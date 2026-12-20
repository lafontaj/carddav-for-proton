package cardfields

import (
	"reflect"
	"strings"

	"github.com/emersion/go-vcard"
)

// Apply writes the fields of a phone's contact into the card Proton holds
// and returns the card to store.
//
// The comparison is made kind by kind: name, nicknames, phones, e-mail
// addresses, postal addresses, organisation, note, birthday and web
// sites. A kind the phone left as it reads in old keeps its fields
// untouched, with every parameter; only the kinds that changed are
// written again. The photo changes only when the phone says it did (see
// PhotoChange). Everything a phone cannot show (contact groups, the keys
// and settings tied to an address, unknown fields) is kept.
//
// To build a new contact, pass an empty card as old.
func Apply(old vcard.Card, c Contact) vcard.Card {
	out := make(vcard.Card, len(old))
	for name, fields := range old {
		for _, f := range fields {
			out.Add(name, copyField(f))
		}
	}
	was := From(old)

	if c.Name != was.Name {
		delete(out, vcard.FieldFormattedName)
		delete(out, vcard.FieldName)
		fn := strings.TrimSpace(c.Name.Formatted)
		if fn == "" {
			fn = strings.Join(nonEmpty(c.Name.Prefix, c.Name.Given, c.Name.Middle, c.Name.Family, c.Name.Suffix), " ")
		}
		if fn != "" {
			out.SetValue(vcard.FieldFormattedName, fn)
		}
		if c.Name.Given != "" || c.Name.Family != "" || c.Name.Middle != "" || c.Name.Prefix != "" || c.Name.Suffix != "" {
			out.SetName(&vcard.Name{
				FamilyName: c.Name.Family, GivenName: c.Name.Given, AdditionalName: c.Name.Middle,
				HonorificPrefix: c.Name.Prefix, HonorificSuffix: c.Name.Suffix,
			})
		}
	}

	if !sameStrings(c.Nicknames, was.Nicknames) {
		delete(out, vcard.FieldNickname)
		if len(c.Nicknames) > 0 {
			out.SetValue(vcard.FieldNickname, strings.Join(c.Nicknames, ","))
		}
	}

	if !sameTyped(c.Phones, was.Phones) {
		delete(out, vcard.FieldTelephone)
		for _, p := range c.Phones {
			if v := strings.TrimSpace(p.Value); v != "" {
				out.Add(vcard.FieldTelephone, typedField(v, phoneTypesFor(p)))
			}
		}
	}

	if !sameTyped(c.Emails, was.Emails) {
		// An address kept keeps its group, and so the keys and settings
		// Proton ties to it.
		oldByValue := map[string]*vcard.Field{}
		for _, f := range old[vcard.FieldEmail] {
			oldByValue[strings.ToLower(strings.TrimSpace(f.Value))] = f
		}
		delete(out, vcard.FieldEmail)
		for _, e := range c.Emails {
			v := strings.TrimSpace(e.Value)
			if v == "" {
				continue
			}
			f := typedField(v, placeTypesFor(e.Kind, e.Label))
			if prev, ok := oldByValue[strings.ToLower(v)]; ok {
				f.Group = prev.Group
				if k, l := placeKind(types(prev)); k == e.Kind && l == e.Label {
					f = copyField(prev)
				}
			}
			out.Add(vcard.FieldEmail, f)
		}
		dropOrphanGroups(out)
	}

	if !sameAddresses(c.Addresses, was.Addresses) {
		delete(out, vcard.FieldAddress)
		for _, a := range c.Addresses {
			addr := &vcard.Address{
				Field:         typedField("", placeTypesFor(a.Kind, a.Label)),
				PostOfficeBox: a.POBox, StreetAddress: a.Street, Locality: a.Locality,
				Region: a.Region, PostalCode: a.PostalCode, Country: a.Country,
			}
			out.AddAddress(addr)
		}
	}

	if c.Org.Company != was.Org.Company || c.Org.Department != was.Org.Department {
		delete(out, vcard.FieldOrganization)
		if c.Org.Company != "" || c.Org.Department != "" {
			v := c.Org.Company
			if c.Org.Department != "" {
				v += ";" + c.Org.Department
			}
			out.SetValue(vcard.FieldOrganization, v)
		}
	}
	if c.Org.Title != was.Org.Title {
		delete(out, vcard.FieldTitle)
		if c.Org.Title != "" {
			out.SetValue(vcard.FieldTitle, c.Org.Title)
		}
	}

	if strings.TrimSpace(c.Note) != was.Note {
		delete(out, vcard.FieldNote)
		if n := strings.TrimSpace(c.Note); n != "" {
			out.SetValue(vcard.FieldNote, n)
		}
	}

	if birthday(c.Birthday) != was.Birthday {
		delete(out, vcard.FieldBirthday)
		if b := vcardDate(birthday(c.Birthday)); b != "" {
			out.SetValue(vcard.FieldBirthday, b)
		}
	}

	if !sameStrings(c.URLs, was.URLs) {
		delete(out, vcard.FieldURL)
		for _, u := range c.URLs {
			if u = strings.TrimSpace(u); u != "" {
				out.AddValue(vcard.FieldURL, u)
			}
		}
	}

	switch c.PhotoChange {
	case PhotoRemove:
		delete(out, vcard.FieldPhoto)
	case PhotoSet:
		if v, ok := photoValue(c.Photo); ok {
			delete(out, vcard.FieldPhoto)
			out.Add(vcard.FieldPhoto, &vcard.Field{Value: v})
		}
	}

	return out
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

func typedField(value string, ts []string) *vcard.Field {
	f := &vcard.Field{Value: value}
	if len(ts) > 0 {
		f.Params = vcard.Params{vcard.ParamType: ts}
	}
	return f
}

func phoneTypesFor(p Typed) []string {
	switch p.Kind {
	case "mobile":
		return []string{"cell"}
	case "home", "work", "pager", "main":
		return []string{p.Kind}
	case "fax_home":
		return []string{"fax", "home"}
	case "fax_work":
		return []string{"fax", "work"}
	case "custom":
		if l := strings.TrimSpace(p.Label); l != "" {
			return []string{l}
		}
	}
	return nil
}

func placeTypesFor(kind, label string) []string {
	switch kind {
	case "home", "work":
		return []string{kind}
	case "custom":
		if l := strings.TrimSpace(label); l != "" {
			return []string{l}
		}
	}
	return nil
}

// dropOrphanGroups removes the fields tied to an address that is gone,
// such as its key or its encryption settings.
func dropOrphanGroups(card vcard.Card) {
	groups := map[string]bool{}
	for _, f := range card[vcard.FieldEmail] {
		if f.Group != "" {
			groups[strings.ToLower(f.Group)] = true
		}
	}
	for name, fields := range card {
		if name == vcard.FieldEmail {
			continue
		}
		kept := fields[:0]
		for _, f := range fields {
			if f.Group == "" || groups[strings.ToLower(f.Group)] {
				kept = append(kept, f)
			}
		}
		if len(kept) == 0 {
			delete(card, name)
		} else {
			card[name] = kept
		}
	}
}

// vcardDate turns YYYY-MM-DD into YYYYMMDD and --MM-DD into --MMDD, the
// vCard 4 forms; another value is kept as it is.
func vcardDate(v string) string {
	if strings.HasPrefix(v, "--") && len(v) == 7 {
		return "--" + v[2:4] + v[5:7]
	}
	if len(v) == 10 && v[4] == '-' && v[7] == '-' {
		return v[:4] + v[5:7] + v[8:]
	}
	return v
}

func nonEmpty(parts ...string) []string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func sameStrings(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func sameTyped(a, b []Typed) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}

func sameAddresses(a, b []Address) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	return reflect.DeepEqual(a, b)
}
