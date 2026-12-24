package manual_api_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	api_routes "soarca/pkg/api"
	manual_api "soarca/pkg/api/manual"
	apiModel "soarca/pkg/models/api"
	"soarca/pkg/models/cacao"
	"soarca/pkg/models/execution"
	"soarca/pkg/models/manual"
	"soarca/test/unittest/mocks/mock_interaction_storage"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/go-playground/assert/v2"
	"github.com/google/uuid"
	"github.com/stretchr/testify/mock"
)

func TestGetPendingCommandsCalled(t *testing.T) {
	mock_interaction_storage := mock_interaction_storage.MockInteractionStorage{}
	manualApiHandler := manual_api.NewManualHandler(&mock_interaction_storage)

	app := gin.New()
	gin.SetMode(gin.DebugMode)

	recorder := httptest.NewRecorder()
	api_routes.ManualRoutes(app, manualApiHandler)

	mock_interaction_storage.On("GetPendingCommands").Return([]manual.CommandInfo{}, nil)

	request, err := http.NewRequest("GET", "/manual/", nil)
	if err != nil {
		t.Fail()
	}

	app.ServeHTTP(recorder, request)
	expectedString := "[]"

	assert.Equal(t, expectedString, recorder.Body.String())
	assert.Equal(t, 200, recorder.Code)

	mock_interaction_storage.AssertExpectations(t)
}

func TestGetPendingCommandCalled(t *testing.T) {
	mock_interaction_storage := mock_interaction_storage.MockInteractionStorage{}
	manualApiHandler := manual_api.NewManualHandler(&mock_interaction_storage)

	app := gin.New()
	gin.SetMode(gin.DebugMode)

	recorder := httptest.NewRecorder()
	api_routes.ManualRoutes(app, manualApiHandler)
	testExecId := "50b6d52c-6efc-4516-a242-dfbc5c89d421"
	testStepId := "61a4d52c-6efc-4516-a242-dfbc5c89d312"
	path := "/manual/" + testExecId + "/" + testStepId
	executionMetadata := execution.Metadata{
		ExecutionId: uuid.MustParse(testExecId), StepId: testStepId,
	}

	testEmptyResponsePendingCommand := apiModel.InteractionCommandData{
		Type:        "manual-command-info",
		ExecutionId: "00000000-0000-0000-0000-000000000000",
	}
	emptyCommandInfoList := manual.CommandInfo{}

	mock_interaction_storage.On("GetPendingCommand", executionMetadata).Return(emptyCommandInfoList, nil)

	request, err := http.NewRequest("GET", path, nil)
	if err != nil {
		t.Fail()
	}

	app.ServeHTTP(recorder, request)

	expectedJSON, err := json.Marshal(testEmptyResponsePendingCommand)
	if err != nil {
		t.Fatalf("Error marshalling expected JSON: %v", err)
	}
	t.Log("response:")
	t.Log(recorder.Body.String())

	expectedString := string(expectedJSON)
	assert.Equal(t, expectedString, recorder.Body.String())
	assert.Equal(t, 200, recorder.Code)

	mock_interaction_storage.AssertExpectations(t)
}

func TestPostContinueCalled(t *testing.T) {
	mock_interaction_storage := mock_interaction_storage.MockInteractionStorage{}
	manualApiHandler := manual_api.NewManualHandler(&mock_interaction_storage)

	app := gin.New()
	gin.SetMode(gin.DebugMode)

	recorder := httptest.NewRecorder()
	api_routes.ManualRoutes(app, manualApiHandler)
	testExecId := "50b6d52c-6efc-4516-a242-dfbc5c89d421"
	testStepId := "61a4d52c-6efc-4516-a242-dfbc5c89d312"
	testPlaybookId := "21a4d52c-6efc-4516-a242-dfbc5c89d312"
	path := "/manual/continue"

	testManualUpdatePayload := apiModel.ManualOutArgsUpdatePayload{
		Type:           "manual-step-response",
		ExecutionId:    testExecId,
		StepId:         testStepId,
		PlaybookId:     testPlaybookId,
		ResponseStatus: "success",
		ResponseOutArgs: cacao.Variables{
			"testvar": {
				Type:  "string",
				Name:  "testvar",
				Value: "testing!",
			},
		},
	}

	testManualResponse := manual.InteractionResponse{
		Metadata: execution.Metadata{
			ExecutionId: uuid.MustParse(testExecId),
			StepId:      testStepId,
			PlaybookId:  testPlaybookId,
		},
		ResponseStatus: "success",
		OutArgsVariables: cacao.Variables{
			"testvar": {
				Type:  "string",
				Name:  "testvar",
				Value: "testing!",
			},
		},
	}
	jsonData, err := json.Marshal(testManualUpdatePayload)
	if err != nil {
		t.Fatalf("Error marshalling JSON: %v", err)
	}

	mock_interaction_storage.On("PostContinue", testManualResponse).Return(nil)

	request, err := http.NewRequest("POST", path, bytes.NewBuffer(jsonData))
	if err != nil {
		t.Fail()
	}

	app.ServeHTTP(recorder, request)
	t.Log(recorder.Body.String())
	assert.Equal(t, 200, recorder.Code)

	mock_interaction_storage.AssertExpectations(t)
}

