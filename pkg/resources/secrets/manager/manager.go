package manager

import (
	"fmt"
	"regexp"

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

// Secrets validates input and passes it to a repository. Hand it to the API
// as secrets.ISecretsManager and to the executor as secrets.ISecretsReader.
type Secrets struct {
	repository secrets.ISecretsRepository
}

func New(repository secrets.ISecretsRepository) *Secrets {
	return &Secrets{repository: repository}
}

func (manager *Secrets) List() ([]models.Metadata, error) {
	return manager.repository.List()
}

func (manager *Secrets) Metadata(name string) (models.Metadata, error) {
	return manager.repository.Metadata(name)
}

func (manager *Secrets) Versions(name string) ([]models.VersionInfo, error) {
	return manager.repository.Versions(name)
}

func (manager *Secrets) GetLatestValue(name string) (models.Value, error) {
	secret, err := manager.repository.Read(name)
	return secret.Value, err
}

func (manager *Secrets) GetValue(name string, version int) (models.Value, error) {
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
	return manager.repository.Create(newSecret(name, kind, description, value))
}

func (manager *Secrets) Update(name string, cas int, kind models.Kind, description string, value models.Value) (models.Metadata, error) {
	if err := validate(kind, value); err != nil {
		return models.Metadata{}, err
	}
	return manager.repository.Update(cas, newSecret(name, kind, description, value))
}

func (manager *Secrets) Rollback(name string, cas int, version int) (models.Metadata, error) {
	secret, err := manager.repository.ReadVersion(name, version)
	if err != nil {
		return models.Metadata{}, err
	}
	return manager.repository.Update(cas, secret)
}

func (manager *Secrets) DeleteVersion(name string, version int) error {
	return manager.repository.DeleteVersion(name, version)
}

func (manager *Secrets) UndeleteVersion(name string, version int) error {
	return manager.repository.UndeleteVersion(name, version)
}

func (manager *Secrets) DestroyVersion(name string, version int) error {
	return manager.repository.DestroyVersion(name, version)
}

func (manager *Secrets) Delete(name string) error {
	return manager.repository.Delete(name)
}

func newSecret(name string, kind models.Kind, description string, value models.Value) models.Secret {
	return models.Secret{
		Name:        name,
		VersionInfo: models.VersionInfo{Kind: kind, Description: description},
		Value:       value,
	}
}

func validate(kind models.Kind, value models.Value) error {
	if !kinds[kind] {
		return fmt.Errorf("%w: unknown kind %q", models.ErrInvalid, kind)
	}
	if value.IsEmpty() {
		return fmt.Errorf("%w: value is empty", models.ErrInvalid)
	}
	return nil
}
