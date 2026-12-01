package oauth

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	soarcaHttp "soarca/pkg/utils/http"

	"github.com/go-playground/assert/v2"
)

var _ soarcaHttp.ITokenSource = (*TokenSource)(nil)

const clientSecret = "s3cr3t-value"

func writeFile(t *testing.T, name string, content string) string {
	path := filepath.Join(t.TempDir(), name)
	assert.Equal(t, os.WriteFile(path, []byte(content), 0o600), nil)
	return path
}

// tokenServer is a client credentials token endpoint. It accepts the client
// secret in the Authorization header or in the form, as real ones do.
type tokenServer struct {
	*httptest.Server
	requests  atomic.Int32
	expiresIn int
	secret    string
}

func newTokenServer(t *testing.T, expiresIn int) *tokenServer {
	server := &tokenServer{expiresIn: expiresIn, secret: clientSecret}
	server.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		count := server.requests.Add(1)
		if err := request.ParseForm(); err != nil {
			t.Error(err)
		}
		clientId, secret, ok := request.BasicAuth()
		if !ok {
			clientId, secret = request.PostForm.Get("client_id"), request.PostForm.Get("client_secret")
		}
		writer.Header().Set("Content-Type", "application/json")
		if request.PostForm.Get("grant_type") != "client_credentials" || clientId != "soarca" || secret != server.secret {
			writer.WriteHeader(http.StatusUnauthorized)
			_, _ = writer.Write([]byte(`{"error":"invalid_client","error_description":"Client authentication failed."}`))
			return
		}
		_ = json.NewEncoder(writer).Encode(map[string]any{
			"access_token": fmt.Sprintf("token-%d-%s", count, request.PostForm.Get("scope")),
			"token_type":   "Bearer",
			"expires_in":   server.expiresIn,
		})
	}))
	t.Cleanup(server.Close)
	return server
}

// loadFor loads a clients file with one client, "ticketing", whose secret is
// in a file, for the token endpoint at tokenUrl.
func loadFor(t *testing.T, tokenUrl string) (*TokenSource, string) {
	secretFile := writeFile(t, "secret", clientSecret+"\n")
	path := writeFile(t, "clients.json", `[{
		"id": "ticketing",
		"token_url": "`+tokenUrl+`",
		"client_id": "soarca",
		"client_secret_file": "`+secretFile+`",
		"scopes": ["tickets:read", "tickets:write"]
	}]`)
	source, err := LoadFile(path)
	assert.Equal(t, err, nil)
	return source, secretFile
}

func TestTokenIsRequestedOnceAndReused(t *testing.T) {
	server := newTokenServer(t, 3600)
	source, _ := loadFor(t, server.URL+"/token")

	first, err := source.Token("ticketing")
	assert.Equal(t, err, nil)
	assert.Equal(t, first, "token-1-tickets:read tickets:write")

	second, err := source.Token("ticketing")
	assert.Equal(t, err, nil)
	assert.Equal(t, second, first)
	assert.Equal(t, server.requests.Load(), int32(1))
}

func TestExpiredTokenIsReplaced(t *testing.T) {
	// x/oauth2 treats a token as expired 10 seconds before expires_in.
	server := newTokenServer(t, 5)
	source, _ := loadFor(t, server.URL+"/token")

	first, err := source.Token("ticketing")
	assert.Equal(t, err, nil)
	second, err := source.Token("ticketing")
	assert.Equal(t, err, nil)
	assert.NotEqual(t, second, first)
}

func TestInvalidateRequestsANewTokenWithTheCurrentSecret(t *testing.T) {
	server := newTokenServer(t, 3600)
	source, secretFile := loadFor(t, server.URL+"/token")
	first, err := source.Token("ticketing")
	assert.Equal(t, err, nil)

	// The secret is rotated at both ends.
	server.secret = "rotated"
	assert.Equal(t, os.WriteFile(secretFile, []byte("rotated"), 0o600), nil)
	source.Invalidate("ticketing")

	second, err := source.Token("ticketing")
	assert.Equal(t, err, nil)
	assert.NotEqual(t, second, first)
}

