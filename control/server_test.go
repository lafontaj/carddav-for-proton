package control

import (
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-vcard"

	"github.com/lafontaj/carddav-for-proton/engine"
	"github.com/lafontaj/carddav-for-proton/version"
)

type fixture struct {
	e      *engine.Engine
	server *Server
	client *Client
	log    *LogBuffer
}

// newFixture serves the control requests on a real Unix socket, with an
// engine on temporary folders and no Proton account.
func newFixture(t *testing.T, books ...engine.BookConfig) *fixture {
	t.Helper()
	dir := t.TempDir()
	e := &engine.Engine{
		ConfigPath: filepath.Join(dir, "config.json"),
		Secrets:    &engine.Secrets{Store: engine.NewMemoryStore()},
		Trash:      &engine.FileTrash{Dir: filepath.Join(dir, "trash")},
		Index:      &engine.FileIndexStore{Dir: filepath.Join(dir, "cache")},
	}
	cfg := &engine.Config{Listen: engine.DefaultListen, Books: books}
	if err := cfg.Save(e.ConfigPath); err != nil {
		t.Fatal(err)
	}

	sockDir, err := os.MkdirTemp("", "cdp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(sockDir) })
	sock := filepath.Join(sockDir, "c.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}

	f := &fixture{e: e, log: NewLogBuffer(3)}
	f.server = NewServer(e, f.log)
	srv := &http.Server{Handler: f.server.Handler()}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { srv.Close() })
	f.client = NewClient(UnixDialer(sock))
	return f
}

func card(name string) vcard.Card {
	c := vcard.Card{}
	c.SetValue(vcard.FieldVersion, "4.0")
	c.SetValue(vcard.FieldFormattedName, name)
	return c
}

func TestStatusListsTheBooks(t *testing.T) {
	f := newFixture(t, engine.BookConfig{Slug: "home", Name: "Proton Home", Writable: true, Account: "user1@example.com"})
	st, err := f.client.Status(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// No service runs in this test: the book is still pending, and its
	// account comes from the settings.
	if b := st.Books[0]; b.State != engine.BookPending || b.Account != "user1@example.com" {
		t.Fatalf("%+v", b)
	}
	if st.Version != version.String() || st.TrashDays != engine.DefaultTrashDays || st.Started.IsZero() {
		t.Fatalf("%+v", st)
	}
	if len(st.Books) != 1 || st.Books[0].Slug != "home" || !st.Books[0].Writable {
		t.Fatalf("books: %+v", st.Books)
	}
}

func TestNoServiceIsReported(t *testing.T) {
	c := NewClient(UnixDialer(filepath.Join(t.TempDir(), "none.sock")))
	if _, err := c.Status(context.Background()); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("got %v", err)
	}
}

func TestWritable(t *testing.T) {
	f := newFixture(t, engine.BookConfig{Slug: "home"})
	ctx := context.Background()
	if err := f.client.SetWritable(ctx, "home", true); err != nil {
		t.Fatal(err)
	}
	st, _ := f.client.Status(ctx)
	if !st.Books[0].Writable {
		t.Fatal("not writable")
	}

	err := f.client.SetWritable(ctx, "nobody", true)
	var re *RequestError
	if !errors.As(err, &re) || re.Status != http.StatusNotFound || !strings.Contains(re.Message, "nobody") {
		t.Fatalf("unknown book: %v", err)
	}
}

func TestThunderbirdSettings(t *testing.T) {
	f := newFixture(t, engine.BookConfig{Slug: "home"})
	tb, err := f.client.Thunderbird(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want, _ := f.e.LocalPassword()
	if tb.User != engine.LocalUser || tb.Location != "http://127.0.0.1:1085/" || tb.Password != want || want == "" {
		t.Fatalf("%+v", tb)
	}
}

func TestTrashThroughTheChannel(t *testing.T) {
	f := newFixture(t, engine.BookConfig{Slug: "home"})
	ctx := context.Background()
	old := time.Now().Add(-10 * 24 * time.Hour)
	for i, n := range []string{"Ann", "Bob", "Cy"} {
		at := time.Now()
		if i == 0 {
			at = old
		}
		if _, err := f.e.Trash.Save("home", card(n), at); err != nil {
			t.Fatal(err)
		}
	}

	page, err := f.client.Trash(ctx, "home")
	if err != nil || len(page.Items) != 3 || page.Folder == "" {
		t.Fatalf("%+v %v", page, err)
	}

	removed, err := f.client.TrashRemove(ctx, "home", []string{page.Items[2].ID})
	if err != nil || len(removed) != 1 || removed[0].Name != "Cy" {
		t.Fatalf("%+v %v", removed, err)
	}
	if _, err := f.client.TrashRemove(ctx, "home", []string{"../config.json"}); err == nil {
		t.Fatal("a path was accepted")
	}
	if _, err := os.Stat(f.e.ConfigPath); err != nil {
		t.Fatal("the settings file was touched")
	}

	n, err := f.client.TrashEmpty(ctx, "home", 5)
	if err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if err := f.client.SetTrashKeepDays(ctx, 30); err != nil {
		t.Fatal(err)
	}
	if st, _ := f.client.Status(ctx); st.TrashDays != 30 {
		t.Fatalf("delay %d", st.TrashDays)
	}
	if err := f.client.SetTrashKeepDays(ctx, -1); err == nil {
		t.Fatal("negative delay accepted")
	}
}

func TestLogKeepsTheLastLines(t *testing.T) {
	f := newFixture(t)
	for i := 1; i <= 5; i++ {
		f.log.Printf("note %d", i)
	}
	lines, err := f.client.Log(context.Background(), 0)
	if err != nil || len(lines) != 3 || lines[0].Text != "note 3" {
		t.Fatalf("%+v %v", lines, err)
	}
	more, _ := f.client.Log(context.Background(), lines[1].Seq)
	if len(more) != 1 || more[0].Text != "note 5" {
		t.Fatalf("%+v", more)
	}
}

func TestLogoutWithoutSession(t *testing.T) {
	f := newFixture(t, engine.BookConfig{Slug: "home"})
	res, err := f.client.Logout(context.Background(), "home")
	if err != nil || res.HadSession {
		t.Fatalf("%+v %v", res, err)
	}
	if st, _ := f.client.Status(context.Background()); len(st.Books) != 0 {
		t.Fatal("book kept")
	}
}

// fakeLogin stands for Proton's sign-in page.
type fakeLogin struct {
	approve chan error
}

func (p *fakeLogin) SignInURL() string { return "https://example.invalid/sign-in" }
func (p *fakeLogin) Finish(ctx context.Context) (*engine.LoginResult, error) {
	select {
	case err := <-p.approve:
		if err != nil {
			return nil, err
		}
		return &engine.LoginResult{Slug: "home", Name: "Proton Home", Account: "user1@example.com", Contacts: 204}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *fixture) fakeSignIn() *fakeLogin {
	p := &fakeLogin{approve: make(chan error, 1)}
	f.server.begin = func(context.Context, string, string) (pendingLogin, error) { return p, nil }
	return p
}

func waitState(t *testing.T, c *Client, id, want string) *LoginStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st, err := c.Login(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if st.State == want {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("sign-in never reached %q", want)
	return nil
}

func TestLoginIsFollowedToTheEnd(t *testing.T) {
	f := newFixture(t)
	p := f.fakeSignIn()
	ctx := context.Background()

	st, err := f.client.StartLogin(ctx, "home", "Proton Home")
	if err != nil || st.State != LoginWaiting || st.URL == "" || st.ID == "" {
		t.Fatalf("%+v %v", st, err)
	}
	p.approve <- nil
	done := waitState(t, f.client, st.ID, LoginDone)
	if done.Contacts != 204 || done.Name != "Proton Home" || done.Account != "user1@example.com" {
		t.Fatalf("%+v", done)
	}
}

func TestFailedLoginIsReported(t *testing.T) {
	f := newFixture(t)
	p := f.fakeSignIn()
	st, err := f.client.StartLogin(context.Background(), "home", "")
	if err != nil {
		t.Fatal(err)
	}
	p.approve <- errors.New("contacts unreadable")
	failed := waitState(t, f.client, st.ID, LoginFailed)
	if !strings.Contains(failed.Error, "contacts unreadable") {
		t.Fatalf("%+v", failed)
	}
}

func TestLoginCanBeCancelled(t *testing.T) {
	f := newFixture(t)
	f.fakeSignIn()
	ctx := context.Background()
	st, err := f.client.StartLogin(ctx, "home", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := f.client.CancelLogin(ctx, st.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, f.client, st.ID, LoginCancelled)
	if _, err := f.client.Login(ctx, "unknown"); err == nil {
		t.Fatal("unknown sign-in answered")
	}
}

// A bad book name is refused before Proton is contacted.
func TestLoginRefusesABadBookName(t *testing.T) {
	f := newFixture(t)
	_, err := f.client.StartLogin(context.Background(), "Bad Name", "")
	var re *RequestError
	if !errors.As(err, &re) || re.Status != http.StatusBadRequest {
		t.Fatalf("got %v", err)
	}
}

func TestUnknownFieldsAreRefused(t *testing.T) {
	f := newFixture(t, engine.BookConfig{Slug: "home"})
	err := f.client.do(context.Background(), http.MethodPost, "/v1/books/home/writable", map[string]any{"on": true, "all": true}, nil)
	var re *RequestError
	if !errors.As(err, &re) || re.Status != http.StatusBadRequest {
		t.Fatalf("got %v", err)
	}
}

func TestChangePasswordThroughTheChannel(t *testing.T) {
	f := newFixture(t, engine.BookConfig{Slug: "home"})
	ctx := context.Background()
	before, err := f.client.Thunderbird(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.client.ChangePassword(ctx); err != nil {
		t.Fatal(err)
	}
	after, _ := f.client.Thunderbird(ctx)
	if after.Password == before.Password || after.Password == "" {
		t.Fatal("password not changed")
	}
}

func TestStopWhereTheWindowMayStopTheService(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	// Without a way to stop, as under systemd, the request is refused.
	err := f.client.Stop(ctx)
	var re *RequestError
	if !errors.As(err, &re) || re.Status != http.StatusNotImplemented {
		t.Fatalf("stop without OnStop: %v", err)
	}

	stopped := make(chan struct{})
	f.server.OnStop(func() { close(stopped) })
	if err := f.client.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("the service was not told to stop")
	}
}
