package core_test

import (
	"context"
	"errors"
	"testing"

	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"github.com/emersion/go-vcard"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/core/coretest"
)

// writeBench is an account over a fake that checks writes as Proton does.
type writeBench struct {
	fake *coretest.FakeContacts
	kr   *crypto.KeyRing
	acc  *core.Account
}

func newWriteBench(t *testing.T) *writeBench {
	t.Helper()
	kr := mustKeyRing(t, "user")
	fake := coretest.NewFakeContacts()
	fake.Keys = kr
	return &writeBench{fake: fake, kr: kr, acc: core.NewAccount(fake, &core.Keys{User: kr, Decrypt: kr})}
}

// field adds a field to a card, with an optional group.
func field(c vcard.Card, name, group, value string) {
	c.Add(name, &vcard.Field{Value: value, Group: group})
}

// protonContact builds a contact laid out as Proton's web client does,
// with a contact group on its address.
func (b *writeBench) protonContact(t *testing.T) string {
	t.Helper()

	signed := vcard.Card{}
	field(signed, vcard.FieldVersion, "", "4.0")
	field(signed, vcard.FieldFormattedName, "", "Ada Example")
	field(signed, vcard.FieldUID, "", "uid-ada")
	field(signed, vcard.FieldEmail, "item1", "ada@example.com")
	field(signed, "X-PM-ENCRYPT", "item1", "true")

	private := vcard.Card{}
	field(private, vcard.FieldVersion, "", "4.0")
	field(private, vcard.FieldTelephone, "", "+1 555 0100")
	field(private, vcard.FieldNote, "", "met at the conference")

	clear := vcard.Card{}
	field(clear, vcard.FieldVersion, "", "4.0")
	field(clear, vcard.FieldCategories, "item1", "Family")

	return b.fake.Add(proton.Cards{
		mustCard(t, proton.CardTypeClear, clear, nil, nil),
		mustCard(t, proton.CardTypeSigned, signed, b.kr, nil),
		mustCard(t, proton.CardTypeSigned|proton.CardTypeEncrypted, private, b.kr, b.kr),
	})
}

// asClient returns the card a client holds: what the service served.
func (b *writeBench) asClient(t *testing.T, id string) (vcard.Card, string) {
	t.Helper()
	got, err := b.acc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return got.Card, got.ETag
}

func typesOf(cards proton.Cards) map[proton.CardType]int {
	out := map[proton.CardType]int{}
	for _, c := range cards {
		out[c.Type]++
	}
	return out
}

func TestSplitPutsEachFieldInItsCard(t *testing.T) {
	c := vcard.Card{}
	field(c, vcard.FieldVersion, "", "4.0")
	field(c, vcard.FieldFormattedName, "", "Ada")
	field(c, vcard.FieldUID, "", "uid-ada")
	field(c, vcard.FieldEmail, "", "ada@example.com")
	field(c, vcard.FieldEmail, "item1", "work@example.com")
	field(c, "X-PM-SIGN", "item1", "true")
	field(c, vcard.FieldCategories, "item1", "Team")
	field(c, vcard.FieldTelephone, "", "+1 555 0100")
	field(c, vcard.FieldName, "", "Example;Ada;;;")
	field(c, vcard.FieldNote, "", "note")

	signed, encrypted, clear := core.SplitCard(c)

	for _, name := range []string{vcard.FieldFormattedName, vcard.FieldUID, vcard.FieldEmail, "X-PM-SIGN"} {
		if signed[name] == nil {
			t.Errorf("%s missing from the signed card", name)
		}
	}
	for _, name := range []string{vcard.FieldTelephone, vcard.FieldName, vcard.FieldNote} {
		if signed[name] != nil || encrypted[name] == nil {
			t.Errorf("%s not in the encrypted card alone", name)
		}
	}
	if clear[vcard.FieldCategories] == nil || encrypted[vcard.FieldCategories] != nil {
		t.Error("CATEGORIES not in the clear card alone")
	}

	groups := map[string]bool{}
	for _, e := range signed[vcard.FieldEmail] {
		if e.Group == "" {
			t.Error("an address has no group")
		}
		if groups[e.Group] {
			t.Errorf("group %s given twice", e.Group)
		}
		groups[e.Group] = true
	}
	for _, card := range []vcard.Card{signed, encrypted, clear} {
		if card.Value(vcard.FieldVersion) != "4.0" {
			t.Error("a card is not vCard 4.0")
		}
	}
}

