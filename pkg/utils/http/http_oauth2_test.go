package http

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"soarca/pkg/models/cacao"
	"soarca/test/unittest/mocks/mock_token_source"

	"github.com/go-playground/assert/v2"
	"github.com/stretchr/testify/mock"
)

// apiServer accepts only the bearer token in valid, and echoes it back.
func apiServer(t *testing.T, valid string) (*httptest.Server, *atomic.Int32) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		if request.Header.Get("Authorization") != "Bearer "+valid {
			writer.WriteHeader(http.StatusUnauthorized)
			_, _ = writer.Write([]byte(`{"error":"invalid_token"}`))
			return
		}
		_, _ = writer.Write([]byte(request.Header.Get("Authorization")))
	}))
	t.Cleanup(server.Close)
	return server, &requests
}

func oauth2Options(url string, auth cacao.AuthenticationInformation, headers cacao.Headers) HttpOptions {
	auth.ID = "oauth2--1b0e7c2d-3f4a-4b5c-8d6e-9f0a1b2c3d4e"
	auth.Type = cacao.AuthInfoOAuth2Type
	auth.OauthHeader = "Bearer"
	return HttpOptions{
		Target:  &cacao.AgentTarget{Address: map[cacao.NetAddressType][]string{"url": {url}}, AuthInfoIdentifier: auth.ID},
		Command: &cacao.Command{Type: "http-api", Command: "GET / HTTP/1.1", Headers: headers},
		Auth:    &auth,
	}
}

var fromKms = cacao.AuthenticationInformation{Kms: true, KmsKeyIdentifier: "ticketing"}

func TestStaticTokenIsSentAsBearer(t *testing.T) {
	server, _ := apiServer(t, "static")

	body, err := (&HttpRequest{}).Request(oauth2Options(server.URL, cacao.AuthenticationInformation{Token: "static"}, nil))

	assert.Equal(t, err, nil)
	assert.Equal(t, string(body), "Bearer static")
}

func TestTokenReplacesAnAuthorizationHeaderFromTheCommand(t *testing.T) {
	server, _ := apiServer(t, "static")
	headers := cacao.Headers{"Authorization": {"Bearer from-command"}}

	body, err := (&HttpRequest{}).Request(oauth2Options(server.URL, cacao.AuthenticationInformation{Token: "static"}, headers))

	assert.Equal(t, err, nil)
	assert.Equal(t, string(body), "Bearer static")
}

func TestEmptyStaticTokenIsNotSent(t *testing.T) {
	server, requests := apiServer(t, "static")

	for _, token := range []string{"", "  "} {
		_, err := (&HttpRequest{}).Request(oauth2Options(server.URL, cacao.AuthenticationInformation{Token: token}, nil))
		assert.NotEqual(t, err, nil)
	}
	assert.Equal(t, requests.Load(), int32(0))
}

func TestKmsTokenComesFromTheTokenSource(t *testing.T) {
	server, _ := apiServer(t, "fresh")
	tokens := &mock_token_source.Mock_TokenSource{}
	tokens.On("Token", "ticketing").Return("fresh", nil)
	request := &HttpRequest{}
	request.SetTokenSource(tokens)

	body, err := request.Request(oauth2Options(server.URL, fromKms, nil))

	assert.Equal(t, err, nil)
	assert.Equal(t, string(body), "Bearer fresh")
	tokens.AssertExpectations(t)
}

func TestRejectedKmsTokenIsReplacedOnce(t *testing.T) {
	server, requests := apiServer(t, "new")
	tokens := &mock_token_source.Mock_TokenSource{}
	tokens.On("Token", "ticketing").Return("revoked", nil).Once()
	tokens.On("Token", "ticketing").Return("new", nil).Once()
	tokens.On("Invalidate", "ticketing").Once()
	request := &HttpRequest{}
	request.SetTokenSource(tokens)

	body, err := request.Request(oauth2Options(server.URL, fromKms, nil))

	assert.Equal(t, err, nil)
	assert.Equal(t, string(body), "Bearer new")
	assert.Equal(t, requests.Load(), int32(2))
	tokens.AssertExpectations(t)
}

func TestSecondRejectionIsReturned(t *testing.T) {
	server, requests := apiServer(t, "never")
	tokens := &mock_token_source.Mock_TokenSource{}
	tokens.On("Token", "ticketing").Return("rejected", nil)
	tokens.On("Invalidate", "ticketing")
	request := &HttpRequest{}
	request.SetTokenSource(tokens)

	_, err := request.Request(oauth2Options(server.URL, fromKms, nil))

	assert.Equal(t, isUnauthorized(err), true)
	assert.Equal(t, err.Error(), `{"error":"invalid_token"}`)
	assert.Equal(t, requests.Load(), int32(2))
	tokens.AssertNumberOfCalls(t, "Invalidate", 1)
}

func TestRejectedStaticTokenIsNotRetried(t *testing.T) {
	server, requests := apiServer(t, "other")
	tokens := &mock_token_source.Mock_TokenSource{}
	request := &HttpRequest{}
	request.SetTokenSource(tokens)

	_, err := request.Request(oauth2Options(server.URL, cacao.AuthenticationInformation{Token: "static"}, nil))

	assert.Equal(t, isUnauthorized(err), true)
	assert.Equal(t, requests.Load(), int32(1))
	tokens.AssertNotCalled(t, "Invalidate", mock.Anything)
}

func TestFailingTokenSourceSkipsTheRequest(t *testing.T) {
	server, requests := apiServer(t, "fresh")
	tokens := &mock_token_source.Mock_TokenSource{}
	tokens.On("Token", "ticketing").Return("", errors.New("token endpoint down"))
	request := &HttpRequest{}
	request.SetTokenSource(tokens)

	_, err := request.Request(oauth2Options(server.URL, fromKms, nil))

	assert.NotEqual(t, err, nil)
	assert.Equal(t, requests.Load(), int32(0))
}

func TestKmsWithoutTokenSourceOrClient(t *testing.T) {
	server, requests := apiServer(t, "fresh")

	_, err := (&HttpRequest{}).Request(oauth2Options(server.URL, fromKms, nil))
	assert.NotEqual(t, err, nil)

	tokens := &mock_token_source.Mock_TokenSource{}
	request := &HttpRequest{}
	request.SetTokenSource(tokens)
	_, err = request.Request(oauth2Options(server.URL, cacao.AuthenticationInformation{Kms: true}, nil))
	assert.NotEqual(t, err, nil)

	assert.Equal(t, requests.Load(), int32(0))
	tokens.AssertNotCalled(t, "Token", mock.Anything)
}

func TestErrorResponseKeepsTheBodyAsMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusInternalServerError)
		_, _ = writer.Write([]byte("broken"))
	}))
	t.Cleanup(server.Close)

	_, err := (&HttpRequest{}).Request(oauth2Options(server.URL, cacao.AuthenticationInformation{Token: "static"}, nil))

	assert.Equal(t, err.Error(), "broken")
	assert.Equal(t, isUnauthorized(err), false)
}
