package engine

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/ProtonMail/go-proton-api"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/service"
)

// Serve resumes every stored session and serves the books until ctx ends.
// A book whose session cannot be resumed is reported and left out; the
// others are served.
func (e *Engine) Serve(ctx context.Context) error {
	cfg, err := e.Config()
	if err != nil {
		return err
	}
	if len(cfg.Books) == 0 {
		return errors.New(i18n.T("no book to serve; add one with: carddav-for-proton login <book>"))
	}

	password, err := e.Secrets.LocalPassword()
	if err != nil {
		return wrap(err, "local password")
	}

	m := e.newManager()
	defer m.Close()

	var books []*service.Book
	for _, b := range cfg.Books {
		acc, err := e.resume(ctx, m, b.Slug)
		if err != nil {
			e.logf("%s", i18n.T("book %s: not served: %v", b.Slug, err))
			continue
		}
		books = append(books, &service.Book{Slug: b.Slug, Name: b.Name, Account: acc, Writable: b.Writable})
		if b.Writable {
			e.logf("%s", i18n.T("book %s: session resumed, writable", b.Slug))
		} else {
			e.logf("%s", i18n.T("book %s: session resumed, read-only", b.Slug))
		}
	}
	if len(books) == 0 {
		return errors.New(i18n.T("no book could be served"))
	}

	backend, err := service.NewBackend(books...)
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

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           service.Handler(backend, LocalUser, password, e.logf),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	e.logf("%s", i18n.N("serving %d book on http://%s/", "serving %d books on http://%s/",
		len(books), len(books), cfg.Listen))

	// Build the indexes and load the cards while already listening:
	// requests arriving meanwhile wait for the index of their book.
	go backend.Warm(ctx)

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

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		e.logf("%s", i18n.T("stopping"))
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// resume reopens a stored session, keeps every renewed token, and unlocks
// the keys.
func (e *Engine) resume(ctx context.Context, m *proton.Manager, slug string) (*core.Account, error) {
	sess, err := e.Secrets.Session(slug)
	if err != nil {
		return nil, errors.New(i18n.T("no session in the keyring (%v); run: carddav-for-proton login %s", err, slug))
	}

	c, auth, err := m.NewClientWithRefresh(ctx, sess.UID, sess.RefreshToken)
	if err != nil {
		return nil, errors.New(i18n.T("Proton refused to resume the session (%v); run: carddav-for-proton login %s", err, slug))
	}
	if err := e.Secrets.UpdateTokens(slug, auth.UID, auth.AccessToken, auth.RefreshToken); err != nil {
		e.logf("%s", i18n.T("book %s: could not store the renewed session: %v", slug, err))
	}

	c.AddAuthHandler(func(a proton.Auth) {
		if err := e.Secrets.UpdateTokens(slug, a.UID, a.AccessToken, a.RefreshToken); err != nil {
			e.logf("%s", i18n.T("book %s: could not store the renewed session: %v", slug, err))
		}
	})
	c.AddDeauthHandler(func() {
		e.logf("%s", i18n.T("book %s: Proton revoked the session; run: carddav-for-proton login %s", slug, slug))
	})

	keys, err := core.UnlockWithKeyPassword(ctx, c, sess.KeyPassword)
	if err != nil {
		return nil, err
	}

	return core.NewAccount(c, keys), nil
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
