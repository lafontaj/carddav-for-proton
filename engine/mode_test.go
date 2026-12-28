package engine

import (
	"os"
	"runtime"
	"testing"
)

// wantMode checks the permission bits of a file or folder where the
// system has them. Windows has none: there the user's profile, which
// holds the settings, the index and the trash, is open only to its
// owner, the system and the administrators.
func wantMode(t *testing.T, what string, info os.FileInfo, want os.FileMode) {
	t.Helper()
	if runtime.GOOS == "windows" {
		return
	}
	if got := info.Mode().Perm(); got != want {
		t.Errorf("%s mode = %v, want %#o", what, got, want)
	}
}
