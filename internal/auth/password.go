package auth

import (
	"errors"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
)

const (
	bcryptCost        = 12
	minPasswordLength = 10
	// bcrypt silently ignores bytes past 72; reject instead of truncating, so
	// two different long passwords cannot both work.
	maxPasswordBytes = 72
)

// dummyHash is compared against when the email is unknown, so a login for a
// non-existent account takes as long as one for a real account and the
// response time does not reveal which emails are registered.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("timing-equaliser-not-a-password"), bcryptCost)

// HashPassword validates and hashes a password.
func HashPassword(pw string) (string, error) {
	if utf8.RuneCountInString(pw) < minPasswordLength {
		return "", apperr.Invalid("password must be at least %d characters", minPasswordLength)
	}
	if len(pw) > maxPasswordBytes {
		return "", apperr.Invalid("password must be at most %d bytes", maxPasswordBytes)
	}
	h, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

// checkPassword compares in constant time relative to the hash cost. A nil
// hash means "unknown account": we still pay the bcrypt cost.
func checkPassword(hash *string, pw string) bool {
	if hash == nil {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(pw))
		return false
	}
	err := bcrypt.CompareHashAndPassword([]byte(*hash), []byte(pw))
	return err == nil && !errors.Is(err, bcrypt.ErrMismatchedHashAndPassword)
}
