package cacao

import (
	"testing"

	"github.com/go-playground/assert/v2"
)

func TestNewVariables(t *testing.T) {
	variable := Variable{
		Type:  "string",
		Name:  "variable 1",
		Value: "value 1",
	}
	variables := NewVariables(variable)
	expected := Variables{"variable 1": variable}
	assert.Equal(t, variables, expected)
}

func TestVariablesFind(t *testing.T) {
	variables := make(Variables)
	inserted := Variable{
		Name:  "__var0__",
		Value: "value",
	}
	variables["__var0__"] = inserted
	variable, found := variables.Find("__var0__")
	assert.Equal(t, found, true)
	assert.Equal(t, variable, inserted)
}

func TestVariablesInsertNew(t *testing.T) {
	vars := NewVariables()
	inserted := vars.Insert(Variable{
		Name:  "__var0__",
		Value: "value",
	})

	assert.Equal(t, inserted, true)
	assert.Equal(t, vars["__var0__"].Value, "value")
}

func TestVariablesInsertExisting(t *testing.T) {
	vars := NewVariables(Variable{
		Name:  "__var0__",
		Value: "old",
	})
	inserted := vars.Insert(Variable{
		Name:  "__var0__",
		Value: "new",
	})

	assert.Equal(t, inserted, false)
	assert.Equal(t, vars["__var0__"].Value, "old")
}

func TestVariablesInsertOrReplace(t *testing.T) {
	vars := NewVariables(Variable{
		Name:  "__var0__",
		Value: "old",
	})
	replaced := vars.InsertOrReplace(Variable{
		Name:  "__var0__",
		Value: "new",
	})

	assert.Equal(t, replaced, true)
	assert.Equal(t, vars["__var0__"].Value, "new")
}

func TestVariablesInsertRange(t *testing.T) {
	vars := NewVariables(Variable{
		Name:  "__var0__",
		Value: "old",
	})
	otherRange := NewVariables(Variable{
		Name:  "__var0__",
		Value: "new",
	}, Variable{
		Name:  "__var1__",
		Value: "new2",
	})
	vars.InsertRange(otherRange)

	assert.Equal(t, vars["__var0__"].Value, "old")
	assert.Equal(t, vars["__var1__"].Value, "new2")
}

func TestVariablesMerge(t *testing.T) {
	base := NewVariables(Variable{
		Name:  "__var0__",
		Value: "OLD",
	})

	new := NewVariables(Variable{
		Name:  "__var1__",
		Value: "NEW",
	})

	base.Merge(new)

	assert.Equal(t, base["__var0__"].Value, "OLD")
	assert.Equal(t, new["__var0__"].Value, "")
	assert.Equal(t, base["__var1__"].Value, "NEW")
	assert.Equal(t, new["__var1__"].Value, "NEW")
}

func TestVariablesMergeWithUpdate(t *testing.T) {
	base := NewVariables(Variable{
		Name:  "__var0__",
		Value: "OLD",
	})

	new := NewVariables(Variable{
		Name:  "__var0__",
		Value: "NEW",
	})

	base.Merge(new)

	assert.Equal(t, base["__var0__"].Value, "NEW")
}

func TestVariablesStringInterpolation(t *testing.T) {
	original := "__var0__:value is __var0__:value"

	vars := NewVariables(Variable{
		Name:  "__var0__",
		Value: "GO",
	})

	replaced := vars.Interpolate(original)
	assert.Equal(t, replaced, "GO is GO")
}

func TestVariablesStringInterpolationEmptyString(t *testing.T) {
	original := ""

	vars := NewVariables(Variable{
		Name:  "__var0__",
		Value: "GO",
	})

	replaced := vars.Interpolate(original)
	assert.Equal(t, replaced, "")
}

func TestVariablesStringInterpolateMultiple(t *testing.T) {
	original := "__var0__:value is __var1__:value"

	vars := NewVariables(Variable{
		Name:  "__var0__",
		Value: "GO",
	}, Variable{
		Name:  "__var1__",
		Value: "COOL",
	})

	replaced := vars.Interpolate(original)
	assert.Equal(t, replaced, "GO is COOL")
}

func TestVariablesStringInterpolateMultipleAndUnkown(t *testing.T) {
	original := "__var0__:value is __var1_unknown__:value"

	vars := NewVariables(Variable{
		Name:  "__var0__",
		Value: "GO",
	}, Variable{
		Name:  "__var1__",
		Value: "COOL",
	})

	replaced := vars.Interpolate(original)
	assert.Equal(t, replaced, "GO is __var1_unknown__:value")
}

func TestVariablesSelect(t *testing.T) {
	vars := NewVariables(Variable{
		Name:  "__var0__",
		Value: "GO",
	}, Variable{
		Name:  "__var1__",
		Value: "COOL",
	})
	filteredVars := vars.Select([]string{"__var0__", "__unknown__"})

	assert.Equal(t, filteredVars, NewVariables(Variable{
		Name:  "__var0__",
		Value: "GO",
	}))
}

