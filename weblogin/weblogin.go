// Package weblogin signs in through Proton's own web page, the way
// Proton's Drive CLI does: the user types their password, second factor
// and mailbox password on account.proton.me, never in this program, and
// Proton hands a forked session back.
//
// The flow, ported from Proton's Drive SDK (MIT licence):
//
//  1. GET /auth/v4/sessions/forks returns a selector and a user code.
//  2. The sign-in page is opened with the user code and a fresh 256-bit
//     key in the URL fragment, which browsers never send to the server.
//  3. GET /auth/v4/sessions/forks/<selector> answers 422 until the user
//     has signed in, then returns the session and a payload holding the
//     key password, encrypted with AES-256-GCM under that key.
package weblogin

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the API host Proton's Drive CLI uses for forks.
	DefaultBaseURL = "https://drive-api.proton.me"
	// DefaultAccountURL hosts the sign-in page.
	DefaultAccountURL = "https://account.proton.me"
	// DefaultClientID names a third-party Drive client in the fork.
	DefaultClientID = "external-drive"

	gcmNonceLength = 12
	gcmTagLength   = 16
)

var forkAAD = []byte("fork")

// ErrTimeout means the user did not finish signing in in time.
var ErrTimeout = errors.New("sign-in not completed in time")

// ErrUnreachable means the wait ended while Proton could not be reached:
// the last attempts failed on the network, not on a refusal by Proton.
var ErrUnreachable = errors.New("Proton could not be reached while waiting for the sign-in")

// Session is what a completed sign-in yields.
type Session struct {
	UID          string
	AccessToken  string
	RefreshToken string
	// KeyPassword unlocks the user keys. It is already derived: it is not
	// the account password.
	KeyPassword []byte
}

// Client holds the settings of the flow. Zero values take the defaults.
type Client struct {
	BaseURL      string
	AccountURL   string
	ClientID     string
	AppVersion   string
	HTTP         *http.Client
	InitialDelay time.Duration
	PollInterval time.Duration
	Timeout      time.Duration
}

func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimSuffix(c.BaseURL, "/")
	}
	return DefaultBaseURL
}

func (c *Client) accountURL() string {
	if c.AccountURL != "" {
		return strings.TrimSuffix(c.AccountURL, "/")
	}
	return DefaultAccountURL
}

func (c *Client) clientID() string {
	if c.ClientID != "" {
		return c.ClientID
	}
	return DefaultClientID
}

func (c *Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 30 * time.Second}
}

func orDefault(d, def time.Duration) time.Duration {
	if d > 0 {
		return d
	}
	return def
}

// Pending is a sign-in waiting for the user.
type Pending struct {
	client   *Client
	selector string
	key      []byte
	wake     chan struct{}
	// SignInURL is the page to open, on this machine or another device.
	SignInURL string
}

// APIError is an error answer from Proton.
type APIError struct {
	Status  int
	Code    int
	Message string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Proton answered %d (code %d): %s", e.Status, e.Code, e.Message)
}

// NetError means Proton could not be reached: no network, a name that does
// not resolve, a connection cut. It can pass on its own.
//
// The address of the request is left out of the message on purpose: while
// a sign-in waits, it holds the selector, and whoever knows the selector
// can collect the session once the user has signed in.
type NetError struct{ Err error }

func (e *NetError) Error() string { return "Proton could not be reached: " + e.Err.Error() }
func (e *NetError) Unwrap() error { return e.Err }

// netError wraps a failure of the network, without the request's address.
func netError(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		err = u.Err
	}
	return &NetError{Err: err}
}

// transient tells the failures that may pass on their own: the network,
// and Proton being busy or failing for a moment.
func transient(err error) bool {
	var n *NetError
	if errors.As(err, &n) {
		return true
	}
	var a *APIError
	return errors.As(err, &a) && (a.Status >= 500 || a.Status == http.StatusTooManyRequests)
}

func (c *Client) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("x-pm-appversion", c.AppVersion)
	req.Header.Set("Accept", "application/json")

	res, err := c.http().Do(req)
	if err != nil {
		return netError(err)
	}
	defer res.Body.Close()

	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return netError(err)
	}

	if res.StatusCode != http.StatusOK {
		var e struct {
			Code  int
			Error string
		}
		_ = json.Unmarshal(body, &e)
		return &APIError{Status: res.StatusCode, Code: e.Code, Message: e.Error}
	}

	return json.Unmarshal(body, out)
}

