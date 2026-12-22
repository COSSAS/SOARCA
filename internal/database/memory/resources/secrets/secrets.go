package secrets

import (
	"slices"
	"strings"
	"sync"
	"time"

	"soarca/pkg/models/resources/secrets"
)

// InMemorySecretsDatabase keeps only the current value of each secret.
// Everything is lost on restart.
type InMemorySecretsDatabase struct {
	mutex   sync.RWMutex
	secrets map[string]secrets.Secret
}

func New() *InMemorySecretsDatabase {
	return &InMemorySecretsDatabase{secrets: make(map[string]secrets.Secret)}
}

func (database *InMemorySecretsDatabase) List() ([]secrets.Metadata, error) {
	database.mutex.RLock()
	defer database.mutex.RUnlock()

	list := make([]secrets.Metadata, 0, len(database.secrets))
	for _, secret := range database.secrets {
		list = append(list, secret.Metadata)
	}
	slices.SortFunc(list, func(a, b secrets.Metadata) int { return strings.Compare(a.Name, b.Name) })
	return list, nil
}

func (database *InMemorySecretsDatabase) Read(name string) (secrets.Secret, error) {
	database.mutex.RLock()
	defer database.mutex.RUnlock()

	secret, ok := database.secrets[name]
	if !ok {
		return secrets.Secret{}, secrets.ErrNotFound
	}
	return secret, nil
}

// ReadVersion returns ErrDestroyed for an older version, since only the
// current value is kept.
func (database *InMemorySecretsDatabase) ReadVersion(name string, version int) (secrets.Secret, error) {
	secret, err := database.Read(name)
	switch {
	case err != nil:
		return secrets.Secret{}, err
	case version == secret.Version:
		return secret, nil
	case version >= 1 && version < secret.Version:
		return secrets.Secret{}, secrets.ErrDestroyed
	default:
		return secrets.Secret{}, secrets.ErrNotFound
	}
}

func (database *InMemorySecretsDatabase) Create(secret secrets.Secret) (secrets.Metadata, error) {
	database.mutex.Lock()
	defer database.mutex.Unlock()

	if _, ok := database.secrets[secret.Name]; ok {
		return secrets.Metadata{}, secrets.ErrExists
	}
	now := time.Now().UTC()
	secret.Version = 1
	secret.OldestVersion = 1
	secret.Created = now
	secret.Modified = now
	database.secrets[secret.Name] = secret
	return secret.Metadata, nil
}

func (database *InMemorySecretsDatabase) Update(name string, cas int, value secrets.Value) (secrets.Metadata, error) {
	database.mutex.Lock()
	defer database.mutex.Unlock()

	secret, ok := database.secrets[name]
	if !ok {
		return secrets.Metadata{}, secrets.ErrNotFound
	}
	if secret.Version != cas {
		return secrets.Metadata{}, &secrets.ConflictError{Current: secret.Version}
	}
	secret.Version++
	secret.OldestVersion = secret.Version // older values are not kept
	secret.Modified = time.Now().UTC()
	secret.Value = value
	database.secrets[name] = secret
	return secret.Metadata, nil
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
