package control

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/lafontaj/carddav-for-proton/engine"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/version"
)

// LoginTimeout is how long a sign-in waits for the user.
const LoginTimeout = 15 * time.Minute

// pendingLogin is a sign-in waiting for the user, as the server sees it.
type pendingLogin interface {
	SignInURL() string
	Finish(ctx context.Context) (*engine.LoginResult, error)
}

type engineLogin struct{ l *engine.Login }

func (p engineLogin) SignInURL() string { return p.l.URL }
func (p engineLogin) Finish(ctx context.Context) (*engine.LoginResult, error) {
	return p.l.Finish(ctx)
}

// loginState follows one sign-in.
type loginState struct {
	cancel context.CancelFunc
	status LoginStatus
}

// Server answers the window's requests.
type Server struct {
	engine *engine.Engine
	log    *LogBuffer

	// begin starts a sign-in; tests replace it.
	begin func(ctx context.Context, slug, name string) (pendingLogin, error)

	mu     sync.Mutex
	logins map[string]*loginState

	// stop ends the service when the window asks; nil where something
	// else stops it.
	stop func()
}

// OnStop lets the window stop the service, by calling stop. On Linux
// systemd stops the service; on Windows nothing else can.
func (s *Server) OnStop(stop func()) { s.stop = stop }

// NewServer serves the operations of e; log holds the service's notes.
func NewServer(e *engine.Engine, log *LogBuffer) *Server {
	s := &Server{engine: e, log: log, logins: map[string]*loginState{}}
	s.begin = func(ctx context.Context, slug, name string) (pendingLogin, error) {
		l, err := e.BeginLogin(ctx, slug, name)
		if err != nil {
			return nil, err
		}
		return engineLogin{l}, nil
	}
	return s
}

// Handler returns the HTTP handler of the requests.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/status", s.status)
	mux.HandleFunc("POST /v1/stop", s.stopService)
	mux.HandleFunc("GET /v1/thunderbird", s.thunderbird)
	mux.HandleFunc("POST /v1/password", s.changePassword)
	mux.HandleFunc("PUT /v1/listen", s.setListen)
	mux.HandleFunc("PUT /v1/language", s.setLanguage)
	mux.HandleFunc("GET /v1/log", s.logLines)
	mux.HandleFunc("POST /v1/books/{slug}/writable", s.writable)
	mux.HandleFunc("POST /v1/books/{slug}/logout", s.logout)
	mux.HandleFunc("GET /v1/books/{slug}/trash", s.trashList)
	mux.HandleFunc("POST /v1/books/{slug}/trash/remove", s.trashRemove)
	mux.HandleFunc("POST /v1/books/{slug}/trash/empty", s.trashEmpty)
	mux.HandleFunc("PUT /v1/trash/keep", s.trashKeep)
	mux.HandleFunc("POST /v1/logins", s.loginStart)
	mux.HandleFunc("GET /v1/logins/{id}", s.loginGet)
	mux.HandleFunc("DELETE /v1/logins/{id}", s.loginCancel)
	return mux
}

// errorBody is the answer to a failed request; Error is worded for the
// user.
type errorBody struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	var nb *engine.NoBookError
	if errors.As(err, &nb) {
		code = http.StatusNotFound
	}
	writeJSON(w, code, errorBody{Error: err.Error()})
}

func badRequest(w http.ResponseWriter, msg string) {
	writeJSON(w, http.StatusBadRequest, errorBody{Error: msg})
}

// readJSON decodes a small request body.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		badRequest(w, i18n.T("unreadable request: %v", err))
		return false
	}
	return true
}

// stopService answers, then stops the service.
func (s *Server) stopService(w http.ResponseWriter, _ *http.Request) {
	if s.stop == nil {
		writeJSON(w, http.StatusNotImplemented, errorBody{Error: "the service is stopped by the system"})
		return
	}
	writeJSON(w, http.StatusAccepted, struct{}{})
	go s.stop()
}

func (s *Server) status(w http.ResponseWriter, _ *http.Request) {
	cfg, err := s.engine.Config()
	if err != nil {
		writeError(w, err)
		return
	}
	states, _ := s.engine.BookStates()
	lang := cfg.Language
	if lang == "" {
		lang = i18n.Auto
	}
	st := Status{Version: version.String(), Started: s.log.Started(), Language: lang, Note: s.engine.Note(), Listen: cfg.Listen, TrashDays: cfg.TrashKeepDays(), Books: []Book{}}
	for _, b := range cfg.Books {
		book := Book{Slug: b.Slug, Name: b.Name, Writable: b.Writable, Account: b.Account, State: engine.BookPending}
		if bs, ok := states[b.Slug]; ok {
			book.State, book.Error, book.Contacts = bs.State, bs.Error, bs.Contacts
			if bs.Account != "" {
				book.Account = bs.Account
			}
		}
		st.Books = append(st.Books, book)
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) thunderbird(w http.ResponseWriter, _ *http.Request) {
	cfg, err := s.engine.Config()
	if err != nil {
		writeError(w, err)
		return
	}
	password, err := s.engine.LocalPassword()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, Thunderbird{User: engine.LocalUser, Location: "http://" + cfg.Listen + "/", Password: password})
}

