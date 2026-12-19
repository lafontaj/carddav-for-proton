package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
)

// DefaultListen is the address served when the settings name none.
const DefaultListen = "127.0.0.1:1085"

// BookConfig describes one served address book. It holds no secret: the
// session of its account lives in the keyring, under the same slug.
type BookConfig struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
	// Account is the address of the Proton account, read when signing
	// in, so that one can tell which account a book shows.
	Account string `json:"account,omitempty"`
	// Writable lets Thunderbird create, change and delete contacts; a
	// copy of each deleted contact goes to the trash first. Off by
	// default.
	Writable bool `json:"writable,omitempty"`
}

// Config is the settings file. The commands keep it up to date; it never
// needs editing by hand.
type Config struct {
	Listen string       `json:"listen"`
	Books  []BookConfig `json:"books"`
	// TrashDays is how many days a deleted contact's copy is kept; 0
	// keeps copies until the trash is emptied by hand. Unset means
	// DefaultTrashDays.
	TrashDays *int `json:"trash_days,omitempty"`
	// Language is the language of the window, the journal and the
	// command line: a two-letter code, or "auto" (or empty) for the
	// language of the session.
	Language string `json:"language,omitempty"`
}

// TrashKeepDays returns how many days copies are kept; 0 means forever.
func (c *Config) TrashKeepDays() int {
	if c.TrashDays == nil {
		return DefaultTrashDays
	}
	return *c.TrashDays
}

// SetTrashKeepDays sets how many days copies are kept; 0 means forever.
func (c *Config) SetTrashKeepDays(days int) {
	c.TrashDays = &days
}

var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// ValidSlug tells whether s can name a book: lower-case letters, digits
// and dashes, starting with a letter or digit, at most 32 characters.
func ValidSlug(s string) bool { return slugPattern.MatchString(s) }

// LoadConfig reads the settings. A missing file gives the defaults.
func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &Config{Listen: DefaultListen}, nil
	}
	if err != nil {
		return nil, err
	}

	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if c.Listen == "" {
		c.Listen = DefaultListen
	}
	if err := c.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &c, nil
}

// Validate checks the slugs and refuses any address other than loopback:
// the service must never be reachable from another machine.
func (c *Config) Validate() error {
	if err := CheckLoopback(c.Listen); err != nil {
		return err
	}
	if c.TrashDays != nil && *c.TrashDays < 0 {
		return fmt.Errorf("trash_days cannot be negative")
	}
	seen := map[string]bool{}
	for _, b := range c.Books {
		if !ValidSlug(b.Slug) {
			return fmt.Errorf("invalid book slug %q", b.Slug)
		}
		if seen[b.Slug] {
			return fmt.Errorf("book %q listed twice", b.Slug)
		}
		seen[b.Slug] = true
	}
	return nil
}

// CheckLoopback accepts host:port only when host is a loopback address.
func CheckLoopback(listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return fmt.Errorf("listen address %q: %w", listen, err)
	}
	if port == "" {
		return fmt.Errorf("listen address %q has no port", listen)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("listen address %q is not a loopback address such as 127.0.0.1", listen)
	}
	return nil
}

// Book returns the book with this slug.
func (c *Config) Book(slug string) (BookConfig, bool) {
	for _, b := range c.Books {
		if b.Slug == slug {
			return b, true
		}
	}
	return BookConfig{}, false
}

// SetBook adds the book, or renames it if it exists, keeping whether it
// is writable. An empty account keeps the one already known.
func (c *Config) SetBook(b BookConfig) {
	for i := range c.Books {
		if c.Books[i].Slug == b.Slug {
			c.Books[i].Name = b.Name
			if b.Account != "" {
				c.Books[i].Account = b.Account
			}
			return
		}
	}
	c.Books = append(c.Books, b)
}

// SetWritable turns writing on or off for a book. It reports false when
// the book does not exist.
func (c *Config) SetWritable(slug string, on bool) bool {
	for i := range c.Books {
		if c.Books[i].Slug == slug {
			c.Books[i].Writable = on
			return true
		}
	}
	return false
}

// RemoveBook drops the book with this slug, if any.
func (c *Config) RemoveBook(slug string) {
	kept := c.Books[:0]
	for _, b := range c.Books {
		if b.Slug != slug {
			kept = append(kept, b)
		}
	}
	c.Books = kept
}

// Save writes the settings atomically, readable by the owner only.
func (c *Config) Save(path string) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())

	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
