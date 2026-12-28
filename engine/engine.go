// Package engine holds every operation of the application: adding and
// removing books, signing in, turning writing on or off, managing the
// trash and running the service.
//
// It knows neither the window nor the platform. The program built for a
// platform supplies where secrets are kept (the desktop keyring on Linux)
// and which folders hold the settings, the cache and the trash, then
// offers these operations to its command line and to its window. Texts
// meant for the user go through i18n, so that every platform shows the
// same, translated wording.
package engine

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ProtonMail/go-proton-api"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/version"
)

// AppVersion is the identity sent to Proton. Proton admits third-party
// clients in the external-drive family only; the name after it says which
// tool is connecting.
const AppVersion = "external-drive-carddav_for_proton@" + version.Number + "-alpha"

// LocalUser is the user name Thunderbird gives the local service.
const LocalUser = "carddav"

// Engine runs the operations. Its fields are set once by the program and
// not changed afterwards.
type Engine struct {
	// ConfigPath is the settings file.
	ConfigPath string
	// Secrets keeps the sessions and the local password.
	Secrets *Secrets
	// Trash keeps the copies of deleted contacts.
	Trash *FileTrash
	// Index keeps each book's index between runs; nil keeps none.
	Index *FileIndexStore
	// Logf receives the service's notes, already worded for the user;
	// nil drops them.
	Logf func(format string, args ...any)

	// CheckEvery is how often the running service looks for a change
	// of the settings made by another program; 0 means
	// DefaultCheckEvery.
	CheckEvery time.Duration
	// RetryEvery is how often a book that could not be served is tried
	// again; 0 means DefaultRetryEvery.
	RetryEvery time.Duration
	// KeyringEvery is how often a locked keyring is asked again; 0
	// means DefaultKeyringEvery.
	KeyringEvery time.Duration

	// mu serialises the changes to the settings file.
	mu sync.Mutex

	// changed tells the running service that this process changed the
	// settings.
	changedOnce sync.Once
	changed     chan struct{}

	// OpenAccount, when set, replaces Proton: it gives the contacts of a
	// book and the address of its account. The program that takes the
	// screenshots of the documentation uses it; nil reaches Proton.
	OpenAccount func(ctx context.Context, slug string) (*core.Account, string, error)

	// resume replaces the opening of a session at Proton, in tests.
	resume resumeFunc

	// password is what the running service checks.
	pwMu     sync.Mutex
	password string

	// note is what the running service waits for.
	noteMu sync.Mutex
	note   string

	// live is the running service, if this process runs one.
	liveMu sync.Mutex
	live   *reloader
}

// changes returns the channel on which the running service learns that
// this process changed the settings.
func (e *Engine) changes() chan struct{} {
	e.changedOnce.Do(func() { e.changed = make(chan struct{}, 1) })
	return e.changed
}

// notifyChange wakes the running service, if any, without ever waiting.
func (e *Engine) notifyChange() {
	select {
	case e.changes() <- struct{}{}:
	default:
	}
}

func (e *Engine) logf(format string, args ...any) {
	if e.Logf != nil {
		e.Logf(format, args...)
	}
}

// wrap adds a translated explanation in front of an error.
func wrap(err error, msgid string, args ...any) error {
	return fmt.Errorf("%s: %w", i18n.T(msgid, args...), err)
}

// NoBookError means no book has this name.
type NoBookError struct{ Slug string }

func (e *NoBookError) Error() string { return i18n.T("no book named %q", e.Slug) }

// Config reads the settings.
func (e *Engine) Config() (*Config, error) {
	return LoadConfig(e.ConfigPath)
}

// update reads the settings, lets change modify them, and writes them
// back, one change at a time.
func (e *Engine) update(change func(*Config) error) error {
	e.mu.Lock()
	defer e.mu.Unlock()

	cfg, err := LoadConfig(e.ConfigPath)
	if err != nil {
		return err
	}
	if err := change(cfg); err != nil {
		return err
	}
	if err := cfg.Save(e.ConfigPath); err != nil {
		return err
	}
	e.notifyChange()
	return nil
}

// SetWritable lets Thunderbird change the contacts of a book, or stops
// it. The running service reads the setting when it starts.
func (e *Engine) SetWritable(slug string, on bool) error {
	return e.update(func(cfg *Config) error {
		if !cfg.SetWritable(slug, on) {
			return &NoBookError{slug}
		}
		return nil
	})
}

// SetTrashKeepDays sets after how many days the copies of deleted
// contacts are removed; 0 keeps them until removed by hand.
func (e *Engine) SetTrashKeepDays(days int) error {
	if days < 0 {
		return errors.New(i18n.T("%q is not a number of days", fmt.Sprint(days)))
	}
	err := e.update(func(cfg *Config) error {
		cfg.SetTrashKeepDays(days)
		return nil
	})
	if err != nil {
		return err
	}
	if days == 0 {
		e.logf("%s", i18n.T("trash: copies are now kept until removed by hand"))
	} else {
		e.logf("%s", i18n.N("trash: copies are now removed after %d day", "trash: copies are now removed after %d days", days, days))
	}
	return nil
}

