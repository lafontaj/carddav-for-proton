package core

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"github.com/emersion/go-vcard"
)

// Proton spreads a contact over up to three cards, following its web
// client (the rules below are the ones documented by pcontacts, checked
// against what Proton accepts):
//
//   - the signed card, in clear text: FN, UID, EMAIL, and the per-address
//     fields KEY and X-PM-*; every EMAIL carries a group (item1., item2.);
//   - the clear card, unsigned: CATEGORIES, which ties an address to a
//     contact group through that group;
//   - the encrypted and signed card: everything else.
//
// All cards are vCard 4.0. A contact has exactly one signed card.

func isSignedField(name string) bool {
	switch name {
	case vcard.FieldFormattedName, vcard.FieldUID, vcard.FieldEmail, vcard.FieldKey:
		return true
	}
	return strings.HasPrefix(name, "X-PM-")
}

func isClearField(name string) bool {
	return name == vcard.FieldCategories
}

// skippedField names fields that each card sets for itself.
func skippedField(name string) bool {
	return name == vcard.FieldVersion || name == vcard.FieldProductID
}

// managedByClients lists the fields a CardDAV client such as Thunderbird
// edits. When a client sends a contact without one of the other fields,
// it most likely does not know the field, so the value Proton holds is
// kept rather than erased.
var managedByClients = map[string]bool{
	vcard.FieldFormattedName: true, vcard.FieldName: true, vcard.FieldNickname: true,
	vcard.FieldEmail: true, vcard.FieldTelephone: true, vcard.FieldAddress: true,
	vcard.FieldURL: true, vcard.FieldBirthday: true, vcard.FieldAnniversary: true,
	vcard.FieldNote: true, vcard.FieldOrganization: true, vcard.FieldTitle: true,
	vcard.FieldRole: true, vcard.FieldTimezone: true, vcard.FieldIMPP: true,
	vcard.FieldPhoto: true, vcard.FieldUID: true, vcard.FieldVersion: true,
	vcard.FieldProductID: true, vcard.FieldRevision: true,
}

func copyField(f *vcard.Field) *vcard.Field {
	c := *f
	if f.Params != nil {
		c.Params = make(vcard.Params, len(f.Params))
		for k, v := range f.Params {
			c.Params[k] = append([]string(nil), v...)
		}
	}
	return &c
}

// Merge builds the card to store from the card Proton holds (old) and the
// card a client sends (incoming). The incoming card wins for every field
// it carries and for every field clients edit. A field the client does
// not know and did not send, such as a contact group, is kept from old.
// The UID never changes: the contact's file name depends on it.
func Merge(old, incoming vcard.Card) vcard.Card {
	out := make(vcard.Card, len(incoming))
	for name, fields := range incoming {
		for _, f := range fields {
			out.Add(name, copyField(f))
		}
	}

	groupsWithEmail := map[string]bool{}
	for _, f := range out[vcard.FieldEmail] {
		if f.Group != "" {
			groupsWithEmail[strings.ToLower(f.Group)] = true
		}
	}

	for name, fields := range old {
		if managedByClients[name] {
			continue
		}
		if _, sent := incoming[name]; sent {
			continue
		}
		for _, f := range fields {
			// A field tied to an address is dropped with the address.
			if f.Group != "" && !groupsWithEmail[strings.ToLower(f.Group)] {
				continue
			}
			out.Add(name, copyField(f))
		}
	}

	if uid := old.Value(vcard.FieldUID); uid != "" {
		out.SetValue(vcard.FieldUID, uid)
	}

	return out
}

// SplitCard spreads a contact over the signed, encrypted and clear cards.
// Every EMAIL without a group is given one. A missing FN is filled from
// the structured name or the first address, as Proton requires one.
func SplitCard(card vcard.Card) (signed, encrypted, clear vcard.Card) {
	signed, encrypted, clear = vcard.Card{}, vcard.Card{}, vcard.Card{}
	for _, c := range []vcard.Card{signed, encrypted, clear} {
		c.SetValue(vcard.FieldVersion, "4.0")
	}

	used := map[string]bool{}
	for _, fields := range card {
		for _, f := range fields {
			if f.Group != "" {
				used[strings.ToLower(f.Group)] = true
			}
		}
	}
	next := 1
	freshGroup := func() string {
		for {
			g := fmt.Sprintf("item%d", next)
			next++
			if !used[g] {
				used[g] = true
				return g
			}
		}
	}

	names := make([]string, 0, len(card))
	for name := range card {
		names = append(names, name)
	}
	sort.Strings(names) // stable output

	for _, name := range names {
		if skippedField(name) {
			continue
		}
		for i, f := range card[name] {
			f = copyField(f)
			switch {
			case isSignedField(name):
				// Proton takes one FN and one UID.
				if (name == vcard.FieldFormattedName || name == vcard.FieldUID) && i > 0 {
					continue
				}
				if name == vcard.FieldEmail && f.Group == "" {
					f.Group = freshGroup()
				}
				signed.Add(name, f)
			case isClearField(name):
				clear.Add(name, f)
			default:
				encrypted.Add(name, f)
			}
		}
	}

	if signed.Value(vcard.FieldFormattedName) == "" {
		fn := ""
		if n := card.Name(); n != nil {
			fn = strings.TrimSpace(strings.Join([]string{n.GivenName, n.FamilyName}, " "))
		}
		if fn == "" {
			fn = signed.Value(vcard.FieldEmail)
		}
		signed.SetValue(vcard.FieldFormattedName, fn)
	}

	return signed, encrypted, clear
}

// hasContent tells whether a card says more than its VERSION.
func hasContent(c vcard.Card) bool {
	for name := range c {
		if !skippedField(name) {
			return true
		}
	}
	return false
}

