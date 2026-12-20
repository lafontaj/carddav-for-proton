package cardfields

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/emersion/go-vcard"
)

func testJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, w, h)), nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func cardWithPhoto(value string, params vcard.Params) vcard.Card {
	card := vcard.Card{}
	card.SetValue(vcard.FieldFormattedName, "Test")
	card.Add(vcard.FieldPhoto, &vcard.Field{Value: value, Params: params})
	return card
}

// The forms of a photo a card can hold: only an image in the card itself
// reaches the phone.
func TestPhotoForms(t *testing.T) {
	raw := testJPEG(t, 18, 24)
	b64 := base64.StdEncoding.EncodeToString(raw)
	for _, c := range []struct {
		name   string
		card   vcard.Card
		wanted bool
	}{
		{"data URI, as Proton's web client writes it", cardWithPhoto("data:image/jpeg;base64,"+b64, nil), true},
		{"vCard 3 base64", cardWithPhoto(b64[:20]+"\r\n "+b64[20:], vcard.Params{"ENCODING": {"b"}, "TYPE": {"JPEG"}}), true},
		{"address", cardWithPhoto("https://example.com/p.jpg", vcard.Params{"VALUE": {"uri"}}), false},
		{"not an image", cardWithPhoto(base64.StdEncoding.EncodeToString([]byte("hello")), nil), false},
		{"no photo", vcard.Card{}, false},
	} {
		got := From(c.card)
		if (got.Photo != "") != c.wanted {
			t.Errorf("%s: photo %v, want %v", c.name, got.Photo != "", c.wanted)
		}
		if c.wanted && (got.Photo != b64 || got.PhotoTag != PhotoTagOf(raw)) {
			t.Errorf("%s: photo or tag differs from the image", c.name)
		}
		if !c.wanted && got.PhotoTag != "" {
			t.Errorf("%s: a tag without a photo", c.name)
		}
	}
}

// A photo is written only when the phone says it changed: reading it back
// from the phone never sends it.
func TestApplyPhoto(t *testing.T) {
	proton := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(testJPEG(t, 18, 24))
	old := cardWithPhoto(proton, nil)

	// Left as it is, even when the phone sends another image along.
	c := From(old)
	c.Photo = base64.StdEncoding.EncodeToString(testJPEG(t, 50, 50))
	if got := Apply(old, c); got.Value(vcard.FieldPhoto) != proton {
		t.Error("a photo the phone did not change was rewritten")
	}

	// Set: the new image, in the form Proton's web client writes.
	newer := testJPEG(t, 30, 40)
	c.PhotoChange = PhotoSet
	c.Photo = base64.StdEncoding.EncodeToString(newer)
	got := Apply(old, c)
	if len(got[vcard.FieldPhoto]) != 1 {
		t.Fatalf("%d PHOTO fields, want 1", len(got[vcard.FieldPhoto]))
	}
	v := got.Value(vcard.FieldPhoto)
	if !strings.HasPrefix(v, "data:image/jpeg;base64,") || From(got).PhotoTag != PhotoTagOf(newer) {
		t.Errorf("new photo written as %.40q", v)
	}

	// Set with something that is not an image: the old photo stays.
	c.Photo = base64.StdEncoding.EncodeToString([]byte("hello"))
	if got := Apply(old, c); got.Value(vcard.FieldPhoto) != proton {
		t.Error("a broken image replaced the photo")
	}

	// Removed.
	c.PhotoChange = PhotoRemove
	if got := Apply(old, c); len(got[vcard.FieldPhoto]) != 0 {
		t.Error("the photo was not removed")
	}

	// A new contact with a photo.
	n := Contact{Name: Name{Formatted: "New"}, PhotoChange: PhotoSet, Photo: base64.StdEncoding.EncodeToString(newer)}
	if From(Apply(vcard.Card{}, n)).PhotoTag != PhotoTagOf(newer) {
		t.Error("a new contact lost its photo")
	}
}
