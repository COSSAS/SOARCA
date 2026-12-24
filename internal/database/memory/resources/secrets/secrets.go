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

type entry struct {
	created  time.Time
	modified time.Time
	versions []secrets.Secret // oldest first, never empty, numbered without gaps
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

func (database *InMemorySecretsDatabase) Capabilities() (secrets.Capabilities, error) {
	return secrets.Capabilities{Backend: "internal", Operations: slices.Clone(secrets.AllOperations)}, nil
}

func (database *InMemorySecretsDatabase) List() ([]secrets.Metadata, error) {
	database.mutex.RLock()
	defer database.mutex.RUnlock()

	list := make([]secrets.Metadata, 0, len(database.secrets))
	for _, entry := range database.secrets {
		list = append(list, entry.metadata())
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
	return entry.metadata(), nil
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
		infos[i] = visible(stored.VersionInfo)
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
	return entry.read(entry.newest().Version)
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
	created := &entry{created: now}
	created.add(secret, 1, now)
	database.secrets[secret.Name] = created
	return created.metadata(), nil
}

func (database *InMemorySecretsDatabase) Update(cas int, secret secrets.Secret) (secrets.Metadata, error) {
	database.mutex.Lock()
	defer database.mutex.Unlock()

	entry, ok := database.secrets[secret.Name]
	if !ok {
		return secrets.Metadata{}, secrets.ErrNotFound
	}
	if current := entry.newest().Version; current != cas {
		return secrets.Metadata{}, &secrets.ConflictError{Current: current}
	}
	entry.add(secret, cas+1, time.Now().UTC())
	if len(entry.versions) > database.maxVersions {
		// Clear the slot first, or the old value stays reachable through
		// the backing array.
		entry.versions[0] = secrets.Secret{}
		entry.versions = entry.versions[1:]
	}
	return entry.metadata(), nil
}

func (database *InMemorySecretsDatabase) DeleteVersion(name string, version int) error {
	return database.change(name, version, func(stored *secrets.Secret) {
		stored.Deleted = true
	})
}

func (database *InMemorySecretsDatabase) UndeleteVersion(name string, version int) error {
	return database.change(name, version, func(stored *secrets.Secret) {
		stored.Deleted = false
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
	stored.Value = secrets.Value{}
	stored.Destroyed = true
	database.secrets[name].modified = time.Now().UTC()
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
func (database *InMemorySecretsDatabase) change(name string, version int, apply func(*secrets.Secret)) error {
	database.mutex.Lock()
	defer database.mutex.Unlock()

	stored, err := database.find(name, version)
	if err != nil {
		return err
	}
	if stored.Destroyed {
		return secrets.ErrDestroyed
	}
	apply(stored)
	database.secrets[name].modified = time.Now().UTC()
	return nil
}

// find returns a stored version. The caller holds the lock.
func (database *InMemorySecretsDatabase) find(name string, version int) (*secrets.Secret, error) {
	entry, ok := database.secrets[name]
	if !ok {
		return nil, secrets.ErrNotFound
	}
	return entry.find(version)
}

func (entry *entry) newest() secrets.Secret {
	return entry.versions[len(entry.versions)-1]
}

func (entry *entry) metadata() secrets.Metadata {
	newest := visible(entry.newest().VersionInfo)
	return secrets.Metadata{
		Name:          entry.newest().Name,
		Kind:          newest.Kind,
		Description:   newest.Description,
		Version:       newest.Version,
		OldestVersion: entry.versions[0].Version,
		Created:       entry.created,
		Modified:      entry.modified,
	}
}

// visible hides the kind and description of a deleted or destroyed version,
// as OpenBao does: it keeps them with the value.
func visible(info secrets.VersionInfo) secrets.VersionInfo {
	if info.Deleted || info.Destroyed {
		info.Kind = ""
		info.Description = ""
	}
	return info
}

// add stores secret as the newest version.
func (entry *entry) add(secret secrets.Secret, version int, now time.Time) {
	secret.Version = version
	secret.Created = now
	secret.Deleted = false
	secret.Destroyed = false
	entry.versions = append(entry.versions, secret)
	entry.modified = now
}

func (entry *entry) find(number int) (*secrets.Secret, error) {
	index := number - entry.versions[0].Version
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
	case stored.Destroyed:
		return secrets.Secret{}, secrets.ErrDestroyed
	case stored.Deleted:
		return secrets.Secret{}, secrets.ErrDeleted
	}
	return *stored, nil
}
