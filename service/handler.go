package service

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"io"
	"net/http"
	"time"

	"github.com/emersion/go-webdav/carddav"
)

// LogFunc receives one line per request. It never sees contact data:
// only the method, the path, the kind of report, the status and the time.
type LogFunc func(format string, args ...any)

// Handler serves the backend over CardDAV behind HTTP Basic
// authentication. The address 127.0.0.1 is shared by every session of the
// machine; the local password keeps one session out of another's books.
// When logf is not nil, every request is logged.
func Handler(b *Backend, username, password string, logf LogFunc) http.Handler {
	return HandlerWithPassword(b, username, func() string { return password }, logf)
}

// HandlerWithPassword is Handler with a password read at each request,
// so that a new password takes effect without restarting the service.
func HandlerWithPassword(b *Backend, username string, password func() string, logf LogFunc) http.Handler {
	dav := &carddav.Handler{Backend: b}
	wantUser := sha256.Sum256([]byte(username))

	auth := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantPass := sha256.Sum256([]byte(password()))
		user, pass, ok := r.BasicAuth()
		gotUser := sha256.Sum256([]byte(user))
		gotPass := sha256.Sum256([]byte(pass))

		// Compare hashes in constant time so that timing reveals nothing,
		// and check both fields before deciding.
		userOK := subtle.ConstantTimeCompare(gotUser[:], wantUser[:]) == 1
		passOK := subtle.ConstantTimeCompare(gotPass[:], wantPass[:]) == 1

		if !ok || !userOK || !passOK {
			w.Header().Set("WWW-Authenticate", `Basic realm="carddav-for-proton", charset="UTF-8"`)
			http.Error(w, http.StatusText(http.StatusUnauthorized), http.StatusUnauthorized)
			return
		}

		dav.ServeHTTP(w, r)
	})

	if logf == nil {
		return auth
	}
	return logRequests(auth, logf)
}

// statusRecorder remembers the status code written by the handler.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(b)
}

// reportKinds are the REPORT bodies worth telling apart in the log.
var reportKinds = []string{"sync-collection", "addressbook-multiget", "addressbook-query"}

// reportKind peeks at the start of a REPORT body and puts it back.
func reportKind(r *http.Request) string {
	if r.Method != "REPORT" || r.Body == nil {
		return ""
	}
	head := make([]byte, 1024)
	n, _ := io.ReadFull(r.Body, head)
	head = head[:n]
	r.Body = io.NopCloser(io.MultiReader(bytes.NewReader(head), r.Body))

	for _, k := range reportKinds {
		if bytes.Contains(head, []byte(k)) {
			return k
		}
	}
	return "other"
}

func logRequests(next http.Handler, logf LogFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		kind := reportKind(r)
		rec := &statusRecorder{ResponseWriter: w}

		next.ServeHTTP(rec, r)

		status := rec.status
		if status == 0 {
			status = http.StatusOK
		}
		depth := r.Header.Get("Depth")
		if depth == "" {
			depth = "-"
		}
		if kind == "" {
			kind = "-"
		}
		logf("http %s %s depth=%s report=%s status=%d %s",
			r.Method, r.URL.Path, depth, kind, status, time.Since(start).Round(time.Millisecond))
	})
}
