package validator

import (
	"errors"
	"fmt"
	"io"
	"os"
	"testing"

	"soarca/pkg/models/cacao"

	"github.com/go-playground/assert/v2"
)

var PB_PATH string = "../../../test/playbooks/"

func close(file *os.File) {
	err := file.Close()
	if err != nil {
		fmt.Println(err)
	}
}

func violationsOf(t *testing.T, err error) []Violation {
	t.Helper()
	var invalid *cacao.ValidationError
	if !errors.As(err, &invalid) {
		t.Fatalf("got error %v, want a ValidationError", err)
	}
	return invalid.Violations
}

func TestNotValidCacaoJsonInvalidAgentTargetType(t *testing.T) {
	jsonFile, err := os.Open(PB_PATH + "invalid_playbook.json")
	if err != nil {
		fmt.Println(err)
		t.Fail()
	}
	defer close(jsonFile)
	byteValue, _ := io.ReadAll(jsonFile)
	assert.Equal(t, violationsOf(t, IsValidCacaoJson(byteValue)), []Violation{{
		Path:    "/agent_definitions/http-api--7e9174ec-a293-43df-a72d-471c79e276bf/type",
		Message: "value must be 'http-api'",
	}})

}

func TestValidCacaoJson(t *testing.T) {
	jsonFile, err := os.Open(PB_PATH + "playbook.json")
	if err != nil {
		fmt.Println(err)
		t.Fail()
	}
	defer close(jsonFile)
	byteValue, _ := io.ReadAll(jsonFile)
	assert.Equal(t, IsValidCacaoJson(byteValue), nil)

}

func TestIsValidCacaoJsonRefusesOtherInput(t *testing.T) {
	err := IsValidCacaoJson([]byte(`{"type": `))
	assert.Equal(t, errors.Is(err, ErrInvalidJson), true)

	for body, expected := range map[string]Violation{
		`[]`:                            {Path: "", Message: "got array, want object"},
		`{}`:                            {Path: "/spec_version", Message: "unsupported cacao version"},
		`{"spec_version": "cacao-2.0"}`: {Path: "", Message: "missing properties 'type', 'id', 'name', 'created_by', 'created', 'modified', 'workflow_start', 'workflow'"},
	} {
		assert.Equal(t, violationsOf(t, IsValidCacaoJson([]byte(body))), []Violation{expected})
	}
}
