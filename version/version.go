// Package version identifies the program: its number, the commit it was
// built from, and a fingerprint of the executable file.
//
// The number follows MAJOR.MINOR.PATCH and changes with each published
// version. The commit, its date and whether uncommitted files went into
// the build are written into the program by Go itself. The fingerprint
// tells apart two builds of the same commit, as happens while working.
package version

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

// Number is the version of the program.
const Number = "0.1.0"

// Build describes how the program was built.
type Build struct {
	Revision string // the commit, shortened; empty when unknown
	Date     string // the local date of the commit, as YYYY-MM-DD
	Modified bool   // uncommitted files went into the build
}

// ReadBuild returns what Go wrote into the program at build time.
func ReadBuild() Build {
	var b Build
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return b
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			b.Revision = s.Value
			if len(b.Revision) > 7 {
				b.Revision = b.Revision[:7]
			}
		case "vcs.time":
			// Go writes the time in UTC; the date is shown in local
			// time, the day the commit was made here.
			if t, err := time.Parse(time.RFC3339, s.Value); err == nil {
				b.Date = t.Local().Format("2006-01-02")
			}
		case "vcs.modified":
			b.Modified = s.Value == "true"
		}
	}
	return b
}

var (
	fpOnce sync.Once
	fp     string
)

// Fingerprint returns the first 8 hexadecimal digits of the SHA-256 of
// the running executable; empty when it cannot be read.
func Fingerprint() string {
	fpOnce.Do(func() {
		self, err := os.Executable()
		if err != nil {
			return
		}
		fp = FileFingerprint(self)
	})
	return fp
}

// FileFingerprint returns the first 8 hexadecimal digits of the SHA-256
// of a file; empty when it cannot be read.
func FileFingerprint(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))[:8]
}

// String describes the running program, such as
// "0.1.0 (3d505df, 2026-12-18, modified) · 3f8bbe37".
func String() string {
	return Describe(ReadBuild(), Fingerprint())
}

// Describe words a build and a fingerprint.
func Describe(b Build, fingerprint string) string {
	var parts []string
	if b.Revision != "" {
		parts = append(parts, b.Revision)
	}
	if b.Date != "" {
		parts = append(parts, b.Date)
	}
	if b.Modified {
		parts = append(parts, i18n.T("modified"))
	}
	s := Number
	if len(parts) > 0 {
		s += " (" + strings.Join(parts, ", ") + ")"
	}
	if fingerprint != "" {
		s += " · " + fingerprint
	}
	return s
}
