// Command carddav-for-proton serves the contacts of Proton accounts to
// Thunderbird, or any CardDAV client, on this machine only.
//
// Usage:
//
//	carddav-for-proton login <book> ["Display name"]
//	carddav-for-proton serve
//	carddav-for-proton info
//	carddav-for-proton write <book> on|off
//	carddav-for-proton trash list|remove|empty|keep ...
//	carddav-for-proton logout <book>
//
// login signs in through Proton's web page and keeps the session in the
// desktop keyring; serve runs the service; info prints what Thunderbird
// needs; write lets Thunderbird change the contacts of a book, or stops
// it; logout closes the session at Proton and forgets it.
//
// Books are read-only until writing is turned on. A contact deleted in a
// writable book is first copied to a trash folder, from which it can be
// restored by importing the copy.
//
// Every text meant for the user goes through i18n.T or i18n.N, so that it
// can be translated later.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/ProtonMail/go-proton-api"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/service"
	"github.com/lafontaj/carddav-for-proton/weblogin"
)

// AppVersion is the identity sent to Proton. Proton admits third-party
// clients in the external-drive family only; the name after it says which
// tool is connecting.
const AppVersion = "external-drive-carddav_for_proton@0.1.0-alpha"

// LocalUser is the user name Thunderbird gives the local service.
const LocalUser = "carddav"

// wrap adds a translated explanation in front of an error.
func wrap(err error, msgid string, args ...any) error {
	return fmt.Errorf("%s: %w", i18n.T(msgid, args...), err)
}

func usage() {
	fmt.Fprint(os.Stderr, i18n.T(`usage:
  carddav-for-proton login <book> ["Display name"]   sign in through the browser
  carddav-for-proton serve                            run the service
  carddav-for-proton info                             show the Thunderbird settings
  carddav-for-proton write <book> on|off              let Thunderbird change contacts, or not
  carddav-for-proton trash list <book>                show the copies of deleted contacts
  carddav-for-proton trash remove <book> <n>...       remove the copies numbered n
  carddav-for-proton trash empty <book> [days]        remove every copy, or those older than days
  carddav-for-proton trash keep <days>                remove copies after days (0: never)
  carddav-for-proton logout <book>                    sign out and forget the book
`))
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}

	configPath, err := ConfigPath()
	if err != nil {
		log.Fatal(i18n.T("cannot locate the settings: %v", err))
	}
	secrets := &Secrets{Store: KeyringStore{}}

	args := os.Args[2:]
	switch os.Args[1] {
	case "login":
		if len(args) < 1 || len(args) > 2 {
			usage()
		}
		name := ""
		if len(args) == 2 {
			name = args[1]
		}
		err = cmdLogin(configPath, secrets, args[0], name)
	case "serve":
		if len(args) != 0 {
			usage()
		}
		err = cmdServe(configPath, secrets)
	case "info":
		if len(args) != 0 {
			usage()
		}
		err = cmdInfo(configPath, secrets)
	case "write":
		if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
			usage()
		}
		err = cmdWrite(configPath, args[0], args[1] == "on")
	case "trash":
		err = cmdTrash(configPath, args)
	case "logout":
		if len(args) != 1 {
			usage()
		}
		err = cmdLogout(configPath, secrets, args[0])
	default:
		usage()
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("error: %v", err))
		os.Exit(1)
	}
}

func newManager() *proton.Manager {
	return proton.New(proton.WithAppVersion(AppVersion))
}

