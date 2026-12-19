package version

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDescribe(t *testing.T) {
	got := Describe(Build{Revision: "3d505df", Date: "2026-12-18", Modified: true}, "3f8bbe37")
	if got != Number+" (3d505df, 2026-12-18, modified) · 3f8bbe37" {
		t.Fatalf("got %q", got)
	}
	if got := Describe(Build{}, ""); got != Number {
		t.Fatalf("got %q", got)
	}
}

func TestFileFingerprint(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("abc"), 0o600); err != nil {
		t.Fatal(err)
	}
	// SHA-256 of "abc" starts with ba7816bf.
	if got := FileFingerprint(p); got != "ba7816bf" {
		t.Fatalf("got %q", got)
	}
	if FileFingerprint(filepath.Join(t.TempDir(), "missing")) != "" {
		t.Fatal("a missing file has a fingerprint")
	}
	if Fingerprint() == "" {
		t.Fatal("the running program has no fingerprint")
	}
}
