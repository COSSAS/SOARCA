package manager_test

import (
	"errors"
	"testing"

	memorysecrets "soarca/internal/database/memory/resources/secrets"
	models "soarca/pkg/models/resources/secrets"
	"soarca/pkg/resources/secrets"
	"soarca/pkg/resources/secrets/manager"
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
