package validator

import (
	"os"
	"sync"
	"testing"

	"github.com/go-playground/assert/v2"
)

const testUuid = "6ba7b810-9dad-41d1-80b4-00c04fd430c8"

type objectTestCase struct {
	name     string
	body     string
	expected []Violation
}

func runObjectTestCases(t *testing.T, validate func([]byte) []Violation, testCases []objectTestCase) {
	t.Helper()
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := validate([]byte(testCase.body))
			assert.Equal(t, result, testCase.expected)
		})
	}
}

func TestValidateAuthenticationInfo(t *testing.T) {
	runObjectTestCases(t, ValidateAuthenticationInfo, []objectTestCase{
		{
			name:     "http-basic",
			body:     `{"type":"http-basic","name":"svc","user_id":"admin","password":"secret"}`,
			expected: nil,
		},
		{
			name:     "http-basic user_id not a string",
			body:     `{"type":"http-basic","user_id":5}`,
			expected: []Violation{{Path: "/user_id", Message: "got number, want string"}},
		},
		{
			name:     "oauth2",
			body:     `{"type":"oauth2","oauth_header":"Authorization","token":"abc"}`,
			expected: nil,
		},
		{
			name: "oauth2 without token",
			body: `{"type":"oauth2","oauth_header":"Authorization"}`,
		},
		{
			name:     "oauth2 missing oauth_header",
			body:     `{"type":"oauth2","token":"abc"}`,
			expected: []Violation{{Path: "", Message: "missing property 'oauth_header'"}},
		},
		{
			name: "oauth2 kms without token",
			body: `{"type":"oauth2","oauth_header":"Bearer","kms":true,"kms_key_identifier":"client"}`,
		},
		{
			name:     "user-auth valid",
			body:     `{"type":"user-auth","username":"root","password":"pw"}`,
			expected: nil,
		},
		{
			name:     "user-auth kms not a boolean",
			body:     `{"type":"user-auth","kms":"yes"}`,
			expected: []Violation{{Path: "/kms", Message: "got string, want boolean"}},
		},
		{
			name:     "type missing",
			body:     `{"name":"no type"}`,
			expected: []Violation{{Path: "", Message: "missing property 'type'"}},
		},
		{
			name:     "unknown type uses base schema",
			body:     `{"type":"private-key","name":"k"}`,
			expected: nil,
		},
		{
			name:     "not an object",
			body:     `[1,2]`,
			expected: []Violation{{Path: "", Message: "got array, want object"}},
		},
		{
			name:     "id matches type",
			body:     `{"id":"http-basic--` + testUuid + `","type":"http-basic"}`,
			expected: nil,
		},
		{
			name: "id prefix differs from type",
			body: `{"id":"http-basic--` + testUuid + `","type":"oauth2","oauth_header":"h","token":"t"}`,
			expected: []Violation{{
				Path:    "/id",
				Message: `identifier prefix "http-basic" does not match type "oauth2"`,
			}},
		},
		{
			name: "id malformed",
			body: `{"id":"http-basic--1234","type":"http-basic"}`,
			expected: []Violation{{
				Path:    "/id",
				Message: `"http-basic--1234" is not a CACAO identifier (<type>--<uuid>)`,
			}},
		},
		{
			name:     "id not a string",
			body:     `{"id":7,"type":"http-basic"}`,
			expected: []Violation{{Path: "/id", Message: "got number, want string"}},
		},
	})
}

func TestValidateAuthenticationInfoInvalidJson(t *testing.T) {
	result := ValidateAuthenticationInfo([]byte(`{"type":`))
	assert.Equal(t, len(result), 1)
	assert.Equal(t, result[0].Path, "")
	assert.MatchRegex(t, result[0].Message, "^invalid JSON: ")
}

