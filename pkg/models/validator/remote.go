package validator

import (
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

const remoteSchemaTimeout = 15 * time.Second

// remoteSchemaUrl is the playbook schema to fetch instead of the embedded one.
// Empty means use the embedded schemas. The controller sets it from
// config.Dynamic().ValidationSchemaUrl at start-up and on every change.
var remoteSchemaUrl atomic.Pointer[string]

// SetRemoteSchemaUrl switches playbook validation to the schema at schemaUrl,
// or back to the embedded schemas when schemaUrl is empty. Safe to call at any
// time.
func SetRemoteSchemaUrl(schemaUrl string) {
	remoteSchemaUrl.Store(&schemaUrl)
}

// RemoteSchemaUrl returns the URL set by SetRemoteSchemaUrl, or "".
func RemoteSchemaUrl() string {
	if schemaUrl := remoteSchemaUrl.Load(); schemaUrl != nil {
		return *schemaUrl
	}
	return ""
}

// remoteSchemas compiles each remote URL once. A failed fetch is not cached,
// so the next validation tries again.
var remoteSchemas = struct {
	mutex    sync.Mutex
	compiled map[string]*jsonschema.Schema
}{compiled: make(map[string]*jsonschema.Schema)}

func validateWithRemoteSchema(data map[string]interface{}, schemaUrl string) error {
	schema, err := remoteSchema(schemaUrl)
	if err != nil {
		log.Error(err)
		return fmt.Errorf("loading validation schema %s: %w", schemaUrl, err)
	}
	return schema.Validate(data)
}

func remoteSchema(schemaUrl string) (*jsonschema.Schema, error) {
	remoteSchemas.mutex.Lock()
	defer remoteSchemas.mutex.Unlock()
	if schema, found := remoteSchemas.compiled[schemaUrl]; found {
		return schema, nil
	}

	// jsonschema v6 loads only files unless told otherwise. Register http(s)
	// too, so the playbook schema and every $ref it follows can be fetched.
	loader := &httpSchemaLoader{client: &http.Client{Timeout: remoteSchemaTimeout}}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(jsonschema.SchemeURLLoader{
		"file":  jsonschema.FileLoader{},
		"http":  loader,
		"https": loader,
	})
	schema, err := compiler.Compile(schemaUrl)
	if err != nil {
		return nil, err
	}
	remoteSchemas.compiled[schemaUrl] = schema
	return schema, nil
}

// httpSchemaLoader implements jsonschema.URLLoader for http and https.
type httpSchemaLoader struct {
	client *http.Client
}

func (loader *httpSchemaLoader) Load(schemaUrl string) (any, error) {
	response, err := loader.client.Get(schemaUrl)
	if err != nil {
		return nil, err
	}
	defer func() {
		if response.Body.Close() != nil {
			log.Warning("error closing response body")
		}
	}()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s returned status %d", schemaUrl, response.StatusCode)
	}
	return jsonschema.UnmarshalJSON(response.Body)
}
