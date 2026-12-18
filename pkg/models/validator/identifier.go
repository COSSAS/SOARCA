package validator

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

const identifierSchemaPath = "schemas/data-types/identifier.json"

// identifierPattern is read from the embedded identifier.json so the two
// cannot drift: <type>--<uuid>, UUID versions 1 to 5, UUID part in either case.
var identifierPattern = mustLoadIdentifierPattern()

func mustLoadIdentifierPattern() *regexp.Regexp {
	content, err := schemas.ReadFile(identifierSchemaPath)
	if err != nil {
		panic(fmt.Sprintf("validator: reading %s: %v", identifierSchemaPath, err))
	}
	var schema struct {
		Pattern string `json:"pattern"`
	}
	if err := json.Unmarshal(content, &schema); err != nil || schema.Pattern == "" {
		panic(fmt.Sprintf("validator: no pattern in %s: %v", identifierSchemaPath, err))
	}
	return regexp.MustCompile(schema.Pattern)
}

// NewIdentifier returns a new CACAO identifier for objectType with a version 4
// UUID, for example "http-basic--6ba7b810-9dad-41d1-80b4-00c04fd430c8".
func NewIdentifier(objectType string) string {
	return objectType + "--" + uuid.NewString()
}

// CheckIdentifier reports whether id has the identifier form and, when
// objectType is not empty, whether its prefix is objectType. It accepts what
// identifier.json accepts, including UUID versions 1 to 5 and upper-case hex.
func CheckIdentifier(id, objectType string) error {
	if !identifierPattern.MatchString(id) {
		return fmt.Errorf("%q is not a CACAO identifier (<type>--<uuid>)", id)
	}
	if objectType == "" {
		return nil
	}
	// The pattern lets the type part contain "--", the UUID part never does,
	// so the last "--" is the separator.
	prefix := id[:strings.LastIndex(id, "--")]
	if prefix != objectType {
		return fmt.Errorf("identifier prefix %q does not match type %q", prefix, objectType)
	}
	return nil
}