// cmdLogin signs in through the browser, checks that the contacts can be
// read, then stores the session and adds the book.
func cmdLogin(configPath string, secrets *Secrets, slug, name string) error {
	if !ValidSlug(slug) {
		return errors.New(i18n.T("book name %q: use lower-case letters, digits and dashes, such as \"personal\"", slug))
	}
	if name == "" {
		name = i18n.T("Proton %s", slug)
	}

	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	m := newManager()
	defer m.Close()

	pending, err := (&weblogin.Client{AppVersion: AppVersion}).Start(ctx)
	if err != nil {
		return wrap(err, "Proton refused to start a browser sign-in")
	}

	fmt.Println(i18n.T("Sign in on Proton's page in your browser. Keep this terminal open."))
	fmt.Println(i18n.T("If the browser did not open, open this address (it also works from another device):"))
	fmt.Println()
	fmt.Println(pending.SignInURL)
	fmt.Println()
	_ = exec.Command("xdg-open", pending.SignInURL).Start()

	session, err := pending.Wait(ctx)
	if err != nil {
		return wrap(err, "browser sign-in not completed")
	}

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

	keys, err := core.UnlockWithKeyPassword(ctx, c, session.KeyPassword)
	if err == nil {
		var entries []core.Entry
		entries, err = core.NewAccount(c, keys).List(ctx)
		if err == nil {
			fmt.Println(i18n.N("Signed in. %d contact can be read.", "Signed in. %d contacts can be read.",
				len(entries), len(entries)))
		}
	}
	if err != nil {
		_ = c.AuthDelete(context.Background())
		return wrap(err, "signed in, but the contacts cannot be read; the session was closed")
	}

	// Close the previous session of this book at Proton, if any.
	if old, err := secrets.Session(slug); err == nil {
		oc := m.NewClient(old.UID, old.AccessToken, old.RefreshToken)
		_ = oc.AuthDelete(ctx)
		oc.Close()
	}

	mu.Lock()
	toSave := current
	mu.Unlock()
	if err := secrets.SaveSession(slug, &toSave); err != nil {
		_ = c.AuthDelete(context.Background())
		return wrap(err, "the keyring refused the session, which was closed")
	}

	cfg.SetBook(BookConfig{Slug: slug, Name: name})
	if err := cfg.Save(configPath); err != nil {
		return wrap(err, "session stored, but the settings could not be written")
	}

	if _, err := secrets.LocalPassword(); err != nil {
		return wrap(err, "could not create the local password")
	}

	fmt.Println(i18n.T("Book %q (%s) added.", slug, name))
	fmt.Println()
	return cmdInfo(configPath, secrets)
}

// cmdInfo prints what Thunderbird needs.
func cmdInfo(configPath string, secrets *Secrets) error {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}
	if len(cfg.Books) == 0 {
		fmt.Println(i18n.T("No book yet. Add one with: carddav-for-proton login <book>"))
		return nil
	}

	password, err := secrets.LocalPassword()
	if err != nil {
		return err
	}

	fmt.Println(i18n.T("Thunderbird settings (New Address Book > Add CardDAV Address Book):"))
	fmt.Println(i18n.T("  User name: %s", LocalUser))
	fmt.Println(i18n.T("  Location:  http://%s/", cfg.Listen))
	fmt.Println(i18n.T("  Password:  %s", password))
	fmt.Println(i18n.T("Books:"))
	for _, b := range cfg.Books {
		state := i18n.T("read-only")
		if b.Writable {
			state = i18n.T("writable")
		}
		fmt.Printf("  %-12s %-24s %s\n", b.Slug, b.Name, state)
	}
	fmt.Println(i18n.T("Settings file: %s", configPath))
	return nil
}

// cmdWrite turns writing on or off for a book. The running service reads
// the setting when it starts.
func cmdWrite(configPath, slug string, on bool) error {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}
	if !cfg.SetWritable(slug, on) {
		return errors.New(i18n.T("no book named %q", slug))
	}
	if err := cfg.Save(configPath); err != nil {
		return err
	}

	if on {
		fmt.Println(i18n.T("Book %q is now writable: Thunderbird can create, change and delete its contacts. A deleted contact is first copied to the trash.", slug))
	} else {
		fmt.Println(i18n.T("Book %q is now read-only.", slug))
	}
	fmt.Println(i18n.T("Restart the service for the change to take effect."))
	return nil
}

// cmdLogout closes the session at Proton, forgets it and drops the book.
func cmdLogout(configPath string, secrets *Secrets, slug string) error {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}

	sess, err := secrets.Session(slug)
	switch {
	case err == nil:
		m := newManager()
		c := m.NewClient(sess.UID, sess.AccessToken, sess.RefreshToken)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		if err := c.AuthDelete(ctx); err != nil {
			fmt.Fprintln(os.Stderr, i18n.T("warning: Proton did not confirm the sign-out (%v); the session will expire on its own.", err))
		} else {
			fmt.Println(i18n.T("Session closed at Proton."))
		}
		cancel()
		c.Close()
		m.Close()
	case errors.Is(err, ErrNoSecret):
		fmt.Println(i18n.T("No stored session for this book."))
	default:
		return err
	}

	if err := secrets.DeleteSession(slug); err != nil {
		return wrap(err, "could not remove the session from the keyring")
	}

	if store, err := DefaultIndexStore(); err == nil {
		if err := store.Remove(slug); err != nil {
			fmt.Fprintln(os.Stderr, i18n.T("warning: the index cache of this book was not removed: %v", err))
		}
	}

	if _, ok := cfg.Book(slug); ok {
		cfg.RemoveBook(slug)
		if err := cfg.Save(configPath); err != nil {
			return err
		}
	}

	fmt.Println(i18n.T("Book %q removed.", slug))
	return nil
}

