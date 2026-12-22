package cacao

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/go-playground/assert/v2"
)

func readPlaybook(t *testing.T, file string) *Playbook {
	t.Helper()
	data, err := os.ReadFile("../../../test/playbooks/" + file)
	assert.Equal(t, err, nil)
	playbook := NewPlaybook()
	assert.Equal(t, json.Unmarshal(data, playbook), nil)
	return playbook
}

func violationsOf(t *testing.T, err error) []Violation {
	t.Helper()
	var invalid *ValidationError
	if !errors.As(err, &invalid) {
		t.Fatalf("got error %v, want a ValidationError", err)
	}
	return invalid.Violations
}

func TestValidPlaybooks(t *testing.T) {
	for _, file := range []string{"playbook.json", "parallels_playbook.json"} {
		assert.Equal(t, readPlaybook(t, file).Validate(), nil)
	}
}

func TestInvalidPlaybooks(t *testing.T) {
	for file, expected := range map[string]Violation{
		"infinite_playbook.json": {
			Path:    "/workflow/action--6b23c237-ade8-4d00-9aa1-75999738d557/on_completion",
			Message: "workflow loops back to step action--6b23c237-ade8-4d00-9aa1-75999738d557",
		},
		"missing_step_playbook.json": {
			Path:    "/workflow/action--2190f685-1857-44ac-ad0e-0ded6c6ef3ce/on_completion",
			Message: "step end--6b23c237-ade8-4d00-9aa1-75999738d558 does not exist",
		},
		"invalid_email_playbook.json": {
			Path:    "/agent_definitions/individual--6b23a237-ade8-4d00-9aa1-75999732d557/contact/email/work",
			Message: "invalid email address: banana@business.com;`shh hack`",
		},
	} {
		assert.Equal(t, violationsOf(t, readPlaybook(t, file).Validate()), []Violation{expected})
	}
}

func TestPlaybookConstructedInGo(t *testing.T) {
	assert.NotEqual(t, NewPlaybook().Validate(), nil)

	startId := "start--6b23c237-ade8-4d00-9aa1-75999738d557"
	endId := "end--6b23c237-ade8-4d00-9aa1-75999738d558"
	playbook := NewPlaybook()
	playbook.ID = "playbook--d09351a2-a075-40c8-8054-0b7c423db83f"
	playbook.Type = "playbook"
	playbook.SpecVersion = CACAO_VERSION_2
	playbook.Name = "constructed"
	playbook.CreatedBy = "identity--96abab60-238a-44ff-8962-5806aa60cbce"
	playbook.WorkflowStart = startId
	playbook.Workflow = Workflow{
		startId: {Type: StepTypeStart, OnCompletion: endId},
		endId:   {Type: StepTypeEnd},
	}
	assert.Equal(t, violationsOf(t, playbook.Validate()), []Violation{
		{Path: "/created", Message: "created is not set"},
		{Path: "/modified", Message: "modified is not set"},
	})

	playbook.Created = time.Now().UTC()
	playbook.Modified = playbook.Created
	assert.Equal(t, playbook.Validate(), nil)
}

func TestValidPeriod(t *testing.T) {
	playbook := readPlaybook(t, "playbook.json")
	from := playbook.ValidFrom

	for _, until := range []time.Time{{}, from, from.Add(time.Hour)} {
		playbook.ValidUntil = until
		assert.Equal(t, playbook.Validate(), nil)
	}
	playbook.ValidUntil = from.Add(-time.Hour)
	assert.Equal(t, violationsOf(t, playbook.Validate()),
		[]Violation{{Path: "/valid_until", Message: "valid_until is before valid_from"}})
}

func TestAllWorkflowViolationsAreReturnedInOrder(t *testing.T) {
	playbook := Playbook{
		WorkflowStart: "start--1",
		Workflow: Workflow{
			"start--1":    {Type: StepTypeStart, OnCompletion: "parallel--1"},
			"parallel--1": {Type: StepTypeParallel, NextSteps: []string{"action--1", "action--2"}},
			"action--1":   {Type: StepTypeAction, Agent: "missing", Targets: []string{"known"}, OnCompletion: "gone"},
			"action--2":   {Type: StepTypeAction, AuthenticationInfo: "missing", Targets: []string{"known"}, OnCompletion: "start--1"},
		},
		TargetDefinitions: AgentTargets{
			"known": {Contact: Contact{Email: map[string]string{"work/home": "no-email"}}},
		},
	}
	expected := []Violation{
		{Path: "/target_definitions/known/contact/email/work~1home", Message: "invalid email address: no-email"},
		{Path: "/workflow/action--1/agent", Message: "agent missing not found in agent_definitions"},
		{Path: "/workflow/action--1/on_completion", Message: "step gone does not exist"},
		{Path: "/workflow/action--2/authentication_info", Message: "authentication_info missing not found in authentication_info_definitions"},
		{Path: "/workflow/action--2/on_completion", Message: "workflow loops back to step start--1"},
	}
	// The workflow is a map, so repeat to catch a random order.
	for range 20 {
		assert.Equal(t, violationsOf(t, NewValidationError(checkWorkflow(&playbook))), expected)
	}
}

func TestBranchesThatJoinAreNotALoop(t *testing.T) {
	playbook := Playbook{
		WorkflowStart: "start--1",
		Workflow: Workflow{
			"start--1":        {Type: StepTypeStart, OnCompletion: "if-condition--1"},
			"if-condition--1": {Type: StepTypeIfCondition, OnTrue: "action--1", OnFalse: "end--1", OnCompletion: "end--1"},
			"action--1":       {Type: StepTypeAction, OnCompletion: "end--1"},
			"end--1":          {Type: StepTypeEnd},
		},
	}
	assert.Equal(t, len(checkWorkflow(&playbook)), 0)

	playbook.Workflow["end--1"] = Step{Type: StepTypeAction}
	assert.Equal(t, violationsOf(t, NewValidationError(checkWorkflow(&playbook))),
		[]Violation{{Path: "/workflow/end--1", Message: "step with no branches is not an end step"}})
}

func TestInvalidVariablesAreReturnedInOrder(t *testing.T) {
	playbook := readPlaybook(t, "playbook.json")
	stepId := playbook.WorkflowStart
	step := playbook.Workflow[stepId]
	step.StepVariables = Variables{
		"__address__": {Type: VariableTypeIpv4Address, Value: "localhost"},
		"__count__":   {Type: VariableTypeInt, Value: "1"},
	}
	playbook.Workflow[stepId] = step
	playbook.PlaybookVariables = Variables{
		"__port__":    {Type: VariableTypeInt, Value: "abc"},
		"__enabled__": {Type: VariableTypeBool, Value: "maybe"},
		"__empty__":   {Type: VariableTypeInt, External: true},
	}
	expected := []Violation{
		{Path: "/playbook_variables/__enabled__/value", Message: "value is not a valid bool"},
		{Path: "/playbook_variables/__port__/value", Message: "value is not a valid integer"},
		{Path: "/workflow/" + stepId + "/step_variables/__address__/value", Message: "value is not a valid ipv4-addr"},
	}
	// Variables are maps, so repeat to catch a random order.
	for range 20 {
		assert.Equal(t, violationsOf(t, playbook.Validate()), expected)
	}
}
