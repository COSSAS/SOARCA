package validator

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"soarca/internal/logger"
	"soarca/pkg/models/cacao"
	"strings"
	"sync"

	"github.com/go-playground/validator/v10"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

type Empty struct{}

var component = reflect.TypeOf(Empty{}).PkgPath()
var log *logger.Log

const (
	oca_cacao_schemas string = "./schemas/playbook.json"
)

//go:embed schemas/*
var schemas embed.FS

// localSchemas holds one compiler loaded with every embedded schema file and
// the schemas compiled from it so far. The files are read once, on first use;
// each schema is compiled once and then reused.
var localSchemas = &schemaCache{}

type schemaCache struct {
	loadOnce  sync.Once
	loadError error

	// mutex guards compiler and compiled. A jsonschema.Compiler is not safe
	// for concurrent use; a compiled *jsonschema.Schema is, so Validate runs
	// outside the lock.
	mutex    sync.Mutex
	compiler *jsonschema.Compiler
	compiled map[string]*jsonschema.Schema
}

// load registers every embedded file with the compiler under its path.
// Resources are addressed by path, never by $id: all files in a folder share
// the same $id ("authentication-info", "agent-target").
func (cache *schemaCache) load() {
	cache.compiler = jsonschema.NewCompiler()
	cache.compiled = make(map[string]*jsonschema.Schema)
	cache.loadError = fs.WalkDir(schemas, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		content, err := fs.ReadFile(schemas, path)
		if err != nil {
			return err
		}
		document, err := jsonschema.UnmarshalJSON(strings.NewReader(string(content)))
		if err != nil {
			return err
		}
		return cache.compiler.AddResource(path, document)
	})
}

// get returns the compiled schema at path, compiling it on first request.
func (cache *schemaCache) get(path string) (*jsonschema.Schema, error) {
	cache.loadOnce.Do(cache.load)
	if cache.loadError != nil {
		return nil, cache.loadError
	}

	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if schema, found := cache.compiled[path]; found {
		return schema, nil
	}
	schema, err := cache.compiler.Compile(path)
	if err != nil {
		return nil, err
	}
	cache.compiled[path] = schema
	return schema, nil
}

//var oasis_cacao_schemas string = "https://raw.githubusercontent.com/oasis-open/cacao-json-schemas/main/schemas/playbook.json"
//var cyentific_cacao_schemas string = "https://raw.githubusercontent.com/cyentific-rni/cacao-json-schemas/cacao-v2.0-csd03/schemas/playbook.json"

func init() {
	log = logger.Logger(component, logger.Info, "", logger.Json)
}

// function unmarshalls and validates againts the generic object type and return a pointer
// to the unmarshalled object.
// if input object is not in accordance with object type err is returned
func UnmarshalJson[BodyType any](b *[]byte) (any, error) {
	var body BodyType
	validate := validator.New()
	err := json.Unmarshal(*b, &body)
	if err != nil {
		return nil, err
	}

	err = validate.Struct(body)
	if err != nil {
		return nil, err
	}

	return body, nil
}

func validateWithLocalSchema(playbookToValidate map[string]interface{}) error {
	schema, err := localSchemas.get(oca_cacao_schemas)
	if err != nil {
		log.Error(err)
		return err
	}
	return schema.Validate(playbookToValidate)
}

func IsValidCacaoJson(data []byte) error {

	var rawJson map[string]interface{}
	if err := json.Unmarshal([]byte(data), &rawJson); err != nil {
		return err
	}

	version := rawJson["spec_version"]

	switch version {
	case cacao.CACAO_VERSION_1:
		return errors.New("you submitted a cacao v1 playbook. at the moment, soarca only supports cacao v2 playbooks")
	case cacao.CACAO_VERSION_2:
		if schemaUrl := RemoteSchemaUrl(); schemaUrl != "" {
			return validateWithRemoteSchema(rawJson, schemaUrl)
		} else {
			return validateWithLocalSchema(rawJson)
		}
	default:
		return errors.New("unsupported cacao version")
	}

}
