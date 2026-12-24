package secrets

import (
	"errors"
	"sync"
	"testing"

	"soarca/pkg/models/resources/secrets"

	"github.com/go-playground/assert/v2"
)

func newSecret(name string, value string) secrets.Secret {
	return secrets.Secret{
		Name:        name,
		Kind:        secrets.Password,
		Description: "about " + value,
		Value:       secrets.NewValue([]byte(value)),
	}
}

func TestCreateAndRead(t *testing.T) {
	database := New(0)

	meta, err := database.Create(newSecret("db", "v1"))
	assert.Equal(t, err, nil)
	assert.Equal(t, meta.Name, "db")
	assert.Equal(t, meta.Version, 1)
	assert.Equal(t, meta.OldestVersion, 1)
	assert.Equal(t, meta.Created.IsZero(), false)

	secret, err := database.Read("db")
	assert.Equal(t, err, nil)
	assert.Equal(t, string(secret.Value.Reveal()), "v1")

	_, err = database.Create(newSecret("db", "v1"))
	assert.Equal(t, err, secrets.ErrExists)
	_, err = database.Read("missing")
	assert.Equal(t, err, secrets.ErrNotFound)
}

func TestUpdateKeepsVersions(t *testing.T) {
	database := New(0)

	created, err := database.Create(newSecret("db", "v1"))
	assert.Equal(t, err, nil)

	second := newSecret("db", "v2")
	second.Kind = secrets.Token
	meta, err := database.Update(1, second)
	assert.Equal(t, err, nil)
	assert.Equal(t, meta.Version, 2)
	assert.Equal(t, meta.OldestVersion, 1)
	assert.Equal(t, meta.Kind, secrets.Token)
	assert.Equal(t, meta.Description, "about v2")
	assert.Equal(t, meta.Created, created.Created)

	secret, err := database.ReadVersion("db", 1)
	assert.Equal(t, err, nil)
	assert.Equal(t, secret.Version, 1)
	assert.Equal(t, secret.Kind, secrets.Password)
	assert.Equal(t, secret.Description, "about v1")
	assert.Equal(t, string(secret.Value.Reveal()), "v1")

	secret, err = database.ReadVersion("db", 2)
	assert.Equal(t, err, nil)
	assert.Equal(t, secret.Version, 2)
	assert.Equal(t, secret.Kind, secrets.Token)
	assert.Equal(t, secret.Description, "about v2")
	assert.Equal(t, string(secret.Value.Reveal()), "v2")

	for _, missing := range []int{0, 3, -1} {
		_, err = database.ReadVersion("db", missing)
		assert.Equal(t, err, secrets.ErrNotFound)
	}

	_, err = database.Update(1, newSecret("db", "stale"))
	assert.Equal(t, err, &secrets.ConflictError{Current: 2})
	assert.Equal(t, errors.Is(err, secrets.ErrConflict), true)
	_, err = database.Update(1, newSecret("missing", "x"))
	assert.Equal(t, err, secrets.ErrNotFound)
}

func TestMaxVersionsTrimsOldest(t *testing.T) {
	database := New(2)
	_, err := database.Create(newSecret("db", "v1"))
	assert.Equal(t, err, nil)
	_, err = database.Update(1, newSecret("db", "v2"))
	assert.Equal(t, err, nil)
	_, err = database.Update(2, newSecret("db", "v3"))
	assert.Equal(t, err, nil)

	meta, err := database.Metadata("db")
	assert.Equal(t, err, nil)
	assert.Equal(t, meta.Version, 3)
	assert.Equal(t, meta.OldestVersion, 2)

	_, err = database.ReadVersion("db", 1)
	assert.Equal(t, err, secrets.ErrNotFound)
	secret, err := database.ReadVersion("db", 2)
	assert.Equal(t, err, nil)
	assert.Equal(t, string(secret.Value.Reveal()), "v2")
	assert.Equal(t, len(database.secrets["db"].versions), 2)
}

func TestDeleteAndUndeleteVersion(t *testing.T) {
	database := New(0)
	_, err := database.Create(newSecret("db", "v1"))
	assert.Equal(t, err, nil)
	_, err = database.Update(1, newSecret("db", "v2"))
	assert.Equal(t, err, nil)

	err = database.DeleteVersion("db", 2)
	assert.Equal(t, err, nil)

	// The newest version is deleted: Read must not fall back to version 1.
	_, err = database.Read("db")
	assert.Equal(t, err, secrets.ErrDeleted)
	meta, err := database.Metadata("db")
	assert.Equal(t, err, nil)
	assert.Equal(t, meta.Version, 2)
	secret, err := database.ReadVersion("db", 1)
	assert.Equal(t, err, nil)
	assert.Equal(t, string(secret.Value.Reveal()), "v1")

	err = database.UndeleteVersion("db", 2)
	assert.Equal(t, err, nil)
	secret, err = database.ReadVersion("db", 2)
	assert.Equal(t, err, nil)
	assert.Equal(t, string(secret.Value.Reveal()), "v2")

	err = database.DeleteVersion("db", 9)
	assert.Equal(t, err, secrets.ErrNotFound)
}

