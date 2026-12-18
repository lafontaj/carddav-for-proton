package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/lafontaj/carddav-for-proton/service"
)

// FileIndexStore keeps each book's index in
// ~/.cache/carddav-for-proton/index-<book>.json. The index holds Proton
// IDs, version tags and UIDs only; losing it costs one slower start.
type FileIndexStore struct {
	Dir string
}

// DefaultIndexStore uses the user's cache directory, honouring
// XDG_CACHE_HOME.
func DefaultIndexStore() (*FileIndexStore, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	return &FileIndexStore{Dir: filepath.Join(dir, "carddav-for-proton")}, nil
}

func (s *FileIndexStore) path(book string) string {
	return filepath.Join(s.Dir, "index-"+book+".json")
}

func (s *FileIndexStore) Load(book string) (map[string]service.IndexEntry, error) {
	data, err := os.ReadFile(s.path(book))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries map[string]service.IndexEntry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, err
	}
	return entries, nil
}

func (s *FileIndexStore) Save(book string, entries map[string]service.IndexEntry) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(entries)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(s.Dir, ".index-*.json")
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
	return os.Rename(tmp.Name(), s.path(book))
}

// Remove forgets a book's index, when the book is removed.
func (s *FileIndexStore) Remove(book string) error {
	err := os.Remove(s.path(book))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
