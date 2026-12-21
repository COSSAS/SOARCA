package validator

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"reflect"
	"regexp"
	"soarca/internal/logger"
	"soarca/pkg/models/cacao"
	"strings"
	"sync"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

type Empty struct{}

var component = reflect.TypeOf(Empty{}).PkgPath()
var log *logger.Log

// The go:embed directive cannot take a constant, so the schema folder is named
// twice: in the directive and in schemaRoot. Every other path in this package
// is a schemaPath, relative to that folder.
//
//go:embed schemas/*
var schemas embed.FS

const schemaRoot = "schemas"

// schemaPath is the path of an embedded schema file inside schemaRoot, for
// example "authentication-info/oauth2.json".
type schemaPath string

const playbookSchema schemaPath = "playbook.json"

// objectKind names the property in playbook.json whose patternProperties pick
// the schema for one kind of CACAO object.
type objectKind string

const (
	authenticationInfoKind objectKind = "authentication_info_definitions"
	// Agents and targets share the agent-target schemas; agent_definitions
	// lists the same types.
	agentTargetKind objectKind = "target_definitions"
)

//var oasis_cacao_schemas string = "https://raw.githubusercontent.com/oasis-open/cacao-json-schemas/main/schemas/playbook.json"
//var cyentific_cacao_schemas string = "https://raw.githubusercontent.com/cyentific-rni/cacao-json-schemas/cacao-v2.0-csd03/schemas/playbook.json"

func init() {
	log = logger.Logger(component, logger.Info, "", logger.Json)
}

// location is where the file sits in the embedded file system. The compiler
// registers and reports schemas under this name.
func (schemaFile schemaPath) location() string {
	return path.Join(schemaRoot, string(schemaFile))
}

func (schemaFile schemaPath) read() ([]byte, error) {
	return schemas.ReadFile(schemaFile.location())
}

// typeSchemas is the schema choice for one object kind as playbook.json makes
// it: a schema per known type, and a base schema for every other type.
type typeSchemas struct {
	byType     map[string]schemaPath
	baseSchema schemaPath
}

func (selection typeSchemas) schemaFor(objectType string) schemaPath {
	if schemaFile, known := selection.byType[objectType]; known {
		return schemaFile
	}
	return selection.baseSchema
}

// typePrefixPattern matches a patternProperties key that names one type, such
// as "^http-basic--[0-9a-fA-F]{8}-...". The catch-all key starts with "^[" and
// does not match.
var typePrefixPattern = regexp.MustCompile(`^\^([a-z0-9-]+)--`)

