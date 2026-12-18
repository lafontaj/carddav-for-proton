package core

import (
	"errors"

	"github.com/ProtonMail/go-proton-api"
)

// Code identifies a kind of failure. Callers translate codes into
// messages; the core never does.
type Code string

const (
	// CodeAPI: the Proton API call failed (network, server, session).
	CodeAPI Code = "api"
	// CodeNotFound: Proton has no contact with this ID, for instance
	// because it was deleted elsewhere.
	CodeNotFound Code = "not_found"
	// CodeUnlock: the keys could not be unlocked with the given password.
	CodeUnlock Code = "unlock"
	// CodeDecrypt: an encrypted card could not be opened.
	CodeDecrypt Code = "decrypt"
	// CodeSignature: a signed card did not verify. Its data is kept.
	CodeSignature Code = "signature"
	// CodeParse: a card was not valid vCard.
	CodeParse Code = "parse"
	// CodeConflict: the contact changed at Proton since the client read
	// it; nothing was written.
	CodeConflict Code = "conflict"
	// CodeRefused: Proton refused the write, for instance an invalid
	// address.
	CodeRefused Code = "refused"
	// CodeUnsafe: a card of the contact cannot be read, so writing would
	// lose it; nothing was written.
	CodeUnsafe Code = "unsafe"
)

// Error carries a Code and the underlying cause.
type Error struct {
	Code Code
	Err  error
}

func (e *Error) Error() string {
	if e.Err == nil {
		return string(e.Code)
	}
	return string(e.Code) + ": " + e.Err.Error()
}

func (e *Error) Unwrap() error { return e.Err }

// ErrNotFound is what a ContactsAPI returns for an unknown contact when it
// has no Proton error code of its own to give, as a test double does.
var ErrNotFound = errors.New("contact not found")

// Proton's codes for a contact that no longer exists: 2061 is the name
// used in Proton's web client, 2501 is what the server has been seen to
// return. Both are documented by pcontacts.
const (
	protonCodeContactMissing  proton.Code = 2061
	protonCodeContactMissing2 proton.Code = 2501
)

// IsNotFound tells whether err means the contact does not exist.
func IsNotFound(err error) bool {
	if errors.Is(err, ErrNotFound) {
		return true
	}

	var coreErr *Error
	if errors.As(err, &coreErr) && coreErr.Code == CodeNotFound {
		return true
	}

	var apiErr *proton.APIError
	if errors.As(err, &apiErr) {
		return apiErr.Code == protonCodeContactMissing || apiErr.Code == protonCodeContactMissing2
	}

	return false
}

// apiError wraps an error from a ContactsAPI call, singling out the
// missing-contact case.
func apiError(err error) *Error {
	if IsNotFound(err) {
		return &Error{Code: CodeNotFound, Err: err}
	}
	return &Error{Code: CodeAPI, Err: err}
}