func TestPostContinueFailsOnNonMatchingOutArgNames(t *testing.T) {
	mock_interaction_storage := mock_interaction_storage.MockInteractionStorage{}
	manualApiHandler := manual_api.NewManualHandler(&mock_interaction_storage)

	app := gin.New()
	gin.SetMode(gin.DebugMode)

	recorder := httptest.NewRecorder()
	api_routes.ManualRoutes(app, manualApiHandler)
	testExecId := "50b6d52c-6efc-4516-a242-dfbc5c89d421"
	testStepId := "61a4d52c-6efc-4516-a242-dfbc5c89d312"
	testPlaybookId := "21a4d52c-6efc-4516-a242-dfbc5c89d312"
	path := "/manual/continue"

	testManualUpdatePayload := apiModel.ManualOutArgsUpdatePayload{
		Type:           "manual-step-response",
		ExecutionId:    testExecId,
		StepId:         testStepId,
		PlaybookId:     testPlaybookId,
		ResponseStatus: "success",
		ResponseOutArgs: cacao.Variables{
			"__this_var__": {
				Type:  "string",
				Name:  "__is_invalid__",
				Value: "testing!",
			},
		},
	}

	manualUpdatePayloadJson, err := json.Marshal(testManualUpdatePayload)
	if err != nil {
		t.Fatalf("Error marshalling JSON: %v", err)
	}

	request, err := http.NewRequest("POST", path, bytes.NewBuffer(manualUpdatePayloadJson))
	if err != nil {
		t.Fail()
	}

	expectedErr := errors.New("variable name mismatch for variable __this_var__: has different name property: __is_invalid__")

	app.ServeHTTP(recorder, request)
	t.Log(recorder.Body.String())
	assert.Equal(t, 400, recorder.Code)
	mock_interaction_storage.AssertExpectations(t)
	assert.Equal(t, true, strings.Contains(recorder.Body.String(), expectedErr.Error()))
}

func TestPostContinueInvalidVariableValue(t *testing.T) {
	mock_interaction_storage := mock_interaction_storage.MockInteractionStorage{}
	mock_interaction_storage.On("PostContinue", mock.Anything).
		Return(cacao.NewValidationError([]cacao.Violation{{Path: "/__port__/value", Message: "value is not a valid integer"}}))

	app := gin.New()
	api_routes.ManualRoutes(app, manual_api.NewManualHandler(&mock_interaction_storage))

	body, err := json.Marshal(apiModel.ManualOutArgsUpdatePayload{
		Type:           "manual-step-response",
		ExecutionId:    "50b6d52c-6efc-4516-a242-dfbc5c89d421",
		StepId:         "61a4d52c-6efc-4516-a242-dfbc5c89d312",
		PlaybookId:     "21a4d52c-6efc-4516-a242-dfbc5c89d312",
		ResponseStatus: "success",
		ResponseOutArgs: cacao.NewVariables(
			cacao.Variable{Type: cacao.VariableTypeInt, Name: "__port__", Value: "abc"}),
	})
	assert.Equal(t, err, nil)
	request, err := http.NewRequest("POST", "/manual/continue", bytes.NewReader(body))
	assert.Equal(t, err, nil)
	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, request)

	var result apiModel.Error
	assert.Equal(t, json.Unmarshal(recorder.Body.Bytes(), &result), nil)
	assert.Equal(t, recorder.Code, http.StatusUnprocessableEntity)
	assert.Equal(t, result.Details, []apiModel.ErrorDetail{
		{Path: "/response_out_args/__port__/value", Message: "value is not a valid integer"},
	})
}
