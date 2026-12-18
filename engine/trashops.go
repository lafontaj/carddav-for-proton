package engine

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

// TrashList returns the copies of a book's deleted contacts, oldest first.
func (e *Engine) TrashList(slug string) ([]TrashItem, error) {
	if err := e.requireBook(slug); err != nil {
		return nil, err
	}
	return e.Trash.List(slug)
}

// TrashRemove removes the copies named by their IDs and returns those
// removed. An ID is a file name in the book's trash and nothing else: a
// name holding a path is refused, so that no file outside the trash can
// ever be removed this way.
func (e *Engine) TrashRemove(slug string, ids []string) ([]TrashItem, error) {
	items, err := e.TrashList(slug)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]TrashItem, len(items))
	for _, it := range items {
		byID[it.ID] = it
	}

	var picked []TrashItem
	for _, id := range ids {
		if id == "" || id != filepath.Base(id) || strings.ContainsRune(id, filepath.Separator) {
			return nil, errors.New(i18n.T("%q does not name a copy in the trash", id))
		}
		it, ok := byID[id]
		if !ok {
			return nil, errors.New(i18n.T("%q does not name a copy in the trash", id))
		}
		picked = append(picked, it)
	}

	var removed []TrashItem
	for _, it := range picked {
		if err := e.Trash.Discard(it.Path); err != nil {
			return removed, err
		}
		removed = append(removed, it)
	}
	return removed, nil
}

// TrashEmpty removes every copy of a book, or only those deleted more than
// olderThanDays days ago, and returns how many were removed.
func (e *Engine) TrashEmpty(slug string, olderThanDays int) (int, error) {
	if olderThanDays < 0 {
		return 0, errors.New(i18n.T("a number of days cannot be negative"))
	}
	if err := e.requireBook(slug); err != nil {
		return 0, err
	}
	return e.Trash.Purge(slug, time.Duration(olderThanDays)*24*time.Hour, time.Now())
}

// PurgeTrash removes, for every book, the copies older than the delay of
// the settings. The service calls it at start and once a day.
func (e *Engine) PurgeTrash() {
	cfg, err := e.Config()
	if err != nil {
		e.logf("%s", i18n.T("trash not emptied: %v", err))
		return
	}
	days := cfg.TrashKeepDays()
	if days == 0 {
		return
	}
	for _, b := range cfg.Books {
		n, err := e.Trash.Purge(b.Slug, time.Duration(days)*24*time.Hour, time.Now())
		if err != nil {
			e.logf("%s", i18n.T("book %s: trash not emptied: %v", b.Slug, err))
			continue
		}
		if n > 0 {
			e.logf("%s", i18n.N("book %s: %d copy older than %d days removed from the trash",
				"book %s: %d copies older than %d days removed from the trash", n, b.Slug, n, days))
		}
	}
}