func TestSplitFillsAMissingName(t *testing.T) {
	c := vcard.Card{}
	field(c, vcard.FieldUID, "", "u")
	field(c, vcard.FieldEmail, "", "only@example.com")
	signed, _, _ := core.SplitCard(c)
	if signed.Value(vcard.FieldFormattedName) != "only@example.com" {
		t.Errorf("FN = %q", signed.Value(vcard.FieldFormattedName))
	}
}

func TestUpdateIsAcceptedAndReadBack(t *testing.T) {
	b := newWriteBench(t)
	id := b.protonContact(t)
	ctx := context.Background()

	card, etag := b.asClient(t, id)
	card.SetValue(vcard.FieldTelephone, "+1 555 0199")
	card.AddValue(vcard.FieldTitle, "Engineer")

	entry, err := b.acc.Update(ctx, id, etag, card)
	if err != nil {
		t.Fatal(err)
	}
	if entry.ETag == etag {
		t.Error("ETag unchanged after an update")
	}

	back, _ := b.asClient(t, id)
	if back.Value(vcard.FieldTelephone) != "+1 555 0199" || back.Value(vcard.FieldTitle) != "Engineer" {
		t.Errorf("update not read back: tel %q, title %q", back.Value(vcard.FieldTelephone), back.Value(vcard.FieldTitle))
	}
	if back.Value(vcard.FieldNote) != "met at the conference" {
		t.Error("untouched field lost")
	}
}

func TestUpdateKeepsWhatTheClientDoesNotKnow(t *testing.T) {
	b := newWriteBench(t)
	id := b.protonContact(t)

	// A client that knows neither contact groups nor X-PM fields.
	card, etag := b.asClient(t, id)
	delete(card, vcard.FieldCategories)
	delete(card, "X-PM-ENCRYPT")
	card.SetValue(vcard.FieldNote, "edited")

	if _, err := b.acc.Update(context.Background(), id, etag, card); err != nil {
		t.Fatal(err)
	}

	types := typesOf(b.fake.Cards(id))
	if types[proton.CardTypeClear] != 1 {
		t.Errorf("contact group card lost: %v", types)
	}
	back, _ := b.asClient(t, id)
	if back.Value(vcard.FieldCategories) != "Family" || back.Value("X-PM-ENCRYPT") != "true" {
		t.Errorf("group %q or X-PM %q lost", back.Value(vcard.FieldCategories), back.Value("X-PM-ENCRYPT"))
	}
	if back.Value(vcard.FieldNote) != "edited" {
		t.Error("the edit itself was lost")
	}
}

func TestRemovedAddressTakesItsFieldsAlong(t *testing.T) {
	b := newWriteBench(t)
	id := b.protonContact(t)

	card, etag := b.asClient(t, id)
	delete(card, vcard.FieldEmail)
	delete(card, vcard.FieldCategories)
	delete(card, "X-PM-ENCRYPT")

	if _, err := b.acc.Update(context.Background(), id, etag, card); err != nil {
		t.Fatal(err)
	}
	back, _ := b.asClient(t, id)
	if back.Value(vcard.FieldCategories) != "" || back.Value("X-PM-ENCRYPT") != "" {
		t.Error("fields of a removed address were brought back")
	}
}

