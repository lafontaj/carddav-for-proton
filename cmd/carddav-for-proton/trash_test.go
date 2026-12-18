package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-vcard"
)

func trashCard(name string) vcard.Card {
	c := vcard.Card{}
	c.SetValue(vcard.FieldVersion, "4.0")
	c.SetValue(vcard.FieldFormattedName, name)
	c.SetValue(vcard.FieldUID, "uid-"+name)
	c.AddValue(vcard.FieldTelephone, "+1 555 0100")
	return c
}

func TestTrashKeepsAReadableCopy(t *testing.T) {
	tr := &FileTrash{Dir: filepath.Join(t.TempDir(), "trash")}
	at := time.Date(2026, 12, 18, 13, 11, 5, 0, time.Local)

	path, err := tr.Save("personal", trashCard("Ada Example / Test"), at)
	if err != nil {
		t.Fatal(err)
	}
	if base := filepath.Base(path); base != "2026-12-18_131105_Ada-Example-Test.vcf" {
		t.Errorf("file name %q", base)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("copy mode %v, want 0600", info.Mode().Perm())
	}
	dirInfo, _ := os.Stat(filepath.Dir(path))
	if dirInfo.Mode().Perm() != 0o700 {
		t.Errorf("trash folder mode %v, want 0700", dirInfo.Mode().Perm())
	}

	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "TEL:+1 555 0100") || !strings.Contains(string(data), "UID:uid-Ada Example / Test") {
		t.Errorf("copy is incomplete: %s", data)
	}
}

func TestTrashNeverOverwritesACopy(t *testing.T) {
	tr := &FileTrash{Dir: t.TempDir()}
	at := time.Now()
	p1, err := tr.Save("b", trashCard("Same"), at)
	if err != nil {
		t.Fatal(err)
	}
	p2, err := tr.Save("b", trashCard("Same"), at)
	if err != nil {
		t.Fatal(err)
	}
	if p1 == p2 {
		t.Fatal("second copy overwrote the first")
	}
	items, _ := tr.List("b")
	if len(items) != 2 {
		t.Errorf("%d copies listed, want 2", len(items))
	}
}

func TestTrashListAndPurge(t *testing.T) {
	tr := &FileTrash{Dir: t.TempDir()}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.Local)

	for _, c := range []struct {
		name string
		age  time.Duration
	}{{"Old", 100 * 24 * time.Hour}, {"Middle", 30 * 24 * time.Hour}, {"Recent", time.Hour}} {
		if _, err := tr.Save("b", trashCard(c.name), now.Add(-c.age)); err != nil {
			t.Fatal(err)
		}
	}

	items, err := tr.List("b")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 3 || items[0].Name != "Old" || items[2].Name != "Recent" {
		t.Fatalf("list: %+v", items)
	}

	n, err := tr.Purge("b", 90*24*time.Hour, now)
	if err != nil || n != 1 {
		t.Fatalf("purge older than 90 days removed %d (%v), want 1", n, err)
	}
	n, err = tr.Purge("b", 7*24*time.Hour, now)
	if err != nil || n != 1 {
		t.Fatalf("purge older than 7 days removed %d (%v), want 1", n, err)
	}
	items, _ = tr.List("b")
	if len(items) != 1 || items[0].Name != "Recent" {
		t.Fatalf("left: %+v", items)
	}

	n, err = tr.Purge("b", 0, now)
	if err != nil || n != 1 {
		t.Fatalf("empty removed %d (%v), want 1", n, err)
	}
	if items, _ := tr.List("b"); len(items) != 0 {
		t.Errorf("trash not empty: %+v", items)
	}
}

func TestEmptyTrashOfAnUnknownBook(t *testing.T) {
	tr := &FileTrash{Dir: t.TempDir()}
	items, err := tr.List("none")
	if err != nil || len(items) != 0 {
		t.Fatalf("%v %v", items, err)
	}
}

func TestTrashDaysSetting(t *testing.T) {
	c := &Config{}
	if c.TrashKeepDays() != DefaultTrashDays {
		t.Errorf("default %d", c.TrashKeepDays())
	}
	c.SetTrashKeepDays(0)
	if c.TrashKeepDays() != 0 {
		t.Errorf("0 (never) not kept: %d", c.TrashKeepDays())
	}
	c.SetTrashKeepDays(30)
	if c.TrashKeepDays() != 30 {
		t.Errorf("30 not kept: %d", c.TrashKeepDays())
	}
}

func TestParseSelection(t *testing.T) {
	got, err := parseSelection([]string{"3", "1", "3"}, 4)
	if err != nil || len(got) != 2 || got[0] != 1 || got[1] != 3 {
		t.Fatalf("%v %v", got, err)
	}
	for _, bad := range [][]string{{"0"}, {"5"}, {"x"}, {}} {
		if _, err := parseSelection(bad, 4); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
