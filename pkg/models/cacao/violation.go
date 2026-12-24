package cacao

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
)

// Violation is one thing that is wrong with a CACAO object. Path is a JSON
// pointer to the property.
type Violation struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}

// ValidationError is returned for a playbook or variables that are not valid.
type ValidationError struct {
	Violations []Violation
}

// NewValidationError returns a *ValidationError, or nil without violations. It
// drops duplicates and sorts by path and message, because violations are
// collected from maps and their order would otherwise differ per call.
func NewValidationError(violations []Violation) error {
	if len(violations) == 0 {
		return nil
	}
	slices.SortFunc(violations, func(first, second Violation) int {
		return cmp.Or(
			cmp.Compare(first.Path, second.Path),
			cmp.Compare(first.Message, second.Message))
	})
	return &ValidationError{Violations: slices.Compact(violations)}
}

func (validation *ValidationError) Error() string {
	return fmt.Sprintf("validation failed: %v", validation.Violations)
}

// JsonPointer builds an RFC 6901 pointer from path tokens.
func JsonPointer(tokens ...string) string {
	var builder strings.Builder
	for _, token := range tokens {
		builder.WriteByte('/')
		token = strings.ReplaceAll(token, "~", "~0")
		token = strings.ReplaceAll(token, "/", "~1")
		builder.WriteString(token)
	}
	return builder.String()
}
