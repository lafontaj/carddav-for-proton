package engine

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/ProtonMail/go-proton-api"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/service"
	"github.com/lafontaj/carddav-for-proton/version"
)

// liveBook is a book whose session is open.
type liveBook struct {
	account *core.Account
	// email is the address of the Proton account; empty when unknown.
	email string
	// close ends the session's client; nil for a test account.
	close func()

	mu sync.Mutex
	// uid is the session the client uses, kept up to date when Proton
	// renews it. A different session in the keyring means the book was
	// signed in again, and the client must be replaced.
	uid string
}

func (lb *liveBook) currentUID() string {
	lb.mu.Lock()
	defer lb.mu.Unlock()
	return lb.uid
}

// resumeFunc opens the stored session of a book.
type resumeFunc func(ctx context.Context, slug string) (*liveBook, error)

// DefaultCheckEvery is how often the service looks for a change of its
// settings made by another program, such as the command line.
const DefaultCheckEvery = 2 * time.Second

// Serve serves the books until ctx ends. It keeps serving as the settings
// change: a book added, removed, renamed, made writable or read-only, or
// signed in again is taken into account within seconds, without losing
// what the other books hold in memory. It also runs with no book at all,
// waiting for the first. A book whose session cannot be resumed is
// reported and left out; the others are served.
func (e *Engine) Serve(ctx context.Context) error {
	e.logf("%s", i18n.T("starting carddav-for-proton %s", version.String()))

	cfg, err := e.ensureConfig()
	if err != nil {
		return err
	}
	i18n.SetLanguage(cfg.Language)

	// Started before the session opens (systemd's linger), the service
	// waits for the keyring to be unlocked rather than stopping.
	password, err := e.waitForKeyring(ctx)
	if err != nil {
		return err
	}
	e.pwMu.Lock()
	e.password = password
	e.pwMu.Unlock()

	m := e.newManager()
	defer m.Close()

	resume := e.resume
	if resume == nil && e.OpenAccount != nil {
		resume = func(ctx context.Context, slug string) (*liveBook, error) {
			sess, err := e.Secrets.Session(slug)
			if err != nil {
				return nil, err
			}
			account, email, err := e.OpenAccount(ctx, slug)
			if err != nil {
				return nil, err
			}
			// The stored session's UID marks the book as already open,
			// as for a session resumed at Proton.
			return &liveBook{account: account, email: email, uid: sess.UID}, nil
		}
	}
	if resume == nil {
		resume = func(ctx context.Context, slug string) (*liveBook, error) {
			return e.resumeProton(ctx, m, slug)
		}
	}

	backend, err := service.NewBackend()
	if err != nil {
		return err
	}
	if e.Index != nil {
		backend.Store = e.Index
	}
	backend.Trash = e.Trash
	backend.Logf = func(format string, args ...any) {
		e.logf("%s", backendNote(format, args...))
	}
	backend.OnProblem = func(book, contactID string, problems []core.Problem) {
		codes := make([]string, 0, len(problems))
		for _, p := range problems {
			codes = append(codes, string(p.Code))
		}
		e.logf("%s", i18n.T("book %s: contact %s served with problems: %s", book, contactID, strings.Join(codes, ", ")))
	}

	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return listenError(cfg.Listen, err)
	}
	srv := &http.Server{
		Handler:           service.HandlerWithPassword(backend, LocalUser, e.currentPassword, e.logf),
		ReadHeaderTimeout: 10 * time.Second,
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(listener) }()

	r := &reloader{e: e, backend: backend, resume: resume, listen: cfg.Listen,
		addr: listener.Addr().String(), live: map[string]*liveBook{}}
	defer r.closeAll()
	backend.OnWarm = func(book string, err error) {
		r.states.update(book, func(st *BookState) {
			if err != nil {
				st.State, st.Error = BookFailed, i18n.T("the contacts could not be read: %v", err)
				return
			}
			st.State, st.Error = BookReady, ""
			if n, ok := backend.Contacts(book); ok {
				st.Contacts = n
			}
		})
	}
	e.liveMu.Lock()
	e.live = r
	e.liveMu.Unlock()
	defer func() {
		e.liveMu.Lock()
		e.live = nil
		e.liveMu.Unlock()
	}()
	r.apply(ctx, cfg)

	// Remove old copies from the trash now, then once a day.
	go func() {
		e.PurgeTrash()
		tick := time.NewTicker(24 * time.Hour)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				e.PurgeTrash()
			}
		}
	}()

	// Apply each change of the settings: at once when it comes from this
	// process, within seconds when another program made it.
	every := e.CheckEvery
	if every <= 0 {
		every = DefaultCheckEvery
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	seen := fileStamp(e.ConfigPath)

	// A book that could not be served, after a network outage for
	// instance, is tried again now and then.
	retryEvery := e.RetryEvery
	if retryEvery <= 0 {
		retryEvery = DefaultRetryEvery
	}
	retry := time.NewTicker(retryEvery)
	defer retry.Stop()

	for {
		select {
		case err := <-errc:
			return err
		case <-ctx.Done():
			e.logf("%s", i18n.T("stopping"))
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			return srv.Shutdown(shutdownCtx)
		case <-e.changes():
		case <-tick.C:
			if now := fileStamp(e.ConfigPath); now == seen {
				continue
			}
		case <-retry.C:
			if !r.hasFailed() {
				continue
			}
		}
		seen = fileStamp(e.ConfigPath)
		if pw, err := e.Secrets.LocalPassword(); err == nil {
			e.pwMu.Lock()
			e.password = pw
			e.pwMu.Unlock()
		}
		cfg, err := e.Config()
		if err != nil {
			e.logf("%s", i18n.T("settings unreadable, books left as they are: %v", err))
			continue
		}
		r.apply(ctx, cfg)
	}
}

