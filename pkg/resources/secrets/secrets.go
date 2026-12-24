package secrets

import (
	models "soarca/pkg/models/resources/secrets"
)

// ISecretsRepository stores secrets. It owns the version counter and the
// timestamps, so the check-and-set on Update is atomic with the write.
type ISecretsRepository interface {
	// Capabilities returns ErrUnavailable while the backend cannot be reached.
	Capabilities() (models.Capabilities, error)
	List() ([]models.Metadata, error)
	Metadata(name string) (models.Metadata, error)
	Versions(name string) ([]models.VersionInfo, error)
	// Read returns the newest version, or its error if that version is
	// deleted or destroyed. It never falls back to an older version.
	Read(name string) (models.Secret, error)
	ReadVersion(name string, version int) (models.Secret, error)
	// Create and Update use Name, Kind, Description and Value; they set the
	// rest.
	Create(secret models.Secret) (models.Metadata, error)
	// Update adds a new version if cas equals the current version.
	Update(cas int, secret models.Secret) (models.Metadata, error)
	DeleteVersion(name string, version int) error
	UndeleteVersion(name string, version int) error
	DestroyVersion(name string, version int) error
	// Delete removes the secret and all its versions. Creating it again starts
	// at version 1, so a cas from before the delete can match the new secret.
	Delete(name string) error
}

// ISecretsManager is what the API gets. It cannot return a value.
type ISecretsManager interface {
	Capabilities() (models.Capabilities, error)
	List() ([]models.Metadata, error)
	Metadata(name string) (models.Metadata, error)
	Versions(name string) ([]models.VersionInfo, error)
	Create(name string, kind models.Kind, description string, value models.Value) (models.Metadata, error)
	Update(name string, cas int, kind models.Kind, description string, value models.Value) (models.Metadata, error)
	// Rollback adds a new version that copies the kind, description and value
	// of an older one, if cas equals the current version.
	// Destroying the older version afterwards does not destroy this copy.
	Rollback(name string, cas int, version int) (models.Metadata, error)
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
