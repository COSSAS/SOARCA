package routes_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"soarca/internal/database/memory"
	playbookrepository "soarca/internal/database/playbook"
	api_routes "soarca/pkg/api"
	trigger_handler "soarca/pkg/api/trigger"
	"soarca/pkg/models/api"
	"soarca/pkg/models/cacao"
	"soarca/pkg/models/validator"
	mock_database_controller "soarca/test/unittest/mocks/mock_controller/database"
	mock_decomposer_controller "soarca/test/unittest/mocks/mock_controller/decomposer"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const testPlaybooks = "../../../../playbooks/"
const examplePlaybooks = "../../../../../examples/"

// newApp serves the playbook and trigger routes over an in-memory repository.
func newApp() (*gin.Engine, playbookrepository.IPlaybookRepository) {
	repository := memory.New()
	database := new(mock_database_controller.Mock_Controller)
	database.On("GetDatabaseInstance").Return(repository)
	// Without NewDecomposer set up, a playbook that does run panics.
	decomposer := new(mock_decomposer_controller.Mock_Controller)

	app := gin.New()
	api_routes.PlaybookRoutes(app, database)
	api_routes.TriggerRoutes(app, trigger_handler.NewTriggerHandler(decomposer, database))
	return app, repository
}

func call(app *gin.Engine, method string, path string, body []byte) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(method, path, bytes.NewReader(body)))
	return recorder
}

func requireError(t *testing.T, recorder *httptest.ResponseRecorder, status int) api.Error {
	t.Helper()
	require.Equal(t, status, recorder.Code, recorder.Body.String())
	var body api.Error
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	require.Equal(t, status, body.Status)
	return body
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	return content
}

func TestInvalidPlaybookIsRefusedWithTheReason(t *testing.T) {
	expected := map[string]api.ErrorDetail{
		"invalid_playbook.json": {
			Path:    "/agent_definitions/http-api--7e9174ec-a293-43df-a72d-471c79e276bf/type",
			Message: "value must be 'http-api'",
		},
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
	}
	for file, detail := range expected {
		t.Run(file, func(t *testing.T) {
			playbook := readFile(t, testPlaybooks+file)
			app, _ := newApp()
			for _, request := range [][2]string{
				{http.MethodPost, "/playbook/"},
				{http.MethodPut, "/playbook/any"},
				{http.MethodPost, "/trigger/playbook"},
			} {
				body := requireError(t, call(app, request[0], request[1], playbook), http.StatusUnprocessableEntity)
				assert.Equal(t, []api.ErrorDetail{detail}, body.Details)
			}
		})
	}
}

func TestSchemaErrorNamesTheProperty(t *testing.T) {
	const stepPath = "/workflow/action--2fd6bca0-24ed-4d74-8eae-da126a84f7c4"
	fin := bytes.ReplaceAll(readFile(t, examplePlaybooks+"fin-playbook.json"), []byte("soarca-fin--"), []byte("soarca-fin-pong-"))

	app, _ := newApp()
	body := requireError(t, call(app, http.MethodPost, "/playbook/", fin), http.StatusUnprocessableEntity)
	require.Len(t, body.Details, 1)
	assert.Equal(t, stepPath+"/agent", body.Details[0].Path)
}

func TestExamplesPassWhenSubmittedAndWhenReadBack(t *testing.T) {
	files, err := filepath.Glob(examplePlaybooks + "*.json")
	require.NoError(t, err)
	require.NotEmpty(t, files)

	app, repository := newApp()
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			recorder := call(app, http.MethodPost, "/playbook/", readFile(t, file))
			require.Equal(t, http.StatusCreated, recorder.Code, recorder.Body.String())
			var submitted cacao.Playbook
			require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &submitted))

			stored, err := repository.Read(submitted.ID)
			require.NoError(t, err)
			assert.NoError(t, stored.Validate())

			// Some examples share an id.
			require.NoError(t, repository.Delete(submitted.ID))
		})
	}
}

func TestBadRequestAndConflict(t *testing.T) {
	playbook := readFile(t, testPlaybooks+"playbook.json")

	app, _ := newApp()
	notJson := []byte(`{"type": `)
	requireError(t, call(app, http.MethodPost, "/playbook/", notJson), http.StatusBadRequest)
	requireError(t, call(app, http.MethodPut, "/playbook/any", notJson), http.StatusBadRequest)
	requireError(t, call(app, http.MethodPost, "/trigger/playbook", notJson), http.StatusBadRequest)

	require.Equal(t, http.StatusCreated, call(app, http.MethodPost, "/playbook/", playbook).Code)
	requireError(t, call(app, http.MethodPost, "/playbook/", playbook), http.StatusConflict)
	requireError(t, call(app, http.MethodPut, "/playbook/playbook--other", playbook), http.StatusBadRequest)
}

func TestInvalidStoredPlaybookIsReadableButDoesNotRun(t *testing.T) {
	// Stored directly, as by a SOARCA version that did not validate it.
	playbook := *cacao.Decode(readFile(t, testPlaybooks+"missing_step_playbook.json"))

	app, repository := newApp()
	_, err := repository.Create(playbook)
	require.NoError(t, err)

	assert.Equal(t, http.StatusOK, call(app, http.MethodGet, "/playbook/"+playbook.ID, nil).Code)

	body := requireError(t, call(app, http.MethodPost, "/trigger/playbook/"+playbook.ID, nil), http.StatusUnprocessableEntity)
	assert.NotEmpty(t, body.Details)
}

func TestUnavailableSchemaIsAServerError(t *testing.T) {
	server := httptest.NewServer(http.NotFoundHandler())
	defer server.Close()
	validator.SetRemoteSchemaUrl(server.URL + "/playbook.json")
	defer validator.SetRemoteSchemaUrl("")
	playbook := readFile(t, testPlaybooks+"playbook.json")

	app, _ := newApp()
	body := requireError(t, call(app, http.MethodPost, "/playbook/", playbook), http.StatusInternalServerError)
	assert.Empty(t, body.Details)
	assert.Contains(t, body.DownstreamCall, "returned status 404")
}
