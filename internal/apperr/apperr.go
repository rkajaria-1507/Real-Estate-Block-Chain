// Package apperr defines the small set of domain errors that the HTTP layer
// translates into problem documents. Services return these (wrapped is fine);
// they never return HTTP concepts themselves.
//
// Every error has a Kind (which decides the status) and a Code: a stable,
// machine-readable string clients switch on. Codes are part of the API
// contract (api/openapi.yaml, Problem.code); never rename one.
package apperr

import (
	"errors"
	"fmt"
	"time"
)

// Kind classifies an error for the transport layer.
type Kind int

// Kinds, one per HTTP status family the API uses.
const (
	KindInternal Kind = iota
	KindNotFound
	KindForbidden
	KindUnauthenticated
	KindInvalid
	KindConflict
	KindTooLarge
	KindBadRequest
	KindUnsupportedMedia
	KindRateLimited
	KindMethodNotAllowed
	KindUnavailable
)

// Default codes per kind.
const (
	CodeInternal         = "internal"
	CodeNotFound         = "not_found"
	CodeForbidden        = "forbidden"
	CodeUnauthenticated  = "unauthenticated"
	CodeValidation       = "validation_failed"
	CodeConflict         = "conflict"
	CodeTooLarge         = "payload_too_large"
	CodeBadRequest       = "bad_request"
	CodeUnsupportedMedia = "unsupported_media_type"
	CodeRateLimited      = "rate_limited"
	CodeMethodNotAllowed = "method_not_allowed"
	CodeUnavailable      = "unavailable"
)

// FieldError is one field-level problem in a validation error.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Error is a domain error with a message that is safe to show to the caller.
type Error struct {
	Kind    Kind
	Code    string
	Message string
	Fields  []FieldError
	// RetryAfter is set on rate-limit errors.
	RetryAfter time.Duration
	Err        error // optional cause, never shown to callers
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.Err }

// WithCode returns a copy of e with a more specific code.
func (e *Error) WithCode(code string) *Error {
	c := *e
	c.Code = code
	return &c
}

func defaultCode(k Kind) string {
	switch k {
	case KindNotFound:
		return CodeNotFound
	case KindForbidden:
		return CodeForbidden
	case KindUnauthenticated:
		return CodeUnauthenticated
	case KindInvalid:
		return CodeValidation
	case KindConflict:
		return CodeConflict
	case KindTooLarge:
		return CodeTooLarge
	case KindBadRequest:
		return CodeBadRequest
	case KindUnsupportedMedia:
		return CodeUnsupportedMedia
	case KindRateLimited:
		return CodeRateLimited
	case KindMethodNotAllowed:
		return CodeMethodNotAllowed
	case KindUnavailable:
		return CodeUnavailable
	default:
		return CodeInternal
	}
}

func newf(k Kind, format string, args ...any) *Error {
	return &Error{Kind: k, Code: defaultCode(k), Message: fmt.Sprintf(format, args...)}
}

// NotFound is also used when the caller may not know the thing exists:
// answering 403 for someone else's document would confirm the id is real.
func NotFound(format string, args ...any) *Error { return newf(KindNotFound, format, args...) }

// Forbidden means the caller is known but may not do this.
func Forbidden(format string, args ...any) *Error { return newf(KindForbidden, format, args...) }

// Invalid is well-formed input that breaks a rule (422).
func Invalid(format string, args ...any) *Error { return newf(KindInvalid, format, args...) }

// Conflict means the resource is in a state that does not allow this (409).
func Conflict(format string, args ...any) *Error { return newf(KindConflict, format, args...) }

// TooLarge is a body over the route's limit (413).
func TooLarge(format string, args ...any) *Error { return newf(KindTooLarge, format, args...) }

// BadRequest is malformed input: bad JSON, unknown fields, bad parameters (400).
func BadRequest(format string, args ...any) *Error { return newf(KindBadRequest, format, args...) }

// New builds an error of any kind.
func New(k Kind, format string, args ...any) *Error { return newf(k, format, args...) }

// UnsupportedMedia is a wrong Content-Type (415).
func UnsupportedMedia(format string, args ...any) *Error {
	return newf(KindUnsupportedMedia, format, args...)
}

// Unauthenticated means no usable credentials were presented (401).
func Unauthenticated() *Error { return newf(KindUnauthenticated, "sign in to continue") }

// InvalidToken is a bearer token that failed verification (401).
func InvalidToken() *Error {
	return newf(KindUnauthenticated, "your session is not valid; sign in again").WithCode("invalid_token")
}

// RateLimited is a request over its budget (429).
func RateLimited(retryAfter time.Duration) *Error {
	e := newf(KindRateLimited, "too many requests; try again shortly")
	e.RetryAfter = retryAfter
	return e
}

// Fields builds a validation error listing field-level problems.
func Fields(fields ...FieldError) *Error {
	e := newf(KindInvalid, "some fields are not valid")
	e.Fields = fields
	if len(fields) == 1 {
		e.Message = fields[0].Message
	}
	return e
}

// KindOf returns the kind of err, KindInternal for anything unclassified.
func KindOf(err error) Kind {
	var e *Error
	if errors.As(err, &e) {
		return e.Kind
	}
	return KindInternal
}

// As returns the *Error in err's chain, if any.
func As(err error) (*Error, bool) {
	var e *Error
	ok := errors.As(err, &e)
	return e, ok
}

// CodeOf returns the stable code of err ("internal" for anything unclassified).
func CodeOf(err error) string {
	var e *Error
	if errors.As(err, &e) && e.Kind != KindInternal {
		if e.Code != "" {
			return e.Code
		}
		return defaultCode(e.Kind)
	}
	return CodeInternal
}

// PublicMessage returns text safe to show a caller. Internal errors are never
// echoed, since they can carry SQL or file paths.
func PublicMessage(err error) string {
	var e *Error
	if errors.As(err, &e) && e.Kind != KindInternal {
		return e.Message
	}
	return "something went wrong on our side; quote the request id if you contact support"
}