func TestUpdateNeverChangesTheUID(t *testing.T) {
	b := newWriteBench(t)
	id := b.protonContact(t)

	card, etag := b.asClient(t, id)
	card.SetValue(vcard.FieldUID, "another-uid")
	if _, err := b.acc.Update(context.Background(), id, etag, card); err != nil {
		t.Fatal(err)
	}
	back, _ := b.asClient(t, id)
	if back.Value(vcard.FieldUID) != "uid-ada" {
		t.Errorf("UID changed to %q", back.Value(vcard.FieldUID))
	}
}

func TestStaleUpdateIsRefusedAndWritesNothing(t *testing.T) {
	b := newWriteBench(t)
	id := b.protonContact(t)
	ctx := context.Background()

	card, staleETag := b.asClient(t, id)

	// Someone edits the contact elsewhere meanwhile.
	other, freshETag := b.asClient(t, id)
	other.SetValue(vcard.FieldNote, "edited elsewhere")
	if _, err := b.acc.Update(ctx, id, freshETag, other); err != nil {
		t.Fatal(err)
	}
	updatesBefore := b.fake.Updates

	card.SetValue(vcard.FieldNote, "edited here")
	_, err := b.acc.Update(ctx, id, staleETag, card)

	var coreErr *core.Error
	if !errors.As(err, &coreErr) || coreErr.Code != core.CodeConflict {
		t.Fatalf("err = %v, want CodeConflict", err)
	}
	if b.fake.Updates != updatesBefore {
		t.Error("a stale update was written")
	}
	back, _ := b.asClient(t, id)
	if back.Value(vcard.FieldNote) != "edited elsewhere" {
		t.Errorf("note = %q", back.Value(vcard.FieldNote))
	}
}

func TestUpdateOfAContactWithAnUnreadableCardIsRefused(t *testing.T) {
	b := newWriteBench(t)
	stranger := mustKeyRing(t, "stranger")
	id := b.fake.Add(proton.Cards{
		mustCard(t, proton.CardTypeSigned, identity(), b.kr, nil),
		mustCard(t, proton.CardTypeSigned|proton.CardTypeEncrypted, private(), b.kr, stranger),
	})

	card, etag := b.asClient(t, id)
	_, err := b.acc.Update(context.Background(), id, etag, card)

	var coreErr *core.Error
	if !errors.As(err, &coreErr) || coreErr.Code != core.CodeUnsafe {
		t.Fatalf("err = %v, want CodeUnsafe", err)
	}
	if b.fake.Updates != 0 {
		t.Error("the contact was written anyway")
	}
}

