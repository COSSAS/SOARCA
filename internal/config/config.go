// Package config loads SOARCA's settings from .env and the environment once at
// startup. Static holds settings that are wired into long-lived objects
// (HTTP server, Mongo client, MQTT, TheHive connector, worker pools) and only
// take effect on restart. Dynamic holds the few settings SOARCA reads at the
// point of use, so they can be swapped at runtime, e.g. from an API handler.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/caarlos0/env/v11"
)

type Static struct {
	Server   Server
	Database Database
	Log      LogStatic
	Fins     Fins
	TheHive  TheHive
	Auth     Auth
	SshKms   SshKms
	Oauth2   Oauth2
	OpenBao  OpenBao

	// MAX_EXECUTIONS sizes the execution cache when it is created.
	MaxExecutions int `env:"MAX_EXECUTIONS" envDefault:"10"`
	// MAX_REPORTERS sets the reporter worker count when the reporter is created.
	MaxReporters int `env:"MAX_REPORTERS" envDefault:"10"`
}

type Server struct {
	Port        int    `env:"PORT" envDefault:"8080"`
	EnableTls   bool   `env:"ENABLE_TLS" envDefault:"false"`
	CertFile    string `env:"CERT_FILE" envDefault:"./certs/server.crt"`
	CertKeyFile string `env:"CERT_KEY_FILE" envDefault:"./certs/server.key"`
	GinMode     string `env:"GIN_MODE" envDefault:"release"`
}

type Database struct {
	Enabled  bool   `env:"DATABASE" envDefault:"false"`
	Uri      string `env:"MONGODB_URI"`
	Username string `env:"DB_USERNAME"`
	Password string `env:"DB_PASSWORD"`
}

// LogStatic covers logger settings that are applied when each logger is built.
// LOG_GLOBAL_LEVEL lives in Dynamic.
type LogStatic struct {
	Mode     string `env:"LOG_MODE" envDefault:"production"`
	FilePath string `env:"LOG_FILE_PATH" envDefault:""`
	Format   string `env:"LOG_FORMAT" envDefault:"json"`
}

type Fins struct {
	Enabled    bool   `env:"ENABLE_FINS" envDefault:"false"`
	MqttBroker string `env:"MQTT_BROKER" envDefault:"localhost"`
	MqttPort   int    `env:"MQTT_PORT" envDefault:"1883"`
}

type TheHive struct {
	Activate      bool   `env:"THEHIVE_ACTIVATE" envDefault:"false"`
	ApiToken      string `env:"THEHIVE_API_TOKEN"`
	ApiBaseUrl    string `env:"THEHIVE_API_BASE_URL"`
	AllowInsecure bool   `env:"THEHIVE_ALLOW_INSECURE" envDefault:"true"`
	Reporter      bool   `env:"THEHIVE_REPORTER" envDefault:"false"`
}

// Auth configures who may call the API. With AUTH_ENABLED=true, at least one
// identity provider must be configured.
type Auth struct {
	Enabled       bool   `env:"AUTH_ENABLED" envDefault:"false"`
	Issuer        string `env:"OIDC_ISSUER"`
	ClientId      string `env:"OIDC_CLIENT_ID"`
	SkipTlsVerify bool   `env:"OIDC_SKIP_TLS_VERIFY" envDefault:"false"`
	// Members of AUTH_ADMIN_GROUP get every permission.
	AdminGroup string `env:"AUTH_ADMIN_GROUP" envDefault:"soarca_admin"`
	Entra      Entra
	// JSON file with hashed static API keys. Empty disables API keys.
	ApiKeysFile string `env:"AUTH_API_KEYS_FILE"`
	// ResourceUrl is SOARCA's public URL, published as the "resource" of the
	// protected resource metadata. Empty takes it from each request.
	ResourceUrl string `env:"AUTH_RESOURCE_URL"`
}

