package engine

import (
	"context"

	"github.com/lafontaj/carddav-for-proton/core"
)

// SessionError means the stored session of a book cannot be used: there
// is none, or Proton refused to resume it. Signing in again cures it,
// unless the cause, given by Unwrap, is the network.
type SessionError struct {
	msg string
	Err error
}

func (e *SessionError) Error() string { return e.msg }
func (e *SessionError) Unwrap() error { return e.Err }

// OpenBook opens the stored session of one book for a short use, such as
// one synchronisation on a phone. Renewed tokens are stored as the
// service stores them. close releases the connections; the session stays
// open at Proton.
func (e *Engine) OpenBook(ctx context.Context, slug string) (account *core.Account, email string, close func(), err error) {
	if e.OpenAccount != nil {
		a, mail, err := e.OpenAccount(ctx, slug)
		if err != nil {
			return nil, "", nil, err
		}
		return a, mail, func() {}, nil
	}

	m := e.newManager()
	lb, err := e.resumeProton(ctx, m, slug)
	if err != nil {
		m.Close()
		return nil, "", nil, err
	}
	return lb.account, lb.email, func() {
		lb.close()
		m.Close()
	}, nil
}
