package core

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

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
	api ContactsAPI

	mu        sync.Mutex
	keys      *Keys
	rekey     func(context.Context) (*Keys, error)
	lastRekey time.Time
}

// RekeyEvery is the shortest time between two reloads of the keys.
const RekeyEvery = 5 * time.Minute

// NewAccount binds an API client to the unlocked keys of its account.
func NewAccount(api ContactsAPI, keys *Keys) *Account {
	return &Account{api: api, keys: keys}
}

// SetRekey gives the account a way to unlock its keys again. The keys of
// an account change at Proton, when post-quantum protection is turned on
// for instance; a card written with a new key then cannot be decrypted
// with the keys unlocked before. When a card cannot be decrypted, the
// account reloads its keys with rekey and decodes the card again, at
// most once every RekeyEvery.
func (a *Account) SetRekey(rekey func(context.Context) (*Keys, error)) {
	a.mu.Lock()
	a.rekey = rekey
	a.mu.Unlock()
}

// currentKeys returns the keys in use.
func (a *Account) currentKeys() *Keys {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.keys
}

// decode opens the cards of a contact, reloading the keys once when a
// card cannot be decrypted.
func (a *Account) decode(ctx context.Context, cards proton.Cards) (vcard.Card, []Problem) {
	card, problems := DecodeCards(cards, a.currentKeys())
	if !hasCode(problems, CodeDecrypt) {
		return card, problems
	}

	a.mu.Lock()
	rekey := a.rekey
	if rekey == nil || time.Since(a.lastRekey) < RekeyEvery {
		a.mu.Unlock()
		return card, problems
	}
	a.lastRekey = time.Now()
	a.mu.Unlock()

	keys, err := rekey(ctx)
	if err != nil {
		return card, problems
	}
	a.mu.Lock()
	a.keys = keys
	a.mu.Unlock()
	return DecodeCards(cards, keys)
}

func hasCode(problems []Problem, code Code) bool {
	for _, p := range problems {
		if p.Code == code {
			return true
		}
	}
	return false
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

	card, problems := a.decode(ctx, c.Cards)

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

	merged, _ := a.decode(ctx, c.Cards)
	id.UID = merged.Value(vcard.FieldUID)
	return id, nil
}