// Entra configures Microsoft Entra ID; it's enabled when tenants are set.
type Entra struct {
	TenantIds         []string `env:"AUTH_ENTRA_TENANT_IDS" envSeparator:","`
	ApiClientId       string   `env:"AUTH_ENTRA_API_CLIENT_ID"`
	ApiAppIdUri       string   `env:"AUTH_ENTRA_API_APP_ID_URI"`
	AllowedClientIds  []string `env:"AUTH_ENTRA_ALLOWED_CLIENT_IDS" envSeparator:","`
	RequiredUserScope string   `env:"AUTH_ENTRA_REQUIRED_USER_SCOPE" envDefault:"access_as_user"`
	AcceptV1Tokens    bool     `env:"AUTH_ENTRA_ACCEPT_V1" envDefault:"false"`
	Authority         string   `env:"AUTH_ENTRA_AUTHORITY" envDefault:"https://login.microsoftonline.com"`
}

// UserScope is the API scope users request, so their tokens pass the
// RequiredUserScope check. It is published in the protected resource
// metadata.
func (entra Entra) UserScope() string {
	appIdUri := entra.ApiAppIdUri
	if appIdUri == "" {
		appIdUri = "api://" + entra.ApiClientId
	}
	scope := entra.RequiredUserScope
	if scope == "" {
		scope = ".default"
	}
	return strings.TrimSuffix(appIdUri, "/") + "/" + scope
}

// OidcEnabled reports whether a generic OIDC provider is configured.
func (auth Auth) OidcEnabled() bool {
	return auth.Issuer != "" || auth.ClientId != ""
}

// EntraEnabled reports whether Entra ID is configured.
func (auth Auth) EntraEnabled() bool {
	return len(auth.Entra.TenantIds) > 0 || auth.Entra.ApiClientId != ""
}

// validate checks the provider settings only with AUTH_ENABLED=true: the
// shipped docker-compose.yaml sets OIDC_CLIENT_ID with auth disabled, and that
// must keep starting. AUTH_RESOURCE_URL is checked either way, since the
// protected resource metadata is always served.
func (auth Auth) validate() []error {
	var errs []error
	if err := validateResourceUrl(auth.ResourceUrl); err != nil {
		errs = append(errs, err)
	}
	if !auth.Enabled {
		return errs
	}
	if auth.OidcEnabled() && (auth.Issuer == "" || auth.ClientId == "") {
		errs = append(errs, errors.New("OIDC_ISSUER and OIDC_CLIENT_ID must be set together"))
	}
	if auth.EntraEnabled() && (len(auth.Entra.TenantIds) == 0 || auth.Entra.ApiClientId == "") {
		errs = append(errs, errors.New("AUTH_ENTRA_TENANT_IDS and AUTH_ENTRA_API_CLIENT_ID must be set together"))
	}
	if !auth.OidcEnabled() && !auth.EntraEnabled() && auth.ApiKeysFile == "" {
		errs = append(errs, errors.New("AUTH_ENABLED=true requires OIDC_ISSUER, AUTH_ENTRA_TENANT_IDS or AUTH_API_KEYS_FILE"))
	}
	return errs
}

// validateResourceUrl accepts an empty value or an absolute http(s) URL
// without a path. SOARCA serves the metadata at the root of its host, which
// RFC 9728 only allows for a resource URL without a path.
func validateResourceUrl(resourceUrl string) error {
	if resourceUrl == "" {
		return nil
	}
	parsed, err := url.Parse(resourceUrl)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
		parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return fmt.Errorf("AUTH_RESOURCE_URL must be an http(s) URL without a path, e.g. https://soarca.example.com, not %q", resourceUrl)
	}
	return nil
}

type SshKms struct {
	Enabled bool   `env:"ENABLE_SSH_KMS" envDefault:"false"`
	Dir     string `env:"SSH_KMS_DIR"`
}

// Oauth2 configures the OAuth2 clients that playbooks refer to from "oauth2"
// authentication information with kms set and a kms_key_identifier.
type Oauth2 struct {
	// JSON file with the clients. Empty means none are configured.
	ClientsFile string `env:"OAUTH2_CLIENTS_FILE"`
}

// OpenBao configures the OpenBao secret backend. It is used when OPENBAO_ADDR
// is set; otherwise secrets are kept in memory. The client also reads the
// BAO_* variables, such as BAO_CACERT for a private CA.
type OpenBao struct {
	Address      string        `env:"OPENBAO_ADDR"`
	Mount        string        `env:"OPENBAO_MOUNT" envDefault:"kv"`
	Prefix       string        `env:"OPENBAO_PREFIX" envDefault:"soarca"`
	RoleId       string        `env:"OPENBAO_ROLE_ID"`
	SecretIdFile string        `env:"OPENBAO_SECRET_ID_FILE"`
	Timeout      time.Duration `env:"OPENBAO_TIMEOUT" envDefault:"10s"`
}

