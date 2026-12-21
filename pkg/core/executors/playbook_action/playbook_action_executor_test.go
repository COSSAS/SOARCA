package playbook_action

import (
	"testing"
	"time"

	"soarca/pkg/core/decomposer"
	mock_database_controller "soarca/test/unittest/mocks/mock_controller/database"
	mock_decomposer_controller "soarca/test/unittest/mocks/mock_controller/decomposer"
	"soarca/test/unittest/mocks/mock_decomposer"
	mocks_playbook_test "soarca/test/unittest/mocks/mock_playbook_database"
	"soarca/test/unittest/mocks/mock_reporter"
	mock_time "soarca/test/unittest/mocks/mock_utils/time"

	"soarca/pkg/models/cacao"
	"soarca/pkg/models/execution"

	"github.com/go-playground/assert/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
)

// newPlaybook returns the smallest playbook that passes validation.
func newPlaybook(id string, variables ...cacao.Variable) cacao.Playbook {
	startId := "start--6b23c237-ade8-4d00-9aa1-75999738d557"
	endId := "end--6b23c237-ade8-4d00-9aa1-75999738d558"
	return cacao.Playbook{
		ID:            id,
		Type:          "playbook",
		SpecVersion:   cacao.CACAO_VERSION_2,
		Name:          "test",
		CreatedBy:     "identity--96abab60-238a-44ff-8962-5806aa60cbce",
		Created:       time.Unix(1, 0).UTC(),
		Modified:      time.Unix(1, 0).UTC(),
		WorkflowStart: startId,
		Workflow: cacao.Workflow{
			startId: {Type: cacao.StepTypeStart, OnCompletion: endId},
			endId:   {Type: cacao.StepTypeEnd},
		},
		PlaybookVariables: cacao.NewVariables(variables...),
	}
}

func TestExecutePlaybook(t *testing.T) {

	playbookRepoMock := new(mocks_playbook_test.MockPlaybook)
	mockDecomposer := new(mock_decomposer.Mock_Decomposer)
	mock_reporter := new(mock_reporter.Mock_Reporter)
	mock_time := new(mock_time.MockTime)

	controller := new(mock_decomposer_controller.Mock_Controller)
	database := new(mock_database_controller.Mock_Controller)

	executerObject := New(controller, database, mock_reporter, mock_time)
	executionId, _ := uuid.Parse("6ba7b810-9dad-11d1-80b4-00c04fd430c8")
	playbookId := "playbook--d09351a2-a075-40c8-8054-0b7c423db83f"
	stepId := "step--81eff59f-d084-4324-9e0a-59e353dbd28f"

	metadata := execution.Metadata{ExecutionId: executionId, PlaybookId: playbookId, StepId: stepId}

	initialVariables := cacao.Variable{
		Type:  "string",
		Name:  "var1",
		Value: "testing",
	}

	addedVariables := cacao.Variable{
		Type:  "string",
		Name:  "var1",
		Value: "testing2",
	}

	expectedVariables := cacao.Variable{
		Type:  "string",
		Name:  "var1",
		Value: "testing2",
	}

	returnedVariables := cacao.Variable{
		Type:  "string",
		Name:  "var1",
		Value: "testing2",
	}

	step := cacao.Step{
		Type:        cacao.StepTypePlaybookAction,
		Name:        "Playbook action test",
		ID:          stepId,
		Description: "",
		PlaybookID:  playbookId,
	}

	layout := "2006-01-02T15:04:05.000Z"
	str := "2014-11-12T11:45:26.371Z"
	timeNow, _ := time.Parse(layout, str)
	mock_time.On("Now").Return(timeNow)

	database.On("GetDatabaseInstance").Return(playbookRepoMock)
	controller.On("NewDecomposer").Return(mockDecomposer)

	mock_reporter.On("ReportStepStart", executionId, step, cacao.NewVariables(addedVariables), timeNow).Return()
	mock_reporter.On("ReportStepEnd", executionId, step, cacao.NewVariables(returnedVariables), nil, timeNow).Return()

	playbook := newPlaybook(playbookId, initialVariables)
	playbookRepoMock.On("Read", playbookId).Return(playbook, nil)
	details := decomposer.ExecutionDetails{ExecutionId: executionId,
		PlaybookId: playbookId,
		Variables:  cacao.NewVariables(returnedVariables)}

	playbook2 := newPlaybook(playbookId, expectedVariables)

	mockDecomposer.On("Execute", playbook2).Return(&details, nil)

	results, err := executerObject.Execute(metadata, step, cacao.NewVariables(addedVariables))

	mockDecomposer.AssertExpectations(t)
	mock_reporter.AssertExpectations(t)
	mock_time.AssertExpectations(t)
	assert.Equal(t, err, nil)
	assert.Equal(t, results, cacao.NewVariables(returnedVariables))

}

func TestInvalidStoredPlaybookFailsTheStep(t *testing.T) {
	playbookRepoMock := new(mocks_playbook_test.MockPlaybook)
	mockDecomposer := new(mock_decomposer.Mock_Decomposer)
	mock_reporter := new(mock_reporter.Mock_Reporter)
	mock_time := new(mock_time.MockTime)
	controller := new(mock_decomposer_controller.Mock_Controller)
	database := new(mock_database_controller.Mock_Controller)

	playbook := newPlaybook("playbook--d09351a2-a075-40c8-8054-0b7c423db83f")
	playbook.WorkflowStart = "start--00000000-ade8-4d00-9aa1-75999738d557"
	step := cacao.Step{Type: cacao.StepTypePlaybookAction, PlaybookID: playbook.ID}

	database.On("GetDatabaseInstance").Return(playbookRepoMock)
	controller.On("NewDecomposer").Return(mockDecomposer)
	playbookRepoMock.On("Read", playbook.ID).Return(playbook, nil)
	mock_time.On("Now").Return(time.Time{})
	mock_reporter.On("ReportStepStart", mock.Anything, step, mock.Anything, mock.Anything).Return()
	mock_reporter.On("ReportStepEnd", mock.Anything, step, mock.Anything, mock.MatchedBy(func(err error) bool {
		return err != nil
	}), mock.Anything).Return()

	_, err := New(controller, database, mock_reporter, mock_time).Execute(execution.Metadata{}, step, cacao.NewVariables())

	assert.MatchRegex(t, err.Error(), "/workflow_start start step .* not found in workflow")
	mockDecomposer.AssertNotCalled(t, "Execute", mock.Anything)
	mock_reporter.AssertExpectations(t)
}
