package manager_test

import (
	"errors"
	"testing"

	memorysecrets "soarca/internal/database/memory/resources/secrets"
	models "soarca/pkg/models/resources/secrets"
	"soarca/pkg/resources/secrets"
	"soarca/pkg/resources/secrets/manager"

	"github.com/go-playground/assert/v2"
)

func TestCreateValidates(t *testing.T) {
	service := manager.New(memorysecrets.New(0))
	value := models.NewValue([]byte("hunter2"))

	cases := []struct {
		name  string
		kind  models.Kind
		value models.Value
	}{
		{"Prod_Key", models.Password, value},
		{"", models.Password, value},
		{"db", "certificate", value},
		{"db", models.Password, models.NewValue(nil)},
		{"db", models.Password, models.Value{}},
	}
	for _, c := range cases {
		if _, err := service.Create(c.name, c.kind, "", c.value); !errors.Is(err, models.ErrInvalid) {
			t.Errorf("Create(%q, %q): got %v, want ErrInvalid", c.name, c.kind, err)
		}
	}
}

func TestManagerAndReader(t *testing.T) {
	service := manager.New(memorysecrets.New(0))
	var manager secrets.ISecretsManager = service
	var reader secrets.ISecretsReader = service

	if _, err := manager.Create("db", models.Password, "database login", models.NewValue([]byte("hunter2"))); err != nil {
		t.Fatal(err)
	}
	meta, err := manager.Metadata("db")
	if err != nil || meta.Description != "database login" || meta.Kind != models.Password {
		t.Fatalf("metadata: %+v, %v", meta, err)
	}
	value, err := reader.GetLatestValue("db")
	if err != nil || string(value.Reveal()) != "hunter2" {
		t.Fatalf("read: %v", err)
	}
	value, err = reader.GetValue("db", 1)
	if err != nil || string(value.Reveal()) != "hunter2" {
		t.Fatalf("read version 1: %v", err)
	}
	if err := manager.DeleteVersion("db", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := reader.GetLatestValue("db"); !errors.Is(err, models.ErrDeleted) {
		t.Fatalf("read deleted: got %v", err)
	}
	if meta, err := manager.Metadata("db"); err != nil || meta.Version != 1 {
		t.Fatalf("metadata of deleted version: %+v, %v", meta, err)
	}
	if _, err := manager.Metadata("missing"); !errors.Is(err, models.ErrNotFound) {
		t.Fatalf("missing: got %v", err)
	}
}

func TestUpdateValidates(t *testing.T) {
	service := manager.New(memorysecrets.New(0))
	value := models.NewValue([]byte("hunter2"))
	_, err := service.Create("db", models.Password, "", value)
	assert.Equal(t, err, nil)

	_, err = service.Update("db", 1, "certificate", "", value)
	assert.Equal(t, errors.Is(err, models.ErrInvalid), true)
	_, err = service.Update("db", 1, models.Password, "", models.Value{})
	assert.Equal(t, errors.Is(err, models.ErrInvalid), true)
}

func TestRollback(t *testing.T) {
	service := manager.New(memorysecrets.New(0))
	_, err := service.Create("db", models.Password, "old login", models.NewValue([]byte("old")))
	assert.Equal(t, err, nil)
	_, err = service.Update("db", 1, models.Token, "new login", models.NewValue([]byte("new")))
	assert.Equal(t, err, nil)

	_, err = service.Rollback("db", 1, 1)
	assert.Equal(t, errors.Is(err, models.ErrConflict), true)
	_, err = service.Rollback("db", 2, 9)
	assert.Equal(t, errors.Is(err, models.ErrNotFound), true)

	meta, err := service.Rollback("db", 2, 1)
	assert.Equal(t, err, nil)
	assert.Equal(t, meta.Version, 3)
	assert.Equal(t, meta.Kind, models.Password)
	assert.Equal(t, meta.Description, "old login")
	value, err := service.GetLatestValue("db")
	assert.Equal(t, err, nil)
	assert.Equal(t, string(value.Reveal()), "old")

	// The version that was rolled back is still there.
	value, err = service.GetValue("db", 2)
	assert.Equal(t, err, nil)
	assert.Equal(t, string(value.Reveal()), "new")

	assert.Equal(t, service.DeleteVersion("db", 1), nil)
	_, err = service.Rollback("db", 3, 1)
	assert.Equal(t, errors.Is(err, models.ErrDeleted), true)
}

func TestCreateRejectsValuesThatAreNotUtf8(t *testing.T) {
	service := manager.New(memorysecrets.New(0))
	_, err := service.Create("db", models.Password, "", models.NewValue([]byte{0xff, 0xfe}))
	assert.Equal(t, errors.Is(err, models.ErrInvalid), true)
}

// limited is a backend that allows only some operations, like an OpenBao
// token with a narrow policy.
type limited struct {
	secrets.ISecretsRepository
	operations []models.Operation
	err        error
}

func (repository limited) Capabilities() (models.Capabilities, error) {
	return models.Capabilities{Operations: repository.operations}, repository.err
}

func TestManagerRefusesUnsupportedOperations(t *testing.T) {
	backend := memorysecrets.New(0)
	_, err := backend.Create(models.Secret{Name: "db", VersionInfo: models.VersionInfo{Kind: models.Password}, Value: models.NewValue([]byte("x"))})
	assert.Equal(t, err, nil)
	service := manager.New(limited{ISecretsRepository: backend, operations: []models.Operation{models.OperationList, models.OperationRead}})

	_, err = service.List()
	assert.Equal(t, err, nil)
	_, err = service.GetLatestValue("db")
	assert.Equal(t, err, nil)

	_, err = service.Create("other", models.Password, "", models.NewValue([]byte("x")))
	assert.Equal(t, errors.Is(err, models.ErrUnsupported), true)
	_, err = service.Rollback("db", 1, 1) // needs update as well as read
	assert.Equal(t, errors.Is(err, models.ErrUnsupported), true)
	assert.Equal(t, errors.Is(service.DestroyVersion("db", 1), models.ErrUnsupported), true)
}

func TestManagerReportsAnUnavailableBackend(t *testing.T) {
	service := manager.New(limited{ISecretsRepository: memorysecrets.New(0), err: models.ErrUnavailable})
	_, err := service.GetLatestValue("db")
	assert.Equal(t, errors.Is(err, models.ErrUnavailable), true)
}
