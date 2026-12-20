package cardfields

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"image"
	_ "image/gif"  // formats a phone can show
	_ "image/jpeg" // the one Proton's web client writes
	_ "image/png"
	"strings"

	"github.com/emersion/go-vcard"
)

// What a phone did to the photo of a contact (see Contact.PhotoChange).
const (
	PhotoSet    = "set"
	PhotoRemove = "remove"
)

// photoOf returns the image of a card in base64, and its tag. Proton's
// web client writes the image into the card as a data URI
// ("data:image/jpeg;base64,…"); vCard 3 writes it as bare base64 with
// ENCODING=b. A photo given by its address, or that is not an image a
// phone can decode, is left out: the phone would refuse it.
func photoOf(card vcard.Card) (string, string) {
	for _, f := range card[vcard.FieldPhoto] {
		raw, ok := imageBytes(f.Value)
		if !ok {
			continue
		}
		return base64.StdEncoding.EncodeToString(raw), PhotoTagOf(raw)
	}
	return "", ""
}

// PhotoTagOf names an image by the first 16 hexadecimal digits of its
// SHA-256. The phone names the images it sends the same way.
func PhotoTagOf(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// imageBytes decodes the value of a PHOTO field into the bytes of an
// image, if it holds one.
func imageBytes(value string) ([]byte, bool) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "data:") {
		head, rest, ok := strings.Cut(value, ",")
		if !ok || !strings.HasSuffix(head, ";base64") {
			return nil, false
		}
		value = rest
	} else if strings.Contains(value, "://") {
		return nil, false
	}
	clean := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return -1
		}
		return r
	}, value)
	raw, err := base64.StdEncoding.DecodeString(clean)
	if err != nil {
		if raw, err = base64.RawStdEncoding.DecodeString(clean); err != nil {
			return nil, false
		}
	}
	if _, _, err := image.DecodeConfig(bytes.NewReader(raw)); err != nil {
		return nil, false
	}
	return raw, true
}

// photoValue turns an image sent by a phone, in base64, into the value
// Proton's web client writes: a data URI naming the format of the image.
func photoValue(b64 string) (string, bool) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil {
		return "", false
	}
	_, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return "", false
	}
	return "data:image/" + format + ";base64," + base64.StdEncoding.EncodeToString(raw), true
}
