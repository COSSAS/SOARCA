package memory

import (
	"errors"
	"soarca/internal/database"
	"soarca/pkg/models/api"
	"soarca/pkg/models/cacao"
)

type InMemoryDatabase struct {
	playbooks map[string]cacao.Playbook
}

func New() *InMemoryDatabase {
	return &InMemoryDatabase{playbooks: make(map[string]cacao.Playbook)}
}

func (memory *InMemoryDatabase) GetPlaybooks() ([]cacao.Playbook, error) {
	size := len(memory.playbooks)
	playbookList := make([]cacao.Playbook, 0, size)
	for _, playbook := range memory.playbooks {
		playbookList = append(playbookList, playbook)
	}

	return playbookList, nil
}

func (memory *InMemoryDatabase) GetPlaybookMetas() ([]api.PlaybookMeta, error) {
	size := len(memory.playbooks)
	playbookList := make([]api.PlaybookMeta, 0, size)
	for _, playbook := range memory.playbooks {
		meta := api.PlaybookMeta{ID: playbook.ID, Name: playbook.Name,
			Description: playbook.Description,
			ValidFrom:   playbook.ValidFrom,
			ValidUntil:  playbook.ValidUntil,
			Labels:      playbook.Labels}
		playbookList = append(playbookList, meta)
	}

	return playbookList, nil
}

func (memory *InMemoryDatabase) Create(playbook cacao.Playbook) (cacao.Playbook, error) {
	if _, ok := memory.playbooks[playbook.ID]; ok {
		return cacao.Playbook{}, database.ErrDuplicate
	}
	memory.playbooks[playbook.ID] = playbook
	return playbook, nil
}

func (memory *InMemoryDatabase) Read(id string) (cacao.Playbook, error) {
	playbook, ok := memory.playbooks[id]
	if !ok {
		return cacao.Playbook{}, errors.New("playbook is not in repository")
	}
	return playbook, nil
}

func (memory *InMemoryDatabase) Update(id string, playbook cacao.Playbook) (cacao.Playbook, error) {
	if _, err := memory.Read(id); err != nil {
		return cacao.Playbook{}, err
	}
	memory.playbooks[id] = playbook
	return playbook, nil
}

func (memory *InMemoryDatabase) Delete(id string) error {
	delete(memory.playbooks, id)
	return nil
}
