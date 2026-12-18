package engine

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// newTestEngine builds an engine on temporary folders and an in-memory
// secret store, with the given books already in the settings.
func newTestEngine(t *testing.T, books ...BookConfig) *Engine {
	t.Helper()
	dir := t.TempDir()
	e := &Engine{
		ConfigPath: filepath.Join(dir, "config", "config.json"),
		Secrets:    &Secrets{Store: NewMemoryStore()},
		Trash:      &FileTrash{Dir: filepath.Join(dir, "trash")},
		Index:      &FileIndexStore{Dir: filepath.Join(dir, "cache")},
	}
	cfg := &Config{Listen: DefaultListen, Books: books}
	if err := cfg.Save(e.ConfigPath); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestSetWritable(t *testing.T) {
	e := newTestEngine(t, BookConfig{Slug: "home", Name: "Proton Home"})

	if err := e.SetWritable("home", true); err != nil {
		t.Fatal(err)
	}
	cfg, _ := e.Config()
	if b, _ := cfg.Book("home"); !b.Writable {
		t.Fatal("writing not turned on")
	}

	var nb *NoBookError
	if err := e.SetWritable("nobody", true); !errors.As(err, &nb) || nb.Slug != "nobody" {
		t.Fatalf("unknown book: %v", err)
	}
}

func TestTrashKeepDaysThroughTheEngine(t *testing.T) {
	e := newTestEngine(t)
	if err := e.SetTrashKeepDays(30); err != nil {
		t.Fatal(err)
	}
	cfg, _ := e.Config()
	if cfg.TrashKeepDays() != 30 {
		t.Fatalf("kept %d days", cfg.TrashKeepDays())
	}
	if err := e.SetTrashKeepDays(-1); err == nil {
		t.Fatal("negative delay accepted")
	}
}

func TestTrashRemoveByID(t *testing.T) {
	e := newTestEngine(t, BookConfig{Slug: "home"})
	now := time.Now()
	for _, n := range []string{"Ann", "Bob", "Cy"} {
		if _, err := e.Trash.Save("home", trashCard(n), now); err != nil {
			t.Fatal(err)
		}
	}
	items, err := e.TrashList("home")
	if err != nil || len(items) != 3 {
		t.Fatalf("%d items, %v", len(items), err)
	}

	removed, err := e.TrashRemove("home", []string{items[0].ID, items[2].ID})
	if err != nil || len(removed) != 2 {
		t.Fatalf("%d removed, %v", len(removed), err)
	}
	left, _ := e.TrashList("home")
	if len(left) != 1 || left[0].ID != items[1].ID {
		t.Fatalf("left: %+v", left)
	}
}

// A request can only name a copy of the book's trash: a path, or a name
// that is not in the trash, removes nothing at all.
func TestTrashRemoveRefusesPaths(t *testing.T) {
	e := newTestEngine(t, BookConfig{Slug: "home"})
	if _, err := e.Trash.Save("home", trashCard("Ann"), time.Now()); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(filepath.Dir(e.ConfigPath), "keep.txt")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	items, _ := e.TrashList("home")

	for _, bad := range [][]string{
		{outside},
		{"../config/keep.txt"},
		{items[0].ID, "missing.vcf"},
		{""},
	} {
		if removed, err := e.TrashRemove("home", bad); err == nil || len(removed) != 0 {
			t.Errorf("%q: removed %d, err %v", bad, len(removed), err)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("a file outside the trash was touched")
	}
	if left, _ := e.TrashList("home"); len(left) != 1 {
		t.Fatal("a refused request removed a copy")
	}
}

func TestTrashOfAnUnknownBookIsRefused(t *testing.T) {
	e := newTestEngine(t)
	var nb *NoBookError
	if _, err := e.TrashList("nobody"); !errors.As(err, &nb) {
		t.Fatalf("list: %v", err)
	}
	if _, err := e.TrashEmpty("nobody", 0); !errors.As(err, &nb) {
		t.Fatalf("empty: %v", err)
	}
}

// The daily purge reads the delay at each run, so that a delay changed
// while the service runs is honoured without a restart.
func TestPurgeTrashFollowsTheCurrentDelay(t *testing.T) {
	e := newTestEngine(t, BookConfig{Slug: "home"})
	old := time.Now().Add(-40 * 24 * time.Hour)
	if _, err := e.Trash.Save("home", trashCard("Old"), old); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Trash.Save("home", trashCard("New"), time.Now()); err != nil {
		t.Fatal(err)
	}

	e.PurgeTrash() // 90 days by default: nothing goes
	if items, _ := e.TrashList("home"); len(items) != 2 {
		t.Fatalf("%d left after the default purge", len(items))
	}

	if err := e.SetTrashKeepDays(30); err != nil {
		t.Fatal(err)
	}
	e.PurgeTrash()
	items, _ := e.TrashList("home")
	if len(items) != 1 || items[0].Name != "New" {
		t.Fatalf("left: %+v", items)
	}
}

// Signing out of a book without a stored session contacts no one and
// still removes the book and its index cache.
func TestLogoutWithoutSession(t *testing.T) {
	e := newTestEngine(t, BookConfig{Slug: "home"}, BookConfig{Slug: "work"})
	if err := e.Index.Save("home", nil); err != nil {
		t.Fatal(err)
	}

	res, err := e.Logout(context.Background(), "home")
	if err != nil {
		t.Fatal(err)
	}
	if res.HadSession || res.ProtonErr != nil || res.IndexErr != nil {
		t.Fatalf("%+v", res)
	}
	cfg, _ := e.Config()
	if _, ok := cfg.Book("home"); ok {
		t.Fatal("book kept")
	}
	if _, ok := cfg.Book("work"); !ok {
		t.Fatal("the other book was removed")
	}
	if _, err := os.Stat(filepath.Join(e.Index.Dir, "index-home.json")); !os.IsNotExist(err) {
		t.Fatal("index cache kept")
	}
}

func TestLoginRefusesABadBookName(t *testing.T) {
	e := newTestEngine(t)
	if _, err := e.BeginLogin(context.Background(), "Bad Name", ""); err == nil {
		t.Fatal("bad name accepted")
	}
}

func TestServeWithoutBooksStopsAtOnce(t *testing.T) {
	e := newTestEngine(t)
	if err := e.Serve(context.Background()); err == nil {
		t.Fatal("served nothing without complaint")
	}
}
