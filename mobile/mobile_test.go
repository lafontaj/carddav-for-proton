package mobile

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ProtonMail/go-proton-api"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/engine"
	"github.com/lafontaj/carddav-for-proton/version"
)

// The version carries no fingerprint, which on Android would be that of
// the launcher shared by every application.
func TestVersionHasNoFingerprint(t *testing.T) {
	v := Version()
	if !strings.HasPrefix(v, version.Number) {
		t.Fatalf("Version() = %q, want it to start with %q", v, version.Number)
	}
	if strings.Contains(v, "·") {
		t.Fatalf("Version() = %q, want no fingerprint", v)
	}
}

func TestKinds(t *testing.T) {
	dns := &net.DNSError{Err: "no such host", Name: "example", IsNotFound: true}
	for _, c := range []struct {
		name string
		err  error
		want string
	}{
		{"none", nil, FailNone},
		{"lookup", fmt.Errorf("list: %w", dns), FailNetwork},
		{"session refused for want of network", &engine.SessionError{Err: &proton.NetError{Cause: dns}}, FailNetwork},
		{"session refused", &engine.SessionError{Err: &proton.APIError{Status: 422}}, FailSession},
		{"no session", &engine.SessionError{Err: engine.ErrNoSecret}, FailSession},
		{"revoked", &core.Error{Code: core.CodeAPI, Err: &proton.APIError{Status: 401}}, FailSession},
		{"address refused", &core.Error{Code: core.CodeAPI, Err: &proton.APIError{Status: 422, Code: 2050}}, FailRefused},
		{"request refused", &core.Error{Code: core.CodeAPI, Err: &proton.APIError{Status: 400}}, FailRefused},
		{"refresh token refused", &core.Error{Code: core.CodeAPI, Err: &proton.APIError{Status: 400, Code: 10013}}, FailSession},
		{"conflict", &core.Error{Code: core.CodeConflict, Err: errors.New("changed")}, FailConflict},
		{"timeout", context.DeadlineExceeded, FailNetwork},
		{"other", errors.New("card unreadable"), FailOther},
	} {
		if got := kind(c.err); got != c.want {
			t.Errorf("%s: kind = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestNewSlugIsValid(t *testing.T) {
	a, b := NewSlug(), NewSlug()
	if !engine.ValidSlug(a) || a == b {
		t.Fatalf("slugs %q and %q", a, b)
	}
}

func TestRefusedRenewalIsASession(t *testing.T) {
	deauth := &atomic.Bool{}
	if got := failure(errors.New("failed to refresh auth"), deauth); got != FailOther {
		t.Fatalf("before the refusal: %q", got)
	}
	deauth.Store(true)
	if got := failure(errors.New("failed to refresh auth"), deauth); got != FailSession {
		t.Fatalf("after the refusal: %q, want %q", got, FailSession)
	}
	if got := failure(nil, deauth); got != FailNone {
		t.Fatalf("no error: %q", got)
	}
}

func TestOneOperationAtATimePerBook(t *testing.T) {
	b := &Bridge{e: &engine.Engine{OpenAccount: func(context.Context, string) (*core.Account, string, error) {
		return nil, "", nil
	}}}

	first, err := b.OpenBook("a")
	if err != nil {
		t.Fatal(err)
	}

	// Another book does not wait.
	other, err := b.OpenBook("b")
	if err != nil {
		t.Fatal(err)
	}
	other.Close()

	opened := make(chan *Book, 1)
	go func() {
		bk, _ := b.OpenBook("a")
		opened <- bk
	}()
	select {
	case <-opened:
		t.Fatal("a second operation on the same book did not wait")
	case <-time.After(100 * time.Millisecond):
	}

	first.Close()
	first.Close() // a second Close does nothing
	select {
	case bk := <-opened:
		bk.Close()
	case <-time.After(2 * time.Second):
		t.Fatal("the second operation did not start once the first was closed")
	}
}
