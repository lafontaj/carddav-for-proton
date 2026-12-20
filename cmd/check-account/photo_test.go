package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/emersion/go-vcard"
)

// A photo is described by its form, size and dimensions, never by its
// content.
func TestDescribePhoto(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 40, 30))); err != nil {
		t.Fatal(err)
	}
	b64 := base64.StdEncoding.EncodeToString(buf.Bytes())

	for _, c := range []struct {
		name  string
		field *vcard.Field
		want  []string
	}{
		{"data URI", &vcard.Field{Value: "data:image/png;base64," + b64},
			[]string{"data URI (image/png;base64)", "png 40x30", "no parameters"}},
		{"raw base64", &vcard.Field{Value: b64, Params: vcard.Params{"ENCODING": {"b"}, "TYPE": {"PNG"}}},
			[]string{"raw base64", "png 40x30", "ENCODING=b TYPE=PNG"}},
		{"folded base64", &vcard.Field{Value: b64[:10] + " \r\n" + b64[10:]},
			[]string{"png 40x30"}},
		{"address", &vcard.Field{Value: "https://example.com/secret/photo.jpg", Params: vcard.Params{"VALUE": {"uri"}}},
			[]string{"address (https)", "VALUE=uri"}},
		{"not an image", &vcard.Field{Value: base64.StdEncoding.EncodeToString([]byte("hello"))},
			[]string{"image not recognised"}},
	} {
		got := describePhoto(3, c.field)
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q lacks %q", c.name, got, w)
			}
		}
		if strings.Contains(got, "example.com") || strings.Contains(got, b64[:20]) {
			t.Errorf("%s: %q shows the content", c.name, got)
		}
	}
}
