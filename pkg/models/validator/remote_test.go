package validator

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"soarca/pkg/models/cacao"

	"github.com/go-playground/assert/v2"
)

// Serves the embedded schemas over https, the way raw.githubusercontent.com
// serves the OASIS ones.
func TestRemoteSchemaOverHttps(t *testing.T) {
	schemaFiles, err := fs.Sub(schemas, schemaRoot)
	assert.Equal(t, err, nil)
	var requests atomic.Int32
	fileServer := http.FileServer(http.FS(schemaFiles))
	server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		fileServer.ServeHTTP(writer, request)
	}))
	defer server.Close()

	// The loader's client uses the default transport; make it trust the
	// test server's certificate.
	defaultTransport := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	defer func() { http.DefaultTransport = defaultTransport }()

	SetRemoteSchemaUrl(server.URL + "/playbook.json")
	defer SetRemoteSchemaUrl("")

	validPlaybook, err := os.ReadFile(PB_PATH + "playbook.json")
	assert.Equal(t, err, nil)
	assert.Equal(t, IsValidCacaoJson(validPlaybook), nil)
	requestsAfterFirstValidation := requests.Load()

	invalidPlaybook, err := os.ReadFile(PB_PATH + "invalid_playbook.json")
	assert.Equal(t, err, nil)
	err = IsValidCacaoJson(invalidPlaybook)
	assert.NotEqual(t, err, nil)
	assert.Equal(t, strings.Contains(err.Error(), "value must be 'http-api'"), true)

	// The second validation reuses the compiled schema.
	assert.Equal(t, requests.Load(), requestsAfterFirstValidation)
}

func TestRemoteSchemaNotFound(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()

	defaultTransport := http.DefaultTransport
	http.DefaultTransport = server.Client().Transport
	defer func() { http.DefaultTransport = defaultTransport }()

	SetRemoteSchemaUrl(server.URL + "/playbook.json")
	defer SetRemoteSchemaUrl("")

	validPlaybook, err := os.ReadFile(PB_PATH + "playbook.json")
	assert.Equal(t, err, nil)
	err = IsValidCacaoJson(validPlaybook)
	assert.NotEqual(t, err, nil)
	var invalid *cacao.ValidationError
	assert.Equal(t, errors.As(err, &invalid), false)
	assert.Equal(t, errors.Is(err, ErrInvalidJson), false)
	assert.Equal(t, strings.Contains(err.Error(), "returned status 404"), true)
}

func TestRemoteSchemaUrlDefaultsToEmbedded(t *testing.T) {
	assert.Equal(t, RemoteSchemaUrl(), "")
}
