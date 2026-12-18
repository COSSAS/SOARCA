package validator

import (
	"strings"
	"testing"

	"github.com/go-playground/assert/v2"
	"github.com/google/uuid"
)

func TestNewIdentifier(t *testing.T) {
	id := NewIdentifier("http-basic")
	assert.Equal(t, CheckIdentifier(id, "http-basic"), nil)

	parsed, err := uuid.Parse(strings.TrimPrefix(id, "http-basic--"))
	assert.Equal(t, err, nil)
	assert.Equal(t, parsed.Version(), uuid.Version(4))

	assert.NotEqual(t, NewIdentifier("ssh"), NewIdentifier("ssh"))
}

func TestCheckIdentifier(t *testing.T) {
	testCases := []struct {
		name       string
		id         string
		objectType string
		valid      bool
	}{
		{"version 4", "http-basic--" + testUuid, "http-basic", true},
		{"upper-case hex", "http-basic--" + strings.ToUpper(testUuid), "http-basic", true},
		{"version 1", "ssh--6ba7b810-9dad-11d1-80b4-00c04fd430c8", "ssh", true},
		{"version 5", "ssh--6ba7b810-9dad-51d1-80b4-00c04fd430c8", "ssh", true},
		{"version 6", "ssh--6ba7b810-9dad-61d1-80b4-00c04fd430c8", "ssh", false},
		{"wrong variant", "ssh--6ba7b810-9dad-41d1-c0b4-00c04fd430c8", "ssh", false},
		{"prefix differs from type", "http-basic--" + testUuid, "oauth2", false},
		{"form only", "http-basic--" + testUuid, "", true},
		{"upper-case type", "Http-basic--" + testUuid, "", false},
		{"uuid without type", testUuid, "", false},
		{"empty", "", "", false},
		{"single dash", "http-basic-" + testUuid, "http-basic", false},
		{"trailing characters", "http-basic--" + testUuid + "x", "http-basic", false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := CheckIdentifier(testCase.id, testCase.objectType)
			assert.Equal(t, err == nil, testCase.valid)
		})
	}
}
