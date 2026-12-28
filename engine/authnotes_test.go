package engine

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ProtonMail/go-proton-api"
)

// journal collects the lines written through logf.
type journal struct {
	mu    sync.Mutex
	lines []string
}

func (j *journal) logf(format string, args ...any) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.lines = append(j.lines, fmt.Sprintf(format, args...))
}

func (j *journal) take() []string {
	j.mu.Lock()
	defer j.mu.Unlock()
	l := j.lines
	j.lines = nil
	return l
}

func sameLines(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got %q\nwant %q", what, got, want)
	}
}

func TestAuthNotes(t *testing.T) {
	var j journal
	clock := time.Date(2026, 12, 20, 17, 55, 36, 0, time.Local)
	n := newAuthNotes("perso", j.logf)
	n.now = func() time.Time { return clock }
	var wait func()
	stopped := 0
	n.after = func(d time.Duration, f func()) func() bool {
		if d != renewalGrace {
			t.Errorf("wait of %v", d)
		}
		wait = f
		return func() bool { stopped++; return true }
	}

	// The daily case: refused, then renewed at once. One line.
	n.refusal()
	n.refusal()
	sameLines(t, "refusals", j.take(), nil)
	n.renewed()
	sameLines(t, "renewal", j.take(), []string{"book perso: session renewed"})
	if stopped != 1 {
		t.Errorf("wait stopped %d times, want 1", stopped)
	}

	// No renewal within the grace: the refusal is written.
	clock = clock.Add(24 * time.Hour)
	since := clock
	n.refusal()
	clock = clock.Add(renewalGrace)
	wait()
	refused := "book perso: Proton refuses the access token; the session is not renewed (since " + since.Format("2006-01-02 15:04:05") + ")"
	sameLines(t, "no renewal", j.take(), []string{refused})

	clock = clock.Add(stillRefusedEvery - time.Second)
	n.refusal()
	sameLines(t, "refusals that follow", j.take(), nil)

	clock = clock.Add(time.Second)
	n.refusal()
	sameLines(t, "refusals that go on", j.take(), []string{refused})

	n.renewed()
	sameLines(t, "renewal at last", j.take(), []string{"book perso: session renewed"})

	// A wait that ends after the renewal writes nothing.
	wait()
	sameLines(t, "late wait", j.take(), nil)
}

func TestRefusedToken(t *testing.T) {
	for line, want := range map[string]bool{
		// The two lines of the Proton client for one refusal, as seen in a
		// real journal.
		"401 GET https://mail.proton.me/api/contacts/v4?Page=0&PageSize=150: Invalid access token (Code=401, Status=401), Attempt 1": true,
		"401 GET https://mail.proton.me/api/contacts/v4?Page=0&PageSize=150: Invalid access token (Code=401, Status=401)":            true,
		// The renewal itself refused: kept.
		"401 POST https://mail.proton.me/api/auth/v4/refresh: Invalid refresh token (Code=10013, Status=401)": false,
		// Other errors: kept.
		"422 PUT https://mail.proton.me/api/contacts/v4/x: Invalid email (Code=2050, Status=422)": false,
		"Get \"https://mail.proton.me/api/core/v4/users\": dial tcp: i/o timeout, Attempt 1":      false,
	} {
		if got := refusedToken(line); got != want {
			t.Errorf("refusedToken(%q) = %v, want %v", line, got, want)
		}
	}
}

// fakeProton refuses the access token "old", renews the session and then
// answers with the new token.
func fakeProton(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/auth/v4/refresh":
			fmt.Fprint(w, `{"Code":1000,"UID":"uid","AccessToken":"new","RefreshToken":"ref2","Scope":"full"}`)
		case r.Header.Get("Authorization") != "Bearer new":
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"Code":401,"Error":"Invalid access token"}`)
		case r.URL.Path == "/core/v4/users":
			fmt.Fprint(w, `{"Code":1000,"User":{"ID":"u1","Name":"user1","Email":"user1@example.com"}}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// TestRefusalReachesTheBook goes through the real Proton client: a refused
// token, renewed at once, gives the book's one line, and none of the
// client's own.
func TestRefusalReachesTheBook(t *testing.T) {
	srv := fakeProton(t)
	var j journal
	e := &Engine{Logf: j.logf}

	m := proton.New(
		proton.WithHostURL(srv.URL),
		proton.WithTransport(refusalTransport{next: http.DefaultTransport}),
		proton.WithLogger(apiLogger{e}),
		proton.WithRetryCount(0),
	)
	defer m.Close()

	c := m.NewClient("uid", "old", "ref")
	defer c.Close()
	notes := newAuthNotes("perso", e.logf)
	// The refusal reached the notes when they start waiting for the
	// renewal.
	waited := false
	notes.after = func(time.Duration, func()) func() bool {
		waited = true
		return func() bool { return true }
	}
	markRequests(c, notes)
	c.AddAuthHandler(func(proton.Auth) { notes.renewed() })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	user, err := c.GetUser(ctx)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if user.Email != "user1@example.com" {
		t.Fatalf("user %+v", user)
	}
	sameLines(t, "journal", j.take(), []string{"book perso: session renewed"})
	if !waited {
		t.Error("the refusal did not reach the book's notes")
	}
}

// TestUnmarkedClientIsNotCounted: a client that is not a book's, as when
// signing in, leaves the notes alone.
func TestUnmarkedClientIsNotCounted(t *testing.T) {
	srv := fakeProton(t)
	var j journal
	notes := newAuthNotes("perso", j.logf)

	m := proton.New(
		proton.WithHostURL(srv.URL),
		proton.WithTransport(refusalTransport{next: http.DefaultTransport}),
		proton.WithRetryCount(0),
	)
	defer m.Close()

	marked := m.NewClient("uid", "new", "ref")
	defer marked.Close()
	markRequests(marked, notes)

	other := m.NewClient("uid", "old", "ref")
	defer other.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := other.GetUser(ctx); err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	sameLines(t, "journal", j.take(), nil)
}
