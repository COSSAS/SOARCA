package secrets

import (
	"errors"
	"sync"
	"testing"

	"soarca/pkg/models/resources/secrets"
)

func newSecret(name string) secrets.Secret {
	return secrets.Secret{
		Metadata: secrets.Metadata{Name: name, Kind: secrets.Password},
		Value:    secrets.NewValue([]byte("v1")),
	}
}

func value(text string) secrets.Value { return secrets.NewValue([]byte(text)) }

func readVersion(t *testing.T, database *InMemorySecretsDatabase, version int) (string, error) {
	t.Helper()
	secret, err := database.ReadVersion("db", version)
	return string(secret.Value.Reveal()), err
}

func TestCreateAndRead(t *testing.T) {
	database := New(0)

	meta, err := database.Create(newSecret("db"))
	if err != nil || meta.Version != 1 || meta.OldestVersion != 1 || meta.Created.IsZero() {
		t.Fatalf("create: %+v, %v", meta, err)
	}
	secret, err := database.Read("db")
	if err != nil || string(secret.Value.Reveal()) != "v1" {
		t.Fatalf("read: %v", err)
	}
	if _, err := database.Create(newSecret("db")); !errors.Is(err, secrets.ErrExists) {
		t.Fatalf("duplicate: got %v", err)
	}
	if _, err := database.Read("missing"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("missing: got %v", err)
	}
}

func TestUpdateKeepsVersions(t *testing.T) {
	database := New(0)
	if _, err := database.Create(newSecret("db")); err != nil {
		t.Fatal(err)
	}

	meta, err := database.Update("db", 1, value("v2"))
	if err != nil || meta.Version != 2 || meta.OldestVersion != 1 {
		t.Fatalf("update: %+v, %v", meta, err)
	}
	if got, err := readVersion(t, database, 1); err != nil || got != "v1" {
		t.Fatalf("version 1: %q, %v", got, err)
	}
	if got, err := readVersion(t, database, 2); err != nil || got != "v2" {
		t.Fatalf("version 2: %q, %v", got, err)
	}
	for _, missing := range []int{0, 3, -1} {
		if _, err := readVersion(t, database, missing); !errors.Is(err, secrets.ErrNotFound) {
			t.Fatalf("version %d: got %v", missing, err)
		}
	}

	_, err = database.Update("db", 1, value("stale"))
	var conflict *secrets.ConflictError
	if !errors.Is(err, secrets.ErrConflict) || !errors.As(err, &conflict) || conflict.Current != 2 {
		t.Fatalf("stale update: got %v", err)
	}
	if _, err := database.Update("missing", 1, value("x")); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("missing: got %v", err)
	}
}

func TestMaxVersionsTrimsOldest(t *testing.T) {
	database := New(2)
	if _, err := database.Create(newSecret("db")); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Update("db", 1, value("v2")); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Update("db", 2, value("v3")); err != nil {
		t.Fatal(err)
	}

	meta, err := database.Metadata("db")
	if err != nil || meta.Version != 3 || meta.OldestVersion != 2 {
		t.Fatalf("metadata: %+v, %v", meta, err)
	}
	if _, err := readVersion(t, database, 1); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("trimmed version: got %v", err)
	}
	if got, err := readVersion(t, database, 2); err != nil || got != "v2" {
		t.Fatalf("version 2: %q, %v", got, err)
	}
	if stored := len(database.secrets["db"].versions); stored != 2 {
		t.Fatalf("stored versions: %d, want 2", stored)
	}
}

func TestDeleteAndUndeleteVersion(t *testing.T) {
	database := New(0)
	if _, err := database.Create(newSecret("db")); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Update("db", 1, value("v2")); err != nil {
		t.Fatal(err)
	}

	if err := database.DeleteVersion("db", 2); err != nil {
		t.Fatal(err)
	}
	// The newest version is deleted: Read must not fall back to version 1.
	if _, err := database.Read("db"); !errors.Is(err, secrets.ErrDeleted) {
		t.Fatalf("read latest: got %v", err)
	}
	if meta, err := database.Metadata("db"); err != nil || meta.Version != 2 {
		t.Fatalf("metadata: %+v, %v", meta, err)
	}
	if got, err := readVersion(t, database, 1); err != nil || got != "v1" {
		t.Fatalf("version 1: %q, %v", got, err)
	}

	if err := database.UndeleteVersion("db", 2); err != nil {
		t.Fatal(err)
	}
	if got, err := readVersion(t, database, 2); err != nil || got != "v2" {
		t.Fatalf("undeleted: %q, %v", got, err)
	}
	if err := database.DeleteVersion("db", 9); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("missing version: got %v", err)
	}
}

func TestDestroyVersion(t *testing.T) {
	database := New(0)
	if _, err := database.Create(newSecret("db")); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Update("db", 1, value("v2")); err != nil {
		t.Fatal(err)
	}

	if err := database.DestroyVersion("db", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := readVersion(t, database, 1); !errors.Is(err, secrets.ErrDestroyed) {
		t.Fatalf("read destroyed: got %v", err)
	}
	if err := database.UndeleteVersion("db", 1); !errors.Is(err, secrets.ErrDestroyed) {
		t.Fatalf("undelete destroyed: got %v", err)
	}
	if !database.secrets["db"].versions[0].value.IsEmpty() {
		t.Fatal("destroyed value is still stored")
	}

	infos, err := database.Versions("db")
	if err != nil || len(infos) != 2 {
		t.Fatalf("versions: %+v, %v", infos, err)
	}
	if infos[0].Version != 1 || !infos[0].Destroyed || infos[1].Version != 2 || infos[1].Destroyed {
		t.Fatalf("versions: %+v", infos)
	}
}

func TestListAndDelete(t *testing.T) {
	database := New(0)
	for _, name := range []string{"b", "a"} {
		if _, err := database.Create(newSecret(name)); err != nil {
			t.Fatal(err)
		}
	}

	list, err := database.List()
	if err != nil || len(list) != 2 || list[0].Name != "a" || list[1].Name != "b" {
		t.Fatalf("list: %+v", list)
	}
	if err := database.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if err := database.Delete("a"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("second delete: got %v", err)
	}
	if _, err := database.Versions("a"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("versions of deleted secret: got %v", err)
	}
}

// Run with -race. Only one of the concurrent writers with the same cas may win.
func TestConcurrentUpdates(t *testing.T) {
	database := New(0)
	if _, err := database.Create(newSecret("db")); err != nil {
		t.Fatal(err)
	}

	var wins sync.WaitGroup
	var mutex sync.Mutex
	won := 0
	for range 20 {
		wins.Add(1)
		go func() {
			defer wins.Done()
			if _, err := database.Update("db", 1, value("x")); err == nil {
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
	if won != 1 {
		t.Fatalf("%d writers won, want 1", won)
	}
}
