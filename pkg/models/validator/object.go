package validator

import (
	"bytes"
	"fmt"
	"strings"

	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

type Violation struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ValidateAuthenticationInfo checks one CACAO authentication-info object
// against the embedded schema for its type. It returns nil when the object is
// valid.
func ValidateAuthenticationInfo(raw []byte) []Violation {
	return validateObject(raw, authenticationInfoKind)
}

// ValidateAgentTarget checks one CACAO agent-target object against the
// embedded schema for its type. It returns nil when the object is valid.
func ValidateAgentTarget(raw []byte) []Violation {
	return validateObject(raw, agentTargetKind)
}

func validateObject(raw []byte, kind objectKind) []Violation {
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return []Violation{{Path: "", Message: "invalid JSON: " + err.Error()}}
	}

	objectType := typeOf(instance)
	schema, err := localSchemas.getForType(kind, objectType)
	if err != nil {
		log.Error(err)
		return []Violation{{Path: "", Message: "schema unavailable: " + err.Error()}}
	}

	var violations []Violation
	if err := schema.Validate(instance); err != nil {
		violations = flattenValidationError(err)
	}
	violations = append(violations, checkObjectId(instance, objectType)...)

	if len(violations) == 0 {
		return nil
	}
	return violations
}

func typeOf(instance any) string {
	object, isObject := instance.(map[string]any)
	if !isObject {
		return ""
	}
	objectType, _ := object["type"].(string)
	return objectType
}

func checkObjectId(instance any, objectType string) []Violation {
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
		return []Violation{{
			Path:    "/id",
			Message: fmt.Sprintf("got %s, want string", jsonTypeName(rawId)),
		}}
	}
	if err := CheckIdentifier(id, objectType); err != nil {
		return []Violation{{Path: "/id", Message: err.Error()}}
	}
	return nil
}

var messagePrinter = message.NewPrinter(language.English)

func flattenValidationError(err error) []Violation {
	schemaError, isSchemaError := err.(*jsonschema.ValidationError)
	if !isSchemaError {
		return []Violation{{Path: "", Message: err.Error()}}
	}

	var violations []Violation
	seen := make(map[Violation]bool)
	var collectLeaves func(*jsonschema.ValidationError)
	collectLeaves = func(node *jsonschema.ValidationError) {
		if len(node.Causes) > 0 {
			for _, cause := range node.Causes {
				collectLeaves(cause)
			}
			return
		}
		violation := Violation{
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
