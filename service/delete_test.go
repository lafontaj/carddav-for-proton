package service_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ProtonMail/go-proton-api"
	"github.com/emersion/go-vcard"
)

// memTrash keeps copies in memory and can be made to fail.
type memTrash struct {
	mu        sync.Mutex
	copies    map[string]vcard.Card
	fail      error
	discarded []string
	n         int
}

func (m *memTrash) Save(book string, card vcard.Card, _ time.Time) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return "", m.fail
	}
	if m.copies == nil {
		m.copies = map[string]vcard.Card{}
	}
	m.n++
	path := book + "/copy-" + string(rune('0'+m.n)) + ".vcf"
	m.copies[path] = card
	return path, nil
}

func (m *memTrash) Discard(path string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.copies, path)
	m.discarded = append(m.discarded, path)
	return nil
}

func TestDeleteKeepsACopyThenDeletes(t *testing.T) {
	trash := &memTrash{}
	w := newWritableWithTrash(t, trash)

	r := w.do(t, http.MethodDelete, adaFile, "", nil)
	if r.status != http.StatusNoContent && r.status != http.StatusOK {
		t.Fatalf("DELETE: %d %s", r.status, r.body)
	}

	if len(trash.copies) != 1 {
		t.Fatalf("%d copies kept, want 1", len(trash.copies))
	}
	for path, card := range trash.copies {
		if !strings.HasPrefix(path, "first/") {
			t.Errorf("copy filed under %q", path)
		}
		if card.Value(vcard.FieldTelephone) != "+1 555 0100" || card.Value(vcard.FieldEmail) != "ada@example.com" {
			t.Errorf("incomplete copy: %v", card)
		}
	}

	if _, err := w.fake.GetContact(context.Background(), w.adaID); err == nil {
		t.Error("contact still at Proton")
	}
	if got := w.do(t, http.MethodGet, adaFile, "", nil); got.status != http.StatusNotFound {
		t.Errorf("deleted contact still served: %d", got.status)
	}
}

func TestNoCopyMeansNoDeletion(t *testing.T) {
	trash := &memTrash{fail: errors.New("disk full")}
	w := newWritableWithTrash(t, trash)

	if r := w.do(t, http.MethodDelete, adaFile, "", nil); r.status < 400 {
		t.Fatalf("DELETE succeeded without a copy: %d", r.status)
	}
	if w.fake.Deletes != 0 {
		t.Error("contact deleted although no copy was kept")
	}
}

func TestFailedDeletionDropsTheCopy(t *testing.T) {
	trash := &memTrash{}
	w := newWritableWithTrash(t, trash)
	w.fake.FailDelete = &proton.APIError{Status: 422, Code: 2001, Message: "refused"}

	if r := w.do(t, http.MethodDelete, adaFile, "", nil); r.status < 400 {
		t.Fatalf("DELETE reported success: %d", r.status)
	}
	if len(trash.copies) != 0 || len(trash.discarded) != 1 {
		t.Errorf("copy left in the trash for a contact still at Proton: %v", trash.copies)
	}
	if _, err := w.fake.GetContact(context.Background(), w.adaID); err != nil {
		t.Errorf("contact gone: %v", err)
	}
}

func TestContactWithAnUnreadableCardIsNotDeleted(t *testing.T) {
	trash := &memTrash{}
	w := newWritableWithTrash(t, trash)

	// A second contact whose encrypted card was sealed for another key.
	stranger := mustKeyRing(t, "stranger")
	w.fake.Add(contactCards(t, w.kr, stranger, "Locked Example", "locked@example.com", "+1 555 0101"))

	r := w.do(t, http.MethodDelete, "/principal/books/first/uid-locked@example.com.vcf", "", nil)
	if r.status != http.StatusConflict {
		t.Fatalf("DELETE: %d, want 409", r.status)
	}
	if len(trash.copies) != 0 || w.fake.Deletes != 0 {
		t.Error("an incomplete copy was kept or the contact deleted")
	}
}
