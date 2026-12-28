package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// ErrNotRunning means no service answers on the channel.
var ErrNotRunning = errors.New("the service is not running")

// Client sends the window's requests to the service.
type Client struct {
	http *http.Client
}

// NewClient talks to the service through dial, which opens the channel
// (a Unix socket on Linux).
func NewClient(dial func(ctx context.Context) (net.Conn, error)) *Client {
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx) },
	}
	return &Client{http: &http.Client{Transport: tr, Timeout: 3 * time.Minute}}
}

// UnixDialer opens the socket at path.
func UnixDialer(path string) func(ctx context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", path)
	}
}

// RequestError is a request the service refused; its text is worded for
// the user.
type RequestError struct {
	Status  int
	Message string
}

func (e *RequestError) Error() string { return e.Message }

// do sends a request; in, when not nil, is the JSON body, and out, when
// not nil, receives the JSON answer.
func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		data, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://service"+path, body)
	if err != nil {
		return err
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.http.Do(req)
	if err != nil {
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			return ErrNotRunning
		}
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		var eb errorBody
		if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&eb) != nil || eb.Error == "" {
			eb.Error = fmt.Sprintf("%s %s: %s", method, path, resp.Status)
		}
		return &RequestError{Status: resp.StatusCode, Message: eb.Error}
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func bookPath(slug string) string { return "/v1/books/" + url.PathEscape(slug) }

// Status describes the service and its books.
func (c *Client) Status(ctx context.Context) (*Status, error) {
	var s Status
	return &s, c.do(ctx, http.MethodGet, "/v1/status", nil, &s)
}

// Stop asks the service to stop. It answers before stopping.
func (c *Client) Stop(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/v1/stop", nil, nil)
}

// Thunderbird returns what to enter in Thunderbird.
func (c *Client) Thunderbird(ctx context.Context) (*Thunderbird, error) {
	var t Thunderbird
	return &t, c.do(ctx, http.MethodGet, "/v1/thunderbird", nil, &t)
}

// ChangePassword replaces the password Thunderbird uses; read the new
// one with Thunderbird.
func (c *Client) ChangePassword(ctx context.Context) error {
	return c.do(ctx, http.MethodPost, "/v1/password", nil, nil)
}

// SetLanguage chooses the language: a two-letter code, or "auto".
func (c *Client) SetLanguage(ctx context.Context, code string) error {
	return c.do(ctx, http.MethodPut, "/v1/language", LanguageRequest{Language: code}, nil)
}

// SetListen changes the address of the service, used from its next
// start.
func (c *Client) SetListen(ctx context.Context, listen string) error {
	return c.do(ctx, http.MethodPut, "/v1/listen", ListenRequest{Listen: listen}, nil)
}

// Log returns the service's notes numbered above after.
func (c *Client) Log(ctx context.Context, after int64) ([]LogLine, error) {
	var p LogPage
	err := c.do(ctx, http.MethodGet, fmt.Sprintf("/v1/log?after=%d", after), nil, &p)
	return p.Lines, err
}

// SetWritable lets Thunderbird change a book's contacts, or stops it.
func (c *Client) SetWritable(ctx context.Context, slug string, on bool) error {
	return c.do(ctx, http.MethodPost, bookPath(slug)+"/writable", WritableRequest{On: on}, nil)
}

// Logout signs a book out and removes it.
func (c *Client) Logout(ctx context.Context, slug string) (*LogoutResult, error) {
	var r LogoutResult
	return &r, c.do(ctx, http.MethodPost, bookPath(slug)+"/logout", nil, &r)
}

// Trash lists a book's trash.
func (c *Client) Trash(ctx context.Context, slug string) (*TrashPage, error) {
	var p TrashPage
	return &p, c.do(ctx, http.MethodGet, bookPath(slug)+"/trash", nil, &p)
}

// TrashRemove removes the copies named by their IDs.
func (c *Client) TrashRemove(ctx context.Context, slug string, ids []string) ([]TrashItem, error) {
	var r TrashRemoveResult
	err := c.do(ctx, http.MethodPost, bookPath(slug)+"/trash/remove", TrashRemoveRequest{IDs: ids}, &r)
	return r.Removed, err
}

// TrashEmpty removes every copy, or those older than the days given.
func (c *Client) TrashEmpty(ctx context.Context, slug string, olderThanDays int) (int, error) {
	var r TrashEmptyResult
	err := c.do(ctx, http.MethodPost, bookPath(slug)+"/trash/empty", TrashEmptyRequest{OlderThanDays: olderThanDays}, &r)
	return r.Removed, err
}

// SetTrashKeepDays sets after how many days copies are removed.
func (c *Client) SetTrashKeepDays(ctx context.Context, days int) error {
	return c.do(ctx, http.MethodPut, "/v1/trash/keep", TrashKeepRequest{Days: days}, nil)
}

// StartLogin asks for a sign-in; open the URL of the answer, then follow
// it with Login.
func (c *Client) StartLogin(ctx context.Context, slug, name string) (*LoginStatus, error) {
	var s LoginStatus
	return &s, c.do(ctx, http.MethodPost, "/v1/logins", LoginRequest{Slug: slug, Name: name}, &s)
}

// Login returns where a sign-in stands.
func (c *Client) Login(ctx context.Context, id string) (*LoginStatus, error) {
	var s LoginStatus
	return &s, c.do(ctx, http.MethodGet, "/v1/logins/"+url.PathEscape(id), nil, &s)
}

// CancelLogin gives up a sign-in.
func (c *Client) CancelLogin(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/v1/logins/"+url.PathEscape(id), nil, nil)
}
