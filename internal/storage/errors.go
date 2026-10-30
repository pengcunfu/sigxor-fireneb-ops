package storage

import (
	"errors"
)

// Sentinel errors shared by every store. Handlers map them to HTTP statuses.
var (
	ErrNotFound  = errors.New("not found")
	ErrDuplicate = errors.New("duplicate")
	ErrConflict  = errors.New("conflict")
	ErrInvalid   = errors.New("invalid input")
)
