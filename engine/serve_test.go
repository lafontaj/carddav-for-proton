package engine

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/core/coretest"
)

// liveTest runs Serve on a free port with accounts made by the fake
// server instead of Proton, and records what the service reports.
type liveTest struct {
	e      *Engine
	mu     sync.Mutex
	notes  []string
	opened map[string]int
	cancel context.CancelFunc
	done   chan error
}

func startLive(t *testing.T, books ...BookConfig) *liveTest {
	t.Helper()
	e := newTestEngine(t, books...)
	cfg, _ := e.Config()
	cfg.Listen = "127.0.0.1:0"
	if err := cfg.Save(e.ConfigPath); err != nil {
		t.Fatal(err)
	}
	e.CheckEvery = 20 * time.Millisecond

	kr, err := coretest.NewKeyRing("user")
	if err != nil {
		t.Fatal(err)
	}
	keys := &core.Keys{User: kr, Decrypt: kr}

	l := &liveTest{e: e, opened: map[string]int{}, done: make(chan error, 1)}
	e.Logf = func(format string, args ...any) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.notes = append(l.notes, fmt.Sprintf(format, args...))
	}
	e.resume = func(_ context.Context, slug string) (*liveBook, error) {
		sess, err := e.Secrets.Session(slug)
		if err != nil {
			return nil, err
		}
		l.mu.Lock()
		l.opened[slug]++
		l.mu.Unlock()
		return &liveBook{account: core.NewAccount(coretest.NewFakeContacts(), keys), uid: sess.UID, email: slug + "@example.com"}, nil
	}
	for _, b := range books {
		saveSession(t, e, b.Slug, "uid-1")
	}

	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel
	go func() { l.done <- e.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-l.done:
		case <-time.After(5 * time.Second):
			t.Error("the service did not stop")
		}
	})
	return l
}

func saveSession(t *testing.T, e *Engine, slug, uid string) {
	t.Helper()
	if err := e.Secrets.SaveSession(slug, &StoredSession{UID: uid, RefreshToken: "r"}); err != nil {
		t.Fatal(err)
	}
}

// waitFor waits until a note contains want.
func (l *liveTest) waitFor(t *testing.T, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		l.mu.Lock()
		for _, n := range l.notes {
			if strings.Contains(n, want) {
				l.mu.Unlock()
				return
			}
		}
		l.mu.Unlock()
		time.Sleep(10 * time.Millisecond)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	t.Fatalf("no note %q in:\n%s", want, strings.Join(l.notes, "\n"))
}

func (l *liveTest) openedCount(slug string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.opened[slug]
}