func encodeCard(c vcard.Card) (string, error) {
	var buf bytes.Buffer
	if err := vcard.NewEncoder(&buf).Encode(c); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// EncodeCards turns the three cards into what Proton stores: the signed
// card signed with the user key; the private card encrypted to the user
// key and signed in clear; the clear card as is. Empty cards are left
// out, except the signed card, which every contact has.
func EncodeCards(signed, encrypted, clear vcard.Card, keys *Keys) (proton.Cards, error) {
	var out proton.Cards

	if hasContent(clear) {
		data, err := encodeCard(clear)
		if err != nil {
			return nil, err
		}
		out = append(out, &proton.Card{Type: proton.CardTypeClear, Data: data})
	}

	data, err := encodeCard(signed)
	if err != nil {
		return nil, err
	}
	sig, err := keys.User.SignDetached(crypto.NewPlainMessageFromString(data))
	if err != nil {
		return nil, err
	}
	armoredSig, err := sig.GetArmored()
	if err != nil {
		return nil, err
	}
	out = append(out, &proton.Card{Type: proton.CardTypeSigned, Data: data, Signature: armoredSig})

	if hasContent(encrypted) {
		plain, err := encodeCard(encrypted)
		if err != nil {
			return nil, err
		}
		sig, err := keys.User.SignDetached(crypto.NewPlainMessageFromString(plain))
		if err != nil {
			return nil, err
		}
		armoredSig, err := sig.GetArmored()
		if err != nil {
			return nil, err
		}
		enc, err := keys.User.Encrypt(crypto.NewPlainMessageFromString(plain), nil)
		if err != nil {
			return nil, err
		}
		armored, err := enc.GetArmored()
		if err != nil {
			return nil, err
		}
		out = append(out, &proton.Card{
			Type:      proton.CardTypeEncrypted | proton.CardTypeSigned,
			Data:      armored,
			Signature: armoredSig,
		})
	}

	return out, nil
}

// writeError classifies an error from a write call.
func writeError(err error) *Error {
	if IsNotFound(err) {
		return &Error{Code: CodeNotFound, Err: err}
	}
	var apiErr *proton.APIError
	if errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 {
		return &Error{Code: CodeRefused, Err: err}
	}
	return &Error{Code: CodeAPI, Err: err}
}

// Update stores a client's version of an existing contact.
//
// When expectedETag is set and the contact changed at Proton since the
// client read it, nothing is written and CodeConflict is returned: the
// client must read the contact again. A contact with a card that cannot
// be read is not written either (CodeUnsafe): the merge would lose it.
func (a *Account) Update(ctx context.Context, contactID, expectedETag string, card vcard.Card) (Entry, error) {
	current, err := a.api.GetContact(ctx, contactID)
	if err != nil {
		return Entry{}, apiError(err)
	}
	if expectedETag != "" && ETag(current.ContactMetadata) != expectedETag {
		return Entry{}, &Error{Code: CodeConflict, Err: fmt.Errorf("contact changed at Proton since it was read")}
	}

	old, problems := a.decode(ctx, current.Cards)
	for _, p := range problems {
		if p.Code == CodeDecrypt || p.Code == CodeParse {
			return Entry{}, &Error{Code: CodeUnsafe, Err: fmt.Errorf("card %d cannot be read: %w", p.CardIndex, p.Err)}
		}
	}

	vcard.ToV4(card)
	signed, encrypted, clear := SplitCard(Merge(old, card))
	cards, err := EncodeCards(signed, encrypted, clear, a.currentKeys())
	if err != nil {
		return Entry{}, &Error{Code: CodeAPI, Err: err}
	}

	updated, err := a.api.UpdateContact(ctx, contactID, proton.UpdateContactReq{Cards: cards})
	if err != nil {
		return Entry{}, writeError(err)
	}

	return Entry{ID: contactID, ETag: ETag(updated.ContactMetadata)}, nil
}

// Create stores a new contact. A card without a UID is given one.
func (a *Account) Create(ctx context.Context, card vcard.Card) (Entry, error) {
	vcard.ToV4(card)
	if card.Value(vcard.FieldUID) == "" {
		buf := make([]byte, 16)
		if _, err := rand.Read(buf); err != nil {
			return Entry{}, &Error{Code: CodeAPI, Err: err}
		}
		card.SetValue(vcard.FieldUID, "carddav-for-proton-"+hex.EncodeToString(buf))
	}

	signed, encrypted, clear := SplitCard(card)
	cards, err := EncodeCards(signed, encrypted, clear, a.currentKeys())
	if err != nil {
		return Entry{}, &Error{Code: CodeAPI, Err: err}
	}

	res, err := a.api.CreateContacts(ctx, proton.CreateContactsReq{
		Contacts: []proton.ContactCards{{Cards: cards}},
	})
	if err != nil {
		return Entry{}, writeError(err)
	}
	if len(res) != 1 {
		return Entry{}, &Error{Code: CodeAPI, Err: fmt.Errorf("Proton answered %d results for one contact", len(res))}
	}
	r := res[0].Response
	if r.Code != proton.SuccessCode {
		apiErr := r.APIError
		if apiErr.Status == 0 {
			apiErr.Status = 422
		}
		return Entry{}, &Error{Code: CodeRefused, Err: &apiErr}
	}

	return Entry{ID: r.Contact.ID, ETag: ETag(r.Contact.ContactMetadata)}, nil
}

// Delete removes a contact at Proton. Keeping a copy first is the
// caller's job.
func (a *Account) Delete(ctx context.Context, contactID string) error {
	if err := a.api.DeleteContacts(ctx, proton.DeleteContactsReq{IDs: []string{contactID}}); err != nil {
		return writeError(err)
	}
	return nil
}
