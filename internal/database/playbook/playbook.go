package playbookrepository

import (
	"errors"
	"reflect"
	"strings"

	database "soarca/internal/database"
	"soarca/internal/database/projections"
	"soarca/internal/logger"
	"soarca/pkg/models/api"
	"soarca/pkg/models/cacao"
	"soarca/pkg/models/decoder"
)

type Empty struct{}

var component = reflect.TypeOf(Empty{}).PkgPath()
var log *logger.Log

func init() {
	log = logger.Logger(component, logger.Info, "", logger.Json)
}

// IPlaybookRepository only stores playbooks. Callers validate a playbook with
// decoder.ValidatePlaybook before they store it.
type IPlaybookRepository interface {
	GetPlaybooks() ([]cacao.Playbook, error)
	GetPlaybookMetas() ([]api.PlaybookMeta, error)
	Create(playbook cacao.Playbook) (cacao.Playbook, error)
	Read(id string) (cacao.Playbook, error)
	Update(id string, playbook cacao.Playbook) (cacao.Playbook, error)
	Delete(id string) error
}

type PlaybookRepository struct {
	db      database.Database
	options database.FindOptions
}

func SetupPlaybookRepository(db database.Database, options database.FindOptions) *PlaybookRepository {
	repo := &PlaybookRepository{db: db, options: options}
	repo.LogInvalidPlaybooks()
	return repo
}

func (playbookRepo *PlaybookRepository) GetPlaybookMetas() ([]api.PlaybookMeta, error) {
	playbookMetas, err := playbookRepo.db.Find(nil, playbookRepo.options.GetProjectionByType(projections.Meta))
	if err != nil {
		return nil, err
	}

	var returnPlaybookMetas []api.PlaybookMeta

	for _, playbookMeta := range playbookMetas {
		playbookMeta, ok := playbookMeta.(cacao.Playbook)
		if !ok {
			return nil, errors.New("type assertion failed for cacao.Playbook to cacao.PlaybookMeta type")
		}
		returnPlaybookMetas = append(returnPlaybookMetas, api.PlaybookMeta{
			ID:          playbookMeta.ID,
			Name:        playbookMeta.Name,
			Description: playbookMeta.Description,
			ValidFrom:   playbookMeta.ValidFrom,
			ValidUntil:  playbookMeta.ValidUntil,
			Labels:      playbookMeta.Labels,
		})
	}
	return returnPlaybookMetas, nil
}

func (playbookRepo *PlaybookRepository) GetPlaybooks() ([]cacao.Playbook, error) {
	playbooks, err := playbookRepo.db.Find(nil)
	if err != nil {
		return nil, err
	}

	var returnListPlaybooks []cacao.Playbook
	for _, playbook := range playbooks {
		// get the cacao playbook id and add to the return list
		playbook, ok := playbook.(cacao.Playbook)
		if !ok {
			return nil, errors.New("type assertion failed for cacao.playbook type")
		}
		decode(&playbook)
		returnListPlaybooks = append(returnListPlaybooks, playbook)
	}
	return returnListPlaybooks, nil
}

func (playbookRepo *PlaybookRepository) Create(playbook cacao.Playbook) (cacao.Playbook, error) {
	return playbook, playbookRepo.db.Create(playbook)
}

func (playbookRepo *PlaybookRepository) Read(id string) (cacao.Playbook, error) {
	returnedObject, err := playbookRepo.db.Read(id)
	if err != nil {
		return cacao.Playbook{}, err
	}

	cacaoPlaybook, ok := returnedObject.(cacao.Playbook)

	if !ok {
		err = errors.New("could not cast lookup object to cacao.Playbook type")
		return cacao.Playbook{}, err
	}
	decode(&cacaoPlaybook)

	return cacaoPlaybook, nil
}

func (playbookRepo *PlaybookRepository) Update(id string, playbook cacao.Playbook) (cacao.Playbook, error) {
	return playbook, playbookRepo.db.Update(id, playbook)
}

func (playbookRepo *PlaybookRepository) Delete(id string) error {
	return playbookRepo.db.Delete(id)
}

func (playbookRepo *PlaybookRepository) LogInvalidPlaybooks() {
	playbooks, err := playbookRepo.GetPlaybooks()
	if err != nil {
		log.Error("could not read the stored playbooks to validate them: ", err)
		return
	}
	var invalid []string
	for _, playbook := range playbooks {
		if err := playbook.Validate(); err != nil {
			invalid = append(invalid, playbook.ID)
		}
	}
	if len(invalid) > 0 {
		log.Warnf("%d stored playbooks are not valid and will not run: %s", len(invalid), strings.Join(invalid, ", "))
	}
	if len(playbooks) >= database.DefaultLimit {
		log.Warnf("only the first %d stored playbooks were validated", database.DefaultLimit)
	}
}

func decode(playbook *cacao.Playbook) {
	if playbook.PlaybookVariables == nil {
		playbook.PlaybookVariables = cacao.NewVariables()
	}
	decoder.SetPlaybookKeysAsId(playbook)
}
