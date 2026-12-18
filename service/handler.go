package service

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"

	"github.com/emersion/go-webdav/carddav"
)

// Handler serves the backend over CardDAV behind HTTP Basic
// authentication. The address 127.0.0.1 is shared by every session of the
// machine; the local password keeps one session out of another's books.
func Handler(b *Backend, username, password string) http.Handler {
	dav := &carddav.Handler{Backend: b}
	wantUser := sha256.Sum256([]byte(username))
	wantPass := sha256.Sum256([]byte(password))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
}
