// Package mobile is what the Android application calls: a small API over
// the engine, in the types gomobile can carry across to Kotlin.
//
// The engine runs as it does on Linux; Android only supplies the folder
// of the application and a place for the secrets.
package mobile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/url"
	"path/filepath"
	"sync"
	"time"

	"github.com/ProtonMail/go-proton-api"

	"github.com/lafontaj/carddav-for-proton/cardfields"
	"github.com/lafontaj/carddav-for-proton/core"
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

	mu   sync.Mutex
	last string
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

// NewSlug gives a fresh short name for a book. On a phone a book is named
// after its Android account, so the short name only has to be unique.
func NewSlug() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return "p" + hex.EncodeToString(b)
}

// Kinds of failure, so that the application can word them in the
// language of the phone and tell Android whether to try again.
const (
	FailNone    = ""
	FailNetwork = "network"
	FailSession = "session"
	FailOther   = "other"
)

// kind sorts a failure. The network comes first: a session that could not
// be resumed for want of network is still good.
func kind(err error) string {
	if err == nil {
		return FailNone
	}
	var pn *proton.NetError
	var ne net.Error
	var ue *url.Error
	var un *engine.UnreachableError
	if errors.As(err, &pn) || errors.As(err, &ne) || errors.As(err, &ue) || errors.As(err, &un) ||
		errors.Is(err, context.DeadlineExceeded) {
		return FailNetwork
	}
	var se *engine.SessionError
	if errors.As(err, &se) {
		return FailSession
	}
	var ae *proton.APIError
	if errors.As(err, &ae) && ae.Status == 401 {
		return FailSession
	}
	return FailOther
}

// Books returns the books of this phone as JSON: [{"slug","account"}].
func (b *Bridge) Books() (string, error) {
	cfg, err := b.e.Config()
	if err != nil {
		return "", err
	}
	type book struct {
		Slug    string `json:"slug"`
		Account string `json:"account"`
	}
	out := []book{}
	for _, bc := range cfg.Books {
		out = append(out, book{Slug: bc.Slug, Account: bc.Account})
	}
	data, err := json.Marshal(out)
	return string(data), err
}

// Logout closes the session of a book at Proton and forgets the book.
// Nothing is deleted at Proton. If Proton cannot be reached the session
// is forgotten all the same and expires there on its own.
func (b *Bridge) Logout(slug string) error {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	_, err := b.e.Logout(ctx, slug)
	return err
}

// syncTimeout bounds one synchronisation.
const syncTimeout = 30 * time.Minute

// Book is one book open for a synchronisation. Its calls block: make them
// away from the screen's thread.
type Book struct {
	account *core.Account
	email   string
	release func()
	ctx     context.Context
	cancel  context.CancelFunc
	once    sync.Once

	mu   sync.Mutex
	last string
}

// OpenBook resumes the stored session of a book. On failure, LastFailure
// of the bridge tells its kind.
func (b *Bridge) OpenBook(slug string) (*Book, error) {
	ctx, cancel := context.WithTimeout(context.Background(), syncTimeout)
	a, email, release, err := b.e.OpenBook(ctx, slug)
	b.setLast(kind(err))
	if err != nil {
		cancel()
		return nil, err
	}
	return &Book{account: a, email: email, release: release, ctx: ctx, cancel: cancel}, nil
}

// LastFailure is the kind of the last failure of OpenBook: "" when it
// worked, else "network", "session" or "other".
func (b *Bridge) LastFailure() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.last
}

func (b *Bridge) setLast(k string) {
	b.mu.Lock()
	b.last = k
	b.mu.Unlock()
}

// Account is the address of the Proton account; empty if Proton did not
// give it.
func (bk *Book) Account() string { return bk.email }

// List returns every contact with its version tag, as JSON:
// [{"id","etag"}].
func (bk *Book) List() (string, error) {
	entries, err := bk.account.List(bk.ctx)
	bk.setLast(kind(err))
	if err != nil {
		return "", err
	}
	type entry struct {
		ID   string `json:"id"`
		ETag string `json:"etag"`
	}
	out := make([]entry, 0, len(entries))
	for _, e := range entries {
		out = append(out, entry{ID: e.ID, ETag: e.ETag})
	}
	data, err := json.Marshal(out)
	return string(data), err
}

// Get returns one contact as JSON: the fields of cardfields.Contact, with
// "id" and "etag" beside them.
func (bk *Book) Get(id string) (string, error) {
	f, err := bk.account.Get(bk.ctx, id)
	bk.setLast(kind(err))
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(struct {
		ID   string `json:"id"`
		ETag string `json:"etag"`
		cardfields.Contact
	}{f.ID, f.ETag, cardfields.From(f.Card)})
	return string(data), err
}

// LastFailure is the kind of the last failure of List or Get.
func (bk *Book) LastFailure() string {
	bk.mu.Lock()
	defer bk.mu.Unlock()
	return bk.last
}

func (bk *Book) setLast(k string) {
	bk.mu.Lock()
	bk.last = k
	bk.mu.Unlock()
}

// Close ends the synchronisation; a call in progress then fails.
func (bk *Book) Close() {
	bk.once.Do(func() {
		bk.cancel()
		bk.release()
	})
}