func TestCreateIsAcceptedAndReadBack(t *testing.T) {
	b := newWriteBench(t)

	c := vcard.Card{}
	field(c, vcard.FieldVersion, "", "4.0")
	field(c, vcard.FieldUID, "", "uid-new")
	field(c, vcard.FieldFormattedName, "", "New Person")
	field(c, vcard.FieldEmail, "", "new@example.com")
	field(c, vcard.FieldTelephone, "", "+1 555 0123")

	entry, err := b.acc.Create(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if entry.ID == "" || entry.ETag == "" {
		t.Fatalf("incomplete entry: %+v", entry)
	}
	types := typesOf(b.fake.Cards(entry.ID))
	if types[proton.CardTypeSigned] != 1 || types[proton.CardTypeSigned|proton.CardTypeEncrypted] != 1 || types[proton.CardTypeClear] != 0 {
		t.Errorf("unexpected card types: %v", types)
	}

	back, _ := b.asClient(t, entry.ID)
	if back.Value(vcard.FieldUID) != "uid-new" || back.Value(vcard.FieldTelephone) != "+1 555 0123" {
		t.Errorf("not read back: %v", back)
	}
}

func TestCreateWithATakenUIDIsRefused(t *testing.T) {
	b := newWriteBench(t)
	b.protonContact(t)

	c := vcard.Card{}
	field(c, vcard.FieldUID, "", "uid-ada")
	field(c, vcard.FieldFormattedName, "", "Copy")

	_, err := b.acc.Create(context.Background(), c)
	var coreErr *core.Error
	if !errors.As(err, &coreErr) || coreErr.Code != core.CodeRefused {
		t.Fatalf("err = %v, want CodeRefused", err)
	}
}

func TestCreateGivesAUIDWhenMissing(t *testing.T) {
	b := newWriteBench(t)
	c := vcard.Card{}
	field(c, vcard.FieldFormattedName, "", "No UID")

	entry, err := b.acc.Create(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	back, _ := b.asClient(t, entry.ID)
	if back.Value(vcard.FieldUID) == "" {
		t.Error("no UID given")
	}
}

// The fake must refuse what Proton refuses, or the tests above prove
// nothing.
func TestFakeRefusesWhatProtonRefuses(t *testing.T) {
	b := newWriteBench(t)
	ctx := context.Background()

	bad := vcard.Card{}
	field(bad, vcard.FieldVersion, "", "4.0")
	field(bad, vcard.FieldFormattedName, "", "X")
	field(bad, vcard.FieldUID, "", "u-bad")
	field(bad, vcard.FieldTelephone, "", "+1") // not allowed in the signed card

	noGroup := vcard.Card{}
	field(noGroup, vcard.FieldVersion, "", "4.0")
	field(noGroup, vcard.FieldFormattedName, "", "X")
	field(noGroup, vcard.FieldUID, "", "u-nogroup")
	field(noGroup, vcard.FieldEmail, "", "x@example.com")

	v3 := vcard.Card{}
	field(v3, vcard.FieldVersion, "", "3.0")
	field(v3, vcard.FieldFormattedName, "", "X")
	field(v3, vcard.FieldUID, "", "u-v3")

	stranger := mustKeyRing(t, "stranger")

	// valid passes every rule; each case below breaks exactly one.
	valid := func() vcard.Card {
		c := vcard.Card{}
		field(c, vcard.FieldVersion, "", "4.0")
		field(c, vcard.FieldFormattedName, "", "X")
		field(c, vcard.FieldUID, "", "u-valid")
		field(c, vcard.FieldEmail, "item1", "x@example.com")
		return c
	}
	res, err := b.fake.CreateContacts(ctx, proton.CreateContactsReq{Contacts: []proton.ContactCards{{
		Cards: proton.Cards{mustCard(t, proton.CardTypeSigned, valid(), b.kr, nil)},
	}}})
	if err != nil || res[0].Response.Code != proton.SuccessCode {
		t.Fatalf("a valid contact was refused: %v %+v", err, res)
	}
	b.fake.Remove(res[0].Response.Contact.ID)

	noFN := valid()
	delete(noFN, vcard.FieldFormattedName)

	cases := map[string]proton.Cards{
		"phone in the signed card":   {mustCard(t, proton.CardTypeSigned, bad, b.kr, nil)},
		"address without its group":  {mustCard(t, proton.CardTypeSigned, noGroup, b.kr, nil)},
		"vCard 3.0":                  {mustCard(t, proton.CardTypeSigned, v3, b.kr, nil)},
		"signature by another key":   {mustCard(t, proton.CardTypeSigned, valid(), stranger, nil)},
		"two signed cards":           {mustCard(t, proton.CardTypeSigned, valid(), b.kr, nil), mustCard(t, proton.CardTypeSigned, valid(), b.kr, nil)},
		"no signed card":             {mustCard(t, proton.CardTypeSigned|proton.CardTypeEncrypted, private(), b.kr, b.kr)},
		"signed card without its FN": {mustCard(t, proton.CardTypeSigned, noFN, b.kr, nil)},
	}

	for name, cards := range cases {
		res, err := b.fake.CreateContacts(ctx, proton.CreateContactsReq{Contacts: []proton.ContactCards{{Cards: cards}}})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res[0].Response.Code == proton.SuccessCode {
			t.Errorf("%s: accepted", name)
		}
	}
}
