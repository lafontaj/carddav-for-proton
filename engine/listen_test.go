package engine

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"
)

// busyPort occupies a loopback port for the test and returns it.
func busyPort(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	return ln.Addr().String()
}

func TestFreeListenSkipsABusyPort(t *testing.T) {
	busy := busyPort(t)
	got, err := FreeListen(busy)
	if err != nil {
		t.Fatal(err)
	}
	if got == busy {
		t.Fatalf("got the busy address %s", got)
	}
	_, t1, _ := net.SplitHostPort(busy)
	_, t2, _ := net.SplitHostPort(got)
	p1, _ := strconv.Atoi(t1)
	p2, _ := strconv.Atoi(t2)
	if p2 <= p1 {
		t.Fatalf("%s is not above %s", got, busy)
	}
}

func TestSettingsAreCreatedTheFirstTime(t *testing.T) {
	e := &Engine{ConfigPath: filepath.Join(t.TempDir(), "c", "config.json")}
	cfg, err := e.ensureConfig()
	if err != nil {
		t.Fatal(err)
	}
	if CheckLoopback(cfg.Listen) != nil {
		t.Fatalf("listen %q", cfg.Listen)
	}
	again, err := e.Config()
	if err != nil || again.Listen != cfg.Listen {
		t.Fatalf("%v %v", again, err)
	}
}

func TestSetListen(t *testing.T) {
	e := newTestEngine(t)
	busy := busyPort(t)
	if err := e.SetListen(busy); err == nil {
		t.Fatal("a busy port was accepted")
	}
	if err := e.SetListen("0.0.0.0:1086"); err == nil {
		t.Fatal("an address reachable from other machines was accepted")
	}
	free, err := FreeListen("127.0.0.1:41086")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.SetListen(free); err != nil {
		t.Fatal(err)
	}
	cfg, _ := e.Config()
	if cfg.Listen != free {
		t.Fatalf("listen %q", cfg.Listen)
	}
}

// lockedStore refuses to answer until unlocked.
type lockedStore struct {
	*MemoryStore
	mu     sync.Mutex
	locked bool
}

func (s *lockedStore) Get(key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked {
		return "", errors.New("keyring locked")
	}
	return s.MemoryStore.Get(key)
}

func (s *lockedStore) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked {
		return errors.New("keyring locked")
	}
	return s.MemoryStore.Set(key, value)
}

func (s *lockedStore) unlock() {
	s.mu.Lock()
	s.locked = false
	s.mu.Unlock()
}

func TestServiceWaitsForTheKeyring(t *testing.T) {
	store := &lockedStore{MemoryStore: NewMemoryStore(), locked: true}
	e := newTestEngine(t)
	e.Secrets = &Secrets{Store: store}
	e.KeyringEvery = 20 * time.Millisecond
	cfg, _ := e.Config()
	cfg.Listen = "127.0.0.1:0"
	if err := cfg.Save(e.ConfigPath); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- e.Serve(ctx) }()

	time.Sleep(100 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatalf("the service stopped instead of waiting: %v", err)
	default:
	}
	if e.currentPassword() != "" {
		t.Fatal("a password was read from a locked keyring")
	}
	if e.Note() == "" {
		t.Fatal("the wait is not reported")
	}

	store.unlock()
	deadline := time.Now().Add(5 * time.Second)
	for e.currentPassword() == "" && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if e.currentPassword() == "" {
		t.Fatal("the service did not go on once the keyring was unlocked")
	}
	if e.Note() != "" {
		t.Fatalf("note kept: %q", e.Note())
	}
	cancel()
	<-done
}