// resumeTimeout is how long opening the session of a book may take.
var resumeTimeout = 90 * time.Second

// DefaultRetryEvery is how often a book that could not be served is
// tried again.
const DefaultRetryEvery = 5 * time.Minute

// DefaultKeyringEvery is how often the service asks again for a locked
// keyring.
const DefaultKeyringEvery = 30 * time.Second

// waitForKeyring reads the local password, waiting as long as the
// keyring cannot be read.
func (e *Engine) waitForKeyring(ctx context.Context) (string, error) {
	every := e.KeyringEvery
	if every <= 0 {
		every = DefaultKeyringEvery
	}
	waited := false
	for {
		password, err := e.Secrets.LocalPassword()
		if err == nil {
			if waited {
				e.logf("%s", i18n.T("keyring unlocked"))
			}
			return password, nil
		}
		if !waited {
			e.logf("%s", i18n.T("waiting for the keyring to be unlocked: %v", err))
			e.setNote(i18n.T("The service waits for the keyring to be unlocked, which happens when you sign in to your session."))
			waited = true
			defer e.setNote("")
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(every):
		}
	}
}

// fileStamp tells two versions of a file apart.
func fileStamp(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%d %d", info.ModTime().UnixNano(), info.Size())
}

// reloader keeps the served books in line with the settings.
type reloader struct {
	e       *Engine
	backend *service.Backend
	resume  resumeFunc
	listen  string // the address in the settings
	addr    string // the address actually served
	live    map[string]*liveBook
	served  map[string]BookConfig
	states  states

	// Sessions being opened in the background, and their outcomes not
	// yet taken up by apply.
	resMu    sync.Mutex
	inflight map[string]bool
	results  map[string]resumeResult
}

type resumeResult struct {
	lb  *liveBook
	err error
}