// cmdServe resumes every stored session and serves the books. A book whose
// session cannot be resumed is logged and left out; the others are served.
func cmdServe(configPath string, secrets *Secrets) error {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}
	if len(cfg.Books) == 0 {
		return errors.New(i18n.T("no book to serve; add one with: carddav-for-proton login <book>"))
	}

	password, err := secrets.LocalPassword()
	if err != nil {
		return wrap(err, "local password")
	}

	store, err := DefaultIndexStore()
	if err != nil {
		return wrap(err, "cannot locate the cache folder")
	}
	trash, err := DefaultTrash()
	if err != nil {
		return wrap(err, "cannot locate the trash folder")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	m := newManager()
	defer m.Close()

	var books []*service.Book
	for _, b := range cfg.Books {
		acc, err := resume(ctx, m, secrets, b.Slug)
		if err != nil {
			log.Print(i18n.T("book %s: not served: %v", b.Slug, err))
			continue
		}
		books = append(books, &service.Book{Slug: b.Slug, Name: b.Name, Account: acc, Writable: b.Writable})
		if b.Writable {
			log.Print(i18n.T("book %s: session resumed, writable", b.Slug))
		} else {
			log.Print(i18n.T("book %s: session resumed, read-only", b.Slug))
		}
	}
	if len(books) == 0 {
		return errors.New(i18n.T("no book could be served"))
	}

	backend, err := service.NewBackend(books...)
	if err != nil {
		return err
	}
	backend.Store = store
	backend.Trash = trash
	backend.Logf = func(format string, args ...any) {
		log.Print(translateBackendNote(format, args...))
	}
	backend.OnProblem = func(book, contactID string, problems []core.Problem) {
		codes := make([]string, 0, len(problems))
		for _, p := range problems {
			codes = append(codes, string(p.Code))
		}
		log.Print(i18n.T("book %s: contact %s served with problems: %s", book, contactID, strings.Join(codes, ", ")))
	}

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           service.Handler(backend, LocalUser, password, log.Printf),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Print(i18n.N("serving %d book on http://%s/", "serving %d books on http://%s/",
		len(books), len(books), cfg.Listen))

	// Build the indexes and load the cards while already listening:
	// requests arriving meanwhile wait for the index of their book.
	go backend.Warm(ctx)

	// Remove old copies from the trash now, then once a day.
	go func() {
		purgeTrash(cfg, trash)
		tick := time.NewTicker(24 * time.Hour)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				purgeTrash(cfg, trash)
			}
		}
	}()

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		log.Print(i18n.T("stopping"))
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// translateBackendNote gives the wording shown to the user for the notes
// the service package writes. The package only knows its English formats;
// the wording, and so its translation, belongs to the program. A format
// not listed here is printed as is.
func translateBackendNote(format string, args ...any) string {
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

// resume reopens a stored session, keeps every renewed token in the
// keyring, and unlocks the keys.
func resume(ctx context.Context, m *proton.Manager, secrets *Secrets, slug string) (*core.Account, error) {
	sess, err := secrets.Session(slug)
	if err != nil {
		return nil, errors.New(i18n.T("no session in the keyring (%v); run: carddav-for-proton login %s", err, slug))
	}

	c, auth, err := m.NewClientWithRefresh(ctx, sess.UID, sess.RefreshToken)
	if err != nil {
		return nil, errors.New(i18n.T("Proton refused to resume the session (%v); run: carddav-for-proton login %s", err, slug))
	}
	if err := secrets.UpdateTokens(slug, auth.UID, auth.AccessToken, auth.RefreshToken); err != nil {
		log.Print(i18n.T("book %s: could not store the renewed session: %v", slug, err))
	}

	c.AddAuthHandler(func(a proton.Auth) {
		if err := secrets.UpdateTokens(slug, a.UID, a.AccessToken, a.RefreshToken); err != nil {
			log.Print(i18n.T("book %s: could not store the renewed session: %v", slug, err))
		}
	})
	c.AddDeauthHandler(func() {
		log.Print(i18n.T("book %s: Proton revoked the session; run: carddav-for-proton login %s", slug, slug))
	})

	keys, err := core.UnlockWithKeyPassword(ctx, c, sess.KeyPassword)
	if err != nil {
		return nil, err
	}

	return core.NewAccount(c, keys), nil
}
