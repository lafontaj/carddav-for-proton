package weblogin_test

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lafontaj/carddav-for-proton/weblogin"
)

// seal encrypts a payload the way Proton's sign-in page does.
func seal(t *testing.T, key []byte, plain string) string {
	t.Helper()
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, 12)
	if _, err := rand.Read(nonce); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(plain), []byte("fork")))
}

// keyFromURL reads the key back out of the URL fragment, as the page does.
func keyFromURL(t *testing.T, signInURL string) (userCode string, key []byte, clientID string) {
	t.Helper()
	_, fragment, ok := strings.Cut(signInURL, "#payload=")
	if !ok {
		t.Fatalf("no payload fragment in %s", signInURL)
	}
	payload, err := url.QueryUnescape(fragment)
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Split(payload, ":")
	if len(parts) != 4 || parts[0] != "0" {
		t.Fatalf("unexpected payload %q", payload)
	}
	key, err = base64.StdEncoding.DecodeString(parts[2])
	if err != nil {
		t.Fatal(err)
	}
	return parts[1], key, parts[3]
}

// fakeProton answers 422 a few times, then the session.
type fakeProton struct {
	mu          sync.Mutex
	t           *testing.T
	pollsBefore int
	polls       int
	key         []byte
	payload     func(key []byte) string
	appVersions []string
}

func (f *fakeProton) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.appVersions = append(f.appVersions, r.Header.Get("x-pm-appversion"))

	switch {
	case r.URL.Path == "/auth/v4/sessions/forks":
		json.NewEncoder(w).Encode(map[string]any{"Code": 1000, "Selector": "sel-1", "UserCode": "ABCD1234"})
	case r.URL.Path == "/auth/v4/sessions/forks/sel-1":
		f.polls++
		if f.polls <= f.pollsBefore || f.key == nil {
			w.WriteHeader(http.StatusUnprocessableEntity)
			json.NewEncoder(w).Encode(map[string]any{"Code": 2501, "Error": "not ready"})
			return
		}
		json.NewEncoder(w).Encode(map[string]any{
			"Code": 1000, "UID": "uid-1", "AccessToken": "acc-1", "RefreshToken": "ref-1",
			"Payload": f.payload(f.key),
		})
	default:
		http.NotFound(w, r)
	}
}

func newClient(srv *httptest.Server) *weblogin.Client {
	return &weblogin.Client{
		BaseURL:      srv.URL,
		AccountURL:   "https://account.example",
		AppVersion:   "external-drive-test@0.0.1-alpha",
		HTTP:         srv.Client(),
		InitialDelay: time.Millisecond,
		PollInterval: time.Millisecond,
		Timeout:      5 * time.Second,
	}
}

func TestFullSignIn(t *testing.T) {
	f := &fakeProton{t: t, pollsBefore: 2}
	f.payload = func(key []byte) string { return seal(t, key, `{"type":"default","keyPassword":"derived-secret"}`) }
	srv := httptest.NewServer(f)
	defer srv.Close()

	pending, err := newClient(srv).Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	userCode, key, clientID := keyFromURL(t, pending.SignInURL)
	if userCode != "ABCD1234" || clientID != weblogin.DefaultClientID || len(key) != 32 {
		t.Fatalf("bad URL fields: %q %q %d", userCode, clientID, len(key))
	}
	if !strings.HasPrefix(pending.SignInURL, "https://account.example/desktop/login?app=drive&pv=3#") {
		t.Errorf("unexpected sign-in URL: %s", pending.SignInURL)
	}

	// The user signs in: the page now knows the key.
	f.mu.Lock()
	f.key = key
	f.mu.Unlock()

	s, err := pending.Wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if s.UID != "uid-1" || s.AccessToken != "acc-1" || s.RefreshToken != "ref-1" || string(s.KeyPassword) != "derived-secret" {
		t.Fatalf("unexpected session: %+v", s)
	}
	if f.polls != 3 {
		t.Errorf("polled %d times, want 3", f.polls)
	}
	for _, v := range f.appVersions {
		if v != "external-drive-test@0.0.1-alpha" {
			t.Errorf("request sent app version %q", v)
		}
	}
}

func TestPayloadUnderAnotherKeyIsRejected(t *testing.T) {
	other := make([]byte, 32)
	if _, err := rand.Read(other); err != nil {
		t.Fatal(err)
	}
	f := &fakeProton{t: t}
	f.payload = func([]byte) string { return seal(t, other, `{"keyPassword":"x"}`) }
	srv := httptest.NewServer(f)
	defer srv.Close()

	pending, err := newClient(srv).Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	_, key, _ := keyFromURL(t, pending.SignInURL)
	f.key = key

	if _, err := pending.Wait(context.Background()); err == nil {
		t.Fatal("a payload sealed with another key was accepted")
	}
}

func TestPayloadWithoutKeyPasswordIsRejected(t *testing.T) {
	key := make([]byte, 32)
	if _, err := weblogin.DecryptKeyPassword(key, seal(t, key, `{"type":"default"}`)); err == nil {
		t.Fatal("payload without keyPassword accepted")
	}
	if _, err := weblogin.DecryptKeyPassword(key, "AAAA"); err == nil {
		t.Fatal("short payload accepted")
	}
	if _, err := weblogin.DecryptKeyPassword(key, "not base64!"); err == nil {
		t.Fatal("non-base64 payload accepted")
	}
}

func TestTimeoutWhenNobodySignsIn(t *testing.T) {
	f := &fakeProton{t: t}
	srv := httptest.NewServer(f)
	defer srv.Close()

	c := newClient(srv)
	c.Timeout = 20 * time.Millisecond

	pending, err := c.Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pending.Wait(context.Background()); !errors.Is(err, weblogin.ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout", err)
	}
}

func TestOtherRefusalStopsTheWait(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth/v4/sessions/forks" {
			json.NewEncoder(w).Encode(map[string]any{"Selector": "s", "UserCode": "u"})
			return
		}
		w.WriteHeader(http.StatusBadRequest)
		json.NewEncoder(w).Encode(map[string]any{"Code": 5002, "Error": "Invalid app version"})
	}))
	defer srv.Close()

	pending, err := newClient(srv).Start(context.Background())
	if err != nil {
		t.Fatal(err)
	}

	_, err = pending.Wait(context.Background())
	var apiErr *weblogin.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 5002 {
		t.Fatalf("err = %v, want APIError 5002", err)
	}
}

func TestAppVersionIsRequired(t *testing.T) {
	if _, err := (&weblogin.Client{}).Start(context.Background()); err == nil {
		t.Fatal("started without an app version")
	}
}
