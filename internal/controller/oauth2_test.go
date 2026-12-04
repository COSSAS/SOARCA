package controller

import (
	"os"
	"path/filepath"
	"testing"

	"soarca/internal/config"

	"github.com/go-playground/assert/v2"
)

func controllerWithClientsFile(path string) *Controller {
	return &Controller{configuration: &config.Config{Static: config.Static{Oauth2: config.Oauth2{ClientsFile: path}}}}
}

func TestNoOauth2ClientsFile(t *testing.T) {
	controller := controllerWithClientsFile("")

	assert.Equal(t, controller.setupOauth2Clients(), nil)
	assert.Equal(t, controller.oauth2Tokens, nil)
}

func TestOauth2ClientsAreLoaded(t *testing.T) {
	t.Setenv("TEST_CLIENT_SECRET", "secret")
	path := filepath.Join(t.TempDir(), "oauth2-clients.json")
	content := `[{"id":"ticketing","token_url":"https://auth.example.com/oauth2/token","client_id":"soarca","client_secret_env":"TEST_CLIENT_SECRET"}]`
	assert.Equal(t, os.WriteFile(path, []byte(content), 0o600), nil)
	controller := controllerWithClientsFile(path)

	assert.Equal(t, controller.setupOauth2Clients(), nil)
	assert.NotEqual(t, controller.oauth2Tokens, nil)
}

func TestBrokenOauth2ClientsFileStopsStartup(t *testing.T) {
	controller := controllerWithClientsFile("/does/not/exist.json")

	assert.NotEqual(t, controller.setupOauth2Clients(), nil)
}
