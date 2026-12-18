package core

import (
	"context"
	"fmt"
	"strings"

	"github.com/ProtonMail/go-proton-api"
	"github.com/emersion/go-vcard"
)

// ContactsAPI is the part of the Proton API the core relies on.
// *proton.Client satisfies it; tests use a fake that mimics the real
// server.
type ContactsAPI interface {
	// GetAllContacts returns metadata only: the real server leaves the
	// cards empty in a listing.
	GetAllContacts(ctx context.Context) ([]proton.Contact, error)

	// GetContact returns one contact with all its cards.
	GetContact(ctx context.Context, contactID string) (proton.Contact, error)

	// CreateContacts stores new contacts; each gets its own result.
	CreateContacts(ctx context.Context, req proton.CreateContactsReq) ([]proton.CreateContactsRes, error)

	// UpdateContact replaces the cards of a contact.
	UpdateContact(ctx context.Context, contactID string, req proton.UpdateContactReq) (proton.Contact, error)

	// DeleteContacts removes contacts.
	DeleteContacts(ctx context.Context, req proton.DeleteContactsReq) error
}

// Entry identifies one contact and its current version.
type Entry struct {
	ID   string
	ETag string
}

// Fetched is a decoded contact.
type Fetched struct {
	Entry
	Card     vcard.Card
	Problems []Problem
}

// Account gives read access to the contacts of one Proton account.
type Account struct {
	api  ContactsAPI
	keys *Keys
}

// NewAccount binds an API client to the unlocked keys of its account.
func NewAccount(api ContactsAPI, keys *Keys) *Account {
	return &Account{api: api, keys: keys}
}

// ETag derives a version tag from the metadata Proton returns in a
// listing, so that comparing versions never requires decrypting a card.
func ETag(m proton.ContactMetadata) string {
	return fmt.Sprintf("%d-%d", m.ModifyTime, m.Size)
}

// List returns every contact with its version tag.
func (a *Account) List(ctx context.Context) ([]Entry, error) {
	contacts, err := a.api.GetAllContacts(ctx)
	if err != nil {
		return nil, apiError(err)
	}

	entries := make([]Entry, 0, len(contacts))
	for _, c := range contacts {
		entries = append(entries, Entry{ID: c.ID, ETag: ETag(c.ContactMetadata)})
	}

	return entries, nil
}

// Stat returns the version tag of one contact without decrypting it.
func (a *Account) Stat(ctx context.Context, contactID string) (Entry, error) {
	c, err := a.api.GetContact(ctx, contactID)
	if err != nil {
		return Entry{}, apiError(err)
	}

	return Entry{ID: c.ID, ETag: ETag(c.ContactMetadata)}, nil
}

// Get fetches one contact and decodes its cards.
func (a *Account) Get(ctx context.Context, contactID string) (*Fetched, error) {
	c, err := a.api.GetContact(ctx, contactID)
	if err != nil {
		return nil, apiError(err)
	}

	card, problems := DecodeCards(c.Cards, a.keys)

	return &Fetched{
		Entry:    Entry{ID: c.ID, ETag: ETag(c.ContactMetadata)},
		Card:     card,
		Problems: problems,
	}, nil
}

// Identity is a contact's version tag and UID.
type Identity struct {
	Entry
	UID string
}

// Identify returns the UID of one contact. The UID sits in the clear
// cards, so nothing is decrypted unless no clear card carries it.
func (a *Account) Identify(ctx context.Context, contactID string) (Identity, error) {
	c, err := a.api.GetContact(ctx, contactID)
	if err != nil {
		return Identity{}, apiError(err)
	}

	id := Identity{Entry: Entry{ID: c.ID, ETag: ETag(c.ContactMetadata)}}

	for _, card := range c.Cards {
		if card.Type&proton.CardTypeEncrypted != 0 {
			continue
		}
		decoded, err := vcard.NewDecoder(strings.NewReader(card.Data)).Decode()
		if err != nil {
			continue
		}
		if uid := decoded.Value(vcard.FieldUID); uid != "" {
			id.UID = uid
			return id, nil
		}
	}

	merged, _ := DecodeCards(c.Cards, a.keys)
	id.UID = merged.Value(vcard.FieldUID)
	return id, nil
}
