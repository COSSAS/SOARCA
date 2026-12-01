// Package oauth provides OAuth2 access tokens for the clients that playbooks
// name in the kms_key_identifier of "oauth2" authentication information.
//
// TokenSource reads the clients from a JSON file and requests tokens with the
// client credentials grant (RFC 6749 section 4.4). It implements
// http.ITokenSource from pkg/utils/http.
package oauth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"strings"
	"sync"
	"time"

	"soarca/internal/logger"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/clientcredentials"
)

var (
	component = reflect.TypeOf(TokenSource{}).PkgPath()
	log       *logger.Log
)

func init() {
	log = logger.Logger(component, logger.Info, "", logger.Json)
}

// ErrUnknownClient is returned for a client that isn't in the clients file.
var ErrUnknownClient = errors.New("unknown oauth2 client")

// tokenRequestTimeout bounds a single request to a token endpoint.
const tokenRequestTimeout = 30 * time.Second

// Client is one entry in the clients file. The secret is never in the file
// itself: it comes from ClientSecretFile or ClientSecretEnv.
type Client struct {
	Id               string   `json:"id"`
	TokenUrl         string   `json:"token_url"`
	ClientId         string   `json:"client_id"`
	ClientSecretFile string   `json:"client_secret_file,omitempty"`
	ClientSecretEnv  string   `json:"client_secret_env,omitempty"`
	Scopes           []string `json:"scopes,omitempty"`
}

// TokenSource keeps one token per client, shared by every execution, until
// shortly before it expires. It is safe for concurrent use.
type TokenSource struct {
	clients    map[string]Client
	httpClient *http.Client

	mutex  sync.Mutex
	tokens map[string]oauth2.TokenSource
}

// LoadFile reads a JSON array of Client. It fails if an entry is incomplete
// or its secret can't be read, so a mistake shows up at startup rather than
// in the middle of a playbook.
func LoadFile(path string) (*TokenSource, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("oauth2 clients: %w", err)
	}
	var clients []Client
	if err := json.Unmarshal(content, &clients); err != nil {
		return nil, fmt.Errorf("oauth2 clients: %s: %w", path, err)
	}

	source := &TokenSource{
		clients:    map[string]Client{},
		httpClient: &http.Client{Timeout: tokenRequestTimeout},
		tokens:     map[string]oauth2.TokenSource{},
	}
	for _, client := range clients {
		if err := client.validate(); err != nil {
			return nil, fmt.Errorf("oauth2 clients: %s: %w", path, err)
		}
		if _, taken := source.clients[client.Id]; taken {
			return nil, fmt.Errorf("oauth2 clients: %s: id %q is used twice", path, client.Id)
		}
		if _, err := client.secret(); err != nil {
			return nil, fmt.Errorf("oauth2 clients: %s: %w", path, err)
		}
		source.clients[client.Id] = client
	}
	log.Info("loaded ", len(source.clients), " oauth2 clients from ", path)
	return source, nil
}

// Token returns a current access token for client, requesting one when there
// is none or it is about to expire.
func (source *TokenSource) Token(client string) (string, error) {
	tokens, err := source.tokenSource(client)
	if err != nil {
		return "", err
	}
	token, err := tokens.Token()
	if err != nil {
		return "", tokenError(client, err)
	}
	if token.AccessToken == "" {
		return "", fmt.Errorf("oauth2: the token endpoint returned no access token for %q", client)
	}
	return token.AccessToken, nil
}

// Invalidate forgets client's token. The next call to Token requests a new
// one, and reads the client secret again.
func (source *TokenSource) Invalidate(client string) {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	delete(source.tokens, client)
}

func (source *TokenSource) tokenSource(id string) (oauth2.TokenSource, error) {
	source.mutex.Lock()
	defer source.mutex.Unlock()
	if tokens, ok := source.tokens[id]; ok {
		return tokens, nil
	}

	client, ok := source.clients[id]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownClient, id)
	}
	// Read again here, so a rotated secret is used without a restart.
	secret, err := client.secret()
	if err != nil {
		return nil, fmt.Errorf("oauth2: %w", err)
	}
	config := clientcredentials.Config{
		ClientID:     client.ClientId,
		ClientSecret: secret,
		TokenURL:     client.TokenUrl,
		Scopes:       client.Scopes,
	}
	// The token source refreshes on its own long after this call, so it gets
	// a background context.
	tokens := config.TokenSource(context.WithValue(context.Background(), oauth2.HTTPClient, source.httpClient))
	source.tokens[id] = tokens
	return tokens, nil
}

// tokenError describes a failed token request with the provider's error code
// and description (RFC 6749 section 5.2), not the response body.
func tokenError(client string, err error) error {
	var retrieveError *oauth2.RetrieveError
	if errors.As(err, &retrieveError) {
		status := 0
		if retrieveError.Response != nil {
			status = retrieveError.Response.StatusCode
		}
		return fmt.Errorf("oauth2: token request for %q failed with status %d: %s %s",
			client, status, retrieveError.ErrorCode, retrieveError.ErrorDescription)
	}
	return fmt.Errorf("oauth2: token request for %q failed: %w", client, err)
}

func (client Client) validate() error {
	if client.Id == "" {
		return errors.New("a client has no id")
	}
	if client.ClientId == "" {
		return fmt.Errorf("client %q has no client_id", client.Id)
	}
	if err := validateTokenUrl(client.TokenUrl); err != nil {
		return fmt.Errorf("client %q: %w", client.Id, err)
	}
	if (client.ClientSecretFile == "") == (client.ClientSecretEnv == "") {
		return fmt.Errorf("client %q needs exactly one of client_secret_file and client_secret_env", client.Id)
	}
	return nil
}

func (client Client) secret() (string, error) {
	if client.ClientSecretFile != "" {
		content, err := os.ReadFile(client.ClientSecretFile)
		if err != nil {
			return "", fmt.Errorf("client %q: reading client_secret_file: %w", client.Id, err)
		}
		secret := strings.TrimSpace(string(content))
		if secret == "" {
			return "", fmt.Errorf("client %q: client_secret_file is empty", client.Id)
		}
		return secret, nil
	}
	secret := os.Getenv(client.ClientSecretEnv)
	if secret == "" {
		return "", fmt.Errorf("client %q: environment variable %s is empty or not set", client.Id, client.ClientSecretEnv)
	}
	return secret, nil
}

// validateTokenUrl requires HTTPS, because the client secret is sent there.
// Plain HTTP is only allowed for loopback addresses, for local testing.
func validateTokenUrl(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" {
		return fmt.Errorf("token_url %q is not an absolute URL", raw)
	}
	if parsed.Scheme == "https" {
		return nil
	}
	host := parsed.Hostname()
	if ip := net.ParseIP(host); parsed.Scheme == "http" && (host == "localhost" || (ip != nil && ip.IsLoopback())) {
		return nil
	}
	return fmt.Errorf("token_url %q must use https", raw)
}
