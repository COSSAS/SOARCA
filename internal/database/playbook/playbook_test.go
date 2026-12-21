package playbookrepository

import (
	"os"
	"testing"

	"soarca/internal/database"
	"soarca/pkg/models/cacao"

	"github.com/go-playground/assert/v2"
	"github.com/sirupsen/logrus/hooks/test"
)

// storedPlaybooks is a database of which only Find can be used.
type storedPlaybooks struct {
	database.Database
	playbooks []any
}

func (stored storedPlaybooks) Find(map[string]string, ...interface{}) ([]any, error) {
	return stored.playbooks, nil
}

func readPlaybook(t *testing.T, file string) cacao.Playbook {
	t.Helper()
	content, err := os.ReadFile("../../../test/playbooks/" + file)
	assert.Equal(t, err, nil)
	return *cacao.Decode(content)
}

func TestInvalidStoredPlaybooksAreLogged(t *testing.T) {
	invalid := readPlaybook(t, "missing_step_playbook.json")
	stored := storedPlaybooks{playbooks: []any{readPlaybook(t, "playbook.json"), invalid}}
	hook := test.NewLocal(log.Logger)

	SetupPlaybookRepository(stored, nil).LogInvalidPlaybooks()

	assert.Equal(t, len(hook.AllEntries()), 1)
	assert.Equal(t, hook.LastEntry().Message, "1 stored playbooks are not valid and will not run: "+invalid.ID)
}

func TestReachingTheReadLimitIsLogged(t *testing.T) {
	stored := storedPlaybooks{playbooks: make([]any, database.DefaultLimit)}
	for index := range stored.playbooks {
		stored.playbooks[index] = readPlaybook(t, "playbook.json")
	}
	hook := test.NewLocal(log.Logger)

	SetupPlaybookRepository(stored, nil).LogInvalidPlaybooks()

	assert.Equal(t, len(hook.AllEntries()), 1)
	assert.Equal(t, hook.LastEntry().Message, "only the first 100 stored playbooks were validated")
}