func TestValidateAgentTarget(t *testing.T) {
	ipv4Pattern := `'(\\b25[0-5]|\\b2[0-4][0-9]|\\b[01]?[0-9][0-9]?)(\\.(25[0-5]|2[0-4][0-9]|[01]?[0-9][0-9]?)){3}$'`
	l2macPattern := `'^[a-fA-F0-9]{2}(:[a-fA-F0-9]{2}){5}$'`

	runObjectTestCases(t, ValidateAgentTarget, []objectTestCase{
		{
			name: "http-api valid",
			body: `{"type":"http-api","name":"soar","address":{"url":["https://soar.example.com/api"]},"port":"443"}`,
		},
		{
			name:     "http-api missing address",
			body:     `{"type":"http-api","name":"soar"}`,
			expected: []Violation{{Path: "", Message: "missing property 'address'"}},
		},
		{
			name: "ssh valid",
			body: `{"type":"ssh","name":"box","address":{"ipv4":["10.0.0.1"]},"port":"22"}`,
		},
		{
			name: "ssh bad ipv4",
			body: `{"type":"ssh","name":"box","address":{"ipv4":["10.0.0"]}}`,
			expected: []Violation{{
				Path:    "/address/ipv4/0",
				Message: "'10.0.0' does not match pattern " + ipv4Pattern,
			}},
		},
		{
			name: "linux valid",
			body: `{"type":"linux","name":"host","address":{"dname":["host.example.org"]}}`,
		},
		{
			name:     "linux missing name",
			body:     `{"type":"linux","address":{"ipv4":["10.0.0.2"]}}`,
			expected: []Violation{{Path: "", Message: "missing property 'name'"}},
		},
		{
			name: "net-address valid",
			body: `{"type":"net-address","name":"lan","address":{"ipv6":["fe80::1"]}}`,
		},
		{
			name: "net-address bad l2mac",
			body: `{"type":"net-address","name":"lan","address":{"l2mac":["zz:00:00:00:00:00"]}}`,
			expected: []Violation{{
				Path:    "/address/l2mac/0",
				Message: "'zz:00:00:00:00:00' does not match pattern " + l2macPattern,
			}},
		},
		{
			name: "unknown type uses base schema",
			body: `{"type":"webhook","name":"x"}`,
		},
		{
			name:     "type missing",
			body:     `{"name":"x"}`,
			expected: []Violation{{Path: "", Message: "missing property 'type'"}},
		},
		{
			name: "id prefix differs from type",
			body: `{"id":"ssh--` + testUuid + `","type":"linux","name":"h","address":{"ipv4":["10.0.0.3"]}}`,
			expected: []Violation{{
				Path:    "/id",
				Message: `identifier prefix "ssh" does not match type "linux"`,
			}},
		},
	})
}

// The library's message text must survive flattening: an existing test
// matches on it, and C1 and C2 will return it to clients.
func TestTypeSchemaMessageKept(t *testing.T) {
	schema, err := localSchemas.getForType(agentTargetKind, "http-api")
	assert.Equal(t, err, nil)

	err = schema.Validate(map[string]any{"type": "ssh", "name": "x", "address": map[string]any{}})
	violations := flattenValidationError(err)
	expected := []Violation{{Path: "/type", Message: "value must be 'http-api'"}}
	assert.Equal(t, violations, expected)
}

// These pass on purpose. The embedded schemas do not set additionalProperties
// and do not require credential fields to be filled, so these rules belong to
// M1 and C1. If one of these starts failing, the schemas changed.
func TestSchemaDoesNotPoliceProperties(t *testing.T) {
	runObjectTestCases(t, ValidateAuthenticationInfo, []objectTestCase{
		{name: "unknown property", body: `{"type":"http-basic","surprise":1}`},
		{name: "field of another type", body: `{"type":"user-auth","private_key":"-----BEGIN"}`},
		{name: "empty credentials", body: `{"type":"http-basic","user_id":"","password":""}`},
		{name: "oauth2 empty strings", body: `{"type":"oauth2","oauth_header":"","token":""}`},
	})
}

