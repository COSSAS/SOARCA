package mock_playbook_database

import (
	"soarca/pkg/models/api"
	"soarca/pkg/models/cacao"

	"github.com/stretchr/testify/mock"
)

type MockPlaybook struct {
	mock.Mock
}

func (testInterface *MockPlaybook) GetPlaybookMetas() ([]api.PlaybookMeta, error) {
	args := testInterface.Called()
	return args.Get(0).([]api.PlaybookMeta), args.Error(1)
}

func (testInterface *MockPlaybook) GetPlaybooks() ([]cacao.Playbook, error) {
	args := testInterface.Called()
	return args.Get(0).([]cacao.Playbook), args.Error(1)
}

func (testInterface *MockPlaybook) Create(playbook cacao.Playbook) (cacao.Playbook, error) {
	args := testInterface.Called(playbook)
	return args.Get(0).(cacao.Playbook), args.Error(1)
}

func (testInterface *MockPlaybook) Read(id string) (cacao.Playbook, error) {
	args := testInterface.Called(id)
	return args.Get(0).(cacao.Playbook), args.Error(1)
}

func (testInterface *MockPlaybook) Update(id string, playbook cacao.Playbook) (cacao.Playbook, error) {
	args := testInterface.Called(id, playbook)
	return args.Get(0).(cacao.Playbook), args.Error(1)
}

func (testInterface *MockPlaybook) Delete(id string) error {
	args := testInterface.Called(id)
	return args.Error(0)
}
