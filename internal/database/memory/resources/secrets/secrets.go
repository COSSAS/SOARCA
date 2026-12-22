package secrets

import (
	"slices"
	"strings"
	"sync"
	"time"

	"soarca/pkg/models/resources/secrets"
)

// DefaultMaxVersions is used when New gets a value below 1.
const DefaultMaxVersions = 10

type secretVersion struct {
	value     secrets.Value
	created   time.Time
	deleted   bool // soft delete: the value is kept and can be undeleted
	destroyed bool // the value is dropped for good
}

type entry struct {
	metadata secrets.Metadata // Version is the newest, OldestVersion is versions[0]
	versions []secretVersion  // versions[i] is version OldestVersion + i
}

// InMemorySecretsDatabase keeps the newest maxVersions versions of each
// secret. Everything is lost on restart.
type InMemorySecretsDatabase struct {
	mutex       sync.RWMutex
	secrets     map[string]*entry
	maxVersions int
}

func New(maxVersions int) *InMemorySecretsDatabase {
	if maxVersions < 1 {
		maxVersions = DefaultMaxVersions
	}
	return &InMemorySecretsDatabase{secrets: make(map[string]*entry), maxVersions: maxVersions}
}

func (database *InMemorySecretsDatabase) List() ([]secrets.Metadata, error) {
	database.mutex.RLock()
	defer database.mutex.RUnlock()

	list := make([]secrets.Metadata, 0, len(database.secrets))
	for _, entry := range database.secrets {
		list = append(list, entry.metadata)
	}
	slices.SortFunc(list, func(a, b secrets.Metadata) int { return strings.Compare(a.Name, b.Name) })
	return list, nil
}

func (database *InMemorySecretsDatabase) Metadata(name string) (secrets.Metadata, error) {
	database.mutex.RLock()
	defer database.mutex.RUnlock()

	entry, ok := database.secrets[name]
	if !ok {
		return secrets.Metadata{}, secrets.ErrNotFound
	}
	return entry.metadata, nil
}

func (database *InMemorySecretsDatabase) Versions(name string) ([]secrets.VersionInfo, error) {
	database.mutex.RLock()
	defer database.mutex.RUnlock()

	entry, ok := database.secrets[name]
	if !ok {
		return nil, secrets.ErrNotFound
	}
	infos := make([]secrets.VersionInfo, len(entry.versions))
	for i, stored := range entry.versions {
		infos[i] = secrets.VersionInfo{
			Version:   entry.metadata.OldestVersion + i,
			Created:   stored.created,
			Deleted:   stored.deleted,
			Destroyed: stored.destroyed,
		}
	}
	return infos, nil
}

func (database *InMemorySecretsDatabase) Read(name string) (secrets.Secret, error) {
	database.mutex.RLock()
	defer database.mutex.RUnlock()

	entry, ok := database.secrets[name]
	if !ok {
		return secrets.Secret{}, secrets.ErrNotFound
	}
	return entry.read(entry.metadata.Version)
}

func (database *InMemorySecretsDatabase) ReadVersion(name string, version int) (secrets.Secret, error) {
	database.mutex.RLock()
	defer database.mutex.RUnlock()

	entry, ok := database.secrets[name]
	if !ok {
		return secrets.Secret{}, secrets.ErrNotFound
	}
	return entry.read(version)
}

func (database *InMemorySecretsDatabase) Create(secret secrets.Secret) (secrets.Metadata, error) {
	database.mutex.Lock()
	defer database.mutex.Unlock()

	if _, ok := database.secrets[secret.Name]; ok {
		return secrets.Metadata{}, secrets.ErrExists
	}
	now := time.Now().UTC()
	metadata := secret.Metadata
	metadata.Version = 1
	metadata.OldestVersion = 1
	metadata.Created = now
	metadata.Modified = now
	database.secrets[secret.Name] = &entry{
		metadata: metadata,
		versions: []secretVersion{{value: secret.Value, created: now}},
	}
	return metadata, nil
}

func (database *InMemorySecretsDatabase) Update(name string, cas int, value secrets.Value) (secrets.Metadata, error) {
	database.mutex.Lock()
	defer database.mutex.Unlock()

	entry, ok := database.secrets[name]
	if !ok {
		return secrets.Metadata{}, secrets.ErrNotFound
	}
	if entry.metadata.Version != cas {
		return secrets.Metadata{}, &secrets.ConflictError{Current: entry.metadata.Version}
	}
	now := time.Now().UTC()
	entry.versions = append(entry.versions, secretVersion{value: value, created: now})
	entry.metadata.Version++
	entry.metadata.Modified = now
	if len(entry.versions) > database.maxVersions {
		// Clear the slot first, or the old value stays reachable through
		// the backing array.
		entry.versions[0] = secretVersion{}
		entry.versions = entry.versions[1:]
		entry.metadata.OldestVersion++
	}
	return entry.metadata, nil
}

func (database *InMemorySecretsDatabase) DeleteVersion(name string, version int) error {
	return database.change(name, version, func(stored *secretVersion) {
		stored.deleted = true
	})
}

func (database *InMemorySecretsDatabase) UndeleteVersion(name string, version int) error {
	return database.change(name, version, func(stored *secretVersion) {
		stored.deleted = false
	})
}

// DestroyVersion drops the reference to the value. Go cannot promise the
// memory is wiped, only that nothing points to it any more.
func (database *InMemorySecretsDatabase) DestroyVersion(name string, version int) error {
	database.mutex.Lock()
	defer database.mutex.Unlock()

	stored, err := database.find(name, version)
	if err != nil {
		return err
	}
	stored.value = secrets.Value{}
	stored.destroyed = true
	database.secrets[name].metadata.Modified = time.Now().UTC()
	return nil
}

func (database *InMemorySecretsDatabase) Delete(name string) error {
	database.mutex.Lock()
	defer database.mutex.Unlock()

	if _, ok := database.secrets[name]; !ok {
		return secrets.ErrNotFound
	}
	delete(database.secrets, name)
	return nil
}

// change applies a delete or undelete. A destroyed version cannot change.
func (database *InMemorySecretsDatabase) change(name string, version int, apply func(*secretVersion)) error {
	database.mutex.Lock()
	defer database.mutex.Unlock()

	stored, err := database.find(name, version)
	if err != nil {
		return err
	}
	if stored.destroyed {
		return secrets.ErrDestroyed
	}
	apply(stored)
	database.secrets[name].metadata.Modified = time.Now().UTC()
	return nil
}

// find returns a stored version. The caller holds the lock.
func (database *InMemorySecretsDatabase) find(name string, version int) (*secretVersion, error) {
	entry, ok := database.secrets[name]
	if !ok {
		return nil, secrets.ErrNotFound
	}
	return entry.find(version)
}

func (entry *entry) find(number int) (*secretVersion, error) {
	index := number - entry.metadata.OldestVersion
	if index < 0 || index >= len(entry.versions) {
		return nil, secrets.ErrNotFound
	}
	return &entry.versions[index], nil
}

func (entry *entry) read(number int) (secrets.Secret, error) {
	stored, err := entry.find(number)
	switch {
	case err != nil:
		return secrets.Secret{}, err
	case stored.destroyed:
		return secrets.Secret{}, secrets.ErrDestroyed
	case stored.deleted:
		return secrets.Secret{}, secrets.ErrDeleted
	}
	return secrets.Secret{Metadata: entry.metadata, Value: stored.value}, nil
}
