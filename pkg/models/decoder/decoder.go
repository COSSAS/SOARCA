package decoder

import (
	"encoding/json"
	"reflect"
	"soarca/internal/logger"
	"soarca/pkg/models/cacao"
	"soarca/pkg/models/validator"
)

type Empty struct{}

var component = reflect.TypeOf(Empty{}).PkgPath()
var log *logger.Log

func init() {
	log = logger.Logger(component, logger.Info, "", logger.Json)
}

// ValidatePlaybook decodes a playbook and runs every check SOARCA has on it. It
// returns a *cacao.ValidationError when the playbook is not valid. Any other
// error means the checks could not run: data is not JSON
// (validator.ErrInvalidJson) or the schema could not be loaded.
func ValidatePlaybook(data []byte) (*cacao.Playbook, error) {
	if err := validator.IsValidCacaoJson(data); err != nil {
		return nil, err
	}

	playbook := cacao.NewPlaybook()
	if err := json.Unmarshal(data, playbook); err != nil {
		return nil, cacao.NewValidationError([]cacao.Violation{{Message: err.Error()}})
	}
	SetPlaybookKeysAsId(playbook)
	if playbook.WorkflowException == "" {
		log.Warn("workflow exception not implemented")
	}

	if err := playbook.Validate(); err != nil {
		return nil, err
	}
	return playbook, nil
}

// DecodeValidate is ValidatePlaybook for callers that only need the playbook. It
// logs why a playbook is refused and returns nil.
func DecodeValidate(data []byte) *cacao.Playbook {
	playbook, err := ValidatePlaybook(data)
	if err != nil {
		log.Error(err)
	}
	return playbook
}

func SetPlaybookKeysAsId(playbook *cacao.Playbook) {
	for key, step := range playbook.Workflow {
		step.ID = key
		playbook.Workflow[key] = step
	}

	for key, target := range playbook.TargetDefinitions {
		target.ID = key
		playbook.TargetDefinitions[key] = target
	}

	for key, agent := range playbook.AgentDefinitions {
		agent.ID = key
		playbook.AgentDefinitions[key] = agent
	}

	for key, auth := range playbook.AuthenticationInfoDefinitions {
		auth.ID = key
		playbook.AuthenticationInfoDefinitions[key] = auth
	}

	for key, variable := range playbook.PlaybookVariables {
		variable.Name = key
		playbook.PlaybookVariables.InsertOrReplace(variable)
	}

	for _, step := range playbook.Workflow {
		for key, variable := range step.StepVariables {
			variable.Name = key
			step.StepVariables.InsertOrReplace(variable)
		}
	}
}
