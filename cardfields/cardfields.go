// Package cardfields turns a vCard into the plain fields of an address book
// on a phone: names, phones, e-mail addresses, postal addresses and so on,
// each with a kind the phone knows.
//
// It only reads. Whatever a phone has no place for is left out, and the
// contact at Proton keeps it.
package cardfields

import (
	"strings"

	"github.com/emersion/go-vcard"
)

// Contact is one contact as a phone stores it.
type Contact struct {
	Name      Name      `json:"name"`
	Nicknames []string  `json:"nicknames,omitempty"`
	Phones    []Typed   `json:"phones,omitempty"`
	Emails    []Typed   `json:"emails,omitempty"`
	Addresses []Address `json:"addresses,omitempty"`
	Org       Org       `json:"org"`
	Note      string    `json:"note,omitempty"`
	// Birthday is YYYY-MM-DD, or --MM-DD without a year; a value in
	// another form is passed on as it is.
	Birthday string   `json:"birthday,omitempty"`
	URLs     []string `json:"urls,omitempty"`

	// Photo is the image of the contact, in base64, as Proton holds it;
	// PhotoTag tells one image from another without carrying it. Both
	// are empty when the card has no image a phone can show.
	Photo    string `json:"photo,omitempty"`
	PhotoTag string `json:"photoTag,omitempty"`
	// PhotoChange says what a phone did to the photo: PhotoSet when Photo
	// holds a new image, PhotoRemove when the image was taken away, and
	// nothing when the photo is left as Proton has it. A photo read back
	// from a phone is never sent unless it changed there: the phone
	// compresses the images it keeps again, and each round would wear it.
	PhotoChange string `json:"photoChange,omitempty"`
}

// Name is the structured name, with the name as it is shown.
type Name struct {
	Formatted string `json:"formatted,omitempty"`
	Given     string `json:"given,omitempty"`
	Family    string `json:"family,omitempty"`
	Middle    string `json:"middle,omitempty"`
	Prefix    string `json:"prefix,omitempty"`
	Suffix    string `json:"suffix,omitempty"`
}

// Typed is a phone number or an e-mail address with its kind. Kind is
// one of the kinds listed for each field; "custom" comes with a Label.
type Typed struct {
	Value string `json:"value"`
	Kind  string `json:"kind"`
	Label string `json:"label,omitempty"`
}

// Address is a postal address. Kind is home, work, other or custom.
type Address struct {
	Street     string `json:"street,omitempty"`
	POBox      string `json:"pobox,omitempty"`
	Locality   string `json:"locality,omitempty"`
	Region     string `json:"region,omitempty"`
	PostalCode string `json:"postcode,omitempty"`
	Country    string `json:"country,omitempty"`
	Kind       string `json:"kind"`
	Label      string `json:"label,omitempty"`
}

// Org is where the contact works.
type Org struct {
	Company    string `json:"company,omitempty"`
	Department string `json:"department,omitempty"`
	Title      string `json:"title,omitempty"`
}

// From reads the fields of a card.
func From(card vcard.Card) Contact {
	var c Contact

	c.Name.Formatted = strings.TrimSpace(card.PreferredValue(vcard.FieldFormattedName))
	if n := card.Name(); n != nil {
		c.Name.Given = n.GivenName
		c.Name.Family = n.FamilyName
		c.Name.Middle = n.AdditionalName
		c.Name.Prefix = n.HonorificPrefix
		c.Name.Suffix = n.HonorificSuffix
	}

	for _, v := range card.Values(vcard.FieldNickname) {
		for _, n := range strings.Split(v, ",") {
			if n = strings.TrimSpace(n); n != "" {
				c.Nicknames = append(c.Nicknames, n)
			}
		}
	}

	for _, f := range card[vcard.FieldTelephone] {
		if v := strings.TrimSpace(f.Value); v != "" {
			kind, label := phoneKind(types(f))
			c.Phones = append(c.Phones, Typed{Value: v, Kind: kind, Label: label})
		}
	}

	for _, f := range card[vcard.FieldEmail] {
		if v := strings.TrimSpace(f.Value); v != "" {
			kind, label := placeKind(types(f))
			c.Emails = append(c.Emails, Typed{Value: v, Kind: kind, Label: label})
		}
	}

	for _, a := range card.Addresses() {
		street := joinLines(a.StreetAddress, a.ExtendedAddress)
		addr := Address{
			Street: street, POBox: a.PostOfficeBox, Locality: a.Locality,
			Region: a.Region, PostalCode: a.PostalCode, Country: a.Country,
		}
		if addr == (Address{}) {
			continue
		}
		addr.Kind, addr.Label = placeKind(types(a.Field))
		c.Addresses = append(c.Addresses, addr)
	}

	if org := card.Value(vcard.FieldOrganization); org != "" {
		parts := strings.SplitN(org, ";", 2)
		c.Org.Company = strings.TrimSpace(parts[0])
		if len(parts) == 2 {
			c.Org.Department = strings.TrimSpace(strings.ReplaceAll(parts[1], ";", ", "))
		}
	}
	c.Org.Title = strings.TrimSpace(card.Value(vcard.FieldTitle))

	var notes []string
	for _, v := range card.Values(vcard.FieldNote) {
		if v = strings.TrimSpace(v); v != "" {
			notes = append(notes, v)
		}
	}
	c.Note = strings.Join(notes, "\n\n")

	c.Birthday = birthday(card.Value(vcard.FieldBirthday))

	for _, v := range card.Values(vcard.FieldURL) {
		if v = strings.TrimSpace(v); v != "" {
			c.URLs = append(c.URLs, v)
		}
	}

	c.Photo, c.PhotoTag = photoOf(card)

	return c
}

