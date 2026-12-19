package mobile

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/ProtonMail/go-proton-api"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/engine"
)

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
