package main

import (
	"net"
	"os"
	"path/filepath"
	"testing"
)

// The socket lives in a short folder: a Unix socket path is limited to
// about a hundred characters.
func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "cdp")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestControlSocketIsPrivate(t *testing.T) {
	path := filepath.Join(socketDir(t), "run", "control.sock")
	ln, err := listenControl(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	for p, want := range map[string]os.FileMode{filepath.Dir(path): 0o700, path: 0o600} {
		info, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s: mode %o, want %o", p, got, want)
		}
	}
}

func TestSecondServiceIsRefused(t *testing.T) {
	path := filepath.Join(socketDir(t), "control.sock")
	ln, err := listenControl(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()

	if l2, err := listenControl(path); err == nil {
		l2.Close()
		t.Fatal("a second service took the socket")
	}
}

// A socket left by a service that stopped abruptly is replaced.
func TestStaleSocketIsReplaced(t *testing.T) {
	path := filepath.Join(socketDir(t), "control.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	ln.Close()
	if _, err := os.Lstat(path); err != nil {
		t.Fatal("the test needs a stale socket")
	}

	ln2, err := listenControl(path)
	if err != nil {
		t.Fatal(err)
	}
	ln2.Close()
}

func TestOpenFolderIsRefused(t *testing.T) {
	dir := filepath.Join(socketDir(t), "open")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if ln, err := listenControl(filepath.Join(dir, "control.sock")); err == nil {
		ln.Close()
		t.Fatal("a folder others can open was accepted")
	}
}