// startResume opens a book's session in the background, unless it is
// already being opened, and tells the service when it is done. It
// reports whether it started.
func (r *reloader) startResume(ctx context.Context, slug string) bool {
	r.resMu.Lock()
	defer r.resMu.Unlock()
	if r.inflight == nil {
		r.inflight, r.results = map[string]bool{}, map[string]resumeResult{}
	}
	if r.inflight[slug] {
		return false
	}
	r.inflight[slug] = true
	go func() {
		rctx, cancel := context.WithTimeout(ctx, resumeTimeout)
		lb, err := r.resume(rctx, slug)
		cancel()
		r.resMu.Lock()
		delete(r.inflight, slug)
		r.results[slug] = resumeResult{lb, err}
		r.resMu.Unlock()
		r.e.notifyChange()
	}()
	return true
}

// anyOpening tells whether a session is being opened.
func (r *reloader) anyOpening() bool {
	r.resMu.Lock()
	defer r.resMu.Unlock()
	return len(r.inflight) > 0
}

// takeResults hands over the sessions opened since the last apply; one
// whose book left the settings meanwhile is closed.
func (r *reloader) takeResults(inSettings map[string]bool) (map[string]*liveBook, map[string]error) {
	r.resMu.Lock()
	defer r.resMu.Unlock()
	opened, failed := map[string]*liveBook{}, map[string]error{}
	for slug, res := range r.results {
		switch {
		case !inSettings[slug]:
			if res.lb != nil && res.lb.close != nil {
				res.lb.close()
			}
		case res.err != nil:
			failed[slug] = res.err
		default:
			opened[slug] = res.lb
		}
	}
	r.results = map[string]resumeResult{}
	return opened, failed
}

