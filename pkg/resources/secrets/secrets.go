package secrets

import (
	models "soarca/pkg/models/resources/secrets"
)

// ISecretsRepository stores secrets. It owns the version counter and the
// timestamps, so the check-and-set on Update is atomic with the write.
type ISecretsRepository interface {
	List() ([]models.Metadata, error)
	Metadata(name string) (models.Metadata, error)
	Versions(name string) ([]models.VersionInfo, error)
	// Read returns the newest version, or its error if that version is
	// deleted or destroyed. It never falls back to an older version.
	Read(name string) (models.Secret, error)
	ReadVersion(name string, version int) (models.Secret, error)
	// Create uses Name, Kind, Description and Value; it sets the rest.
	Create(secret models.Secret) (models.Metadata, error)
	// Update adds a new version if cas equals the current version.
	Update(name string, cas int, value models.Value) (models.Metadata, error)
	DeleteVersion(name string, version int) error
	UndeleteVersion(name string, version int) error
	DestroyVersion(name string, version int) error
	Delete(name string) error
}

// ISecretsManager is what the API gets. It cannot return a value.
type ISecretsManager interface {
	List() ([]models.Metadata, error)
	Metadata(name string) (models.Metadata, error)
	Versions(name string) ([]models.VersionInfo, error)
	Create(name string, kind models.Kind, description string, value models.Value) (models.Metadata, error)
	Update(name string, cas int, value models.Value) (models.Metadata, error)
	DeleteVersion(name string, version int) error
	UndeleteVersion(name string, version int) error
	DestroyVersion(name string, version int) error
	Delete(name string) error
}

// ISecretsReader is what the executor gets.
type ISecretsReader interface {
	GetLatestValue(name string) (models.Value, error)
	GetValue(name string, version int) (models.Value, error)
}
