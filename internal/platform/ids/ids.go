// Package ids generates UUIDv7 identifiers: time-ordered, so primary-key
// indexes stay append-mostly instead of random-insert (doc 02 s4).
package ids

import "github.com/google/uuid"

// New returns a UUIDv7. It panics only if the system's random source fails,
// which is not recoverable anyway.
func New() uuid.UUID { return uuid.Must(uuid.NewV7()) }

// Parse parses a UUID from user input.
func Parse(s string) (uuid.UUID, error) { return uuid.Parse(s) }