// apply opens the sessions of new books, replaces those signed in again,
// closes those of removed books, and hands the result to the backend.
func (r *reloader) apply(ctx context.Context, cfg *Config) {
	e := r.e
	i18n.SetLanguage(cfg.Language)
	if cfg.Listen != r.listen {
		e.logf("%s", i18n.T("the listening address changed to %s; restart the service for it to take effect", cfg.Listen))
	}

	// Sessions to open are opened in the background, each for a limited
	// time; a book is served as soon as its own session is open, and a
	// session that hangs never holds the other books back.
	inSettings := map[string]bool{}
	for _, b := range cfg.Books {
		inSettings[b.Slug] = true
	}
	opened, failed := r.takeResults(inSettings)
	for _, b := range cfg.Books {
		if _, done := opened[b.Slug]; done {
			continue
		}
		if _, done := failed[b.Slug]; done {
			continue
		}
		if lb := r.live[b.Slug]; lb != nil {
			// Signed in again elsewhere: the keyring holds another
			// session, and the current client is closed at Proton.
			if sess, err := e.Secrets.Session(b.Slug); err == nil && sess.UID == lb.currentUID() {
				continue
			}
		}
		if r.startResume(ctx, b.Slug) {
			if _, known := r.states.snapshot()[b.Slug]; !known {
				r.states.set(b.Slug, BookState{State: BookPreparing})
			}
		}
	}

	var books []*service.Book
	next := map[string]*liveBook{}
	nextServed := map[string]BookConfig{}
	for _, b := range cfg.Books {
		lb := r.live[b.Slug]
		isNew := false
		_, justOpened := opened[b.Slug]
		_, justFailed := failed[b.Slug]
		if lb == nil && !justOpened && !justFailed {
			// Served once its session is open. A session that opened
			// since takeResults, after the loop above started it, is
			// taken up at the next apply, which its notice of change
			// starts.
			continue
		}
		if err, ok := failed[b.Slug]; ok {
			e.logf("%s", i18n.T("book %s: not served: %v", b.Slug, err))
			r.states.set(b.Slug, BookState{State: BookFailed, Error: err.Error()})
			continue
		}
		if o, ok := opened[b.Slug]; ok {
			lb, isNew = o, true
			r.states.set(b.Slug, BookState{State: BookPreparing, Account: lb.email})
		}
		next[b.Slug] = lb
		nextServed[b.Slug] = b
		books = append(books, &service.Book{Slug: b.Slug, Name: b.Name, Account: lb.account, Writable: b.Writable})

		old, wasServed := r.served[b.Slug]
		switch {
		case isNew && b.Writable:
			e.logf("%s", i18n.T("book %s: session resumed, writable", b.Slug))
		case isNew:
			e.logf("%s", i18n.T("book %s: session resumed, read-only", b.Slug))
		case wasServed && old.Writable != b.Writable && b.Writable:
			e.logf("%s", i18n.T("book %s: now writable", b.Slug))
		case wasServed && old.Writable != b.Writable:
			e.logf("%s", i18n.T("book %s: now read-only", b.Slug))
		}
	}

	fresh, err := r.backend.SetBooks(books...)
	if err != nil {
		e.logf("%s", i18n.T("books left as they are: %v", err))
		for slug, lb := range next {
			if r.live[slug] != lb && lb.close != nil {
				lb.close()
			}
		}
		return
	}

	first := r.served == nil
	removed := 0
	for slug, lb := range r.live {
		if next[slug] != lb {
			if lb.close != nil {
				lb.close()
			}
			if _, kept := next[slug]; !kept {
				removed++
				e.logf("%s", i18n.T("book %s: no longer served", slug))
			}
		}
	}
	r.live, r.served = next, nextServed
	for slug := range r.states.snapshot() {
		if !inSettings[slug] {
			r.states.remove(slug)
		}
	}

	switch {
	case len(books) == 0 && (first || removed > 0) && !r.anyOpening():
		e.logf("%s", i18n.T("no book to serve yet; add one with: carddav-for-proton login <book>"))
	case len(books) > 0 && (first || removed > 0 || len(fresh) > 0):
		e.logf("%s", i18n.N("serving %d book on http://%s/", "serving %d books on http://%s/",
			len(books), len(books), r.addr))
	}

	// A served book whose contacts could not be read is read again.
	warm := append([]string(nil), fresh...)
	isFresh := map[string]bool{}
	for _, slug := range fresh {
		isFresh[slug] = true
	}
	for slug, st := range r.states.snapshot() {
		if _, served := next[slug]; served && !isFresh[slug] && st.State == BookFailed {
			r.states.update(slug, func(st *BookState) { st.State, st.Error = BookPreparing, "" })
			warm = append(warm, slug)
		}
	}

	// Build the new indexes and load their cards while already serving:
	// requests arriving meanwhile wait for the index of their book.
	if len(warm) > 0 {
		go r.backend.Warm(ctx, warm...)
	}
}

// hasFailed tells whether a book of the settings is not served.
func (r *reloader) hasFailed() bool {
	for _, st := range r.states.snapshot() {
		if st.State == BookFailed {
			return true
		}
	}
	return false
}

func (r *reloader) closeAll() {
	for _, lb := range r.live {
		if lb.close != nil {
			lb.close()
		}
	}
}