func (s *Server) changePassword(w http.ResponseWriter, _ *http.Request) {
	if err := s.engine.ChangeLocalPassword(); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setLanguage(w http.ResponseWriter, r *http.Request) {
	var req LanguageRequest
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.engine.SetLanguage(req.Language); err != nil {
		badRequest(w, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) setListen(w http.ResponseWriter, r *http.Request) {
	var req ListenRequest
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.engine.SetListen(req.Listen); err != nil {
		badRequest(w, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) logLines(w http.ResponseWriter, r *http.Request) {
	var after int64
	if v := r.URL.Query().Get("after"); v != "" {
		if err := json.Unmarshal([]byte(v), &after); err != nil {
			badRequest(w, i18n.T("unreadable request: %v", err))
			return
		}
	}
	lines := s.log.After(after)
	if lines == nil {
		lines = []LogLine{}
	}
	writeJSON(w, http.StatusOK, LogPage{Lines: lines})
}

func (s *Server) writable(w http.ResponseWriter, r *http.Request) {
	var req WritableRequest
	if !readJSON(w, r, &req) {
		return
	}
	if err := s.engine.SetWritable(r.PathValue("slug"), req.On); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	res, err := s.engine.Logout(ctx, r.PathValue("slug"))
	if err != nil {
		writeError(w, err)
		return
	}
	out := LogoutResult{HadSession: res.HadSession, ProtonConfirmed: res.HadSession && res.ProtonErr == nil}
	if res.ProtonErr != nil {
		out.Warning = i18n.T("Proton did not confirm the sign-out (%v); the session will expire on its own.", res.ProtonErr)
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) trashList(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	items, err := s.engine.TrashList(slug)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, TrashPage{Folder: s.engine.Trash.BookDir(slug), Items: trashItems(items)})
}

func trashItems(items []engine.TrashItem) []TrashItem {
	out := make([]TrashItem, 0, len(items))
	for _, it := range items {
		out = append(out, TrashItem{ID: it.ID, Name: it.Name, DeletedAt: it.DeletedAt})
	}
	return out
}

func (s *Server) trashRemove(w http.ResponseWriter, r *http.Request) {
	var req TrashRemoveRequest
	if !readJSON(w, r, &req) {
		return
	}
	removed, err := s.engine.TrashRemove(r.PathValue("slug"), req.IDs)
	if err != nil {
		var nb *engine.NoBookError
		code := http.StatusBadRequest
		if errors.As(err, &nb) {
			code = http.StatusNotFound
		} else if len(removed) > 0 {
			code = http.StatusInternalServerError
		}
		writeJSON(w, code, errorBody{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, TrashRemoveResult{Removed: trashItems(removed)})
}

func (s *Server) trashEmpty(w http.ResponseWriter, r *http.Request) {
	var req TrashEmptyRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.OlderThanDays < 0 {
		badRequest(w, i18n.T("a number of days cannot be negative"))
		return
	}
	n, err := s.engine.TrashEmpty(r.PathValue("slug"), req.OlderThanDays)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, TrashEmptyResult{Removed: n})
}

func (s *Server) trashKeep(w http.ResponseWriter, r *http.Request) {
	var req TrashKeepRequest
	if !readJSON(w, r, &req) {
		return
	}
	if req.Days < 0 {
		badRequest(w, i18n.T("a number of days cannot be negative"))
		return
	}
	if err := s.engine.SetTrashKeepDays(req.Days); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func newLoginID() string {
	buf := make([]byte, 12)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

// loginStart asks Proton for a sign-in and returns the address to open.
// The sign-in then completes in the background; the window follows it
// with loginGet.
func (s *Server) loginStart(w http.ResponseWriter, r *http.Request) {
	var req LoginRequest
	if !readJSON(w, r, &req) {
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), LoginTimeout)
	p, err := s.begin(ctx, req.Slug, req.Name)
	if err != nil {
		cancel()
		badRequest(w, err.Error())
		return
	}

	id := newLoginID()
	st := &loginState{cancel: cancel, status: LoginStatus{ID: id, State: LoginWaiting, URL: p.SignInURL(), Slug: req.Slug}}
	s.mu.Lock()
	s.logins[id] = st
	s.mu.Unlock()

	go func() {
		defer cancel()
		res, err := p.Finish(ctx)
		s.mu.Lock()
		defer s.mu.Unlock()
		switch {
		case err != nil && ctx.Err() == context.Canceled:
			st.status.State = LoginCancelled
		case err != nil:
			st.status.State = LoginFailed
			st.status.Error = err.Error()
		default:
			st.status.State = LoginDone
			st.status.Name = res.Name
			st.status.Account = res.Account
			st.status.Contacts = res.Contacts
		}
		// Forget the sign-in a while after it ended.
		time.AfterFunc(time.Hour, func() {
			s.mu.Lock()
			delete(s.logins, id)
			s.mu.Unlock()
		})
	}()

	s.mu.Lock()
	status := st.status
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) loginGet(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	st, ok := s.logins[r.PathValue("id")]
	var status LoginStatus
	if ok {
		status = st.status
	}
	s.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, errorBody{Error: i18n.T("no such sign-in")})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *Server) loginCancel(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	st, ok := s.logins[r.PathValue("id")]
	s.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, errorBody{Error: i18n.T("no such sign-in")})
		return
	}
	st.cancel()
	w.WriteHeader(http.StatusNoContent)
}
