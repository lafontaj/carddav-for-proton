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

	// Updates counts accepted UpdateContact calls.
	Updates int

	// Deletes counts deleted contacts; FailDelete, when set, makes
	// DeleteContacts fail.
	Deletes    int
	FailDelete error

	// Keys, when set, lets the fake check signatures and open encrypted
	// cards, as Proton does with the account's keys.
	Keys *crypto.KeyRing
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

// Proton's refusal codes, as documented by pcontacts.
const (
	codeBadCards     proton.Code = 2001  // signature, version, field placement, email without group
	codeMissingField proton.Code = 2002  // no FN or no UID in the signed card
	codeBadType      proton.Code = 2011  // unknown card type
	codeDuplicateUID proton.Code = 2500  // a contact with this UID exists
	codeTwoSigned    proton.Code = 13060 // more than one signed card
)

func refuse(code proton.Code, msg string) *proton.APIError {
	return &proton.APIError{Status: 400, Code: code, Message: msg}
}

// signedCardFields are the fields Proton accepts in the signed card.
func signedCardField(name string) bool {
	switch name {
	case vcard.FieldVersion, vcard.FieldProductID, vcard.FieldFormattedName,
		vcard.FieldUID, vcard.FieldEmail, vcard.FieldKey:
		return true
	}
	return len(name) > 5 && name[:5] == "X-PM-"
}

// validate applies the rules Proton applies to the cards of a contact.
// It returns the UID of the contact. Signatures are checked when Keys is
// set.
func (f *FakeContacts) validate(cards proton.Cards) (string, *proton.APIError) {
	signedCount, uid := 0, ""

	for _, c := range cards {
		if c.Type > proton.CardTypeEncrypted|proton.CardTypeSigned {
			return "", refuse(codeBadType, "unknown card type")
		}

		data := c.Data
		if c.Type&proton.CardTypeEncrypted != 0 && f.Keys != nil {
			msg, err := crypto.NewPGPMessageFromArmored(c.Data)
			if err != nil {
				return "", refuse(codeBadCards, "bad encrypted card")
			}
			plain, err := f.Keys.Decrypt(msg, nil, crypto.GetUnixTime())
			if err != nil {
				return "", refuse(codeBadCards, "encrypted card does not open")
			}
			data = plain.GetString()
		}

		if c.Type&proton.CardTypeSigned != 0 && f.Keys != nil {
			sig, err := crypto.NewPGPSignatureFromArmored(c.Signature)
			if err == nil {
				err = f.Keys.VerifyDetached(crypto.NewPlainMessageFromString(data), sig, crypto.GetUnixTime())
			}
			if err != nil {
				return "", refuse(codeBadCards, "signature does not match its card")
			}
		}

		if c.Type&proton.CardTypeEncrypted != 0 && f.Keys == nil {
			continue
		}
		card, err := vcard.NewDecoder(bytes.NewReader([]byte(data))).Decode()
		if err != nil {
			return "", refuse(codeBadCards, "not a vCard")
		}
		if card.Value(vcard.FieldVersion) != "4.0" {
			return "", refuse(codeBadCards, "vCard version must be 4.0")
		}

		if c.Type == proton.CardTypeSigned {
			signedCount++
			for name, fields := range card {
				if !signedCardField(name) {
					return "", refuse(codeBadCards, "field "+name+" not allowed in the signed card")
				}
				if name == vcard.FieldEmail {
					for _, e := range fields {
						if e.Group == "" {
							return "", refuse(codeBadCards, "email without its group")
						}
					}
				}
			}
			if card.Value(vcard.FieldFormattedName) == "" || card.Value(vcard.FieldUID) == "" {
				return "", refuse(codeMissingField, "missing FN or UID")
			}
			uid = card.Value(vcard.FieldUID)
		}
	}

	switch {
	case signedCount == 0:
		return "", refuse(codeMissingField, "no signed card")
	case signedCount > 1:
		return "", refuse(codeTwoSigned, "two signed cards")
	}
	return uid, nil
}

// CreateContacts stores new contacts after checking them as Proton does.
func (f *FakeContacts) CreateContacts(_ context.Context, req proton.CreateContactsReq) ([]proton.CreateContactsRes, error) {
	out := make([]proton.CreateContactsRes, 0, len(req.Contacts))

	for i, cc := range req.Contacts {
		uid, apiErr := f.validate(cc.Cards)
		if apiErr == nil && f.uidTaken(uid, "") {
			apiErr = refuse(codeDuplicateUID, "a contact with this UID exists")
		}
		if apiErr != nil {
			out = append(out, proton.CreateContactsRes{Index: i, Response: proton.CreateContactResp{APIError: *apiErr}})
			continue
		}

		id := f.Add(cc.Cards)
		c, _ := f.peek(id)
		out = append(out, proton.CreateContactsRes{Index: i, Response: proton.CreateContactResp{
			APIError: proton.APIError{Code: proton.SuccessCode},
			Contact:  c,
		}})
	}

	return out, nil
}

// UpdateContact replaces the cards of a contact after checking them.
func (f *FakeContacts) UpdateContact(_ context.Context, id string, req proton.UpdateContactReq) (proton.Contact, error) {
	if _, ok := f.peek(id); !ok {
		return proton.Contact{}, core.ErrNotFound
	}
	if _, apiErr := f.validate(req.Cards); apiErr != nil {
		return proton.Contact{}, apiErr
	}
	f.mu.Lock()
	f.Updates++
	f.mu.Unlock()
	if err := f.Replace(id, req.Cards); err != nil {
		return proton.Contact{}, err
	}
	c, _ := f.peek(id)
	return c, nil
}

// peek returns a contact without counting a GetContact call.
func (f *FakeContacts) peek(id string) (proton.Contact, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.contacts[id]
	return c, ok
}

// uidTaken tells whether another contact than except has this UID in its
// signed card.
func (f *FakeContacts) uidTaken(uid, except string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, c := range f.contacts {
		if id == except {
			continue
		}
		for _, card := range c.Cards {
			if card.Type != proton.CardTypeSigned {
				continue
			}
			parsed, err := vcard.NewDecoder(bytes.NewReader([]byte(card.Data))).Decode()
			if err == nil && parsed.Value(vcard.FieldUID) == uid {
				return true
			}
		}
	}
	return false
}

// Cards returns the stored cards of a contact, for tests that look at
// what was written.
func (f *FakeContacts) Cards(id string) proton.Cards {
	c, _ := f.peek(id)
	return c.Cards
}

// DeleteContacts removes contacts. Unknown IDs are ignored, and the call
// can be made to fail with FailDelete.
func (f *FakeContacts) DeleteContacts(_ context.Context, req proton.DeleteContactsReq) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.FailDelete != nil {
		return f.FailDelete
	}
	for _, id := range req.IDs {
		delete(f.contacts, id)
	}
	f.Deletes += len(req.IDs)
	return nil
}