// resumeProton reopens a stored session, keeps every renewed token, and
// unlocks the keys.
func (e *Engine) resumeProton(ctx context.Context, m *proton.Manager, slug string) (*liveBook, error) {
	sess, err := e.Secrets.Session(slug)
	if err != nil {
		return nil, &SessionError{msg: i18n.T("no session in the keyring (%v); run: carddav-for-proton login %s", err, slug), Err: err}
	}

	c, auth, err := m.NewClientWithRefresh(ctx, sess.UID, sess.RefreshToken)
	if err != nil {
		return nil, &SessionError{msg: i18n.T("Proton refused to resume the session (%v); run: carddav-for-proton login %s", err, slug), Err: err}
	}
	lb := &liveBook{uid: auth.UID, close: c.Close}
	if err := e.Secrets.UpdateTokens(slug, auth.UID, auth.AccessToken, auth.RefreshToken); err != nil {
		e.logf("%s", i18n.T("book %s: could not store the renewed session: %v", slug, err))
	}

	notes := newAuthNotes(slug, e.logf)
	markRequests(c, notes)
	c.AddAuthHandler(func(a proton.Auth) {
		notes.renewed()
		lb.mu.Lock()
		lb.uid = a.UID
		lb.mu.Unlock()
		if err := e.Secrets.UpdateTokens(slug, a.UID, a.AccessToken, a.RefreshToken); err != nil {
			e.logf("%s", i18n.T("book %s: could not store the renewed session: %v", slug, err))
		}
	})
	c.AddDeauthHandler(func() {
		e.logf("%s", i18n.T("book %s: Proton revoked the session; run: carddav-for-proton login %s", slug, slug))
	})

	keys, err := core.UnlockWithKeyPassword(ctx, c, sess.KeyPassword)
	if err != nil {
		c.Close()
		return nil, err
	}
	// The account's address only helps to recognise the book: it never
	// holds the book back.
	uctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	if user, err := c.GetUser(uctx); err == nil {
		lb.email = user.Email
	}
	cancel()
	lb.account = core.NewAccount(c, keys)
	// The keys change at Proton when post-quantum protection is turned
	// on: a card written with the new key then needs the keys unlocked
	// again, with the key password kept with the session.
	lb.account.SetRekey(func(ctx context.Context) (*core.Keys, error) {
		sess, err := e.Secrets.Session(slug)
		if err == nil {
			var keys *core.Keys
			if keys, err = core.UnlockWithKeyPassword(ctx, c, sess.KeyPassword); err == nil {
				e.logf("%s", i18n.T("book %s: keys reloaded", slug))
				return keys, nil
			}
		}
		e.logf("%s", i18n.T("book %s: keys not reloaded: %v", slug, err))
		return nil, err
	})
	return lb, nil
}

// backendNote gives the wording shown to the user for the notes the
// service package writes. The package only knows its English formats;
// the wording, and so its translation, belongs here. A format not listed
// is printed as is.
func backendNote(format string, args ...any) string {
	switch format {
	case "book %s: %d contacts ready in %s (index %s, %d read from Proton in all, %d for the index)":
		if len(args) == 6 {
			if n, ok := args[1].(int); ok {
				return i18n.N("book %s: %d contact ready in %s (index %s, %d read from Proton in all, %d for the index)",
					"book %s: %d contacts ready in %s (index %s, %d read from Proton in all, %d for the index)", n, args...)
			}
		}
	case "book %s: index not built: %v":
		return i18n.T("book %s: index not built: %v", args...)
	case "book %s: index cache unreadable, rebuilding it: %v":
		return i18n.T("book %s: index cache unreadable, rebuilding it: %v", args...)
	case "book %s: index cache not saved: %v":
		return i18n.T("book %s: index cache not saved: %v", args...)
	case "book %s: contact %s not prefetched: %v":
		return i18n.T("book %s: contact %s not prefetched: %v", args...)
	case "book %s: contact %s changed":
		return i18n.T("book %s: contact %s changed", args...)
	case "book %s: contact %s created":
		return i18n.T("book %s: contact %s created", args...)
	case "book %s: change refused: %v":
		return i18n.T("book %s: change refused: %v", args...)
	case "book %s: index not refreshed after a change: %v":
		return i18n.T("book %s: index not refreshed after a change: %v", args...)
	case "book %s: contact %s deleted, copy kept in %s":
		return i18n.T("book %s: contact %s deleted, copy kept in %s", args...)
	case "book %s: contact %s not deleted: a card cannot be read":
		return i18n.T("book %s: contact %s not deleted: a card cannot be read", args...)
	case "book %s: contact %s not deleted: no copy kept: %v":
		return i18n.T("book %s: contact %s not deleted: no copy kept: %v", args...)
	case "book %s: copy %s left in the trash: %v":
		return i18n.T("book %s: copy %s left in the trash: %v", args...)
	}
	return fmt.Sprintf(format, args...)
}