func (openBao OpenBao) Enabled() bool {
	return openBao.Address != ""
}

func (openBao OpenBao) validate() []error {
	if !openBao.Enabled() {
		return nil
	}
	var errs []error
	address, err := url.Parse(openBao.Address)
	if err != nil || (address.Scheme != "http" && address.Scheme != "https") || address.Host == "" {
		errs = append(errs, fmt.Errorf("OPENBAO_ADDR %q is not an http(s) URL", openBao.Address))
	}
	if openBao.RoleId == "" || openBao.SecretIdFile == "" {
		errs = append(errs, errors.New("OPENBAO_ADDR requires OPENBAO_ROLE_ID and OPENBAO_SECRET_ID_FILE"))
	}
	for _, setting := range []struct{ name, path string }{{"OPENBAO_MOUNT", openBao.Mount}, {"OPENBAO_PREFIX", openBao.Prefix}} {
		if setting.path == "" || strings.HasPrefix(setting.path, "/") || strings.HasSuffix(setting.path, "/") {
			errs = append(errs, fmt.Errorf("%s %q must be set and must not start or end with /", setting.name, setting.path))
		}
	}
	if openBao.Timeout <= 0 {
		errs = append(errs, errors.New("OPENBAO_TIMEOUT must be positive"))
	}
	return errs
}

// Dynamic is everything that may be changed while SOARCA runs. Secrets never
// go here: this struct is what an API handler reads and writes.
type Dynamic struct {
	LogLevel               string   `env:"LOG_GLOBAL_LEVEL" envDefault:"info" json:"log_level"`
	HttpSkipCertValidation bool     `env:"HTTP_SKIP_CERT_VALIDATION" envDefault:"false" json:"http_skip_cert_validation"`
	ValidationSchemaUrl    string   `env:"VALIDATION_SCHEMA_URL" json:"validation_schema_url"`
	AllowedOrigins         []string `env:"SOARCA_ALLOWED_ORIGINS" envSeparator:"," envDefault:"*" json:"allowed_origins"`
}

var validLogLevels = map[string]bool{
	"panic": true, "fatal": true, "error": true, "warning": true,
	"info": true, "debug": true, "trace": true,
}

func (static Static) Validate() error {
	var errs []error
	if static.Server.Port < 1 || static.Server.Port > 65535 {
		errs = append(errs, fmt.Errorf("PORT %d out of range", static.Server.Port))
	}
	database := static.Database
	if database.Enabled && (database.Uri == "" || database.Username == "" || database.Password == "") {
		errs = append(errs, errors.New("DATABASE=true requires MONGODB_URI, DB_USERNAME and DB_PASSWORD"))
	}
	errs = append(errs, static.Auth.validate()...)
	errs = append(errs, static.OpenBao.validate()...)
	if static.MaxExecutions < 1 {
		errs = append(errs, errors.New("MAX_EXECUTIONS must be at least 1"))
	}
	if static.MaxReporters < 1 {
		errs = append(errs, errors.New("MAX_REPORTERS must be at least 1"))
	}
	return errors.Join(errs...)
}

func (dynamic Dynamic) Validate() error {
	if !validLogLevels[strings.ToLower(dynamic.LogLevel)] {
		return fmt.Errorf("unknown log level %q", dynamic.LogLevel)
	}
	if dynamic.ValidationSchemaUrl != "" {
		schemaUrl, err := url.Parse(dynamic.ValidationSchemaUrl)
		if err != nil || (schemaUrl.Scheme != "http" && schemaUrl.Scheme != "https") {
			return errors.New("validation_schema_url must be an http(s) URL")
		}
	}
	if len(dynamic.AllowedOrigins) == 0 {
		return errors.New("allowed_origins cannot be empty")
	}
	for _, origin := range dynamic.AllowedOrigins {
		if origin == "*" {
			if len(dynamic.AllowedOrigins) > 1 {
				return errors.New("allowed_origins: \"*\" cannot be combined with other origins")
			}
			continue
		}
		if !strings.HasPrefix(origin, "http://") && !strings.HasPrefix(origin, "https://") {
			return fmt.Errorf("allowed_origins: %q must start with http:// or https://", origin)
		}
	}
	return nil
}

