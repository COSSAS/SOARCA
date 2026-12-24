package secrets

import (
	"errors"
	"net/url"
	"slices"
	"testing"
	"time"

	"soarca/pkg/models/resources/secrets"

	"github.com/openbao/openbao/api/v2"
)

func TestSecretFrom(t *testing.T) {
	created := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	live := &api.KVSecret{
		Data:            map[string]any{"value": "hunter2", "kind": "password", "description": "db login"},
		VersionMetadata: &api.KVVersionMetadata{Version: 3, CreatedTime: created},
	}
	secret, err := secretFrom("db", live)
	if err != nil || string(secret.Value.Reveal()) != "hunter2" || secret.Kind != secrets.Password ||
		secret.Description != "db login" || secret.Version != 3 || !secret.Created.Equal(created) {
		t.Fatalf("live: %+v, %v", secret, err)
	}

	cases := []struct {
		name   string
		stored *api.KVSecret
		want   error
	}{
		{"deleted", &api.KVSecret{VersionMetadata: &api.KVVersionMetadata{Version: 3, DeletionTime: created}}, secrets.ErrDeleted},
		{"destroyed", &api.KVSecret{VersionMetadata: &api.KVVersionMetadata{Version: 3, Destroyed: true}}, secrets.ErrDestroyed},
		{"no value", &api.KVSecret{Data: map[string]any{"kind": "password"}, VersionMetadata: &api.KVVersionMetadata{Version: 3}}, secrets.ErrInvalid},
		{"value not a string", &api.KVSecret{Data: map[string]any{"value": 42}, VersionMetadata: &api.KVVersionMetadata{Version: 3}}, secrets.ErrInvalid},
		{"nothing", nil, secrets.ErrNotFound},
	}
	for _, c := range cases {
		if _, err := secretFrom("db", c.stored); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
}

func TestSecretFromHasNoKindForEntriesSoarcaDidNotWrite(t *testing.T) {
	stored := &api.KVSecret{Data: map[string]any{"value": "x"}, VersionMetadata: &api.KVVersionMetadata{Version: 1}}
	secret, err := secretFrom("db", stored)
	if err != nil || secret.Kind != "" || secret.Description != "" {
		t.Fatalf("got %+v, %v", secret, err)
	}
}

func TestVersionInfos(t *testing.T) {
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	stored := &api.KVMetadata{Versions: map[string]api.KVVersionMetadata{
		"10": {Version: 10},
		"8":  {Version: 8, Destroyed: true},
		"9":  {Version: 9, DeletionTime: now.Add(-time.Minute)},
		"11": {Version: 11, DeletionTime: now.Add(time.Hour)}, // delete_version_after, not yet due
	}}

	infos := versionInfos(stored, now)
	versions := make([]int, len(infos))
	for i, info := range infos {
		versions[i] = info.Version
	}
	if !slices.Equal(versions, []int{8, 9, 10, 11}) {
		t.Fatalf("order: %v", versions)
	}
	if !infos[0].Destroyed || !infos[1].Deleted || infos[2].Deleted || infos[3].Deleted {
		t.Fatalf("states: %+v", infos)
	}
}

func TestMapError(t *testing.T) {
	response := func(status int, messages ...string) error {
		return &api.ResponseError{StatusCode: status, Errors: messages}
	}
	cases := []struct {
		name string
		err  error
		want error
	}{
		{"not found from the client", api.ErrSecretNotFound, secrets.ErrNotFound},
		{"404", response(404), secrets.ErrNotFound},
		{"403", response(403, "permission denied"), secrets.ErrUnsupported},
		{"503", response(503, "sealed"), secrets.ErrUnavailable},
		{"no answer", &url.Error{Op: "Get", URL: "https://bao", Err: errors.New("connection refused")}, secrets.ErrUnavailable},
	}
	for _, c := range cases {
		if got := mapError(c.err); !errors.Is(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	if mapError(nil) != nil {
		t.Error("nil error mapped to an error")
	}
	if got := mapError(response(400, "bad request")); errors.Is(got, secrets.ErrUnavailable) || errors.Is(got, secrets.ErrNotFound) {
		t.Errorf("400: got %v", got)
	}
}

func TestIsConflict(t *testing.T) {
	conflict := &api.ResponseError{StatusCode: 400, Errors: []string{"check-and-set parameter did not match the current version"}}
	if !isConflict(conflict) {
		t.Error("conflict not recognised")
	}
	if isConflict(&api.ResponseError{StatusCode: 400, Errors: []string{"other"}}) {
		t.Error("other 400 taken for a conflict")
	}
	if isConflict(&api.ResponseError{StatusCode: 500, Errors: conflict.Errors}) {
		t.Error("500 taken for a conflict")
	}
	if isConflict(nil) {
		t.Error("nil taken for a conflict")
	}
}

func TestCapabilitiesFrom(t *testing.T) {
	leastPrivilege := map[string][]string{
		"data":              {"create", "update", "read"},
		"metadata":          {"read"},
		"detailed-metadata": {"list"},
	}
	got := capabilitiesFrom(leastPrivilege)
	want := []secrets.Operation{
		secrets.OperationList, secrets.OperationGet, secrets.OperationRead,
		secrets.OperationCreate, secrets.OperationUpdate,
	}
	if !slices.Equal(got.Operations, want) || got.Backend != "openbao" || !got.Production {
		t.Fatalf("least privilege: %+v", got)
	}

	root := map[string][]string{}
	for _, endpoint := range endpoints {
		root[endpoint] = []string{"root"}
	}
	if got := capabilitiesFrom(root); !slices.Equal(got.Operations, secrets.AllOperations) {
		t.Fatalf("root: %v", got.Operations)
	}

	// Without read on data, kinds cannot be shown, so nothing that lists or
	// reads works.
	noData := map[string][]string{"metadata": {"read"}, "detailed-metadata": {"list"}}
	if got := capabilitiesFrom(noData); len(got.Operations) != 0 {
		t.Fatalf("no data access: %v", got.Operations)
	}
}
