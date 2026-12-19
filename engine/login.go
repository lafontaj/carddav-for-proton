package engine

import (
	"context"
	"errors"
	"sync"

	"github.com/ProtonMail/go-proton-api"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/weblogin"
)

// Login is a sign-in waiting for the user to approve it on Proton's page.
type Login struct {
	// URL is the address of Proton's sign-in page. It works in any
	// browser, on this machine or another device.
	URL string

	e       *Engine
	slug    string
	name    string
	pending *weblogin.Pending
}

// BeginLogin asks Proton for a sign-in through the browser. The book is
// added once Finish succeeds; a book of that name is signed in again.
func (e *Engine) BeginLogin(ctx context.Context, slug, name string) (*Login, error) {
	if !ValidSlug(slug) {
		return nil, errors.New(i18n.T("book name %q: use lower-case letters, digits and dashes, such as \"personal\"", slug))
	}
	if name == "" {
		name = i18n.T("Proton %s", slug)
	}
	if _, err := e.ensureConfig(); err != nil {
		return nil, err
	}

	pending, err := (&weblogin.Client{AppVersion: AppVersion}).Start(ctx)
	var netErr *weblogin.NetError
	if errors.As(err, &netErr) {
		return nil, &UnreachableError{Err: err}
	}
	if err != nil {
		return nil, wrap(err, "Proton refused to start a browser sign-in")
	}
	return &Login{URL: pending.SignInURL, e: e, slug: slug, name: name, pending: pending}, nil
}

// Poke asks the wait to look at once whether the user has signed in. A
// phone calls it when the application comes back to the screen.
func (l *Login) Poke() { l.pending.Poke() }

// UnreachableError means Proton could not be reached. Its message is meant
// for the user; the technical cause stays available to errors.As.
type UnreachableError struct{ Err error }

func (e *UnreachableError) Error() string {
	return i18n.T("Proton cannot be reached. Check the connection, then try again.")
}
func (e *UnreachableError) Unwrap() error { return e.Err }

// LoginResult describes a completed sign-in.
type LoginResult struct {
	Slug string
	Name string
	// Account is the address of the Proton account signed in; empty
	// when Proton did not give it.
	Account  string
	Contacts int
}

// Finish waits for the user to sign in, checks that the contacts can be
// read, stores the session and adds the book. A session that cannot read
// the contacts is closed at once.
func (l *Login) Finish(ctx context.Context) (*LoginResult, error) {
	e := l.e

	session, err := l.pending.Wait(ctx)
	if errors.Is(err, weblogin.ErrUnreachable) {
		return nil, &UnreachableError{Err: err}
	}
	if err != nil {
		return nil, wrap(err, "browser sign-in not completed")
	}

	m := e.newManager()
	defer m.Close()

	c := m.NewClient(session.UID, session.AccessToken, session.RefreshToken)
	defer c.Close()

	// Keep the latest tokens in case Proton renews them during the check.
	current := StoredSession{
		UID: session.UID, AccessToken: session.AccessToken,
		RefreshToken: session.RefreshToken, KeyPassword: session.KeyPassword,
	}
	var mu sync.Mutex
	c.AddAuthHandler(func(a proton.Auth) {
		mu.Lock()
		defer mu.Unlock()
		current.UID, current.AccessToken, current.RefreshToken = a.UID, a.AccessToken, a.RefreshToken
	})

	var entries []core.Entry
	keys, err := core.UnlockWithKeyPassword(ctx, c, session.KeyPassword)
	if err == nil {
		entries, err = core.NewAccount(c, keys).List(ctx)
	}
	if err != nil {
		_ = c.AuthDelete(context.Background())
		return nil, wrap(err, "signed in, but the contacts cannot be read; the session was closed")
	}

	// Which account signed in, so that the user can check it is the
	// intended one. Not knowing it does not stop the sign-in.
	account := ""
	if user, err := c.GetUser(ctx); err == nil {
		account = user.Email
	}

	// Close the previous session of this book at Proton, if any.
	if old, err := e.Secrets.Session(l.slug); err == nil {
		oc := m.NewClient(old.UID, old.AccessToken, old.RefreshToken)
		_ = oc.AuthDelete(ctx)
		oc.Close()
	}

	mu.Lock()
	toSave := current
	mu.Unlock()
	if err := e.Secrets.SaveSession(l.slug, &toSave); err != nil {
		_ = c.AuthDelete(context.Background())
		return nil, wrap(err, "the keyring refused the session, which was closed")
	}

	err = e.update(func(cfg *Config) error {
		cfg.SetBook(BookConfig{Slug: l.slug, Name: l.name, Account: account})
		return nil
	})
	if err != nil {
		return nil, wrap(err, "session stored, but the settings could not be written")
	}

	if _, err := e.Secrets.LocalPassword(); err != nil {
		return nil, wrap(err, "could not create the local password")
	}

	return &LoginResult{Slug: l.slug, Name: l.name, Account: account, Contacts: len(entries)}, nil
}
