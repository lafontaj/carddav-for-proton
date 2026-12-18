package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lafontaj/carddav-for-proton/service"
)

func TestMissingSettingsGiveDefaults(t *testing.T) {
	cfg, err := LoadConfig(filepath.Join(t.TempDir(), "none.json"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != DefaultListen || len(cfg.Books) != 0 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
}

func TestSettingsRoundTripAndPermissions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.json")

	cfg := &Config{Listen: "127.0.0.1:1086"}
	cfg.SetBook(BookConfig{Slug: "personal", Name: "Proton Personal"})
	cfg.SetBook(BookConfig{Slug: "family", Name: "Proton Family"})
	cfg.SetBook(BookConfig{Slug: "personal", Name: "Renamed"})
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("settings mode = %v, want 0600", info.Mode().Perm())
	}

	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Listen != "127.0.0.1:1086" || len(got.Books) != 2 {
		t.Fatalf("unexpected settings: %+v", got)
	}
	if b, _ := got.Book("personal"); b.Name != "Renamed" {
		t.Errorf("rename lost: %+v", b)
	}

	got.RemoveBook("personal")
	if _, ok := got.Book("personal"); ok || len(got.Books) != 1 {
		t.Errorf("remove failed: %+v", got.Books)
	}
}

func TestOnlyLoopbackAddressesAreAccepted(t *testing.T) {
	good := []string{"127.0.0.1:1085", "[::1]:1085", "127.0.0.2:9000"}
	bad := []string{"0.0.0.0:1085", "192.168.1.10:1085", ":1085", "localhost:1085", "127.0.0.1", "example.com:80"}

	for _, a := range good {
		if err := CheckLoopback(a); err != nil {
			t.Errorf("%s refused: %v", a, err)
		}
	}
	for _, a := range bad {
		if err := CheckLoopback(a); err == nil {
			t.Errorf("%s accepted", a)
		}
	}
}

func TestSlugs(t *testing.T) {
	for _, s := range []string{"personal", "home", "family-2", "a"} {
		if !ValidSlug(s) {
			t.Errorf("%q refused", s)
		}
	}
	for _, s := range []string{"", "Home", "-x", "a/b", "a.b", "a b", "abcdefghijklmnopqrstuvwxyz0123456789"} {
		if ValidSlug(s) {
			t.Errorf("%q accepted", s)
		}
	}
}

func TestInvalidSettingsFileIsRefused(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	for _, content := range []string{
		`{"listen":"0.0.0.0:1085","books":[]}`,
		`{"books":[{"slug":"Bad Slug","name":"x"}]}`,
		`{"books":[{"slug":"a","name":"x"},{"slug":"a","name":"y"}]}`,
		`not json`,
	} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil {
			t.Errorf("accepted: %s", content)
		}
	}
}

func TestSessionsAndLocalPassword(t *testing.T) {
	s := &Secrets{Store: NewMemoryStore()}

	if _, err := s.Session("personal"); !errors.Is(err, ErrNoSecret) {
		t.Fatalf("err = %v, want ErrNoSecret", err)
	}

	orig := &StoredSession{UID: "u1", AccessToken: "a1", RefreshToken: "r1", KeyPassword: []byte("kp")}
	if err := s.SaveSession("personal", orig); err != nil {
		t.Fatal(err)
	}
	if err := s.UpdateTokens("personal", "u2", "a2", "r2"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Session("personal")
	if err != nil {
		t.Fatal(err)
	}
	if got.UID != "u2" || got.AccessToken != "a2" || got.RefreshToken != "r2" || string(got.KeyPassword) != "kp" {
		t.Fatalf("tokens not renewed, or key password lost: %+v", got)
	}

	p1, err := s.LocalPassword()
	if err != nil {
		t.Fatal(err)
	}
	p2, err := s.LocalPassword()
	if err != nil {
		t.Fatal(err)
	}
	if p1 == "" || p1 != p2 || len(p1) < 20 {
		t.Fatalf("local password not stable or too short: %q %q", p1, p2)
	}

	if err := s.DeleteSession("personal"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Session("personal"); !errors.Is(err, ErrNoSecret) {
		t.Fatalf("session still there after delete: %v", err)
	}
	if err := s.UpdateTokens("personal", "u", "a", "r"); err == nil {
		t.Fatal("tokens updated for a session that does not exist")
	}
}

func TestIndexStoreRoundTrip(t *testing.T) {
	s := &FileIndexStore{Dir: filepath.Join(t.TempDir(), "cache")}

	got, err := s.Load("personal")
	if err != nil || got != nil {
		t.Fatalf("missing index: %v, %v", got, err)
	}

	want := map[string]service.IndexEntry{"id-1": {ETag: "1-10", UID: "uid-1"}}
	if err := s.Save("personal", want); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(s.path("personal"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("index mode = %v, want 0600", info.Mode().Perm())
	}

	got, err = s.Load("personal")
	if err != nil || got["id-1"] != want["id-1"] {
		t.Fatalf("reloaded %v, %v", got, err)
	}

	if err := s.Remove("personal"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove("personal"); err != nil {
		t.Fatalf("second remove: %v", err)
	}
}

func TestBackendNotesAreWorded(t *testing.T) {
	const ready = "book %s: %d contacts ready in %s (index %s, %d read from Proton in all, %d for the index)"
	if got := translateBackendNote(ready, "home", 1, "1s", "0.5s", int64(1), int64(1)); !strings.HasPrefix(got, "book home: 1 contact ready in 1s") {
		t.Errorf("singular: %q", got)
	}
	if got := translateBackendNote(ready, "home", 204, "9s", "4s", int64(204), int64(204)); !strings.HasPrefix(got, "book home: 204 contacts ready in 9s") {
		t.Errorf("plural: %q", got)
	}
	// A note with a missing argument must still be printed, not crash.
	// The format goes through a variable so that go vet lets the test
	// make this mistake on purpose.
	format := ready
	if got := translateBackendNote(format, "home"); got == "" {
		t.Error("malformed note lost")
	}
	if got := translateBackendNote("unlisted %s", "x"); got != "unlisted x" {
		t.Errorf("unlisted format: %q", got)
	}
}

func TestWritableIsOffByDefaultAndSurvivesARename(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	cfg := &Config{Listen: DefaultListen}
	cfg.SetBook(BookConfig{Slug: "personal", Name: "A"})

	if b, _ := cfg.Book("personal"); b.Writable {
		t.Fatal("a new book is writable")
	}
	if !cfg.SetWritable("personal", true) {
		t.Fatal("SetWritable did not find the book")
	}
	if cfg.SetWritable("missing", true) {
		t.Error("SetWritable invented a book")
	}

	// Signing in again renames the book; it must not reset writing.
	cfg.SetBook(BookConfig{Slug: "personal", Name: "B"})
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := got.Book("personal"); !b.Writable || b.Name != "B" {
		t.Errorf("after rename: %+v", b)
	}
}