// clone returns a deep copy. A plain struct copy would share the
// AllowedOrigins backing array with the original.
func (dynamic Dynamic) clone() Dynamic {
	dynamic.AllowedOrigins = append([]string(nil), dynamic.AllowedOrigins...)
	return dynamic
}

type Config struct {
	Static Static

	current   atomic.Pointer[Dynamic]
	mutex     sync.Mutex
	listeners []func(before Dynamic, after Dynamic)
}

// Load parses the process environment. Load any .env file before calling it.
func Load() (*Config, error) {
	var static Static
	if err := env.Parse(&static); err != nil {
		return nil, err
	}
	static.Auth.Entra.TenantIds = trimList(static.Auth.Entra.TenantIds)
	static.Auth.Entra.AllowedClientIds = trimList(static.Auth.Entra.AllowedClientIds)
	if err := static.Validate(); err != nil {
		return nil, err
	}

	var dynamic Dynamic
	if err := env.Parse(&dynamic); err != nil {
		return nil, err
	}
	for index, origin := range dynamic.AllowedOrigins {
		dynamic.AllowedOrigins[index] = strings.TrimSpace(origin)
	}
	if err := dynamic.Validate(); err != nil {
		return nil, err
	}

	configuration := &Config{Static: static}
	configuration.current.Store(&dynamic)
	return configuration, nil
}

// trimList trims each item of a comma-separated setting and drops empty ones.
func trimList(items []string) []string {
	var trimmed []string
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			trimmed = append(trimmed, item)
		}
	}
	return trimmed
}

// Dynamic returns a copy of the current runtime settings. Call it at the
// point of use; don't store the result.
func (configuration *Config) Dynamic() Dynamic {
	return configuration.current.Load().clone()
}

// OnChange registers a listener for components that hold their own state,
// like logrus loggers. Listeners run after the new settings are current.
func (configuration *Config) OnChange(listener func(before Dynamic, after Dynamic)) {
	configuration.mutex.Lock()
	defer configuration.mutex.Unlock()
	configuration.listeners = append(configuration.listeners, listener)
}

// DynamicPatch describes a change to Dynamic. Nil fields are left as they
// are, so a JSON body only needs the fields it changes.
type DynamicPatch struct {
	LogLevel               *string   `json:"log_level"`
	HttpSkipCertValidation *bool     `json:"http_skip_cert_validation"`
	ValidationSchemaUrl    *string   `json:"validation_schema_url"`
	AllowedOrigins         *[]string `json:"allowed_origins"`
}

func (patch DynamicPatch) applyTo(dynamic *Dynamic) {
	if patch.LogLevel != nil {
		dynamic.LogLevel = *patch.LogLevel
	}
	if patch.HttpSkipCertValidation != nil {
		dynamic.HttpSkipCertValidation = *patch.HttpSkipCertValidation
	}
	if patch.ValidationSchemaUrl != nil {
		dynamic.ValidationSchemaUrl = *patch.ValidationSchemaUrl
	}
	if patch.AllowedOrigins != nil {
		// Copy so the caller's slice never becomes part of the live settings.
		dynamic.AllowedOrigins = append([]string(nil), (*patch.AllowedOrigins)...)
	}
}

// Update applies patch to the current settings, validates the result and only
// then makes it current. Reading and writing happen under one lock, so two
// concurrent updates to different fields both survive. On error nothing
// changes. It returns the settings that are now current.
func (configuration *Config) Update(patch DynamicPatch) (Dynamic, error) {
	configuration.mutex.Lock()
	defer configuration.mutex.Unlock()

	before := configuration.Dynamic()
	after := before.clone()
	patch.applyTo(&after)
	if err := after.Validate(); err != nil {
		return before, err
	}
	configuration.current.Store(&after)

	// after is now the live value; listeners get copies so they can't change it.
	for _, listener := range configuration.listeners {
		listener(before.clone(), after.clone())
	}
	return after.clone(), nil
}
