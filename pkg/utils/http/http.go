package http

import (
	"bytes"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"regexp"
	"strconv"
	"strings"

	"soarca/internal/logger"
	"soarca/pkg/models/cacao"
)

var (
	component = reflect.TypeOf(HttpRequest{}).PkgPath()
	log       *logger.Log
)

func init() {
	log = logger.Logger(component, logger.Info, "", logger.Json)
}

type HttpOptions struct {
	Target  *cacao.AgentTarget
	Command *cacao.Command
	Auth    *cacao.AuthenticationInformation
}

type IHttpOptions interface {
	ExtractUrl() (string, error)
}
type IHttpRequest interface {
	Request(httpOptions HttpOptions) ([]byte, error)
}

// ITokenSource provides access tokens for "oauth2" authentication
// information that sets kms and names a client in kms_key_identifier.
type ITokenSource interface {
	// Token returns a current access token for the client.
	Token(client string) (string, error)
	// Invalidate forgets the client's cached token, so the next call to
	// Token requests a new one.
	Invalidate(client string)
}

type HttpRequest struct {
	skipCertificateValidation bool
	tokens                    ITokenSource
}

// https://gist.githubusercontent.com/ahmetozer/ffa4cd0b319aff32ea9ed0068c8b81cf/raw/fc8742e6e087451e954bf0da214794a620356a4d/IPv4-IPv6-domain-regex.go
const (
	ipv6Regex   = `^(([0-9a-fA-F]{1,4}:){7,7}[0-9a-fA-F]{1,4}|([0-9a-fA-F]{1,4}:){1,7}:|([0-9a-fA-F]{1,4}:){1,6}:[0-9a-fA-F]{1,4}|([0-9a-fA-F]{1,4}:){1,5}(:[0-9a-fA-F]{1,4}){1,2}|([0-9a-fA-F]{1,4}:){1,4}(:[0-9a-fA-F]{1,4}){1,3}|([0-9a-fA-F]{1,4}:){1,3}(:[0-9a-fA-F]{1,4}){1,4}|([0-9a-fA-F]{1,4}:){1,2}(:[0-9a-fA-F]{1,4}){1,5}|[0-9a-fA-F]{1,4}:((:[0-9a-fA-F]{1,4}){1,6})|:((:[0-9a-fA-F]{1,4}){1,7}|:)|fe80:(:[0-9a-fA-F]{0,4}){0,4}%[0-9a-zA-Z]{1,}|::(ffff(:0{1,4}){0,1}:){0,1}((25[0-5]|(2[0-4]|1{0,1}[0-9]){0,1}[0-9])\.){3,3}(25[0-5]|(2[0-4]|1{0,1}[0-9]){0,1}[0-9])|([0-9a-fA-F]{1,4}:){1,4}:((25[0-5]|(2[0-4]|1{0,1}[0-9]){0,1}[0-9])\.){3,3}(25[0-5]|(2[0-4]|1{0,1}[0-9]){0,1}[0-9]))$`
	ipv4Regex   = `^(((25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)(\.|$)){4})`
	domainRegex = `^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9][a-z0-9-]{0,61}[a-z0-9]$`
)

func (httpRequest *HttpRequest) SkipCertificateValidation(skip bool) {
	httpRequest.skipCertificateValidation = skip
}

// SetTokenSource sets where tokens for "oauth2" authentication information
// with kms come from. Without one, such authentication information fails.
func (httpRequest *HttpRequest) SetTokenSource(tokens ITokenSource) {
	httpRequest.tokens = tokens
}

// Request sends the request. When the target rejects a token from the token
// source with 401, the token is invalidated and the request sent once more
// with a new one.
func (httpRequest *HttpRequest) Request(httpOptions HttpOptions) ([]byte, error) {
	data, err := httpRequest.send(httpOptions)
	if isUnauthorized(err) && httpRequest.usesTokenSource(httpOptions) {
		client := httpOptions.Auth.KmsKeyIdentifier
		log.Info("token for oauth2 client ", client, " was rejected, requesting a new one")
		httpRequest.tokens.Invalidate(client)
		data, err = httpRequest.send(httpOptions)
	}
	return data, err
}

func (httpRequest *HttpRequest) usesTokenSource(httpOptions HttpOptions) bool {
	auth := httpOptions.Auth
	return httpRequest.tokens != nil && auth != nil && auth.Type == cacao.AuthInfoOAuth2Type && auth.Kms
}

func (httpRequest *HttpRequest) send(httpOptions HttpOptions) ([]byte, error) {
	request, err := httpOptions.setupRequest(httpRequest.tokens)
	if err != nil {
		return []byte{}, err
	}

	transport := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: httpRequest.skipCertificateValidation},
	}

	client := &http.Client{Transport: transport}
	// Not the request itself: its headers can hold credentials.
	log.Trace(request.Method, " ", request.URL.Redacted())
	response, err := client.Do(request)
	if err != nil {
		log.Error(err)
		return []byte{}, err
	}
	data, err := httpOptions.handleResponse(response)
	if response.Body.Close() != nil {
		log.Warning("error closing response body")
	}
	return data, err
}

