package service_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"github.com/emersion/go-vcard"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/core/coretest"
	"github.com/lafontaj/carddav-for-proton/service"
)

// writable serves one writable book over a fake that checks writes as
// Proton does.
type writable struct {
	server *httptest.Server
	fake   *coretest.FakeContacts
	kr     *crypto.KeyRing
	adaID  string
}

func newWritable(t *testing.T) *writable {
	return newWritableWithTrash(t, nil)
}

// newWritableWithTrash serves the book with a trash, when one is given.
func newWritableWithTrash(t *testing.T, trash service.Trash) *writable {
	t.Helper()
	kr := mustKeyRing(t, "user")
	fake := coretest.NewFakeContacts()
	fake.Keys = kr

	w := &writable{fake: fake, kr: kr}
	w.adaID = fake.Add(groupedContactCards(t, kr, "Ada Example", "ada@example.com"))

	backend, err := service.NewBackend(&service.Book{
		Slug: "first", Name: "First", Writable: true,
		Account: core.NewAccount(fake, &core.Keys{User: kr, Decrypt: kr}),
	})
	if err != nil {
		t.Fatal(err)
	}
	backend.Trash = trash
	w.server = httptest.NewServer(service.Handler(backend, testUser, testPass, nil))
	t.Cleanup(w.server.Close)
	return w
}

