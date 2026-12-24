// Package secrets stores secrets in OpenBao's KV v2 engine. Each version's
// data holds the value, kind and description, so a write is one atomic call.
// Reading a kind or description therefore reads the version's data, and a
// deleted or destroyed version has neither.
package secrets

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"soarca/internal/config"
	"soarca/internal/logger"
	"soarca/pkg/models/resources/secrets"

	"github.com/openbao/openbao/api/auth/approle/v2"
	"github.com/openbao/openbao/api/v2"
)

var component = reflect.TypeOf(OpenBaoSecretsDatabase{}).PkgPath()
var log *logger.Log

func init() {
	log = logger.Logger(component, logger.Info, "", logger.Json)
}

// The client's methods take a context. SOARCA never cancels, so it uses this
// one; the client's own timeout bounds each call.
var background = context.Background()

const (
	retryDelay = 5 * time.Second
	// conflictText is how OpenBao reports a check-and-set mismatch, with
	// status 400. An upgrade that changes it breaks conflict detection, which
	// the integration test catches.
	conflictText = "check-and-set parameter did not match the current version"
)

type OpenBaoSecretsDatabase struct {
	client *api.Client
	kv     *api.KVv2
	auth   *approle.AppRoleAuth
	mount  string
	prefix string

	mutex        sync.RWMutex
	capabilities secrets.Capabilities
	unavailable  error // set until the first login, and after a failed one
}

// New returns at once. It logs in, keeps the token alive and logs in again in
// the background, so SOARCA starts while OpenBao is down; until then every
// call returns ErrUnavailable.
func New(settings config.OpenBao) (*OpenBaoSecretsDatabase, error) {
	clientConfig := api.DefaultConfig()
	if clientConfig.Error != nil {
		return nil, clientConfig.Error
	}
	clientConfig.Address = settings.Address
	clientConfig.Timeout = settings.Timeout
	client, err := api.NewClient(clientConfig)
	if err != nil {
		return nil, err
	}
	auth, err := approle.NewAppRoleAuth(settings.RoleId, &approle.SecretID{FromFile: settings.SecretIdFile})
	if err != nil {
		return nil, err
	}
	database := &OpenBaoSecretsDatabase{
		client:      client,
		kv:          client.KVv2(settings.Mount),
		auth:        auth,
		mount:       settings.Mount,
		prefix:      settings.Prefix,
		unavailable: fmt.Errorf("%w: not logged in to OpenBao yet", secrets.ErrUnavailable),
	}
	go database.run()
	return database, nil
}

func (database *OpenBaoSecretsDatabase) Capabilities() (secrets.Capabilities, error) {
	database.mutex.RLock()
	defer database.mutex.RUnlock()

	if database.unavailable != nil {
		return secrets.Capabilities{}, database.unavailable
	}
	capabilities := database.capabilities
	capabilities.Operations = slices.Clone(capabilities.Operations)
	return capabilities, nil
}

func (database *OpenBaoSecretsDatabase) List() ([]secrets.Metadata, error) {
	list, err := database.kv.ListWithDetails(background, database.prefix+"/")
	if err != nil {
		return nil, mapError(err)
	}
	if list == nil {
		return []secrets.Metadata{}, nil // no secrets under the prefix yet
	}
	result := make([]secrets.Metadata, 0, len(list.Keys))
	for _, name := range list.Keys {
		stored, ok := list.Metadata[name]
		if strings.HasSuffix(name, "/") || !ok || stored == nil {
			continue // a folder, not a secret
		}
		metadata, err := database.withNewest(name, stored)
		if errors.Is(err, secrets.ErrNotFound) {
			continue // removed since the list was taken
		}
		if err != nil {
			return nil, err
		}
		result = append(result, metadata)
	}
	slices.SortFunc(result, func(a, b secrets.Metadata) int { return strings.Compare(a.Name, b.Name) })
	return result, nil
}

func (database *OpenBaoSecretsDatabase) Metadata(name string) (secrets.Metadata, error) {
	stored, err := database.metadata(name)
	if err != nil {
		return secrets.Metadata{}, err
	}
	return database.withNewest(name, stored)
}

func (database *OpenBaoSecretsDatabase) Versions(name string) ([]secrets.VersionInfo, error) {
	stored, err := database.metadata(name)
	if err != nil {
		return nil, err
	}
	infos := versionInfos(stored, time.Now())
	for i, info := range infos {
		if info.Deleted || info.Destroyed {
			continue // the data, and with it the kind, cannot be read
		}
		secret, err := database.ReadVersion(name, info.Version)
		if errors.Is(err, secrets.ErrDeleted) || errors.Is(err, secrets.ErrDestroyed) {
			infos[i].Deleted = errors.Is(err, secrets.ErrDeleted)
			infos[i].Destroyed = errors.Is(err, secrets.ErrDestroyed)
			continue // changed since the metadata was read
		}
		if err != nil {
			return nil, err
		}
		infos[i].Kind = secret.Kind
		infos[i].Description = secret.Description
	}
	return infos, nil
}