func (httpOptions *HttpOptions) setupRequest(tokens ITokenSource) (*http.Request, error) {
	parsedUrl, err := httpOptions.ExtractUrl()
	if err != nil {
		log.Error(err)
		return nil, err
	}
	method, err := GetMethodFrom(httpOptions.Command)
	if err != nil {
		log.Error(err)
		return nil, err
	}

	requestBuffer := bytes.NewBufferString("")
	if httpOptions.Command.Content != "" {
		log.Debug("using the content field")
		requestBuffer = bytes.NewBufferString(httpOptions.Command.Content)
	} else if httpOptions.Command.ContentB64 != "" {
		log.Debug("using base64 content")
		byteString, err := base64.StdEncoding.DecodeString(httpOptions.Command.ContentB64)
		if err != nil {
			log.Error("error decoding base64", err)
		} else {
			log.Trace(string(byteString))
			requestBuffer = bytes.NewBufferString(string(byteString))
		}
	}
	log.Trace("request buffer is: ", requestBuffer)
	request, err := http.NewRequest(method, parsedUrl, requestBuffer)
	if err != nil {
		log.Error(err)
		return nil, err
	}

	httpOptions.addHeaderTo(request)
	err = httpOptions.addAuthTo(request, tokens)
	if err != nil {
		log.Error(err)
		return nil, err
	}

	return request, nil
}

func (httpRequest *HttpOptions) handleResponse(response *http.Response) ([]byte, error) {
	responseBytes, err := io.ReadAll(response.Body)
	if err != nil {
		log.Error(err)
		return []byte{}, err
	}
	sc := response.StatusCode
	log.Trace(fmt.Sprint(sc))
	log.Trace(string(responseBytes))
	if sc < 200 || sc > 299 {
		return []byte{}, &statusError{statusCode: sc, body: string(responseBytes)}
	}
	return responseBytes, nil
}

// statusError is a response outside 2xx. Its message is the response body.
type statusError struct {
	statusCode int
	body       string
}

func (err *statusError) Error() string {
	return err.body
}

func isUnauthorized(err error) bool {
	var status *statusError
	return errors.As(err, &status) && status.statusCode == http.StatusUnauthorized
}

func verifyAuthInfoMatchesAgentTarget(
	target *cacao.AgentTarget, authInfo *cacao.AuthenticationInformation,
) error {
	log.Trace("target id: ", target.AuthInfoIdentifier, " auth info object id: ", authInfo.ID)
	if target.AuthInfoIdentifier == "" || authInfo.ID == "" {
		return errors.New("target target.AuthInfoIdentifier or authInfo.ID is empty")
	}

	if target.AuthInfoIdentifier != authInfo.ID {
		return errors.New("target auth info Id does not match auth info object's")
	}
	return nil
}

func (httpOptions *HttpOptions) addHeaderTo(request *http.Request) {
	for headerKey, headerValues := range httpOptions.Command.Headers {
		for _, headerValue := range headerValues {
			request.Header.Add(headerKey, headerValue)
		}
	}
}

func (httpOptions *HttpOptions) addAuthTo(request *http.Request, tokens ITokenSource) error {
	if httpOptions.Auth == nil {
		return nil
	}
	if (cacao.AuthenticationInformation{}) == *httpOptions.Auth {
		return nil
	}
	if err := verifyAuthInfoMatchesAgentTarget(httpOptions.Target, httpOptions.Auth); err != nil {
		log.Error(err)
		return errors.New("auth info does not match target Id")
	}

	authInfoType := httpOptions.Auth.Type

	switch authInfoType {
	case cacao.AuthInfoHTTPBasicType:
		request.SetBasicAuth(httpOptions.Auth.UserId, httpOptions.Auth.Password)
	case cacao.AuthInfoOAuth2Type:
		token, err := httpOptions.oauth2Token(tokens)
		if err != nil {
			return err
		}
		request.Header.Set("Authorization", "Bearer "+token)
	case "":
		// It means that AuthN information is not set
		return nil
	default:
		return errors.New("unsupported authentication type: " + authInfoType)
	}
	return nil
}

// oauth2Token returns the static token, or with kms set, a token for the
// client in kms_key_identifier from tokens.
func (httpOptions *HttpOptions) oauth2Token(tokens ITokenSource) (string, error) {
	auth := httpOptions.Auth
	if !auth.Kms {
		if strings.TrimSpace(auth.Token) == "" {
			return "", errors.New("oauth2 authentication information has no token")
		}
		return auth.Token, nil
	}
	if auth.KmsKeyIdentifier == "" {
		return "", errors.New("oauth2 authentication information sets kms but no kms_key_identifier")
	}
	if tokens == nil {
		return "", fmt.Errorf("oauth2 client %q is not configured: no OAuth2 clients are loaded (OAUTH2_CLIENTS_FILE)", auth.KmsKeyIdentifier)
	}
	return tokens.Token(auth.KmsKeyIdentifier)
}