// SetLanguage chooses the language: a code of i18n.Languages, or
// i18n.Auto for the language of the session. This process speaks it at
// once; the running service, within seconds.
func (e *Engine) SetLanguage(code string) error {
	if !i18n.Known(code) {
		return errors.New(i18n.T("%q is not a language of this program", code))
	}
	if err := e.update(func(cfg *Config) error {
		cfg.Language = code
		return nil
	}); err != nil {
		return err
	}
	i18n.SetLanguage(code)
	return nil
}

// requireBook checks that the settings name this book.
func (e *Engine) requireBook(slug string) error {
	cfg, err := e.Config()
	if err != nil {
		return err
	}
	if _, ok := cfg.Book(slug); !ok {
		return &NoBookError{slug}
	}
	return nil
}

// LocalPassword returns the password Thunderbird uses, creating it the
// first time.
func (e *Engine) LocalPassword() (string, error) {
	return e.Secrets.LocalPassword()
}

// ChangeLocalPassword replaces the password Thunderbird uses. The running
// service checks the new one at once; every book must be given it in
// Thunderbird.
func (e *Engine) ChangeLocalPassword() error {
	pw, err := e.Secrets.ChangeLocalPassword()
	if err != nil {
		return err
	}
	e.pwMu.Lock()
	e.password = pw
	e.pwMu.Unlock()
	e.logf("%s", i18n.T("the local password was changed; give the new one to each book in Thunderbird"))

	// Rewriting the settings tells a service running in another
	// process to read the new password.
	return e.update(func(*Config) error { return nil })
}

// currentPassword is the password the running service checks. It is
// read from the keyring when the service starts and replaced by
// ChangeLocalPassword; a change made by another program is read again
// when the settings change.
func (e *Engine) currentPassword() string {
	e.pwMu.Lock()
	defer e.pwMu.Unlock()
	return e.password
}

// Limits on every request to Proton. Without them a request whose
// answer never comes, after a network change for instance, waits
// forever; with them it fails, and the client tries it again.
const (
	dialTimeout     = 30 * time.Second
	responseTimeout = 60 * time.Second
)

func (e *Engine) newManager() *proton.Manager {
	dialer := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: responseTimeout,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
		// A connection kept open across a network change can die
		// without a word; checking it is alive closes it soon, and the
		// next requests open a fresh one.
		HTTP2: &http.HTTP2Config{
			SendPingTimeout: 30 * time.Second,
			PingTimeout:     15 * time.Second,
		},
	}
	return proton.New(
		proton.WithAppVersion(AppVersion),
		proton.WithTransport(refusalTransport{next: transport}),
		proton.WithLogger(apiLogger{e}),
	)
}

// apiLogger puts the notes of the Proton client in the service's journal.
// A refused access token is left out: the book's notes say it, with the
// book's name (authnotes.go). Outside the service, a client that is not
// a book's (signing in, listing, signing out) returns the refusal to
// whoever called it.
type apiLogger struct{ e *Engine }

func (l apiLogger) Errorf(format string, v ...any) { l.note(format, v...) }
func (l apiLogger) Warnf(format string, v ...any)  { l.note(format, v...) }

func (l apiLogger) note(format string, v ...any) {
	line := strings.TrimSpace(fmt.Sprintf(format, v...))
	if refusedToken(line) {
		return
	}
	l.e.logf("%s", i18n.T("Proton client: %s", line))
}
func (l apiLogger) Debugf(string, ...any) {}

// LogoutResult says what happened at Proton and on this machine.
type LogoutResult struct {
	// HadSession is false when no session was stored for the book.
	HadSession bool
	// ProtonErr is why Proton did not confirm closing the session; nil
	// when it did. The session then expires on its own.
	ProtonErr error
	// IndexErr is why the book's index cache was not removed, if so.
	IndexErr error
}

// Logout closes the session of a book at Proton, forgets it and removes
// the book. The copies in its trash are kept.
func (e *Engine) Logout(ctx context.Context, slug string) (*LogoutResult, error) {
	// An unreadable settings file stops everything before Proton is
	// contacted.
	if _, err := e.Config(); err != nil {
		return nil, err
	}

	res := &LogoutResult{}

	sess, err := e.Secrets.Session(slug)
	switch {
	case err == nil:
		res.HadSession = true
		m := e.newManager()
		c := m.NewClient(sess.UID, sess.AccessToken, sess.RefreshToken)
		cctx, cancel := context.WithTimeout(ctx, time.Minute)
		res.ProtonErr = c.AuthDelete(cctx)
		cancel()
		c.Close()
		m.Close()
	case errors.Is(err, ErrNoSecret):
	default:
		return nil, err
	}

	if err := e.Secrets.DeleteSession(slug); err != nil {
		return nil, wrap(err, "could not remove the session from the keyring")
	}

	if e.Index != nil {
		res.IndexErr = e.Index.Remove(slug)
	}

	err = e.update(func(cfg *Config) error {
		cfg.RemoveBook(slug)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
