package validator

import (
	"bytes"
	"fmt"
	"strings"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// ValidationError is one violation, addressed by JSON pointer into the
// validated object. Path is "" for the object itself.
type ValidationError struct {
	Path    string `json:"path"`    // "/user_id"
	Message string `json:"message"` // "got number, want string"
}

func (validationError *ValidationError) Error() string {
	if validationError.Path == "" {
		return validationError.Message
	}
	return validationError.Path + ": " + validationError.Message
}

const (
	authenticationInfoBaseSchema = "schemas/authentication-info/authentication-info.json"
	agentTargetBaseSchema        = "schemas/agent-target/agent-target.json"
)

// The type-to-schema tables copy the selection rule in playbook.json
// (authentication_info_definitions, agent_definitions, target_definitions):
// a known type gets its own file, anything else the base schema.
// TestTypeTablesMatchPlaybookSchema keeps them in step with playbook.json.
var authenticationInfoSchemas = map[string]string{
	"http-basic": "schemas/authentication-info/http-basic.json",
	"oauth2":     "schemas/authentication-info/oauth2.json",
	"user-auth":  "schemas/authentication-info/user-auth.json",
}

var agentTargetSchemas = map[string]string{
	"group":             "schemas/agent-target/group.json",
	"http-api":          "schemas/agent-target/http-api.json",
	"individual":        "schemas/agent-target/individual.json",
	"linux":             "schemas/agent-target/linux.json",
	"location":          "schemas/agent-target/location.json",
	"net-address":       "schemas/agent-target/net-address.json",
	"organization":      "schemas/agent-target/organization.json",
	"sector":            "schemas/agent-target/sector.json",
	"security-category": "schemas/agent-target/security-category.json",
	"ssh":               "schemas/agent-target/ssh.json",
}

// ValidateAuthenticationInfo checks one CACAO authentication-info object
// against the embedded schema for its type. It returns nil when the object is
// valid.
//
// It checks the schema and, when the object carries an "id", that the id has
// the identifier form with its type as prefix. Nothing else: the schemas do
// not set additionalProperties, so a token on an http-basic object passes, as
// do empty credential fields. Those rules belong to the caller (M1, C1).
func ValidateAuthenticationInfo(raw []byte) []ValidationError {
	return validateObject(raw, authenticationInfoSchemas, authenticationInfoBaseSchema)
}

// ValidateAgentTarget checks one CACAO agent-target object against the
// embedded schema for its type. It returns nil when the object is valid.
//
// The same limits as ValidateAuthenticationInfo apply: schema and id only, no
// credential-field or mapping rule.
func ValidateAgentTarget(raw []byte) []ValidationError {
	return validateObject(raw, agentTargetSchemas, agentTargetBaseSchema)
}

func validateObject(raw []byte, schemaByType map[string]string, baseSchema string) []ValidationError {
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return []ValidationError{{Path: "", Message: "invalid JSON: " + err.Error()}}
	}

	objectType := typeOf(instance)
	schemaPath, known := schemaByType[objectType]
	if !known {
		schemaPath = baseSchema
	}

	schema, err := localSchemas.get(schemaPath)
	if err != nil {
		// The embedded schemas are broken: a build problem, not a bad request.
		log.Error(err)
		return []ValidationError{{Path: "", Message: "schema unavailable: " + err.Error()}}
	}

	var violations []ValidationError
	if err := schema.Validate(instance); err != nil {
		violations = flattenValidationError(err)
	}
	violations = append(violations, checkObjectId(instance, objectType)...)

	if len(violations) == 0 {
		return nil
	}
	return violations
}

// typeOf returns the "type" property when the instance is an object with a
// string type, and "" otherwise.
func typeOf(instance any) string {
	object, isObject := instance.(map[string]any)
	if !isObject {
		return ""
	}
	objectType, _ := object["type"].(string)
	return objectType
}

// checkObjectId checks an "id" property if there is one. The schemas do not
// define id (objects are keyed by id in a playbook), so this is the only check
// that an http-basic--... id is not stored on an oauth2 object.
func checkObjectId(instance any, objectType string) []ValidationError {
	object, isObject := instance.(map[string]any)
	if !isObject {
		return nil
	}
	rawId, present := object["id"]
	if !present {
		return nil
	}
	id, isString := rawId.(string)
	if !isString {
		return []ValidationError{{
			Path:    "/id",
			Message: fmt.Sprintf("got %s, want string", jsonTypeName(rawId)),
		}}
	}
	if err := CheckIdentifier(id, objectType); err != nil {
		return []ValidationError{{Path: "/id", Message: err.Error()}}
	}
	return nil
}

var messagePrinter = message.NewPrinter(language.English)

// flattenValidationError turns the library's error tree into a flat list.
// Only leaves are kept: inner nodes such as "allOf failed" or the top-level
// "validation failed" wrap other errors and say nothing of their own. The
// message text is the library's, unchanged, so existing checks on strings
// such as "value must be 'http-api'" keep working.
func flattenValidationError(err error) []ValidationError {
	schemaError, isSchemaError := err.(*jsonschema.ValidationError)
	if !isSchemaError {
		return []ValidationError{{Path: "", Message: err.Error()}}
	}

	var violations []ValidationError
	seen := make(map[ValidationError]bool)
	var collectLeaves func(*jsonschema.ValidationError)
	collectLeaves = func(node *jsonschema.ValidationError) {
		if len(node.Causes) > 0 {
			for _, cause := range node.Causes {
				collectLeaves(cause)
			}
			return
		}
		violation := ValidationError{
			Path:    jsonPointer(node.InstanceLocation),
			Message: node.ErrorKind.LocalizedString(messagePrinter),
		}
		if !seen[violation] {
			seen[violation] = true
			violations = append(violations, violation)
		}
	}
	collectLeaves(schemaError)
	return violations
}

// jsonPointer builds an RFC 6901 pointer from path tokens.
func jsonPointer(tokens []string) string {
	var builder strings.Builder
	for _, token := range tokens {
		builder.WriteByte('/')
		token = strings.ReplaceAll(token, "~", "~0")
		token = strings.ReplaceAll(token, "/", "~1")
		builder.WriteString(token)
	}
	return builder.String()
}

func jsonTypeName(value any) string {
	switch value.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return "number"
	}
}
