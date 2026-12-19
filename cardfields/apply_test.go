package cardfields_test

import (
	"reflect"
	"testing"

	"github.com/emersion/go-vcard"

	"github.com/lafontaj/carddav-for-proton/cardfields"
)

const protonCard = `BEGIN:VCARD
VERSION:4.0
UID:proton-1
FN:Anne Exemple
N:Exemple;Anne;;;
TEL;TYPE=voice,work:+1 514 555 0102
item1.EMAIL;TYPE=home;PREF=1:anne@example.com
item1.X-PM-ENCRYPT:true
item1.KEY:data:application/pgp-keys;base64,AAAA
item2.EMAIL:old@example.com
item2.X-PM-SIGN:true
item1.CATEGORIES:Famille
PHOTO:https://example.com/a.jpg
IMPP:xmpp:anne@example.com
ANNIVERSARY:20000101
BDAY:19800102
NOTE:Note
END:VCARD
`

func TestUnchangedContactKeepsEveryField(t *testing.T) {
	old := parse(t, protonCard)
	got := cardfields.Apply(old, cardfields.From(old))
	if !reflect.DeepEqual(got, old) {
		t.Errorf("an unchanged contact was rewritten:\n got  %v\n want %v", got, old)
	}
}

func TestPhoneChangeKeepsWhatAPhoneCannotShow(t *testing.T) {
	old := parse(t, protonCard)
	c := cardfields.From(old)
	c.Phones = []cardfields.Typed{{Value: "+1 514 555 9999", Kind: "mobile"}}
	got := cardfields.Apply(old, c)

	tels := got[vcard.FieldTelephone]
	if len(tels) != 1 || tels[0].Value != "+1 514 555 9999" || tels[0].Params.Get(vcard.ParamType) != "cell" {
		t.Fatalf("phones: %+v", tels)
	}
	for _, name := range []string{vcard.FieldPhoto, vcard.FieldIMPP, vcard.FieldAnniversary, vcard.FieldCategories, "X-PM-ENCRYPT", vcard.FieldKey, "X-PM-SIGN"} {
		if !reflect.DeepEqual(got[name], old[name]) {
			t.Errorf("%s changed: %v, was %v", name, got[name], old[name])
		}
	}
	if !reflect.DeepEqual(got[vcard.FieldEmail], old[vcard.FieldEmail]) {
		t.Errorf("e-mail addresses were rewritten: %v", got[vcard.FieldEmail])
	}
}

func TestRemovedAddressTakesItsSettingsAlong(t *testing.T) {
	old := parse(t, protonCard)
	c := cardfields.From(old)
	c.Emails = c.Emails[:1] // old@example.com removed
	got := cardfields.Apply(old, c)

	if len(got[vcard.FieldEmail]) != 1 || got[vcard.FieldEmail][0].Group != "item1" {
		t.Fatalf("e-mail addresses: %+v", got[vcard.FieldEmail])
	}
	if _, ok := got["X-PM-SIGN"]; ok {
		t.Error("the setting of the removed address is still there")
	}
	if got.Get("X-PM-ENCRYPT") == nil || got.Get(vcard.FieldKey) == nil || got.Get(vcard.FieldCategories) == nil {
		t.Error("the fields of the kept address were lost")
	}
}

func TestAddressKindChangeKeepsItsGroup(t *testing.T) {
	old := parse(t, protonCard)
	c := cardfields.From(old)
	c.Emails[0].Kind = "work"
	got := cardfields.Apply(old, c)

	f := got[vcard.FieldEmail][0]
	if f.Group != "item1" || f.Params.Get(vcard.ParamType) != "work" {
		t.Fatalf("e-mail: %+v", f)
	}
	if got.Get("X-PM-ENCRYPT") == nil {
		t.Error("the setting of the address was lost")
	}
}

func TestNewContact(t *testing.T) {
	c := cardfields.Contact{
		Name:      cardfields.Name{Given: "Bob", Family: "Nouveau"},
		Phones:    []cardfields.Typed{{Value: "555 0101", Kind: "fax_work"}, {Value: "555 0102", Kind: "custom", Label: "chalet"}},
		Emails:    []cardfields.Typed{{Value: "bob@example.com", Kind: "other"}},
		Addresses: []cardfields.Address{{Street: "1 rue A", Locality: "Laval", Kind: "home"}},
		Org:       cardfields.Org{Company: "Exemple inc.", Title: "Chef"},
		Note:      "Une note",
		Birthday:  "--04-15",
		URLs:      []string{"https://example.com"},
	}
	got := cardfields.Apply(vcard.Card{}, c)

	if got.Value(vcard.FieldFormattedName) != "Bob Nouveau" {
		t.Errorf("FN = %q", got.Value(vcard.FieldFormattedName))
	}
	if got.Value(vcard.FieldBirthday) != "--0415" {
		t.Errorf("BDAY = %q", got.Value(vcard.FieldBirthday))
	}
	// What is written reads back as it was given.
	back := cardfields.From(got)
	c.Name.Formatted = "Bob Nouveau"
	if !reflect.DeepEqual(back, c) {
		t.Errorf("read back:\n got  %+v\n want %+v", back, c)
	}
}

func TestBirthdayChange(t *testing.T) {
	old := parse(t, protonCard)
	c := cardfields.From(old)
	c.Birthday = "1981-03-04"
	if got := cardfields.Apply(old, c).Value(vcard.FieldBirthday); got != "19810304" {
		t.Errorf("BDAY = %q", got)
	}
	c.Birthday = ""
	if got := cardfields.Apply(old, c); got.Get(vcard.FieldBirthday) != nil {
		t.Error("a removed birthday is still there")
	}
}
