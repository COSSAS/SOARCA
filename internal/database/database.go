package database

import "errors"

// DefaultLimit is the most objects Find returns.
const DefaultLimit = 100

// ErrDuplicate is returned by Create when an object with the same id exists.
var ErrDuplicate = errors.New("duplicate")

type Database interface {
	Read(string) (any, error)
	Find(map[string]string, ...any) ([]any, error)
	Create(any) error
	Update(string, any) error
	Delete(string) error
}
type FindOptions interface {
	GetIds() any
	GetProjectionByType(any) any
}
