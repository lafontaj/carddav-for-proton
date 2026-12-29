package engine

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// ErrNoSecret means the store holds no such entry.
var ErrNoSecret = errors.New("not found in the keyring")

// SecretStore is where secrets live: the session's keyring on Linux, a
// map in tests. Each platform supplies its own.
type SecretStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// MemoryStore keeps secrets in memory, for tests.
type MemoryStore struct {
	mu sync.Mutex
	m  map[string]string
}

func NewMemoryStore() *MemoryStore { return &MemoryStore{m: map[string]string{}} }

func (s *MemoryStore) Get(key string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.m[key]
	if !ok {
		return "", ErrNoSecret
	}
	return v, nil
}

func (s *MemoryStore) Set(key, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.m[key] = value
	return nil
}

func (s *MemoryStore) Delete(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.m, key)
	return nil
}

// StoredSession is what the keyring keeps for one book. KeyPassword is the
// derived key password, not the account password.
type StoredSession struct {
	UID          string `json:"uid"`
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	KeyPassword  []byte `json:"key_password"`
}

func sessionKey(slug string) string { return "session:" + slug }

const localPasswordKey = "local-password"

// Secrets reads and writes this program's entries.
type Secrets struct {
	Store SecretStore
	mu    sync.Mutex
}

// Session returns the stored session of a book.
func (s *Secrets) Session(slug string) (*StoredSession, error) {
	raw, err := s.Store.Get(sessionKey(slug))
	if err != nil {
		return nil, err
	}
	var sess StoredSession
	if err := json.Unmarshal([]byte(raw), &sess); err != nil {
		return nil, fmt.Errorf("stored session of %q is unreadable: %w", slug, err)
	}
	return &sess, nil
}

// SaveSession stores the session of a book.
func (s *Secrets) SaveSession(slug string, sess *StoredSession) error {
	data, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	return s.Store.Set(sessionKey(slug), string(data))
}

// UpdateTokens replaces the tokens of a stored session, keeping its key
// password. Proton renews tokens while the service runs; each new pair
// must be kept, or the session is lost at the next start.
func (s *Secrets) UpdateTokens(slug, uid, access, refresh string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, err := s.Session(slug)
	if err != nil {
		return err
	}
	sess.UID, sess.AccessToken, sess.RefreshToken = uid, access, refresh
	return s.SaveSession(slug, sess)
}

// DeleteSession forgets the session of a book.
func (s *Secrets) DeleteSession(slug string) error {
	return s.Store.Delete(sessionKey(slug))
}

// DeleteLocalPassword forgets the password Thunderbird uses; a new one
// is made when it is next asked for.
func (s *Secrets) DeleteLocalPassword() error {
	return s.Store.Delete(localPasswordKey)
}

// LocalPassword returns the password Thunderbird uses, creating it the
// first time.
func (s *Secrets) LocalPassword() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	v, err := s.Store.Get(localPasswordKey)
	if err == nil {
		return v, nil
	}
	if !errors.Is(err, ErrNoSecret) {
		return "", err
	}

	return s.newLocalPassword()
}

// ChangeLocalPassword replaces the password Thunderbird uses and returns
// the new one.
func (s *Secrets) ChangeLocalPassword() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.newLocalPassword()
}

// newLocalPassword draws and stores a password; the caller holds s.mu.
func (s *Secrets) newLocalPassword() (string, error) {
	buf := make([]byte, 18)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	v := base64.RawURLEncoding.EncodeToString(buf)
	if err := s.Store.Set(localPasswordKey, v); err != nil {
		return "", err
	}
	return v, nil
}