func TestInsertIntoEmptyMap(t *testing.T) {
	vars := NewVariables(Variable{
		Name:  "__var0__",
		Value: "GO",
	}, Variable{
		Name:  "__var1__",
		Value: "COOL",
	})

	playbook := NewPlaybook()

	playbook.PlaybookVariables.Merge(vars)
}

func TestVariablesValidateValues(t *testing.T) {
	tests := []struct {
		variableType VariableType
		valid        []string
		invalid      []string
	}{
		{VariableTypeBool, []string{"true", "false"}, []string{"yes", "2"}},
		{VariableTypeDictionary, []string{`{"a":"fun"}`, `{}`}, []string{"not json", `["a"]`, `"a"`, "null"}},
		{VariableTypeFloat, []string{"3.14159265", "-1.5", "1e3", "42"}, []string{"abc", "1,5"}},
		{VariableTypeHexString, []string{"0xFCA1", "0xfca1"}, []string{"FCA1", "0x", "0xFCA", "0xzz"}},
		{VariableTypeInt, []string{"123", "-123", "0"}, []string{"abc", "1.0", "0x10", " 1"}},
		{VariableTypeIpv4Address, []string{"127.0.0.1"}, []string{"256.0.0.1", "10.0.0", "2001:db8::1", "example.com"}},
		{VariableTypeIpv6Address, []string{"2001:db8::1", "::1"}, []string{"2001:db8::g", "10.0.0.1"}},
		{VariableTypeLong, []string{"-2147483647", "9223372036854775807"}, []string{"abc", "9223372036854775808"}},
		{VariableTypeMacAddress, []string{"bc:d0:74:7a:3a:31", "bc-d0-74-7a-3a-31"}, []string{"bc:d0:74:7a:3a", "zz:d0:74:7a:3a:31"}},
		{VariableTypeHash, []string{"9e107d9d372bb6826bd81d3542a419d6"}, nil},
		{VariableTypeMd5Has, []string{"9e107d9d372bb6826bd81d3542a419d6"}, []string{"abc", "d7a8fbb307d7809469ca9abcb0082e4f8d5651e46d3cdb762d02d0bf37c9e592", "ze107d9d372bb6826bd81d3542a419d6"}},
		{VariableTypeSha256, []string{"d7a8fbb307d7809469ca9abcb0082e4f8d5651e46d3cdb762d02d0bf37c9e592"}, []string{"abc", "9e107d9d372bb6826bd81d3542a419d6", "z7a8fbb307d7809469ca9abcb0082e4f8d5651e46d3cdb762d02d0bf37c9e592"}},
		{VariableTypeString, []string{"some text"}, nil},
		{VariableTypeUri, []string{"http://www.example.com/", "https://example.com/a?b=c", "urn:isbn:0451450523"}, []string{"example.com", "http://exa mple.com"}},
		{VariableTypeUuid, []string{"ded7157d-ba68-48c5-a093-b6c7b6bafd5f"}, []string{"abc", "ded7157d-ba68-48c5-a093-b6c7b6bafd5g"}},
		{"custom-type", []string{"anything"}, nil},
	}

	validate := func(variableType VariableType, value string) error {
		variables := NewVariables(Variable{Name: "__var0__", Type: variableType, Value: value})
		return variables.Validate()
	}

	for _, test := range tests {
		// A variable of any type may be empty
		for _, value := range append(test.valid, "") {
			t.Run(string(test.variableType)+" accepts "+value, func(t *testing.T) {
				assert.Equal(t, validate(test.variableType, value), nil)
			})
		}
		for _, value := range test.invalid {
			t.Run(string(test.variableType)+" refuses "+value, func(t *testing.T) {
				assert.NotEqual(t, validate(test.variableType, value), nil)
			})
		}
	}
}

func TestVariablesValidateReturnsOnlyInvalid(t *testing.T) {
	variables := NewVariables(
		Variable{Name: "__var0__", Type: VariableTypeString, Value: "GO"},
		Variable{Name: "__var1__", Type: VariableTypeInt, Value: "COOL"},
		Variable{Name: "__var2__", Type: VariableTypeBool, Value: "maybe"},
	)
	assert.Equal(t, violationsOf(t, variables.Validate()), []Violation{
		{Path: "/__var1__/value", Message: "value is not a valid integer"},
		{Path: "/__var2__/value", Message: "value is not a valid bool"},
	})

	variables.InsertOrReplace(Variable{Name: "__var1__", Type: VariableTypeInt, Value: "1"})
	variables.InsertOrReplace(Variable{Name: "__var2__", Type: VariableTypeBool, Value: "true"})
	assert.Equal(t, variables.Validate(), nil)
}