func TestFailedTokenRequestNamesTheProviderError(t *testing.T) {
	server := newTokenServer(t, 3600)
	server.secret = "something else"
	source, _ := loadFor(t, server.URL+"/token")

	_, err := source.Token("ticketing")

	assert.NotEqual(t, err, nil)
	assert.Equal(t, strings.Contains(err.Error(), "status 401: invalid_client Client authentication failed."), true)
	assert.Equal(t, strings.Contains(err.Error(), clientSecret), false)
}

func TestUnknownClient(t *testing.T) {
	source, _ := loadFor(t, "https://auth.example.com/oauth2/token")

	_, err := source.Token("missing")
	assert.Equal(t, errors.Is(err, ErrUnknownClient), true)
}

func TestSecretFromEnvironment(t *testing.T) {
	server := newTokenServer(t, 3600)
	t.Setenv("TEST_CLIENT_SECRET", clientSecret)
	path := writeFile(t, "clients.json", `[{"id":"ticketing","token_url":"`+server.URL+`/token","client_id":"soarca","client_secret_env":"TEST_CLIENT_SECRET"}]`)
	source, err := LoadFile(path)
	assert.Equal(t, err, nil)

	token, err := source.Token("ticketing")
	assert.Equal(t, err, nil)
	assert.Equal(t, token, "token-1-")
}

func TestLoadFileRejectsBadEntries(t *testing.T) {
	t.Setenv("TEST_CLIENT_SECRET", clientSecret)
	secret := writeFile(t, "secret", clientSecret)
	empty := writeFile(t, "empty", "\n")

	cases := map[string]string{
		"no id":            `[{"token_url":"https://auth.example.com/token","client_id":"c","client_secret_env":"TEST_CLIENT_SECRET"}]`,
		"no client_id":     `[{"id":"a","token_url":"https://auth.example.com/token","client_secret_env":"TEST_CLIENT_SECRET"}]`,
		"no secret":        `[{"id":"a","token_url":"https://auth.example.com/token","client_id":"c"}]`,
		"two secrets":      `[{"id":"a","token_url":"https://auth.example.com/token","client_id":"c","client_secret_env":"TEST_CLIENT_SECRET","client_secret_file":"` + secret + `"}]`,
		"missing file":     `[{"id":"a","token_url":"https://auth.example.com/token","client_id":"c","client_secret_file":"/does/not/exist"}]`,
		"empty file":       `[{"id":"a","token_url":"https://auth.example.com/token","client_id":"c","client_secret_file":"` + empty + `"}]`,
		"unset env":        `[{"id":"a","token_url":"https://auth.example.com/token","client_id":"c","client_secret_env":"TEST_NOT_SET"}]`,
		"plain http":       `[{"id":"a","token_url":"http://auth.example.com/token","client_id":"c","client_secret_env":"TEST_CLIENT_SECRET"}]`,
		"relative url":     `[{"id":"a","token_url":"/token","client_id":"c","client_secret_env":"TEST_CLIENT_SECRET"}]`,
		"duplicate id":     `[{"id":"a","token_url":"https://auth.example.com/token","client_id":"c","client_secret_env":"TEST_CLIENT_SECRET"},{"id":"a","token_url":"https://auth.example.com/token","client_id":"d","client_secret_env":"TEST_CLIENT_SECRET"}]`,
		"not a JSON array": `{"id":"a"}`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := LoadFile(writeFile(t, "clients.json", content))
			assert.NotEqual(t, err, nil)
			assert.Equal(t, strings.Contains(err.Error(), clientSecret), false)
		})
	}

	_, err := LoadFile("/does/not/exist.json")
	assert.NotEqual(t, err, nil)
}

func TestLoopbackHttpIsAllowed(t *testing.T) {
	for _, url := range []string{"http://localhost:9000/token", "http://127.0.0.1:9000/token", "http://[::1]:9000/token"} {
		assert.Equal(t, validateTokenUrl(url), nil)
	}
}
