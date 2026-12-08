// Package apperr defines the small set of domain errors that the HTTP layers
// translate into status codes. Services return these (wrapped is fine); they
// never return HTTP concepts themselves.
package apperr

import (
	"errors"
	"fmt"
)

// Kind classifies an error for the transport layer.
type Kind int

const (
	KindInternal Kind = iota
	KindNotFound
	KindForbidden
	KindUnauthenticated
	KindInvalid
	KindConflict
	KindTooLarge
)

// Error is a domain error with a message that is safe to show to the caller.
type Error struct {
	Kind    Kind
	Message string
	Err     error // optional cause, never shown to callers
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.Err }

func newf(k Kind, format string, args ...any) *Error {
	return &Error{Kind: k, Message: fmt.Sprintf(format, args...)}
}

// NotFound is also used when the caller may not know the thing exists:
// answering 403 for someone else's document would confirm the id is real.
func NotFound(format string, args ...any) *Error  { return newf(KindNotFound, format, args...) }
func Forbidden(format string, args ...any) *Error { return newf(KindForbidden, format, args...) }
func Invalid(format string, args ...any) *Error   { return newf(KindInvalid, format, args...) }
func Conflict(format string, args ...any) *Error  { return newf(KindConflict, format, args...) }
func TooLarge(format string, args ...any) *Error  { return newf(KindTooLarge, format, args...) }
func Unauthenticated() *Error                     { return newf(KindUnauthenticated, "login required") }

// KindOf returns the kind of err, KindInternal for anything unclassified.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return KindInternal
}

// PublicMessage returns text safe to show a caller. Internal errors are never
// echoed, since they can carry SQL or file paths.
func PublicMessage(err error) string {
	var e *Error
	if errors.As(err, &e) && e.Kind != KindInternal {
		return e.Message
	}
	return "internal error"
}
