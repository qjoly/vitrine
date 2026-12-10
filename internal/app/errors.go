package app

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/qjoly/vitrine/internal/store"
)

// Error is a user-facing error with an HTTP status and a stable code.
type Error struct {
	Status  int
	Code    string
	Message string
	Extra   map[string]any
}

func (e *Error) Error() string { return e.Message }

func errf(status int, code, format string, args ...any) *Error {
	return &Error{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

func BadRequest(format string, args ...any) *Error {
	return errf(http.StatusBadRequest, "bad_request", format, args...)
}
func Forbidden(format string, args ...any) *Error {
	return errf(http.StatusForbidden, "forbidden", format, args...)
}
func NotFound(what string) *Error {
	return errf(http.StatusNotFound, "not_found", "%s not found", what)
}
func Unauthorized() *Error {
	return errf(http.StatusUnauthorized, "unauthorized", "authentication required")
}

// AsError maps store and app errors to an *Error.
func AsError(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	var conflict *store.ConflictError
	if errors.As(err, &conflict) {
		return &Error{Status: http.StatusConflict, Code: "conflict",
			Message: fmt.Sprintf("base_version is not the live version; the live version is %s (v%d). Read it again and retry.", conflict.CurrentID, conflict.CurrentNumber),
			Extra:   map[string]any{"current_version": map[string]any{"id": conflict.CurrentID, "number": conflict.CurrentNumber}}}
	}
	var limit *store.LimitError
	if errors.As(err, &limit) {
		return errf(http.StatusRequestEntityTooLarge, "too_large", "%s", limit.Msg)
	}
	var perr *store.PathError
	if errors.As(err, &perr) {
		return BadRequest("%s", perr.Error())
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		return NotFound("resource")
	case errors.Is(err, store.ErrNoChanges):
		return BadRequest("no changes: the new version would be identical to the live one")
	case errors.Is(err, store.ErrExists):
		return errf(http.StatusConflict, "conflict", "already exists")
	}
	return &Error{Status: http.StatusInternalServerError, Code: "internal", Message: "internal error"}
}
