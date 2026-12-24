package secrets

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"time"
)

type Kind string

const (
	Password      Kind = "password"
	Token         Kind = "token"
	SshPrivateKey Kind = "ssh-private-key"
	Url           Kind = "url"
	Generic       Kind = "generic"

	redacted = "<redacted>"
)

var (
	ErrNotFound = errors.New("secret does not exist")
	ErrExists   = errors.New("secret already exists")
	ErrConflict = errors.New("secret version conflict")
	ErrInvalid  = errors.New("invalid secret")
	// ErrDeleted means the version is soft-deleted and can be undeleted.
	ErrDeleted = errors.New("secret version deleted")
	// ErrDestroyed means the version existed but its value is gone.
	ErrDestroyed = errors.New("secret version destroyed")
	// ErrUnsupported means the backend does not allow the operation.
	ErrUnsupported = errors.New("operation not supported by the secret backend")
	// ErrUnavailable means the backend cannot be reached.
	ErrUnavailable = errors.New("secret backend unavailable")
)

type Operation string

const (
	OperationList            Operation = "list"   // List
	OperationGet             Operation = "get"    // Metadata, Versions
	OperationRead            Operation = "read"   // GetLatestValue, GetValue, and Rollback
	OperationCreate          Operation = "create" // Create
	OperationUpdate          Operation = "update" // Update, and Rollback
	OperationDeleteVersion   Operation = "delete_version"
	OperationUndeleteVersion Operation = "undelete_version"
	OperationDestroyVersion  Operation = "destroy_version"
	OperationDelete          Operation = "delete"
)

// AllOperations lists every operation, for a backend that supports them all.
var AllOperations = []Operation{
	OperationList, OperationGet, OperationRead, OperationCreate, OperationUpdate,
	OperationDeleteVersion, OperationUndeleteVersion, OperationDestroyVersion, OperationDelete,
}

// Capabilities describes a backend and what it allows SOARCA to do.
type Capabilities struct {
	Backend    string      `json:"backend"`
	Production bool        `json:"production"`
	Operations []Operation `json:"operations"`
}

func (capabilities Capabilities) Supports(operation Operation) bool {
	return slices.Contains(capabilities.Operations, operation)
}

// ConflictError is returned when a write names a version that is not the
// current one. errors.Is(err, ErrConflict) matches it.
type ConflictError struct{ Current int }

func (err *ConflictError) Error() string {
	return fmt.Sprintf("%s: current version is %d", ErrConflict, err.Current)
}

func (err *ConflictError) Unwrap() error { return ErrConflict }

// Metadata describes a secret as a whole. Kind, Description and Version are
// those of the newest version; Kind and Description are empty while it is
// deleted or destroyed.
type Metadata struct {
	Name          string    `json:"name"`
	Kind          Kind      `json:"kind"`
	Description   string    `json:"description"`
	Version       int       `json:"version"`
	OldestVersion int       `json:"oldest_version"`
	Created       time.Time `json:"created"`
	Modified      time.Time `json:"modified"`
}

// VersionInfo describes one version of a secret, without its value. Kind and
// Description are stored with the value, so they are empty while the version
// is deleted or destroyed.
type VersionInfo struct {
	Version     int       `json:"version"`
	Kind        Kind      `json:"kind"`
	Description string    `json:"description"`
	Created     time.Time `json:"created"`
	Deleted     bool      `json:"deleted"`   // soft delete: the value is kept and can be undeleted
	Destroyed   bool      `json:"destroyed"` // the value is dropped for good
}

// Secret is one version of a secret.
type Secret struct {
	Name string `json:"name"`
	VersionInfo
	Value Value `json:"value"`
}

// Value holds secret bytes behind a function. fmt prints a function as an
// address, so no verb prints the bytes, even when the Value is nested in an
// unexported field of another struct.
type Value struct{ get func() []byte }

func NewValue(value []byte) Value {
	stored := bytes.Clone(value)
	return Value{get: func() []byte { return bytes.Clone(stored) }}
}

// Reveal returns a copy of the bytes. Grep for it to find every place a
// secret is read.
func (value Value) Reveal() []byte {
	if value.get == nil {
		return nil
	}
	return value.get()
}

func (value Value) IsEmpty() bool { return len(value.Reveal()) == 0 }

func (Value) String() string               { return redacted }
func (Value) GoString() string             { return redacted }
func (Value) MarshalText() ([]byte, error) { return []byte(redacted), nil }
func (Value) MarshalJSON() ([]byte, error) { return []byte(`"` + redacted + `"`), nil }