// Waiting on the empty-address decision (handover point 1). Today the
// embedded url pattern rejects "". Once the decision is made, drop the Skip
// and set expected to match it.
func TestEmptyTargetAddress(t *testing.T) {
	t.Skip("pending decision: relax embedded address patterns, or skip mapped paths")
	runObjectTestCases(t, ValidateAgentTarget, []objectTestCase{
		{name: "http-api empty url", body: `{"type":"http-api","name":"hook","address":{"url":[""]}}`},
	})
}

func TestValidateConcurrent(t *testing.T) {
	authenticationInfos := [][]byte{
		[]byte(`{"type":"http-basic","user_id":"a"}`),
		[]byte(`{"type":"oauth2","token":"t"}`),
		[]byte(`{"type":"user-auth"}`),
	}
	targets := [][]byte{
		[]byte(`{"type":"ssh","name":"a","address":{"ipv4":["10.0.0.1"]}}`),
		[]byte(`{"type":"linux","name":"b"}`),
		[]byte(`{"type":"group","name":"c"}`),
	}
	var waitGroup sync.WaitGroup
	for index := 0; index < 32; index++ {
		waitGroup.Add(1)
		go func(index int) {
			defer waitGroup.Done()
			ValidateAuthenticationInfo(authenticationInfos[index%len(authenticationInfos)])
			ValidateAgentTarget(targets[index%len(targets)])
		}(index)
	}
	waitGroup.Wait()
}

// The types and files come from playbook.json. This pins what is read, so a
// change to the embedded schemas or to readTypeSchemas shows up here.
func TestReadTypeSchemas(t *testing.T) {
	selections, err := readTypeSchemas(authenticationInfoKind, agentTargetKind, "agent_definitions")
	assert.Equal(t, err, nil)

	authenticationInfo := selections[authenticationInfoKind]
	assert.Equal(t, authenticationInfo.baseSchema, schemaPath("authentication-info/authentication-info.json"))
	assert.Equal(t, authenticationInfo.byType, map[string]schemaPath{
		"http-basic": "authentication-info/http-basic.json",
		"oauth2":     "authentication-info/oauth2.json",
		"user-auth":  "authentication-info/user-auth.json",
	})

	agentTarget := selections[agentTargetKind]
	assert.Equal(t, agentTarget.baseSchema, schemaPath("agent-target/agent-target.json"))
	assert.Equal(t, len(agentTarget.byType), 10)
	assert.Equal(t, agentTarget.schemaFor("ssh"), schemaPath("agent-target/ssh.json"))
	assert.Equal(t, agentTarget.schemaFor("webhook"), agentTarget.baseSchema)

	// Agents and targets share one choice, so validating both as targets is right.
	assert.Equal(t, selections["agent_definitions"], agentTarget)
}

func TestReadTypeSchemasUnknownKind(t *testing.T) {
	_, err := readTypeSchemas("no_such_definitions")
	assert.NotEqual(t, err, nil)
}

// Every schema file that playbook.json points to must exist and compile.
func TestTypeSchemasCompile(t *testing.T) {
	selections, err := readTypeSchemas(authenticationInfoKind, agentTargetKind)
	assert.Equal(t, err, nil)
	for _, selection := range selections {
		for _, schemaFile := range selection.byType {
			_, err := localSchemas.get(schemaFile)
			assert.Equal(t, err, nil)
		}
		_, err := localSchemas.get(selection.baseSchema)
		assert.Equal(t, err, nil)
	}
}

func BenchmarkIsValidCacaoJson(b *testing.B) {
	body, err := os.ReadFile(PB_PATH + "playbook.json")
	if err != nil {
		b.Fatal(err)
	}

	for b.Loop() {
		if err := IsValidCacaoJson(body); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkValidateAuthenticationInfo(b *testing.B) {
	body := []byte(`{"type":"http-basic","user_id":"admin","password":"secret"}`)
	for b.Loop() {
		if violations := ValidateAuthenticationInfo(body); violations != nil {
			b.Fatal(violations)
		}
	}
}
