package openbao

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"soarca/internal/config"
	openbaosecrets "soarca/internal/database/openbao/resources/secrets"
	"soarca/pkg/models/resources/secrets"
)

// TestAgainstOpenBao runs the whole lifecycle against a real OpenBao, such as
// the D1 test stack, with a role that may do everything. It skips when
// OPENBAO_ADDR is not set, so make test works without Docker.
func TestAgainstOpenBao(t *testing.T) {
	if os.Getenv("OPENBAO_ADDR") == "" {
		t.Skip("OPENBAO_ADDR is not set; start the OpenBao test stack to run this test")
	}
	loaded, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	database, err := openbaosecrets.New(loaded.Static.OpenBao)
	if err != nil {
		t.Fatal(err)
	}
	waitForLogin(t, database)

	name := fmt.Sprintf("k2-test-%d", time.Now().UnixNano())
	secret := func(value, description string) secrets.Secret {
		return secrets.Secret{
			Name:        name,
			VersionInfo: secrets.VersionInfo{Kind: secrets.Password, Description: description},
			Value:       secrets.NewValue([]byte(value)),
		}
	}
	t.Cleanup(func() { _ = database.Delete(name) })

	meta, err := database.Create(secret("v1", "first"))
	if err != nil || meta.Version != 1 || meta.Kind != secrets.Password {
		t.Fatalf("create: %+v, %v", meta, err)
	}
	if _, err := database.Create(secret("again", "")); !errors.Is(err, secrets.ErrExists) {
		t.Fatalf("duplicate create: got %v", err)
	}

	// The real conflict text, which a fake cannot prove.
	_, err = database.Update(0, secret("stale", ""))
	var conflict *secrets.ConflictError
	if !errors.As(err, &conflict) || conflict.Current != 1 {
		t.Fatalf("update with cas 0: got %v", err)
	}
	if _, err := database.Update(1, secret("v2", "second")); err != nil {
		t.Fatal(err)
	}
	_, err = database.Update(1, secret("stale", ""))
	if !errors.As(err, &conflict) || conflict.Current != 2 {
		t.Fatalf("stale update: got %v", err)
	}
	if _, err := database.Update(1, secrets.Secret{Name: name + "-missing", Value: secrets.NewValue([]byte("x"))}); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("update of a missing secret: got %v", err)
	}

	old, err := database.ReadVersion(name, 1)
	if err != nil || string(old.Value.Reveal()) != "v1" || old.Description != "first" {
		t.Fatalf("read version 1: %+v, %v", old, err)
	}

	// Deleting the newest version hides its kind, and Read does not fall back.
	if err := database.DeleteVersion(name, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Read(name); !errors.Is(err, secrets.ErrDeleted) {
		t.Fatalf("read deleted newest: got %v", err)
	}
	if meta, err := database.Metadata(name); err != nil || meta.Version != 2 || meta.Kind != "" {
		t.Fatalf("metadata with deleted newest: %+v, %v", meta, err)
	}
	infos, err := database.Versions(name)
	if err != nil || len(infos) != 2 || infos[0].Kind != secrets.Password || !infos[1].Deleted || infos[1].Kind != "" {
		t.Fatalf("versions: %+v, %v", infos, err)
	}

	if err := database.UndeleteVersion(name, 2); err != nil {
		t.Fatal(err)
	}
	if latest, err := database.Read(name); err != nil || string(latest.Value.Reveal()) != "v2" {
		t.Fatalf("read undeleted: %v", err)
	}

	if err := database.DestroyVersion(name, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := database.ReadVersion(name, 1); !errors.Is(err, secrets.ErrDestroyed) {
		t.Fatalf("read destroyed: got %v", err)
	}
	if err := database.UndeleteVersion(name, 1); !errors.Is(err, secrets.ErrDestroyed) {
		t.Fatalf("undelete destroyed: got %v", err)
	}
	if err := database.DeleteVersion(name, 99); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("delete missing version: got %v", err)
	}

	list, err := database.List()
	if err != nil || !contains(list, name) {
		t.Fatalf("list: %v", err)
	}
	if err := database.Delete(name); err != nil {
		t.Fatal(err)
	}
	if err := database.Delete(name); !errors.Is(err, secrets.ErrNotFound) {
		t.Fatalf("second delete: got %v", err)
	}
}

func waitForLogin(t *testing.T, database *openbaosecrets.OpenBaoSecretsDatabase) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		_, err := database.Capabilities()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no login to OpenBao within 30s: %v", err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func contains(list []secrets.Metadata, name string) bool {
	for _, metadata := range list {
		if metadata.Name == name {
			return true
		}
	}
	return false
}
