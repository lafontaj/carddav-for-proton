package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/emersion/go-vcard"
)

// DefaultTrashDays is how long a deleted contact's copy is kept when the
// settings name no other delay.
const DefaultTrashDays = 90

// trashTimeLayout starts every file name in the trash, so that the
// deletion time survives a copy of the files.
const trashTimeLayout = "2006-01-02_150405"

// FileTrash keeps a copy of each deleted contact in
// ~/.local/share/carddav-for-proton/trash/<book>/, one vCard file per
// contact, readable by the owner only. Restoring a contact is importing
// its file into Thunderbird or Proton.
type FileTrash struct {
	Dir string
}

// DefaultTrash uses the user's data directory, honouring XDG_DATA_HOME.
func DefaultTrash() (*FileTrash, error) {
	base := os.Getenv("XDG_DATA_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		base = filepath.Join(home, ".local", "share")
	}
	return &FileTrash{Dir: filepath.Join(base, "carddav-for-proton", "trash")}, nil
}

func (t *FileTrash) bookDir(book string) string {
	return filepath.Join(t.Dir, book)
}

// fileLabel turns a contact's name into a safe part of a file name.
func fileLabel(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_' || r == '.':
			b.WriteRune('-')
		}
		if b.Len() >= 60 {
			break
		}
	}
	label := b.String()
	for strings.Contains(label, "--") {
		label = strings.ReplaceAll(label, "--", "-")
	}
	label = strings.Trim(label, "-")
	if label == "" {
		label = "contact"
	}
	return label
}

// Save writes the copy and makes sure it reached the disk before
// returning, so that the deletion can safely follow.
func (t *FileTrash) Save(book string, card vcard.Card, deletedAt time.Time) (string, error) {
	dir := t.bookDir(book)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}

	base := deletedAt.Format(trashTimeLayout) + "_" + fileLabel(card.Value(vcard.FieldFormattedName))
	var (
		f    *os.File
		path string
		err  error
	)
	for i := 1; i < 1000; i++ {
		path = filepath.Join(dir, base+".vcf")
		if i > 1 {
			path = filepath.Join(dir, fmt.Sprintf("%s-%d.vcf", base, i))
		}
		f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if !errors.Is(err, os.ErrExist) {
			break
		}
	}
	if err != nil {
		return "", err
	}

	if err := vcard.NewEncoder(f).Encode(card); err != nil {
		f.Close()
		os.Remove(path)
		return "", err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		os.Remove(path)
		return "", err
	}
	if err := f.Close(); err != nil {
		os.Remove(path)
		return "", err
	}
	return path, nil
}

// Discard removes a copy.
func (t *FileTrash) Discard(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// TrashItem is one copy in the trash.
type TrashItem struct {
	Path      string
	Name      string
	DeletedAt time.Time
}

// List returns a book's copies, oldest first.
func (t *FileTrash) List(book string) ([]TrashItem, error) {
	entries, err := os.ReadDir(t.bookDir(book))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var items []TrashItem
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".vcf") {
			continue
		}
		item := TrashItem{Path: filepath.Join(t.bookDir(book), e.Name())}

		stem := strings.TrimSuffix(e.Name(), ".vcf")
		if len(stem) >= len(trashTimeLayout) {
			if at, err := time.ParseInLocation(trashTimeLayout, stem[:len(trashTimeLayout)], time.Local); err == nil {
				item.DeletedAt = at
			}
		}
		if item.DeletedAt.IsZero() {
			if info, err := e.Info(); err == nil {
				item.DeletedAt = info.ModTime()
			}
		}

		item.Name = stem
		if f, err := os.Open(item.Path); err == nil {
			if card, err := vcard.NewDecoder(f).Decode(); err == nil && card.Value(vcard.FieldFormattedName) != "" {
				item.Name = card.Value(vcard.FieldFormattedName)
			}
			f.Close()
		}

		items = append(items, item)
	}

	sort.Slice(items, func(i, j int) bool {
		if items[i].DeletedAt.Equal(items[j].DeletedAt) {
			return items[i].Path < items[j].Path
		}
		return items[i].DeletedAt.Before(items[j].DeletedAt)
	})
	return items, nil
}

// Purge removes the copies deleted before now minus age, and returns how
// many were removed. An age of 0 removes every copy.
func (t *FileTrash) Purge(book string, age time.Duration, now time.Time) (int, error) {
	items, err := t.List(book)
	if err != nil {
		return 0, err
	}
	limit := now.Add(-age)
	removed := 0
	for _, it := range items {
		if age > 0 && !it.DeletedAt.Before(limit) {
			continue
		}
		if err := t.Discard(it.Path); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
