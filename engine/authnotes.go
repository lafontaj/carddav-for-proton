package engine

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/ProtonMail/go-proton-api"
	"github.com/go-resty/resty/v2"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

// When Proton refuses a book's access token, its client renews the
// session and tries again, without a word. This happens every day, when
// the token expires. The Proton client itself writes the refusal twice,
// without saying which book it was for, and says nothing when the
// renewal worked. The notes below write one line, with the book's name,
// when the session is renewed. The refusal itself is written only when
// no renewal followed within renewalGrace, and then again every
// stillRefusedEvery while the refusals go on.

// renewalGrace is how long a refused book may take to renew its session
// before the refusal is written.
const renewalGrace = time.Minute

// stillRefusedEvery is how often a book that cannot renew its session
// says so again.
const stillRefusedEvery = 5 * time.Minute

// authNotes writes the refusals and renewals of one book's session.
type authNotes struct {
	slug string
	logf func(format string, args ...any)
	now  func() time.Time
	// after runs f once d has passed, and returns what cancels it.
	after func(d time.Duration, f func()) (stop func() bool)

	mu sync.Mutex
	// refused counts the refusals since the last renewal; 0 when the
	// session is in order.
	refused int
	// since is the time of the first of these refusals; noted, the time
	// of the last line written about them, zero when none was.
	since, noted time.Time
	// stop cancels the wait for the renewal.
	stop func() bool
}

func newAuthNotes(slug string, logf func(string, ...any)) *authNotes {
	return &authNotes{
		slug: slug,
		logf: logf,
		now:  time.Now,
		after: func(d time.Duration, f func()) func() bool {
			return time.AfterFunc(d, f).Stop
		},
	}
}

// refusal records that Proton refused the access token.
func (n *authNotes) refusal() {
	n.mu.Lock()
	defer n.mu.Unlock()
	t := n.now()
	n.refused++
	switch {
	case n.refused == 1:
		n.since, n.noted = t, time.Time{}
		n.stop = n.after(renewalGrace, n.notRenewed)
	case !n.noted.IsZero() && t.Sub(n.noted) >= stillRefusedEvery:
		n.note(t)
	}
}

// notRenewed is called when renewalGrace has passed since the first
// refusal.
func (n *authNotes) notRenewed() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.refused > 0 && n.noted.IsZero() {
		n.note(n.now())
	}
}

// note writes that the refusals go on; n.mu is held.
func (n *authNotes) note(t time.Time) {
	n.noted = t
	n.logf("%s", i18n.T("book %s: Proton refuses the access token; the session is not renewed (since %s)", n.slug, n.since.Format("2006-01-02 15:04:05")))
}

// renewed records that Proton gave the book a new session.
func (n *authNotes) renewed() {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.stop != nil {
		n.stop()
		n.stop = nil
	}
	n.refused, n.noted = 0, time.Time{}
	n.logf("%s", i18n.T("book %s: session renewed", n.slug))
}

// bookKey marks, in a request's context, the notes of the book that
// sent it.
type bookKey struct{}

// markRequests makes every request of the client carry the book's notes,
// for refusalTransport to find them. Only requests the client itself
// sends are marked: the renewal of the session goes out without the
// mark, and a refusal of it stays in the Proton client's own lines.
func markRequests(c *proton.Client, n *authNotes) {
	c.AddPreRequestHook(func(_ *resty.Client, r *resty.Request) error {
		r.SetContext(context.WithValue(r.Context(), bookKey{}, n))
		return nil
	})
}

// refusalTransport passes each refusal of an access token to the notes
// of the book whose request it was. The Proton client's own hooks never
// see a refused request, as its error handling stops them first; the
// transport always does.
type refusalTransport struct{ next http.RoundTripper }

func (t refusalTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	res, err := t.next.RoundTrip(req)
	if err == nil && res.StatusCode == http.StatusUnauthorized {
		if n, ok := req.Context().Value(bookKey{}).(*authNotes); ok {
			n.refusal()
		}
	}
	return res, err
}

// refusedToken tells a line of the Proton client about a refused access
// token, which the book's notes cover, with its name. The client
// starts the line with the HTTP status. A refusal on an /auth/ route is
// kept: it is the renewal itself, or signing in, that failed.
func refusedToken(line string) bool {
	return strings.HasPrefix(line, "401 ") && !strings.Contains(line, "/auth/")
}
