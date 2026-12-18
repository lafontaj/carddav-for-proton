package engine

import "sync"

// The states of a book in the running service.
const (
	// BookPending: in the settings, not yet taken up by the service.
	BookPending = "pending"
	// BookPreparing: session open, index and cards being loaded.
	BookPreparing = "preparing"
	// BookReady: served.
	BookReady = "ready"
	// BookFailed: not served; Error says why.
	BookFailed = "failed"
)

// BookState is where a book stands in the running service.
type BookState struct {
	State string
	// Error is why the book is not served, worded for the user.
	Error string
	// Account is the address of the Proton account, as Proton gave it
	// when the session was resumed; empty when unknown.
	Account string
	// Contacts is how many contacts the book holds, once known.
	Contacts int
}

// states keeps the state of each book of the running service.
type states struct {
	mu sync.Mutex
	m  map[string]BookState
}

func (s *states) set(slug string, st BookState) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]BookState{}
	}
	s.m[slug] = st
}

func (s *states) update(slug string, change func(*BookState)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.m[slug]
	if !ok {
		return
	}
	change(&st)
	s.m[slug] = st
}

func (s *states) remove(slug string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, slug)
}

func (s *states) snapshot() map[string]BookState {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]BookState, len(s.m))
	for k, v := range s.m {
		out[k] = v
	}
	return out
}

// BookStates returns the state of each book of the settings in the
// service running in this process, or false when it runs none.
func (e *Engine) BookStates() (map[string]BookState, bool) {
	e.liveMu.Lock()
	r := e.live
	e.liveMu.Unlock()
	if r == nil {
		return nil, false
	}

	cfg, err := e.Config()
	if err != nil {
		return nil, false
	}
	known := r.states.snapshot()
	out := make(map[string]BookState, len(cfg.Books))
	for _, b := range cfg.Books {
		st, ok := known[b.Slug]
		if !ok {
			st = BookState{State: BookPending}
		}
		if st.State == BookReady {
			if n, ok := r.backend.Contacts(b.Slug); ok {
				st.Contacts = n
			}
		}
		if st.Account == "" {
			st.Account = b.Account
		}
		out[b.Slug] = st
	}
	return out, true
}

// setNote sets what the service says it is waiting for; empty when
// nothing.
func (e *Engine) setNote(note string) {
	e.noteMu.Lock()
	defer e.noteMu.Unlock()
	e.note = note
}

// Note returns what the running service waits for, worded for the user;
// empty when nothing.
func (e *Engine) Note() string {
	e.noteMu.Lock()
	defer e.noteMu.Unlock()
	return e.note
}