func TestDestroyVersion(t *testing.T) {
	database := New(0)
	_, err := database.Create(newSecret("db", "v1"))
	assert.Equal(t, err, nil)
	_, err = database.Update(1, newSecret("db", "v2"))
	assert.Equal(t, err, nil)

	err = database.DestroyVersion("db", 1)
	assert.Equal(t, err, nil)
	_, err = database.ReadVersion("db", 1)
	assert.Equal(t, err, secrets.ErrDestroyed)
	err = database.UndeleteVersion("db", 1)
	assert.Equal(t, err, secrets.ErrDestroyed)
	assert.Equal(t, database.secrets["db"].versions[0].Value.IsEmpty(), true)

	infos, err := database.Versions("db")
	assert.Equal(t, err, nil)
	assert.Equal(t, len(infos), 2)
	assert.Equal(t, infos[0].Version, 1)
	assert.Equal(t, infos[0].Destroyed, true)
	assert.Equal(t, infos[1].Version, 2)
	assert.Equal(t, infos[1].Destroyed, false)
}

func TestListAndDelete(t *testing.T) {
	database := New(0)
	for _, name := range []string{"b", "a"} {
		_, err := database.Create(newSecret(name, "v1"))
		assert.Equal(t, err, nil)
	}

	list, err := database.List()
	assert.Equal(t, err, nil)
	assert.Equal(t, len(list), 2)
	assert.Equal(t, list[0].Name, "a")
	assert.Equal(t, list[1].Name, "b")

	err = database.Delete("a")
	assert.Equal(t, err, nil)
	err = database.Delete("a")
	assert.Equal(t, err, secrets.ErrNotFound)
	_, err = database.Versions("a")
	assert.Equal(t, err, secrets.ErrNotFound)
}

// Run with -race. Only one of the concurrent writers with the same cas may win.
func TestConcurrentUpdates(t *testing.T) {
	database := New(0)
	_, err := database.Create(newSecret("db", "v1"))
	assert.Equal(t, err, nil)

	var wins sync.WaitGroup
	var mutex sync.Mutex
	won := 0
	for range 20 {
		wins.Add(1)
		// assert stops the test, which Go only allows from the test goroutine,
		// so use t.Error in here.
		go func() {
			defer wins.Done()
			if _, err := database.Update(1, newSecret("db", "x")); err == nil {
				mutex.Lock()
				won++
				mutex.Unlock()
			}
			if _, err := database.List(); err != nil {
				t.Error(err)
			}
			if _, err := database.Versions("db"); err != nil {
				t.Error(err)
			}
			if err := database.DeleteVersion("db", 1); err != nil {
				t.Error(err)
			}
		}()
	}
	wins.Wait()
	assert.Equal(t, won, 1)
}

// Kind and description are stored with the value, as on OpenBao, so they are
// hidden while a version is deleted and gone once it is destroyed.
func TestDeletedVersionHidesKindAndDescription(t *testing.T) {
	database := New(0)
	_, err := database.Create(newSecret("db", "v1"))
	assert.Equal(t, err, nil)
	second := newSecret("db", "v2")
	second.Kind = secrets.Token
	_, err = database.Update(1, second)
	assert.Equal(t, err, nil)

	assert.Equal(t, database.DeleteVersion("db", 2), nil)
	meta, err := database.Metadata("db")
	assert.Equal(t, err, nil)
	assert.Equal(t, meta.Kind, secrets.Kind(""))
	assert.Equal(t, meta.Description, "")
	infos, err := database.Versions("db")
	assert.Equal(t, err, nil)
	assert.Equal(t, infos[0].Kind, secrets.Password)
	assert.Equal(t, infos[1].Kind, secrets.Kind(""))

	assert.Equal(t, database.UndeleteVersion("db", 2), nil)
	meta, err = database.Metadata("db")
	assert.Equal(t, err, nil)
	assert.Equal(t, meta.Kind, secrets.Token)
	assert.Equal(t, meta.Description, "about v2")

	assert.Equal(t, database.DestroyVersion("db", 1), nil)
	infos, err = database.Versions("db")
	assert.Equal(t, err, nil)
	assert.Equal(t, infos[0].Kind, secrets.Kind(""))
	assert.Equal(t, infos[0].Description, "")
}

func TestCapabilitiesAllowEverything(t *testing.T) {
	capabilities, err := New(0).Capabilities()
	assert.Equal(t, err, nil)
	assert.Equal(t, capabilities.Backend, "internal")
	assert.Equal(t, capabilities.Production, false)
	for _, operation := range secrets.AllOperations {
		assert.Equal(t, capabilities.Supports(operation), true)
	}

	// The list is a copy.
	capabilities.Operations[0] = "changed"
	again, _ := New(0).Capabilities()
	assert.Equal(t, again.Operations[0], secrets.OperationList)
}