func (database *OpenBaoSecretsDatabase) Read(name string) (secrets.Secret, error) {
	stored, err := database.kv.Get(background, database.path(name))
	if err != nil {
		return secrets.Secret{}, mapError(err)
	}
	return secretFrom(name, stored)
}

func (database *OpenBaoSecretsDatabase) ReadVersion(name string, version int) (secrets.Secret, error) {
	if version < 1 {
		return secrets.Secret{}, secrets.ErrNotFound // OpenBao reads 0 as the newest
	}
	stored, err := database.kv.GetVersion(background, database.path(name), version)
	if err != nil {
		return secrets.Secret{}, mapError(err)
	}
	return secretFrom(name, stored)
}

func (database *OpenBaoSecretsDatabase) Create(secret secrets.Secret) (secrets.Metadata, error) {
	put, err := database.kv.Put(background, database.path(secret.Name), dataFrom(secret), api.WithCheckAndSet(0))
	if isConflict(err) {
		return secrets.Metadata{}, secrets.ErrExists
	}
	if err != nil {
		return secrets.Metadata{}, mapError(err)
	}
	return database.written(secret, put)
}

func (database *OpenBaoSecretsDatabase) Update(cas int, secret secrets.Secret) (secrets.Metadata, error) {
	if cas < 1 {
		// OpenBao would create a missing secret on cas 0.
		return secrets.Metadata{}, database.conflict(secret.Name)
	}
	put, err := database.kv.Put(background, database.path(secret.Name), dataFrom(secret), api.WithCheckAndSet(cas))
	if isConflict(err) {
		return secrets.Metadata{}, database.conflict(secret.Name)
	}
	if err != nil {
		return secrets.Metadata{}, mapError(err)
	}
	return database.written(secret, put)
}

// DeleteVersion, UndeleteVersion and DestroyVersion check the version first,
// because OpenBao accepts them silently for a version that does not exist.
func (database *OpenBaoSecretsDatabase) DeleteVersion(name string, version int) error {
	if err := database.changeable(name, version); err != nil {
		return err
	}
	return mapError(database.kv.DeleteVersions(background, database.path(name), []int{version}))
}

func (database *OpenBaoSecretsDatabase) UndeleteVersion(name string, version int) error {
	if err := database.changeable(name, version); err != nil {
		return err
	}
	return mapError(database.kv.Undelete(background, database.path(name), []int{version}))
}

func (database *OpenBaoSecretsDatabase) DestroyVersion(name string, version int) error {
	if _, err := database.version(name, version); err != nil {
		return err
	}
	return mapError(database.kv.Destroy(background, database.path(name), []int{version}))
}

func (database *OpenBaoSecretsDatabase) Delete(name string) error {
	if _, err := database.metadata(name); err != nil {
		return err
	}
	return mapError(database.kv.DeleteMetadata(background, database.path(name)))
}

func (database *OpenBaoSecretsDatabase) path(name string) string {
	return database.prefix + "/" + name
}

func (database *OpenBaoSecretsDatabase) metadata(name string) (*api.KVMetadata, error) {
	stored, err := database.kv.GetMetadata(background, database.path(name))
	if err != nil {
		return nil, mapError(err)
	}
	if stored.CurrentVersion < 1 {
		return nil, secrets.ErrNotFound // metadata without any version
	}
	return stored, nil
}

// withNewest adds the newest version's kind and description to the metadata.
func (database *OpenBaoSecretsDatabase) withNewest(name string, stored *api.KVMetadata) (secrets.Metadata, error) {
	metadata := metadataFrom(name, stored)
	newest, err := database.ReadVersion(name, metadata.Version)
	switch {
	case errors.Is(err, secrets.ErrDeleted), errors.Is(err, secrets.ErrDestroyed):
		return metadata, nil
	case err != nil:
		return secrets.Metadata{}, err
	}
	metadata.Kind = newest.Kind
	metadata.Description = newest.Description
	return metadata, nil
}

// written returns the metadata after a write. Version, kind and description
// come from the write itself, so the value is not read back and a later
// write by someone else cannot mix in.
func (database *OpenBaoSecretsDatabase) written(secret secrets.Secret, put *api.KVSecret) (secrets.Metadata, error) {
	stored, err := database.metadata(secret.Name)
	if err != nil {
		return secrets.Metadata{}, err
	}
	metadata := metadataFrom(secret.Name, stored)
	metadata.Kind = secret.Kind
	metadata.Description = secret.Description
	if put != nil && put.VersionMetadata != nil {
		metadata.Version = put.VersionMetadata.Version
		metadata.Modified = put.VersionMetadata.CreatedTime
	}
	return metadata, nil
}

