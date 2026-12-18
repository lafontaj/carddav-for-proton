package core

// Code identifies a kind of failure. Callers translate codes into
// messages; the core never does.
type Code string

const (
	// CodeAPI: the Proton API call failed (network, server, session).
	CodeAPI Code = "api"
	// CodeUnlock: the keys could not be unlocked with the given password.
	CodeUnlock Code = "unlock"
	// CodeDecrypt: an encrypted card could not be opened.
	CodeDecrypt Code = "decrypt"
	// CodeSignature: a signed card did not verify. Its data is kept.
	CodeSignature Code = "signature"
	// CodeParse: a card was not valid vCard.
	CodeParse Code = "parse"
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