// Start asks Proton for a fork and builds the sign-in URL.
func (c *Client) Start(ctx context.Context) (*Pending, error) {
	if c.AppVersion == "" {
		return nil, errors.New("weblogin: AppVersion is required")
	}

	var init struct {
		Selector string
		UserCode string
	}
	if err := c.get(ctx, "/auth/v4/sessions/forks", &init); err != nil {
		return nil, err
	}
	if init.Selector == "" || init.UserCode == "" {
		return nil, errors.New("weblogin: incomplete fork answer")
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}

	return &Pending{
		client:    c,
		selector:  init.Selector,
		key:       key,
		wake:      make(chan struct{}, 1),
		SignInURL: SignInURL(c.accountURL(), init.UserCode, key, c.clientID()),
	}, nil
}

// SignInURL builds the page address. The key travels in the fragment.
func SignInURL(accountURL, userCode string, key []byte, clientID string) string {
	payload := fmt.Sprintf("0:%s:%s:%s", userCode, base64.StdEncoding.EncodeToString(key), clientID)
	return accountURL + "/desktop/login?app=drive&pv=3#payload=" + url.QueryEscape(payload)
}

// Poke asks Wait to look at once, without waiting for the next interval.
// An application calls it when it comes back to the screen: a phone may
// cut the network of an application in the background, and the user has
// often finished signing in by the time they come back.
func (p *Pending) Poke() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// Wait polls until the user has signed in, the context ends, or the
// timeout passes. A failure that may pass on its own, such as the network
// being cut for a while, does not end the wait: it ends with
// ErrUnreachable only if Proton still could not be reached at the end.
func (p *Pending) Wait(ctx context.Context) (*Session, error) {
	c := p.client
	deadline := time.Now().Add(orDefault(c.Timeout, 10*time.Minute))
	delay := orDefault(c.InitialDelay, 5*time.Second)

	// lastErr is the failure of the last attempt, nil once Proton answered.
	var lastErr error
	ended := func(cause error) error {
		if lastErr != nil {
			return fmt.Errorf("%w (last failure: %v)", ErrUnreachable, lastErr)
		}
		return cause
	}

	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, ended(ErrTimeout)
			}
			return nil, ctx.Err()
		case <-time.After(delay):
		case <-p.wake:
		}
		delay = orDefault(c.PollInterval, 5*time.Second)

		if time.Now().After(deadline) {
			return nil, ended(ErrTimeout)
		}

		var status struct {
			Payload      string
			UID          string
			AccessToken  string
			RefreshToken string
		}
		err := c.get(ctx, "/auth/v4/sessions/forks/"+url.PathEscape(p.selector), &status)

		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusUnprocessableEntity {
			// Not signed in yet.
			lastErr = nil
			continue
		}
		if err != nil && transient(err) {
			lastErr = err
			continue
		}
		if err != nil {
			return nil, err
		}

		keyPassword, err := DecryptKeyPassword(p.key, status.Payload)
		if err != nil {
			return nil, err
		}

		return &Session{
			UID:          status.UID,
			AccessToken:  status.AccessToken,
			RefreshToken: status.RefreshToken,
			KeyPassword:  keyPassword,
		}, nil
	}
}

// DecryptKeyPassword opens the fork payload: base64 of nonce, ciphertext
// and tag, AES-256-GCM with "fork" as additional data, holding JSON with a
// keyPassword field.
func DecryptKeyPassword(key []byte, payload string) ([]byte, error) {
	blob, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		return nil, fmt.Errorf("weblogin: payload is not base64: %w", err)
	}
	if len(blob) < gcmNonceLength+gcmTagLength {
		return nil, errors.New("weblogin: payload too short")
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}

	// Go expects the tag appended to the ciphertext, as the payload has it.
	plain, err := gcm.Open(nil, blob[:gcmNonceLength], blob[gcmNonceLength:], forkAAD)
	if err != nil {
		return nil, fmt.Errorf("weblogin: payload does not decrypt: %w", err)
	}

	var content struct {
		KeyPassword *string `json:"keyPassword"`
	}
	if err := json.Unmarshal(plain, &content); err != nil {
		return nil, fmt.Errorf("weblogin: payload is not JSON: %w", err)
	}
	if content.KeyPassword == nil {
		return nil, errors.New("weblogin: payload has no key password")
	}

	return []byte(*content.KeyPassword), nil
}
