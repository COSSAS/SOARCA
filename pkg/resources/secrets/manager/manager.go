package manager

import (
	"fmt"
	"regexp"
	"unicode/utf8"

	models "soarca/pkg/models/resources/secrets"
	"soarca/pkg/resources/secrets"
)

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{0,127}$`)

var kinds = map[models.Kind]bool{
	models.Password:      true,
	models.Token:         true,
	models.SshPrivateKey: true,
	models.Url:           true,
	models.Generic:       true,
}

// Secrets validates input, checks that the backend allows the operation, and
// passes it to a repository. Hand it to the API as secrets.ISecretsManager and
// to the executor as secrets.ISecretsReader.
type Secrets struct {
	repository secrets.ISecretsRepository
}

func New(repository secrets.ISecretsRepository) *Secrets {
	return &Secrets{repository: repository}
}

func (manager *Secrets) Capabilities() (models.Capabilities, error) {
	return manager.repository.Capabilities()
}

func (manager *Secrets) List() ([]models.Metadata, error) {
	if err := manager.require(models.OperationList); err != nil {
		return nil, err
	}
	return manager.repository.List()
}

func (manager *Secrets) Metadata(name string) (models.Metadata, error) {
	if err := manager.require(models.OperationGet); err != nil {
		return models.Metadata{}, err
	}
	return manager.repository.Metadata(name)
}

func (manager *Secrets) Versions(name string) ([]models.VersionInfo, error) {
	if err := manager.require(models.OperationGet); err != nil {
		return nil, err
	}
	return manager.repository.Versions(name)
}

func (manager *Secrets) GetLatestValue(name string) (models.Value, error) {
	if err := manager.require(models.OperationRead); err != nil {
		return models.Value{}, err
	}
	secret, err := manager.repository.Read(name)
	return secret.Value, err
}

func (manager *Secrets) GetValue(name string, version int) (models.Value, error) {
	if err := manager.require(models.OperationRead); err != nil {
		return models.Value{}, err
	}
	secret, err := manager.repository.ReadVersion(name, version)
	return secret.Value, err
}

func (manager *Secrets) Create(name string, kind models.Kind, description string, value models.Value) (models.Metadata, error) {
	if !namePattern.MatchString(name) {
		return models.Metadata{}, fmt.Errorf("%w: name must match %s", models.ErrInvalid, namePattern)
	}
	if err := validate(kind, value); err != nil {
		return models.Metadata{}, err
	}
	if err := manager.require(models.OperationCreate); err != nil {
		return models.Metadata{}, err
	}
	return manager.repository.Create(newSecret(name, kind, description, value))
}

func (manager *Secrets) Update(name string, cas int, kind models.Kind, description string, value models.Value) (models.Metadata, error) {
	if err := validate(kind, value); err != nil {
		return models.Metadata{}, err
	}
	if err := manager.require(models.OperationUpdate); err != nil {
		return models.Metadata{}, err
	}
	return manager.repository.Update(cas, newSecret(name, kind, description, value))
}

func (manager *Secrets) Rollback(name string, cas int, version int) (models.Metadata, error) {
	if err := manager.require(models.OperationRead, models.OperationUpdate); err != nil {
		return models.Metadata{}, err
	}
	secret, err := manager.repository.ReadVersion(name, version)
	if err != nil {
		return models.Metadata{}, err
	}
	return manager.repository.Update(cas, secret)
}

func (manager *Secrets) DeleteVersion(name string, version int) error {
	if err := manager.require(models.OperationDeleteVersion); err != nil {
		return err
	}
	return manager.repository.DeleteVersion(name, version)
}

func (manager *Secrets) UndeleteVersion(name string, version int) error {
	if err := manager.require(models.OperationUndeleteVersion); err != nil {
		return err
	}
	return manager.repository.UndeleteVersion(name, version)
}

func (manager *Secrets) DestroyVersion(name string, version int) error {
	if err := manager.require(models.OperationDestroyVersion); err != nil {
		return err
	}
	return manager.repository.DestroyVersion(name, version)
}

func (manager *Secrets) Delete(name string) error {
	if err := manager.require(models.OperationDelete); err != nil {
		return err
	}
	return manager.repository.Delete(name)
}

// require returns ErrUnsupported unless the backend allows every operation.
func (manager *Secrets) require(operations ...models.Operation) error {
	capabilities, err := manager.repository.Capabilities()
	if err != nil {
		return err
	}
	for _, operation := range operations {
		if !capabilities.Supports(operation) {
			return fmt.Errorf("%w: %s", models.ErrUnsupported, operation)
		}
	}
	return nil
}

func newSecret(name string, kind models.Kind, description string, value models.Value) models.Secret {
	return models.Secret{Name: name, Kind: kind, Description: description, Value: value}
}

func validate(kind models.Kind, value models.Value) error {
	if !kinds[kind] {
		return fmt.Errorf("%w: unknown kind %q", models.ErrInvalid, kind)
	}
	revealed := value.Reveal()
	if len(revealed) == 0 {
		return fmt.Errorf("%w: value is empty", models.ErrInvalid)
	}
	// OpenBao stores values as JSON strings, which cannot hold other bytes.
	if !utf8.Valid(revealed) {
		return fmt.Errorf("%w: value is not valid UTF-8", models.ErrInvalid)
	}
	return nil
}