func (httpOptions *HttpOptions) ExtractUrl() (string, error) {
	if httpOptions.Command == nil || httpOptions.Target == nil {
		return "", errors.New("not enough http options supplied, nil found")
	}
	path, err := GetPathFrom(httpOptions.Command)
	if err != nil {
		log.Error(err)
		return "", err
	}
	target := httpOptions.Target

	if len(target.Address) == 0 {
		return "", errors.New("cacao.AgentTarget does not contain enough information to build a proper query path")
	}

	if target.Port != "" {
		if err := validatePort(target.Port); err != nil {
			return "", err
		}
	}

	// If for an http-api command the agent-target address is a URL,
	// we should warn for misuse of the field when appendind command-specified path
	if len(target.Address["url"]) > 0 {
		if target.Address["url"][0] != "" {
			urlObject, err := parsePathBasedUrl(target.Address["url"][0])
			if err != nil {
				return "", err
			}
			if (urlObject.Path != "" && urlObject.Path != "/") && urlObject.Path == path {
				log.Warn("possible http api invocation path duplication: agent-target url has same path of http-api command path")
			}
		}
	}
	return buildSchemeAndHostname(path, target)
}

func buildSchemeAndHostname(path string, target *cacao.AgentTarget) (string, error) {
	var hostname string

	scheme := setDefaultScheme(target)
	hostname, err := extractHostname(target)
	if err != nil {
		return "", err
	}

	// If only URL is used to compose the URL target, then
	// scheme and port are not considered
	if len(target.Address["url"]) > 0 &&
		len(target.Address["dname"]) == 0 &&
		len(target.Address["ipv4"]) == 0 &&
		len(target.Address["ipv6"]) == 0 {

		url := strings.TrimSuffix(hostname, "/")
		if len(path) > 1 && !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		return strings.TrimSuffix(url+path, "/"), nil
	}

	parsedUrl := &url.URL{
		Scheme: scheme,
		Host:   fmt.Sprintf("%s:%s", hostname, target.Port),
		Path:   path,
	}

	return parsedUrl.String(), nil
}

func setDefaultScheme(target *cacao.AgentTarget) string {
	if target.Port == "" {
		target.Port = "80"
	}

	// Set the default scheme to HTTPS
	scheme := "https"
	if target.Port == "80" || target.Port == "8080" {
		scheme = "http"
	}
	return scheme
}

func extractHostname(target *cacao.AgentTarget) (string, error) {
	var address string

	if len(target.Address["dname"]) > 0 {
		match, _ := regexp.MatchString(domainRegex, target.Address["dname"][0])
		if !match {
			return "", errors.New("failed regex rule for domain name")
		}
		address = target.Address["dname"][0]

	} else if len(target.Address["ipv4"]) > 0 {
		match, _ := regexp.MatchString(ipv4Regex, target.Address["ipv4"][0])
		if !match {
			return "", errors.New("failed regex rule for domain name")
		}
		address = target.Address["ipv4"][0]

	} else if len(target.Address["url"]) > 0 {
		_, err := parsePathBasedUrl(target.Address["url"][0])
		if err != nil {
			return "", err
		}
		address = target.Address["url"][0]

	} else {
		return "", errors.New("unsupported target address type")
	}
	return address, nil
}

func parsePathBasedUrl(httpUrl string) (*url.URL, error) {
	parsedUrl, err := url.ParseRequestURI(httpUrl)
	if err != nil {
		return parsedUrl, err
	}
	if parsedUrl.Hostname() == "" {
		return parsedUrl, errors.New("no domain name")
	}
	return parsedUrl, nil
}

func validatePort(port string) error {
	portNum, err := strconv.Atoi(port)
	if err != nil {
		return errors.New("could not parse string to port number")
	}
	if portNum < 1 || portNum > 65535 {
		return errors.New("port must be in the range 1-65535")
	}
	return nil
}

func GetMethodFrom(command *cacao.Command) (string, error) {
	return extractCommandFieldByIndex(command, 0)
}

func GetPathFrom(command *cacao.Command) (string, error) {
	return extractCommandFieldByIndex(command, 1)
}

func GetVersionFrom(command *cacao.Command) (string, error) {
	return extractCommandFieldByIndex(command, 2)
}

func extractCommandFieldByIndex(command *cacao.Command, index int) (string, error) {
	if command == nil {
		return "", errors.New("command pointer is empty")
	}
	if index < 0 || index > 2 {
		return "", errors.New("invalid index")
	}
	parts := strings.Fields(command.Command)
	if len(parts) != 3 {
		return "", errors.New("invalid request format")
	}
	if parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return "", errors.New("method, path, or HTTP version is empty")
	}
	return parts[index], nil
}
