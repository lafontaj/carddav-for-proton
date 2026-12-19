package cardfields_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/emersion/go-vcard"

	"github.com/lafontaj/carddav-for-proton/cardfields"
)

func parse(t *testing.T, text string) vcard.Card {
	t.Helper()
	card, err := vcard.NewDecoder(strings.NewReader(strings.ReplaceAll(text, "\n", "\r\n"))).Decode()
	if err != nil {
		t.Fatal(err)
	}
	return card
}

func TestFullCard(t *testing.T) {
	card := parse(t, `BEGIN:VCARD
VERSION:4.0
FN:Dr Anne-Marie Exemple Jr
N:Exemple;Anne-Marie;Claire;Dr;Jr
NICKNAME:Annie, Am
TEL;TYPE=cell:+1 514 555 0101
TEL;TYPE=work,voice:+1 514 555 0102
TEL;TYPE="work,fax":+1 514 555 0103
TEL;TYPE=fax:+1 514 555 0104
TEL;TYPE=pager:555 0105
TEL:555 0106
TEL;TYPE=chalet:555 0107
item1.EMAIL;TYPE=home,pref:anne@example.com
EMAIL;TYPE=work:anne@work.example
EMAIL:other@example.com
ADR;TYPE=home:;Apt 4;12 rue Exemple;Montréal;QC;H0H 0H0;Canada
ADR;TYPE=work:BP 7;;;Laval;;;
ORG:Exemple inc.;Comptabilité;Paie
TITLE:Analyste
NOTE:Première note
NOTE:Seconde note
BDAY:19800102
URL:https://example.com
END:VCARD
`)
	got := cardfields.From(card)
	want := cardfields.Contact{
		Name: cardfields.Name{
			Formatted: "Dr Anne-Marie Exemple Jr", Given: "Anne-Marie", Family: "Exemple",
			Middle: "Claire", Prefix: "Dr", Suffix: "Jr",
		},
		Nicknames: []string{"Annie", "Am"},
		Phones: []cardfields.Typed{
			{Value: "+1 514 555 0101", Kind: "mobile"},
			{Value: "+1 514 555 0102", Kind: "work"},
			{Value: "+1 514 555 0103", Kind: "fax_work"},
			{Value: "+1 514 555 0104", Kind: "fax_home"},
			{Value: "555 0105", Kind: "pager"},
			{Value: "555 0106", Kind: "other"},
			{Value: "555 0107", Kind: "custom", Label: "chalet"},
		},
		Emails: []cardfields.Typed{
			{Value: "anne@example.com", Kind: "home"},
			{Value: "anne@work.example", Kind: "work"},
			{Value: "other@example.com", Kind: "other"},
		},
		Addresses: []cardfields.Address{
			{Street: "12 rue Exemple\nApt 4", Locality: "Montréal", Region: "QC", PostalCode: "H0H 0H0", Country: "Canada", Kind: "home"},
			{POBox: "BP 7", Locality: "Laval", Kind: "work"},
		},
		Org:      cardfields.Org{Company: "Exemple inc.", Department: "Comptabilité, Paie", Title: "Analyste"},
		Note:     "Première note\n\nSeconde note",
		Birthday: "1980-01-02",
		URLs:     []string{"https://example.com"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestOnlyAFormattedName(t *testing.T) {
	got := cardfields.From(parse(t, "BEGIN:VCARD\nVERSION:4.0\nFN:Bob\nEND:VCARD\n"))
	if got.Name != (cardfields.Name{Formatted: "Bob"}) || got.Phones != nil || got.Org != (cardfields.Org{}) {
		t.Errorf("unexpected fields: %+v", got)
	}
}

func TestEmptyAddressIsLeftOut(t *testing.T) {
	got := cardfields.From(parse(t, "BEGIN:VCARD\nVERSION:4.0\nFN:X\nADR;TYPE=home:;;;;;;\nEND:VCARD\n"))
	if got.Addresses != nil {
		t.Errorf("empty address kept: %+v", got.Addresses)
	}
}

func TestBirthdays(t *testing.T) {
	for in, want := range map[string]string{
		"19800102":         "1980-01-02",
		"1980-01-02":       "1980-01-02",
		"--0415":           "--04-15",
		"--04-15":          "--04-15",
		"19800102T120000Z": "1980-01-02",
		"vers 1980":        "vers 1980",
	} {
		card := parse(t, "BEGIN:VCARD\nVERSION:4.0\nFN:X\nBDAY:"+in+"\nEND:VCARD\n")
		if got := cardfields.From(card).Birthday; got != want {
			t.Errorf("BDAY %q: got %q, want %q", in, got, want)
		}
	}
}