// conflict returns ErrNotFound for a missing secret, otherwise a
// ConflictError with the current version.
func (database *OpenBaoSecretsDatabase) conflict(name string) error {
	stored, err := database.metadata(name)
	if err != nil {
		return err
	}
	return &secrets.ConflictError{Current: stored.CurrentVersion}
}

func (database *OpenBaoSecretsDatabase) version(name string, version int) (api.KVVersionMetadata, error) {
	stored, err := database.metadata(name)
	if err != nil {
		return api.KVVersionMetadata{}, err
	}
	found, ok := stored.Versions[strconv.Itoa(version)]
	if !ok {
		return api.KVVersionMetadata{}, secrets.ErrNotFound
	}
	return found, nil
}

// changeable returns ErrDestroyed for a version that cannot be deleted or
// undeleted any more.
func (database *OpenBaoSecretsDatabase) changeable(name string, version int) error {
	found, err := database.version(name, version)
	if err == nil && found.Destroyed {
		return secrets.ErrDestroyed
	}
	return err
}

func dataFrom(secret secrets.Secret) map[string]any {
	return map[string]any{
		"value":       string(secret.Value.Reveal()),
		"kind":        string(secret.Kind),
		"description": secret.Description,
	}
}

// secretFrom turns a read version into a Secret. OpenBao answers a deleted or
// destroyed version with its metadata and no data.
func secretFrom(name string, stored *api.KVSecret) (secrets.Secret, error) {
	if stored == nil || stored.VersionMetadata == nil {
		return secrets.Secret{}, secrets.ErrNotFound
	}
	if stored.Data == nil {
		if stored.VersionMetadata.Destroyed {
			return secrets.Secret{}, secrets.ErrDestroyed
		}
		return secrets.Secret{}, secrets.ErrDeleted
	}
	value, ok := stored.Data["value"].(string)
	if !ok {
		return secrets.Secret{}, fmt.Errorf("%w: %s version %d has no value", secrets.ErrInvalid, name, stored.VersionMetadata.Version)
	}
	kind, _ := stored.Data["kind"].(string)
	description, _ := stored.Data["description"].(string)
	return secrets.Secret{
		Name: name,
		VersionInfo: secrets.VersionInfo{
			Version:     stored.VersionMetadata.Version,
			Kind:        secrets.Kind(kind),
			Description: description,
			Created:     stored.VersionMetadata.CreatedTime,
		},
		Value: secrets.NewValue([]byte(value)),
	}, nil
}

func metadataFrom(name string, stored *api.KVMetadata) secrets.Metadata {
	return secrets.Metadata{
		Name:          name,
		Version:       stored.CurrentVersion,
		OldestVersion: stored.OldestVersion,
		Created:       stored.CreatedTime,
		Modified:      stored.UpdatedTime,
	}
}

// versionInfos lists the versions oldest first, without kind and description.
// A deletion time in the future, set by delete_version_after, has not
// happened yet.
func versionInfos(stored *api.KVMetadata, now time.Time) []secrets.VersionInfo {
	infos := make([]secrets.VersionInfo, 0, len(stored.Versions))
	for key, version := range stored.Versions {
		number, err := strconv.Atoi(key)
		if err != nil {
			continue
		}
		infos = append(infos, secrets.VersionInfo{
			Version:   number,
			Created:   version.CreatedTime,
			Deleted:   !version.DeletionTime.IsZero() && !version.DeletionTime.After(now),
			Destroyed: version.Destroyed,
		})
	}
	slices.SortFunc(infos, func(a, b secrets.VersionInfo) int { return a.Version - b.Version })
	return infos
}

func isConflict(err error) bool {
	var response *api.ResponseError
	if !errors.As(err, &response) || response.StatusCode != 400 {
		return false
	}
	return slices.ContainsFunc(response.Errors, func(message string) bool {
		return strings.Contains(message, conflictText)
	})
}

// mapError turns a client error into a secrets error. Errors from OpenBao
// never contain secret values.
func mapError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, api.ErrSecretNotFound) {
		return secrets.ErrNotFound
	}
	var response *api.ResponseError
	if !errors.As(err, &response) {
		return fmt.Errorf("%w: %v", secrets.ErrUnavailable, err) // no answer from OpenBao
	}
	switch {
	case response.StatusCode == 403:
		return fmt.Errorf("%w: OpenBao denied the request", secrets.ErrUnsupported)
	case response.StatusCode == 404:
		return secrets.ErrNotFound
	case response.StatusCode >= 500:
		return fmt.Errorf("%w: %v", secrets.ErrUnavailable, err)
	}
	return fmt.Errorf("openbao: %w", err)
}