// types returns the TYPE values of a field, in lower case, split on
// commas as vCard 4 allows.
func types(f *vcard.Field) []string {
	if f == nil {
		return nil
	}
	var out []string
	for _, v := range f.Params[vcard.ParamType] {
		for _, t := range strings.Split(v, ",") {
			if t = strings.ToLower(strings.Trim(strings.TrimSpace(t), `"`)); t != "" {
				out = append(out, t)
			}
		}
	}
	return out
}

// neutral are the types that say nothing about the kind.
var neutral = map[string]bool{
	"pref": true, "voice": true, "internet": true, "text": true,
	"video": true, "msg": true, "x400": true,
}

// custom returns the first type that is neither known nor neutral: a
// label the user gave.
func custom(ts []string, known map[string]bool) string {
	for _, t := range ts {
		if !known[t] && !neutral[t] {
			return t
		}
	}
	return ""
}

var phoneTypes = map[string]bool{
	"cell": true, "mobile": true, "iphone": true, "fax": true, "pager": true,
	"main": true, "work": true, "home": true, "other": true,
}

// phoneKind gives one of mobile, home, work, fax_home, fax_work, pager,
// main, other and custom.
func phoneKind(ts []string) (string, string) {
	has := map[string]bool{}
	for _, t := range ts {
		has[t] = true
	}
	switch {
	case has["fax"] && has["work"]:
		return "fax_work", ""
	case has["fax"]:
		return "fax_home", ""
	case has["cell"] || has["mobile"] || has["iphone"]:
		return "mobile", ""
	case has["pager"]:
		return "pager", ""
	case has["main"]:
		return "main", ""
	case has["work"]:
		return "work", ""
	case has["home"]:
		return "home", ""
	}
	if l := custom(ts, phoneTypes); l != "" {
		return "custom", l
	}
	return "other", ""
}

var placeTypes = map[string]bool{"home": true, "work": true, "other": true}

// placeKind gives home, work, other or custom, for e-mail and postal
// addresses.
func placeKind(ts []string) (string, string) {
	for _, t := range ts {
		if t == "work" || t == "home" {
			return t, ""
		}
	}
	if l := custom(ts, placeTypes); l != "" {
		return "custom", l
	}
	return "other", ""
}

func joinLines(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "\n")
}

// birthday turns the forms of BDAY into YYYY-MM-DD or --MM-DD. A time
// after the date is dropped; another form is kept as it is.
func birthday(v string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return ""
	}
	date := v
	if i := strings.IndexByte(date, 'T'); i > 0 {
		date = date[:i]
	}
	if strings.HasPrefix(date, "--") {
		md := strings.ReplaceAll(date[2:], "-", "")
		if len(md) == 4 && digits(md) {
			return "--" + md[:2] + "-" + md[2:]
		}
		return v
	}
	ymd := strings.ReplaceAll(date, "-", "")
	if len(ymd) == 8 && digits(ymd) {
		return ymd[:4] + "-" + ymd[4:6] + "-" + ymd[6:]
	}
	return v
}

func digits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