// groupedContactCards builds a contact as Proton stores it: the address
// in its group in the signed card, the phone in the encrypted card.
func groupedContactCards(t *testing.T, kr *crypto.KeyRing, name, email string) proton.Cards {
	t.Helper()

	id := make(vcard.Card)
	id.SetValue(vcard.FieldVersion, "4.0")
	id.SetValue(vcard.FieldUID, "uid-"+email)
	id.SetValue(vcard.FieldFormattedName, name)
	id.Add(vcard.FieldEmail, &vcard.Field{Value: email, Group: "item1"})

	priv := make(vcard.Card)
	priv.SetValue(vcard.FieldVersion, "4.0")
	priv.AddValue(vcard.FieldTelephone, "+1 555 0100")

	signed, err := coretest.MakeCard(proton.CardTypeSigned, id, kr, nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := coretest.MakeCard(proton.CardTypeSigned|proton.CardTypeEncrypted, priv, kr, kr)
	if err != nil {
		t.Fatal(err)
	}
	return proton.Cards{signed, sealed}
}

type response struct {
	status int
	etag   string
	where  string
	body   string
}

func (w *writable) do(t *testing.T, method, path, body string, headers map[string]string) response {
	t.Helper()
	req, err := http.NewRequest(method, w.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(testUser, testPass)
	if body != "" {
		req.Header.Set("Content-Type", vcard.MIMEType)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := w.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return response{res.StatusCode, res.Header.Get("ETag"), res.Header.Get("Location"), string(out)}
}

const adaFile = "/principal/books/first/uid-ada@example.com.vcf"

func TestBookIsAdvertisedWritable(t *testing.T) {
	w := newWritable(t)
	body := `<?xml version="1.0"?><D:propfind xmlns:D="DAV:"><D:prop><D:current-user-privilege-set/></D:prop></D:propfind>`
	r := w.do(t, "PROPFIND", "/principal/books/first/", body, map[string]string{
		"Depth": "0", "Content-Type": "application/xml; charset=utf-8",
	})
	if r.status != http.StatusMultiStatus {
		t.Fatalf("status %d", r.status)
	}
	if !strings.Contains(r.body, "write") {
		t.Errorf("privileges do not allow writing: %s", r.body)
	}
}

func TestEditFromTheClientReachesProton(t *testing.T) {
	w := newWritable(t)

	got := w.do(t, http.MethodGet, adaFile, "", nil)
	if got.status != http.StatusOK || got.etag == "" {
		t.Fatalf("GET: %d %q", got.status, got.etag)
	}
	edited := strings.Replace(got.body, "+1 555 0100", "+1 555 0177", 1)

	put := w.do(t, http.MethodPut, adaFile, edited, map[string]string{"If-Match": got.etag})
	if put.status != http.StatusCreated && put.status != http.StatusNoContent {
		t.Fatalf("PUT: %d %s", put.status, put.body)
	}
	if put.etag == "" || put.etag == got.etag {
		t.Errorf("PUT returned ETag %q (before %q)", put.etag, got.etag)
	}

	back := w.do(t, http.MethodGet, adaFile, "", nil)
	if !strings.Contains(back.body, "+1 555 0177") {
		t.Errorf("edit not served back: %s", back.body)
	}
	if back.etag != put.etag {
		t.Errorf("GET ETag %q differs from PUT ETag %q", back.etag, put.etag)
	}
}

func TestStaleEditIsRefusedWith412(t *testing.T) {
	w := newWritable(t)

	got := w.do(t, http.MethodGet, adaFile, "", nil)
	first := strings.Replace(got.body, "+1 555 0100", "+1 555 0111", 1)
	if r := w.do(t, http.MethodPut, adaFile, first, map[string]string{"If-Match": got.etag}); r.status >= 300 {
		t.Fatalf("first PUT: %d", r.status)
	}
	updates := w.fake.Updates

	second := strings.Replace(got.body, "+1 555 0100", "+1 555 0122", 1)
	r := w.do(t, http.MethodPut, adaFile, second, map[string]string{"If-Match": got.etag})
	if r.status != http.StatusPreconditionFailed {
		t.Fatalf("stale PUT: %d, want 412", r.status)
	}
	if w.fake.Updates != updates {
		t.Error("the stale edit was written")
	}
}

func TestNewContactFromTheClientIsCreated(t *testing.T) {
	w := newWritable(t)
	card := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:new-uid\r\nFN:New Person\r\nEMAIL:new@example.com\r\nTEL:+1 555 0133\r\nEND:VCARD\r\n"

	r := w.do(t, http.MethodPut, "/principal/books/first/new-uid.vcf", card, map[string]string{"If-None-Match": "*"})
	if r.status != http.StatusCreated {
		t.Fatalf("PUT new: %d %s", r.status, r.body)
	}
	if r.where != "/principal/books/first/new-uid.vcf" {
		t.Errorf("Location = %q", r.where)
	}

	back := w.do(t, http.MethodGet, "/principal/books/first/new-uid.vcf", "", nil)
	if back.status != http.StatusOK || !strings.Contains(back.body, "+1 555 0133") || !strings.Contains(back.body, "New Person") {
		t.Errorf("new contact not served: %d %s", back.status, back.body)
	}
}

func TestCreateOverAnExistingContactIsRefused(t *testing.T) {
	w := newWritable(t)
	card := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:uid-ada@example.com\r\nFN:Copy\r\nEND:VCARD\r\n"

	r := w.do(t, http.MethodPut, adaFile, card, map[string]string{"If-None-Match": "*"})
	if r.status != http.StatusPreconditionFailed {
		t.Fatalf("status %d, want 412", r.status)
	}
	if w.fake.Updates != 0 {
		t.Error("existing contact overwritten")
	}
}

func TestProtonRefusalReachesTheClient(t *testing.T) {
	w := newWritable(t)
	// The UID is taken by Ada: Proton refuses the creation.
	card := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:uid-ada@example.com\r\nFN:Copy\r\nEND:VCARD\r\n"

	r := w.do(t, http.MethodPut, "/principal/books/first/other-name.vcf", card, map[string]string{"If-None-Match": "*"})
	if r.status != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, want 422", r.status)
	}
}

func TestDeletingIsRefusedWithoutATrash(t *testing.T) {
	w := newWritable(t)

	r := w.do(t, http.MethodDelete, adaFile, "", nil)
	if r.status != http.StatusForbidden {
		t.Fatalf("DELETE: %d, want 403", r.status)
	}
	if _, err := w.fake.GetContact(context.Background(), w.adaID); err != nil {
		t.Fatalf("contact gone: %v", err)
	}
}
