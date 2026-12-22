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
		Value:    secrets.NewValue([]byte("hunter2")),
	}
}

func TestCreateAndRead(t *testing.T) {
	database := New()

	meta, err := database.Create(newSecret("db"))
	if err != nil || meta.Version != 1 || meta.OldestVersion != 1 || meta.Created.IsZero() {
		t.Fatalf("create: %+v, %v", meta, err)
	}
	secret, err := database.Read("db")
	if err != nil || string(secret.Value.Reveal()) != "hunter2" {
		t.Fatalf("read: %v", err)
	}
	if _, err := database.Create(newSecret("db")); !errors.Is(err, secrets.ErrExists) {
		t.Fatalf("duplicate: got %v", err)
	}
	if _, err := database.Read("missing"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("missing: got %v", err)
	}
}

func TestUpdateChecksVersion(t *testing.T) {
	database := New()
	database.Create(newSecret("db"))

	meta, err := database.Update("db", 1, secrets.NewValue([]byte("new")))
	if err != nil || meta.Version != 2 || meta.OldestVersion != 2 {
		t.Fatalf("update: %+v, %v", meta, err)
	}

	_, err = database.Update("db", 1, secrets.NewValue([]byte("stale")))
	var conflict *secrets.ConflictError
	if !errors.Is(err, secrets.ErrConflict) || !errors.As(err, &conflict) || conflict.Current != 2 {
		t.Fatalf("stale update: got %v", err)
	}
	if secret, err := database.ReadVersion("db", 2); err != nil || string(secret.Value.Reveal()) != "new" {
		t.Fatalf("read current version: %v", err)
	}
	if _, err := database.ReadVersion("db", 1); !errors.Is(err, secrets.ErrDestroyed) {
		t.Fatalf("read old version: got %v", err)
	}
	if _, err := database.ReadVersion("db", 3); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("read future version: got %v", err)
	}
	if _, err := database.Update("missing", 1, secrets.NewValue([]byte("x"))); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("missing: got %v", err)
	}
}

func TestListAndDelete(t *testing.T) {
	database := New()
	database.Create(newSecret("b"))
	database.Create(newSecret("a"))

	list, _ := database.List()
	if len(list) != 2 || list[0].Name != "a" || list[1].Name != "b" {
		t.Fatalf("list: %+v", list)
	}
	if err := database.Delete("a"); err != nil {
		t.Fatal(err)
	}
	if err := database.Delete("a"); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("second delete: got %v", err)
	}
}

// Run with -race. Only one of the concurrent writers with the same cas may win.
func TestConcurrentUpdates(t *testing.T) {
	database := New()
	database.Create(newSecret("db"))

	var wins sync.WaitGroup
	var mutex sync.Mutex
	won := 0
	for range 20 {
		wins.Add(1)
		go func() {
			defer wins.Done()
			if _, err := database.Update("db", 1, secrets.NewValue([]byte("x"))); err == nil {
				mutex.Lock()
				won++
				mutex.Unlock()
			}
			database.List()
		}()
	}
	wins.Wait()
	if won != 1 {
		t.Fatalf("%d writers won, want 1", won)
	}
}
