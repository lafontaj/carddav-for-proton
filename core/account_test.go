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

// The real client must satisfy the interfaces the core depends on.
var (
	_ core.ContactsAPI = (*proton.Client)(nil)
	_ core.UnlockAPI   = (*proton.Client)(nil)
)

func mustKeyRing(t *testing.T, name string) *crypto.KeyRing {
	t.Helper()
	kr, err := coretest.NewKeyRing(name)
	if err != nil {
		t.Fatal(err)
	}
	return kr
}

func mustCard(t *testing.T, cardType proton.CardType, card vcard.Card, signKR, encKR *crypto.KeyRing) *proton.Card {
	t.Helper()
	c, err := coretest.MakeCard(cardType, card, signKR, encKR)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// identity and private mirror the usual split of a Proton contact: a
// signed card in clear text and an encrypted, signed card.
func identity() vcard.Card {
	c := make(vcard.Card)
	c.SetValue(vcard.FieldVersion, "4.0")
	c.SetValue(vcard.FieldUID, "uid-1")
	c.SetValue(vcard.FieldFormattedName, "Ada Example")
	c.AddValue(vcard.FieldEmail, "ada@example.com")
	return c
}

func private() vcard.Card {
	c := make(vcard.Card)
	c.SetValue(vcard.FieldVersion, "4.0")
	c.AddValue(vcard.FieldTelephone, "+1 555 0100")
	c.SetValue(vcard.FieldNote, "met at the conference")
	return c
}

func TestListReturnsOneEntryPerContact(t *testing.T) {
	userKR := mustKeyRing(t, "user")
	fake := coretest.NewFakeContacts()
	fake.Add(proton.Cards{mustCard(t, proton.CardTypeSigned, identity(), userKR, nil)})
	fake.Add(proton.Cards{mustCard(t, proton.CardTypeSigned, identity(), userKR, nil)})

	acc := core.NewAccount(fake, &core.Keys{User: userKR, Decrypt: userKR})

	entries, err := acc.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d entries, want 2", len(entries))
	}
	for _, e := range entries {
		if e.ID == "" || e.ETag == "" {
			t.Errorf("incomplete entry: %+v", e)
		}
	}
}

func TestGetMergesSignedAndEncryptedCards(t *testing.T) {
	userKR := mustKeyRing(t, "user")
	fake := coretest.NewFakeContacts()
	id := fake.Add(proton.Cards{
		mustCard(t, proton.CardTypeSigned, identity(), userKR, nil),
		mustCard(t, proton.CardTypeSigned|proton.CardTypeEncrypted, private(), userKR, userKR),
	})

	acc := core.NewAccount(fake, &core.Keys{User: userKR, Decrypt: userKR})

	got, err := acc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Problems) != 0 {
		t.Fatalf("unexpected problems: %+v", got.Problems)
	}

	checks := map[string]string{
		vcard.FieldFormattedName: "Ada Example",
		vcard.FieldEmail:         "ada@example.com",
		vcard.FieldTelephone:     "+1 555 0100",
		vcard.FieldNote:          "met at the conference",
		vcard.FieldVersion:       "4.0",
	}
	for field, want := range checks {
		if v := got.Card.Value(field); v != want {
			t.Errorf("%s = %q, want %q", field, v, want)
		}
	}
	if n := len(got.Card[vcard.FieldVersion]); n != 1 {
		t.Errorf("merged card has %d VERSION fields, want 1", n)
	}
}

func TestGetKeepsDataWhenSignatureFails(t *testing.T) {
	userKR := mustKeyRing(t, "user")
	strangerKR := mustKeyRing(t, "stranger")
	fake := coretest.NewFakeContacts()
	id := fake.Add(proton.Cards{mustCard(t, proton.CardTypeSigned, identity(), strangerKR, nil)})

	acc := core.NewAccount(fake, &core.Keys{User: userKR, Decrypt: userKR})

	got, err := acc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Problems) != 1 || got.Problems[0].Code != core.CodeSignature {
		t.Fatalf("problems = %+v, want one signature problem", got.Problems)
	}
	if v := got.Card.Value(vcard.FieldFormattedName); v != "Ada Example" {
		t.Errorf("name lost after a failed signature: %q", v)
	}
}

func TestGetSkipsCardThatCannotBeDecrypted(t *testing.T) {
	userKR := mustKeyRing(t, "user")
	strangerKR := mustKeyRing(t, "stranger")
	fake := coretest.NewFakeContacts()
	id := fake.Add(proton.Cards{
		mustCard(t, proton.CardTypeSigned, identity(), userKR, nil),
		mustCard(t, proton.CardTypeSigned|proton.CardTypeEncrypted, private(), userKR, strangerKR),
	})

	acc := core.NewAccount(fake, &core.Keys{User: userKR, Decrypt: userKR})

	got, err := acc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Problems) != 1 || got.Problems[0].Code != core.CodeDecrypt || got.Problems[0].CardIndex != 1 {
		t.Fatalf("problems = %+v, want one decrypt problem on card 1", got.Problems)
	}
	if v := got.Card.Value(vcard.FieldEmail); v != "ada@example.com" {
		t.Errorf("readable card lost: email = %q", v)
	}
}

func TestGetOpensCardsWrittenWithAnAddressKey(t *testing.T) {
	userKR := mustKeyRing(t, "user")
	addrKR := mustKeyRing(t, "address")

	all, err := crypto.NewKeyRing(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, kr := range []*crypto.KeyRing{userKR, addrKR} {
		for _, k := range kr.GetKeys() {
			if err := all.AddKey(k); err != nil {
				t.Fatal(err)
			}
		}
	}

	fake := coretest.NewFakeContacts()
	id := fake.Add(proton.Cards{
		mustCard(t, proton.CardTypeSigned|proton.CardTypeEncrypted, private(), addrKR, addrKR),
	})

	acc := core.NewAccount(fake, &core.Keys{User: userKR, Decrypt: all})

	got, err := acc.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Problems) != 0 {
		t.Fatalf("unexpected problems: %+v", got.Problems)
	}
	if v := got.Card.Value(vcard.FieldTelephone); v != "+1 555 0100" {
		t.Errorf("telephone = %q", v)
	}
}

func TestETagChangesWhenContactChanges(t *testing.T) {
	userKR := mustKeyRing(t, "user")
	fake := coretest.NewFakeContacts()
	id := fake.Add(proton.Cards{mustCard(t, proton.CardTypeSigned, identity(), userKR, nil)})

	acc := core.NewAccount(fake, &core.Keys{User: userKR, Decrypt: userKR})
	ctx := context.Background()

	before, err := acc.Get(ctx, id)
	if err != nil {
		t.Fatal(err)
	}

	changed := identity()
	changed.SetValue(vcard.FieldFormattedName, "Ada Changed")
	if err := fake.Replace(id, proton.Cards{mustCard(t, proton.CardTypeSigned, changed, userKR, nil)}); err != nil {
		t.Fatal(err)
	}

	entries, err := acc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if entries[0].ETag == before.ETag {
		t.Errorf("ETag did not change after an edit: %s", before.ETag)
	}
}

func TestGetReportsUnknownContactAsAPIError(t *testing.T) {
	userKR := mustKeyRing(t, "user")
	acc := core.NewAccount(coretest.NewFakeContacts(), &core.Keys{User: userKR, Decrypt: userKR})

	_, err := acc.Get(context.Background(), "missing")

	var coreErr *core.Error
	if !errors.As(err, &coreErr) || coreErr.Code != core.CodeAPI {
		t.Fatalf("err = %v, want a core.Error with CodeAPI", err)
	}
}