func TestServeWithoutBooksWaitsForOne(t *testing.T) {
	l := startLive(t)
	l.waitFor(t, "no book to serve yet")
	select {
	case err := <-l.done:
		t.Fatalf("the service stopped: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestWritableChangeIsAppliedAtOnce(t *testing.T) {
	l := startLive(t, BookConfig{Slug: "home", Name: "Proton Home"})
	l.waitFor(t, "book home: session resumed, read-only")

	if err := l.e.SetWritable("home", true); err != nil {
		t.Fatal(err)
	}
	l.waitFor(t, "book home: now writable")
	if n := l.openedCount("home"); n != 1 {
		t.Fatalf("session opened %d times", n)
	}
}

// A change made by another program, such as the command line, is seen
// by watching the settings file.
func TestChangeByAnotherProgramIsSeen(t *testing.T) {
	l := startLive(t, BookConfig{Slug: "home"})
	l.waitFor(t, "book home: session resumed")

	other := &Engine{ConfigPath: l.e.ConfigPath}
	if err := other.SetWritable("home", true); err != nil {
		t.Fatal(err)
	}
	l.waitFor(t, "book home: now writable")
}

func TestBookAddedAndRemovedWhileServing(t *testing.T) {
	l := startLive(t, BookConfig{Slug: "home"})
	l.waitFor(t, "serving 1 book")

	saveSession(t, l.e, "work", "uid-m")
	if err := l.e.update(func(c *Config) error { c.SetBook(BookConfig{Slug: "work"}); return nil }); err != nil {
		t.Fatal(err)
	}
	l.waitFor(t, "book work: session resumed")
	l.waitFor(t, "serving 2 books")

	if _, err := l.e.Logout(context.Background(), "home"); err != nil {
		t.Fatal(err)
	}
	l.waitFor(t, "book home: no longer served")
	if n := l.openedCount("work"); n != 1 {
		t.Fatalf("work opened %d times", n)
	}
}

// Signing in again puts another session in the keyring: the book is
// opened again with it.
func TestSigningInAgainReplacesTheSession(t *testing.T) {
	l := startLive(t, BookConfig{Slug: "home"})
	l.waitFor(t, "book home: session resumed")

	saveSession(t, l.e, "home", "uid-2")
	if err := l.e.update(func(c *Config) error { return nil }); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for l.openedCount("home") < 2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if n := l.openedCount("home"); n != 2 {
		t.Fatalf("session opened %d times", n)
	}
}

// A book whose session is missing is left out; the others are served.
func TestBookWithoutSessionIsLeftOut(t *testing.T) {
	l := startLive(t, BookConfig{Slug: "home"})
	l.waitFor(t, "book home: session resumed")
	if err := l.e.update(func(c *Config) error { c.SetBook(BookConfig{Slug: "ghost"}); return nil }); err != nil {
		t.Fatal(err)
	}
	l.waitFor(t, "book ghost: not served")
}

// waitState waits until a book reaches the wanted state.
func (l *liveTest) waitState(t *testing.T, slug, want string) BookState {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var last BookState
	for time.Now().Before(deadline) {
		states, ok := l.e.BookStates()
		if ok {
			last = states[slug]
			if last.State == want {
				return last
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("book %s stays %+v, want %s", slug, last, want)
	return last
}

func TestBookStates(t *testing.T) {
	l := startLive(t, BookConfig{Slug: "home"})
	st := l.waitState(t, "home", BookReady)
	if st.Account != "home@example.com" || st.Error != "" {
		t.Fatalf("%+v", st)
	}

	if err := l.e.update(func(c *Config) error { c.SetBook(BookConfig{Slug: "ghost", Account: "ghost@example.com"}); return nil }); err != nil {
		t.Fatal(err)
	}
	ghost := l.waitState(t, "ghost", BookFailed)
	if ghost.Error == "" || ghost.Account != "ghost@example.com" {
		t.Fatalf("%+v", ghost)
	}

	if _, err := l.e.Logout(context.Background(), "ghost"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		states, _ := l.e.BookStates()
		if _, ok := states["ghost"]; !ok {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("state of a removed book kept")
}

func TestNoStatesWithoutAService(t *testing.T) {
	e := newTestEngine(t, BookConfig{Slug: "home"})
	if _, ok := e.BookStates(); ok {
		t.Fatal("states reported without a running service")
	}
}

func TestChangeLocalPassword(t *testing.T) {
	l := startLive(t, BookConfig{Slug: "home"})
	l.waitFor(t, "book home: session resumed")
	before := l.e.currentPassword()
	if before == "" {
		t.Fatal("no password in force")
	}
	if err := l.e.ChangeLocalPassword(); err != nil {
		t.Fatal(err)
	}
	after := l.e.currentPassword()
	stored, _ := l.e.LocalPassword()
	if after == before || after != stored {
		t.Fatalf("in force %q, stored %q, before %q", after, stored, before)
	}
	l.waitFor(t, "the local password was changed")
}

// A password changed by another program, such as the command line, is
// read again by the running service.
func TestPasswordChangedByAnotherProgram(t *testing.T) {
	l := startLive(t, BookConfig{Slug: "home"})
	l.waitFor(t, "book home: session resumed")
	before := l.e.currentPassword()

	other := &Engine{ConfigPath: l.e.ConfigPath, Secrets: l.e.Secrets}
	if err := other.ChangeLocalPassword(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if p := l.e.currentPassword(); p != before {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the running service kept the old password")
}

// A book whose session could not be opened is tried again.
func TestFailedBookIsTriedAgain(t *testing.T) {
	e := newTestEngine(t, BookConfig{Slug: "home"})
	cfg, _ := e.Config()
	cfg.Listen = "127.0.0.1:0"
	if err := cfg.Save(e.ConfigPath); err != nil {
		t.Fatal(err)
	}
	e.CheckEvery = 20 * time.Millisecond
	e.RetryEvery = 50 * time.Millisecond
	saveSession(t, e, "home", "uid-1")

	kr, err := coretest.NewKeyRing("user")
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	attempts := 0
	e.resume = func(_ context.Context, slug string) (*liveBook, error) {
		mu.Lock()
		defer mu.Unlock()
		attempts++
		if attempts == 1 {
			return nil, fmt.Errorf("network down")
		}
		return &liveBook{account: core.NewAccount(coretest.NewFakeContacts(), &core.Keys{User: kr, Decrypt: kr}), uid: "uid-1"}, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Serve(ctx) }()
	defer func() { cancel(); <-done }()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if states, ok := e.BookStates(); ok && states["home"].State == BookReady {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	states, _ := e.BookStates()
	t.Fatalf("book not served after a retry: %+v", states["home"])
}

// A book whose session hangs does not hold the other books back, and is
// left out once its time is up.
func TestHangingSessionDoesNotHoldTheOthers(t *testing.T) {
	old := resumeTimeout
	resumeTimeout = 300 * time.Millisecond
	defer func() { resumeTimeout = old }()

	e := newTestEngine(t, BookConfig{Slug: "slow"}, BookConfig{Slug: "fast"})
	cfg, _ := e.Config()
	cfg.Listen = "127.0.0.1:0"
	if err := cfg.Save(e.ConfigPath); err != nil {
		t.Fatal(err)
	}
	e.CheckEvery = 20 * time.Millisecond
	e.RetryEvery = time.Hour
	saveSession(t, e, "slow", "uid-s")
	saveSession(t, e, "fast", "uid-f")

	kr, err := coretest.NewKeyRing("user")
	if err != nil {
		t.Fatal(err)
	}
	e.resume = func(ctx context.Context, slug string) (*liveBook, error) {
		if slug == "slow" {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		return &liveBook{account: core.NewAccount(coretest.NewFakeContacts(), &core.Keys{User: kr, Decrypt: kr}), uid: "uid-f"}, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Serve(ctx) }()
	defer func() { cancel(); <-done }()

	// The fast book is served well before the slow one gives up.
	deadline := time.Now().Add(200 * time.Millisecond)
	for time.Now().Before(deadline) {
		if states, ok := e.BookStates(); ok && states["fast"].State == BookReady {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if states, _ := e.BookStates(); states["fast"].State != BookReady {
		t.Fatalf("fast book held back: %+v", states)
	}

	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if states, _ := e.BookStates(); states["slow"].State == BookFailed {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	states, _ := e.BookStates()
	t.Fatalf("slow book not reported as failed: %+v", states["slow"])
}
