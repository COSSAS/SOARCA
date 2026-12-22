package cacao

import (
	"maps"
	"net/mail"
	"slices"
	"strconv"
)

// Validate checks what the CACAO JSON schema cannot: the timestamps, the
// workflow and the variable values. It returns a *ValidationError when the
// playbook is not valid.
//
// It does not check the schema. Decoding drops and adds properties, so only the
// original JSON can be checked against it, see decoder.ValidatePlaybook.
func (playbook *Playbook) Validate() error {
	violations := append(checkTimestamps(playbook), checkWorkflow(playbook)...)
	violations = append(violations, checkVariables(playbook.PlaybookVariables, "playbook_variables")...)
	for stepId, step := range playbook.Workflow {
		violations = append(violations, checkVariables(step.StepVariables, "workflow", stepId, "step_variables")...)
	}
	return NewValidationError(violations)
}

// checkVariables checks that every value matches the type of its variable. The
// path tokens say where the variables are in the playbook.
func checkVariables(variables Variables, path ...string) []Violation {
	var violations []Violation
	for name, variable := range variables {
		if err := validVariableValue(variable); err != nil {
			violations = append(violations, Violation{
				Path:    JsonPointer(path...) + JsonPointer(name, "value"),
				Message: err.Error(),
			})
		}
	}
	return violations
}

// checkTimestamps checks that created and modified are set and that valid_until
// is not before valid_from. A playbook without valid_until never expires.
func checkTimestamps(playbook *Playbook) []Violation {
	var violations []Violation
	if playbook.Created.IsZero() {
		violations = append(violations, Violation{Path: "/created", Message: "created is not set"})
	}
	if playbook.Modified.IsZero() {
		violations = append(violations, Violation{Path: "/modified", Message: "modified is not set"})
	}
	if !playbook.ValidUntil.IsZero() && playbook.ValidUntil.Before(playbook.ValidFrom) {
		violations = append(violations, Violation{Path: "/valid_until", Message: "valid_until is before valid_from"})
	}
	return violations
}

// checkWorkflow checks that everything a step refers to exists, that contact
// emails are valid, and that every branch ends.
func checkWorkflow(playbook *Playbook) []Violation {
	var violations []Violation
	if _, ok := playbook.Workflow[playbook.WorkflowStart]; !ok {
		violations = append(violations, Violation{
			Path:    "/workflow_start",
			Message: "start step " + playbook.WorkflowStart + " not found in workflow",
		})
	}
	for stepId, step := range playbook.Workflow {
		violations = append(violations, checkSubStepsExist(playbook.Workflow, stepId)...)
		violations = append(violations, checkAgentAndTargets(playbook, stepId, step)...)
		violations = append(violations, checkAuthInfoExists(playbook, stepId, step)...)
	}
	return append(violations, checkAllBranchesEnd(playbook)...)
}

// stepReference is one place in a step that names a next step.
type stepReference struct {
	path   string
	stepId string
}

func stepReferences(workflow Workflow, stepId string) []stepReference {
	var references []stepReference
	add := func(id string, property ...string) {
		if id != "" {
			path := JsonPointer(append([]string{"workflow", stepId}, property...)...)
			references = append(references, stepReference{path: path, stepId: id})
		}
	}

	step := workflow[stepId]
	add(step.OnCompletion, "on_completion")
	add(step.OnSuccess, "on_success")
	add(step.OnFailure, "on_failure")
	add(step.OnTrue, "on_true")
	add(step.OnFalse, "on_false")
	for index, id := range step.NextSteps {
		add(id, "next_steps", strconv.Itoa(index))
	}
	for _, name := range slices.Sorted(maps.Keys(step.Cases)) {
		add(step.Cases[name], "cases", name)
	}
	return references
}

func checkSubStepsExist(workflow Workflow, stepId string) []Violation {
	var violations []Violation
	for _, reference := range stepReferences(workflow, stepId) {
		if _, ok := workflow[reference.stepId]; !ok {
			violations = append(violations, Violation{
				Path:    reference.path,
				Message: "step " + reference.stepId + " does not exist",
			})
		}
	}
	return violations
}

func checkAgentAndTargets(playbook *Playbook, stepId string, step Step) []Violation {
	var violations []Violation
	if step.Agent != "" {
		if agent, ok := playbook.AgentDefinitions[step.Agent]; ok {
			violations = append(violations, checkEmails("agent_definitions", step.Agent, agent)...)
		} else {
			violations = append(violations, Violation{
				Path:    JsonPointer("workflow", stepId, "agent"),
				Message: "agent " + step.Agent + " not found in agent_definitions",
			})
		}
	}
	for index, targetId := range step.Targets {
		if target, ok := playbook.TargetDefinitions[targetId]; ok {
			violations = append(violations, checkEmails("target_definitions", targetId, target)...)
		} else {
			violations = append(violations, Violation{
				Path:    JsonPointer("workflow", stepId, "targets", strconv.Itoa(index)),
				Message: "target " + targetId + " not found in target_definitions",
			})
		}
	}
	return violations
}

func checkEmails(definitions string, id string, agentTarget AgentTarget) []Violation {
	var violations []Violation
	for name, email := range agentTarget.Contact.Email {
		if _, err := mail.ParseAddress(email); err != nil {
			violations = append(violations, Violation{
				Path:    JsonPointer(definitions, id, "contact", "email", name),
				Message: "invalid email address: " + email,
			})
		}
	}
	return violations
}

func checkAuthInfoExists(playbook *Playbook, stepId string, step Step) []Violation {
	if step.AuthenticationInfo == "" {
		return nil
	}
	if _, ok := playbook.AuthenticationInfoDefinitions[step.AuthenticationInfo]; ok {
		return nil
	}
	return []Violation{{
		Path: JsonPointer("workflow", stepId, "authentication_info"),
		Message: "authentication_info " + step.AuthenticationInfo +
			" not found in authentication_info_definitions",
	}}
}

// checkAllBranchesEnd walks the workflow depth first from the start step. A
// step that refers back to a step on the current branch makes a loop. References
// to missing steps are skipped, checkSubStepsExist reports those.
func checkAllBranchesEnd(playbook *Playbook) []Violation {
	workflow := playbook.Workflow
	var violations []Violation
	onBranch := make(map[string]bool)
	finished := make(map[string]bool)

	var walk func(stepId string)
	walk = func(stepId string) {
		step, exists := workflow[stepId]
		if !exists || finished[stepId] {
			return
		}
		onBranch[stepId] = true
		references := stepReferences(workflow, stepId)
		if len(references) == 0 && step.Type != StepTypeEnd {
			violations = append(violations, Violation{
				Path:    JsonPointer("workflow", stepId),
				Message: "step with no branches is not an end step",
			})
		}
		for _, reference := range references {
			if onBranch[reference.stepId] {
				violations = append(violations, Violation{
					Path:    reference.path,
					Message: "workflow loops back to step " + reference.stepId,
				})
				continue
			}
			walk(reference.stepId)
		}
		onBranch[stepId] = false
		finished[stepId] = true
	}
	walk(playbook.WorkflowStart)
	return violations
}