// readTypeSchemas reads the type-to-schema choice for each kind from
// playbook.json, so the embedded playbook schema is the only list of types.
func readTypeSchemas(kinds ...objectKind) (map[objectKind]typeSchemas, error) {
	content, err := playbookSchema.read()
	if err != nil {
		return nil, err
	}
	var playbook struct {
		Properties map[objectKind]struct {
			PatternProperties map[string]struct {
				Ref string `json:"$ref"`
			} `json:"patternProperties"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(content, &playbook); err != nil {
		return nil, err
	}

	selections := make(map[objectKind]typeSchemas, len(kinds))
	for _, kind := range kinds {
		selection := typeSchemas{byType: make(map[string]schemaPath)}
		for pattern, entry := range playbook.Properties[kind].PatternProperties {
			// $ref is relative to playbook.json.
			schemaFile := schemaPath(path.Join(path.Dir(string(playbookSchema)), entry.Ref))
			if match := typePrefixPattern.FindStringSubmatch(pattern); match != nil {
				selection.byType[match[1]] = schemaFile
			} else if selection.baseSchema == "" {
				selection.baseSchema = schemaFile
			} else {
				return nil, fmt.Errorf("%s in %s has more than one catch-all pattern", kind, playbookSchema)
			}
		}
		if selection.baseSchema == "" {
			return nil, fmt.Errorf("%s in %s has no catch-all pattern", kind, playbookSchema)
		}
		selections[kind] = selection
	}
	return selections, nil
}

// localSchemas holds one compiler loaded with every embedded schema file and
// the schemas compiled from it so far. The files are read once, on first use;
// each schema is compiled once and then reused.
var localSchemas = &schemaCache{}

type schemaCache struct {
	loadOnce    sync.Once
	loadError   error
	typeSchemas map[objectKind]typeSchemas

	// mutex guards compiler and compiled. A jsonschema.Compiler is not safe
	// for concurrent use; a compiled *jsonschema.Schema is, so Validate runs
	// outside the lock.
	mutex    sync.Mutex
	compiler *jsonschema.Compiler
	compiled map[schemaPath]*jsonschema.Schema
}

// load registers every embedded file with the compiler under its location.
// Resources are addressed by path, never by $id: all files in a folder share
// the same $id ("authentication-info", "agent-target").
func (cache *schemaCache) load() {
	cache.compiler = jsonschema.NewCompiler()
	cache.compiled = make(map[schemaPath]*jsonschema.Schema)

	schemaFiles, err := fs.Sub(schemas, schemaRoot)
	if err != nil {
		cache.loadError = err
		return
	}
	err = fs.WalkDir(schemaFiles, ".", func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		content, err := fs.ReadFile(schemaFiles, filePath)
		if err != nil {
			return err
		}
		document, err := jsonschema.UnmarshalJSON(strings.NewReader(string(content)))
		if err != nil {
			return err
		}
		return cache.compiler.AddResource(schemaPath(filePath).location(), document)
	})
	if err != nil {
		cache.loadError = err
		return
	}
	cache.typeSchemas, cache.loadError = readTypeSchemas(authenticationInfoKind, agentTargetKind)
}

// get returns the compiled schema for schemaFile, compiling it on first
// request.
func (cache *schemaCache) get(schemaFile schemaPath) (*jsonschema.Schema, error) {
	cache.loadOnce.Do(cache.load)
	if cache.loadError != nil {
		return nil, cache.loadError
	}

	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	if schema, found := cache.compiled[schemaFile]; found {
		return schema, nil
	}
	schema, err := cache.compiler.Compile(schemaFile.location())
	if err != nil {
		return nil, err
	}
	cache.compiled[schemaFile] = schema
	return schema, nil
}

// getForType returns the compiled schema that playbook.json picks for an
// object of this kind and type.
func (cache *schemaCache) getForType(kind objectKind, objectType string) (*jsonschema.Schema, error) {
	cache.loadOnce.Do(cache.load)
	if cache.loadError != nil {
		return nil, cache.loadError
	}
	return cache.get(cache.typeSchemas[kind].schemaFor(objectType))
}

func validateWithLocalSchema(playbookToValidate map[string]interface{}) error {
	schema, err := localSchemas.get(playbookSchema)
	if err != nil {
		log.Error(err)
		return err
	}
	return schema.Validate(playbookToValidate)
}

// ErrInvalidJson is returned for input that is not JSON at all.
var ErrInvalidJson = errors.New("invalid JSON")

// IsValidCacaoJson checks a playbook against the CACAO JSON schema. It returns a
// *cacao.ValidationError when the playbook does not match, ErrInvalidJson when data is
// not JSON, or the reason why the schema could not be loaded.
func IsValidCacaoJson(data []byte) error {
	var instance any
	if err := json.Unmarshal(data, &instance); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidJson, err)
	}
	rawJson, isObject := instance.(map[string]any)
	if !isObject {
		return cacao.NewValidationError([]Violation{{Message: fmt.Sprintf("got %s, want object", jsonTypeName(instance))}})
	}

	switch rawJson["spec_version"] {
	case cacao.CACAO_VERSION_1:
		return cacao.NewValidationError([]Violation{{
			Path:    "/spec_version",
			Message: "you submitted a cacao v1 playbook. at the moment, soarca only supports cacao v2 playbooks",
		}})
	case cacao.CACAO_VERSION_2:
	default:
		return cacao.NewValidationError([]Violation{{Path: "/spec_version", Message: "unsupported cacao version"}})
	}

	var err error
	if schemaUrl := RemoteSchemaUrl(); schemaUrl != "" {
		err = validateWithRemoteSchema(rawJson, schemaUrl)
	} else {
		err = validateWithLocalSchema(rawJson)
	}
	if _, isViolation := err.(*jsonschema.ValidationError); isViolation {
		return cacao.NewValidationError(flattenValidationError(err))
	}
	return err
}
