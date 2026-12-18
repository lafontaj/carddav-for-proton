// Package coretest provides test doubles for the core package.
package coretest

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"github.com/emersion/go-vcard"

	"github.com/lafontaj/carddav-for-proton/core"
)

// FakeContacts mimics the contacts endpoints of the real Proton server:
// one contact holds several cards, every change moves ModifyTime, and a
// listing returns metadata without cards.
type FakeContacts struct {
	mu       sync.Mutex
	contacts map[string]proton.Contact
	nextID   int
	clock    int64

	// GetContactCalls counts the calls to GetContact, so that tests can
	// check what a cache saves.
	GetContactCalls int
}

// NewFakeContacts returns an empty fake.
func NewFakeContacts() *FakeContacts {
	return &FakeContacts{contacts: make(map[string]proton.Contact)}
}

func (f *FakeContacts) tick() int64 {
	f.clock++
	return f.clock
}

func size(cards proton.Cards) int64 {
	var n int64
	for _, c := range cards {
		n += int64(len(c.Data) + len(c.Signature))
	}
	return n
}

// Add stores a new contact and returns its ID.
func (f *FakeContacts) Add(cards proton.Cards) string {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.nextID++
	id := fmt.Sprintf("contact-%d", f.nextID)
	now := f.tick()

	f.contacts[id] = proton.Contact{
		ContactMetadata: proton.ContactMetadata{
			ID:         id,
			CreateTime: now,
			ModifyTime: now,
			Size:       size(cards),
		},
		ContactCards: proton.ContactCards{Cards: cards},
	}

	return id
}

// Replace swaps the cards of a contact, as an edit made elsewhere would.
func (f *FakeContacts) Replace(id string, cards proton.Cards) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	c, ok := f.contacts[id]
	if !ok {
		return core.ErrNotFound
	}

	c.Cards = cards
	c.ModifyTime = f.tick()
	c.Size = size(cards)
	f.contacts[id] = c

	return nil
}

// GetAllContacts returns metadata only, sorted by ID.
func (f *FakeContacts) GetAllContacts(_ context.Context) ([]proton.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	out := make([]proton.Contact, 0, len(f.contacts))
	for _, c := range f.contacts {
		out = append(out, proton.Contact{ContactMetadata: c.ContactMetadata})
	}

	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })

	return out, nil
}

// GetContact returns one contact with its cards.
func (f *FakeContacts) GetContact(_ context.Context, id string) (proton.Contact, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.GetContactCalls++

	c, ok := f.contacts[id]
	if !ok {
		return proton.Contact{}, core.ErrNotFound
	}

	return c, nil
}

// MakeCard encodes a vCard and, depending on the card type, signs it with
// signKR and encrypts it to encKR, the way Proton clients do: the
// signature covers the plain text.
func MakeCard(cardType proton.CardType, card vcard.Card, signKR, encKR *crypto.KeyRing) (*proton.Card, error) {
	var buf bytes.Buffer
	if err := vcard.NewEncoder(&buf).Encode(card); err != nil {
		return nil, err
	}
	plain := buf.String()

	out := &proton.Card{Type: cardType, Data: plain}

	if cardType&proton.CardTypeSigned != 0 {
		sig, err := signKR.SignDetached(crypto.NewPlainMessageFromString(plain))
		if err != nil {
			return nil, err
		}
		if out.Signature, err = sig.GetArmored(); err != nil {
			return nil, err
		}
	}

	if cardType&proton.CardTypeEncrypted != 0 {
		enc, err := encKR.Encrypt(crypto.NewPlainMessageFromString(plain), nil)
		if err != nil {
			return nil, err
		}
		if out.Data, err = enc.GetArmored(); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// NewKeyRing generates a throwaway unlocked key ring for tests.
func NewKeyRing(name string) (*crypto.KeyRing, error) {
	key, err := crypto.GenerateKey(name, name+"@example.com", "x25519", 0)
	if err != nil {
		return nil, err
	}
	return crypto.NewKeyRing(key)
}

// Calls returns GetContactCalls safely.
func (f *FakeContacts) Calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.GetContactCalls
}

// Remove deletes a contact, as a deletion made elsewhere would.
func (f *FakeContacts) Remove(id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.contacts, id)
}
