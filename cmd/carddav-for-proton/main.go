// Command carddav-for-proton serves the contacts of Proton accounts to
// Thunderbird, or any CardDAV client, on this machine only.
//
// Usage:
//
//	carddav-for-proton login <book> ["Display name"]
//	carddav-for-proton serve
//	carddav-for-proton info
//	carddav-for-proton logout <book>
//
// login signs in through Proton's web page and keeps the session in the
// desktop keyring; serve runs the service; info prints what Thunderbird
// needs; logout closes the session at Proton and forgets it.
//
// This version is read-only: Thunderbird can read the contacts but every
// change is refused.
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
	"github.com/lafontaj/carddav-for-proton/service"
	"github.com/lafontaj/carddav-for-proton/weblogin"
)

// AppVersion is the identity sent to Proton. Proton admits third-party
// clients in the external-drive family only; the name after it says which
// tool is connecting.
const AppVersion = "external-drive-carddav_for_proton@0.1.0-alpha"

// LocalUser is the user name Thunderbird gives the local service.
const LocalUser = "carddav"

func usage() {
	fmt.Fprint(os.Stderr, `usage:
  carddav-for-proton login <book> ["Display name"]   sign in through the browser
  carddav-for-proton serve                            run the service
  carddav-for-proton info                             show the Thunderbird settings
  carddav-for-proton logout <book>                    sign out and forget the book
`)
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}

	configPath, err := ConfigPath()
	if err != nil {
		log.Fatalf("cannot locate the settings: %v", err)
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
	case "logout":
		if len(args) != 1 {
			usage()
		}
		err = cmdLogout(configPath, secrets, args[0])
	default:
		usage()
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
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
		return fmt.Errorf("book name %q: use lower-case letters, digits and dashes, such as \"personal\"", slug)
	}
	if name == "" {
		name = "Proton " + slug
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
		return fmt.Errorf("Proton refused to start a browser sign-in: %w", err)
	}

	fmt.Println("Sign in on Proton's page in your browser. Keep this terminal open.")
	fmt.Println("If the browser did not open, open this address (it also works from another device):")
	fmt.Println()
	fmt.Println(pending.SignInURL)
	fmt.Println()
	_ = exec.Command("xdg-open", pending.SignInURL).Start()

	session, err := pending.Wait(ctx)
	if err != nil {
		return fmt.Errorf("browser sign-in not completed: %w", err)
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
			fmt.Printf("Signed in. %d contacts can be read.\n", len(entries))
		}
	}
	if err != nil {
		_ = c.AuthDelete(context.Background())
		return fmt.Errorf("signed in, but the contacts cannot be read; the session was closed: %w", err)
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
		return fmt.Errorf("the keyring refused the session, which was closed: %w", err)
	}

	cfg.SetBook(BookConfig{Slug: slug, Name: name})
	if err := cfg.Save(configPath); err != nil {
		return fmt.Errorf("session stored, but the settings could not be written: %w", err)
	}

	if _, err := secrets.LocalPassword(); err != nil {
		return fmt.Errorf("could not create the local password: %w", err)
	}

	fmt.Printf("Book %q (%s) added.\n\n", slug, name)
	return cmdInfo(configPath, secrets)
}

// cmdInfo prints what Thunderbird needs.
func cmdInfo(configPath string, secrets *Secrets) error {
	cfg, err := LoadConfig(configPath)
	if err != nil {
		return err
	}
	if len(cfg.Books) == 0 {
		fmt.Println("No book yet. Add one with: carddav-for-proton login <book>")
		return nil
	}

	password, err := secrets.LocalPassword()
	if err != nil {
		return err
	}

	fmt.Println("Thunderbird settings (New Address Book > Add CardDAV Address Book):")
	fmt.Printf("  User name: %s\n", LocalUser)
	fmt.Printf("  Location:  http://%s/\n", cfg.Listen)
	fmt.Printf("  Password:  %s\n", password)
	fmt.Println("Books:")
	for _, b := range cfg.Books {
		fmt.Printf("  %-12s %s\n", b.Slug, b.Name)
	}
	fmt.Printf("Settings file: %s\n", configPath)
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
			fmt.Fprintf(os.Stderr, "warning: Proton did not confirm the sign-out (%v); the session will expire on its own.\n", err)
		} else {
			fmt.Println("Session closed at Proton.")
		}
		cancel()
		c.Close()
		m.Close()
	case errors.Is(err, ErrNoSecret):
		fmt.Println("No stored session for this book.")
	default:
		return err
	}

	if err := secrets.DeleteSession(slug); err != nil {
		return fmt.Errorf("could not remove the session from the keyring: %w", err)
	}

	if _, ok := cfg.Book(slug); ok {
		cfg.RemoveBook(slug)
		if err := cfg.Save(configPath); err != nil {
			return err
		}
	}

	fmt.Printf("Book %q removed.\n", slug)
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
		return errors.New("no book to serve; add one with: carddav-for-proton login <book>")
	}

	password, err := secrets.LocalPassword()
	if err != nil {
		return fmt.Errorf("local password: %w", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	m := newManager()
	defer m.Close()

	var books []*service.Book
	for _, b := range cfg.Books {
		acc, err := resume(ctx, m, secrets, b.Slug)
		if err != nil {
			log.Printf("book %s: not served: %v", b.Slug, err)
			continue
		}
		books = append(books, &service.Book{Slug: b.Slug, Name: b.Name, Account: acc})
		log.Printf("book %s: ready", b.Slug)
	}
	if len(books) == 0 {
		return errors.New("no book could be served")
	}

	backend, err := service.NewBackend(books...)
	if err != nil {
		return err
	}
	backend.OnProblem = func(book, contactID string, problems []core.Problem) {
		codes := make([]string, 0, len(problems))
		for _, p := range problems {
			codes = append(codes, string(p.Code))
		}
		log.Printf("book %s: contact %s served with problems: %s", book, contactID, strings.Join(codes, ", "))
	}

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           service.Handler(backend, LocalUser, password, log.Printf),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Printf("serving %d book(s) on http://%s/ (read-only)", len(books), cfg.Listen)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		log.Print("stopping")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

// resume reopens a stored session, keeps every renewed token in the
// keyring, and unlocks the keys.
func resume(ctx context.Context, m *proton.Manager, secrets *Secrets, slug string) (*core.Account, error) {
	sess, err := secrets.Session(slug)
	if err != nil {
		return nil, fmt.Errorf("no session in the keyring (%w); run: carddav-for-proton login %s", err, slug)
	}

	c, auth, err := m.NewClientWithRefresh(ctx, sess.UID, sess.RefreshToken)
	if err != nil {
		return nil, fmt.Errorf("Proton refused to resume the session (%w); run: carddav-for-proton login %s", err, slug)
	}
	if err := secrets.UpdateTokens(slug, auth.UID, auth.AccessToken, auth.RefreshToken); err != nil {
		log.Printf("book %s: could not store the renewed session: %v", slug, err)
	}

	c.AddAuthHandler(func(a proton.Auth) {
		if err := secrets.UpdateTokens(slug, a.UID, a.AccessToken, a.RefreshToken); err != nil {
			log.Printf("book %s: could not store the renewed session: %v", slug, err)
		}
	})
	c.AddDeauthHandler(func() {
		log.Printf("book %s: Proton revoked the session; run: carddav-for-proton login %s", slug, slug)
	})

	keys, err := core.UnlockWithKeyPassword(ctx, c, sess.KeyPassword)
	if err != nil {
		return nil, err
	}

	return core.NewAccount(c, keys), nil
}
