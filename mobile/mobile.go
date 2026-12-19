// Package mobile is what the Android application calls: a small API over
// the engine, in the types gomobile can carry across to Kotlin.
//
// The engine runs as it does on Linux; Android only supplies the folder
// of the application and a place for the secrets.
package mobile

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/lafontaj/carddav-for-proton/engine"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/version"
)

// Version returns the version of the Go part of the application.
func Version() string {
	return version.String()
}

// SetLanguage chooses the language of the texts the Go part returns;
// "auto" follows the system. It returns the language in use.
func SetLanguage(code string) string {
	return i18n.SetLanguage(code)
}

// Secrets is where Android keeps the sessions, encrypted with a key of the
// Android keystore. gomobile cannot carry a particular error across, so a
// missing entry is told by Has rather than by Get.
type Secrets interface {
	Has(key string) bool
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// store adapts Secrets to the engine's SecretStore.
type store struct{ s Secrets }

func (st store) Get(key string) (string, error) {
	if !st.s.Has(key) {
		return "", engine.ErrNoSecret
	}
	return st.s.Get(key)
}
func (st store) Set(key, value string) error { return st.s.Set(key, value) }
func (st store) Delete(key string) error     { return st.s.Delete(key) }

// Bridge is the engine of one Android user.
type Bridge struct {
	e *engine.Engine
}

// NewBridge opens the engine on the application's own folder.
func NewBridge(dataDir string, secrets Secrets) *Bridge {
	return &Bridge{e: &engine.Engine{
		ConfigPath: filepath.Join(dataDir, "config.json"),
		Secrets:    &engine.Secrets{Store: store{secrets}},
		Trash:      &engine.FileTrash{Dir: filepath.Join(dataDir, "trash")},
		Index:      &engine.FileIndexStore{Dir: filepath.Join(dataDir, "cache")},
	}}
}

// Login is a sign-in through the browser, begun and not yet finished.
type Login struct {
	l      *engine.Login
	ctx    context.Context
	cancel context.CancelFunc
	once   sync.Once
}

// loginTimeout is how long a sign-in may wait for the user.
const loginTimeout = 10 * time.Minute

// StartLogin asks Proton for a sign-in through the browser, for the book
// of that short name. The application opens URL in the browser, then
// calls Finish.
func (b *Bridge) StartLogin(slug, name string) (*Login, error) {
	ctx, cancel := context.WithTimeout(context.Background(), loginTimeout)
	l, err := b.e.BeginLogin(ctx, slug, name)
	if err != nil {
		cancel()
		return nil, err
	}
	return &Login{l: l, ctx: ctx, cancel: cancel}, nil
}

// URL is the address to open in the browser.
func (l *Login) URL() string { return l.l.URL }

// Result tells which account signed in and how many contacts it holds.
type Result struct {
	Account  string
	Contacts int
}

// Finish waits until the user has signed in, checks that the contacts can
// be read and keeps the session. It blocks: call it away from the screen's
// thread.
func (l *Login) Finish() (*Result, error) {
	defer l.Cancel()
	r, err := l.l.Finish(l.ctx)
	if err != nil {
		return nil, err
	}
	return &Result{Account: r.Account, Contacts: r.Contacts}, nil
}

// Poke asks Finish to look at once whether the user has signed in. Call
// it when the application comes back to the screen: Android cuts the
// network of an application in the background, so the wait could not
// look while the browser was in front.
func (l *Login) Poke() { l.l.Poke() }

// Cancel gives up the sign-in; Finish then returns an error.
func (l *Login) Cancel() {
	l.once.Do(l.cancel)
}
