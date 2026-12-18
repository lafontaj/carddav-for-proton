package service_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/core/coretest"
	"github.com/lafontaj/carddav-for-proton/service"
)

const (
	testUser = "local-user"
	testPass = "local-password"
)

type fixture struct {
	server *httptest.Server
	client *carddav.Client
	fake   *coretest.FakeContacts
	ids    []string
	probs  []core.Problem
	logMu  sync.Mutex
	logs   []string
}

func (f *fixture) logf(format string, args ...any) {
	f.logMu.Lock()
	defer f.logMu.Unlock()
	f.logs = append(f.logs, fmt.Sprintf(format, args...))
}

func mustKeyRing(t *testing.T, name string) *crypto.KeyRing {
	t.Helper()
	kr, err := coretest.NewKeyRing(name)
	if err != nil {
		t.Fatal(err)
	}
	return kr
}

func contactCards(t *testing.T, signKR, encKR *crypto.KeyRing, name, email, tel string) proton.Cards {
	t.Helper()

	id := make(vcard.Card)
	id.SetValue(vcard.FieldVersion, "4.0")
	id.SetValue(vcard.FieldUID, "uid-"+email)
	id.SetValue(vcard.FieldFormattedName, name)
	id.AddValue(vcard.FieldEmail, email)

	priv := make(vcard.Card)
	priv.SetValue(vcard.FieldVersion, "4.0")
	priv.AddValue(vcard.FieldTelephone, tel)

	signed, err := coretest.MakeCard(proton.CardTypeSigned, id, signKR, nil)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := coretest.MakeCard(proton.CardTypeSigned|proton.CardTypeEncrypted, priv, signKR, encKR)
	if err != nil {
		t.Fatal(err)
	}

	return proton.Cards{signed, sealed}
}

// newFixture serves two books: "first" with two contacts, "second" empty.
func newFixture(t *testing.T) *fixture {
	t.Helper()

	userKR := mustKeyRing(t, "user")
	keys := &core.Keys{User: userKR, Decrypt: userKR}

	f := &fixture{fake: coretest.NewFakeContacts()}
	f.ids = append(f.ids,
		f.fake.Add(contactCards(t, userKR, userKR, "Ada Example", "ada@example.com", "+1 555 0100")),
		f.fake.Add(contactCards(t, userKR, userKR, "Bob Example", "bob@example.com", "+1 555 0101")),
	)

	backend, err := service.NewBackend(
		&service.Book{Slug: "first", Name: "First", Account: core.NewAccount(f.fake, keys)},
		&service.Book{Slug: "second", Name: "Second", Account: core.NewAccount(coretest.NewFakeContacts(), keys)},
	)
	if err != nil {
		t.Fatal(err)
	}
	backend.OnProblem = func(_, _ string, p []core.Problem) { f.probs = append(f.probs, p...) }

	f.server = httptest.NewServer(service.Handler(backend, testUser, testPass, f.logf))
	t.Cleanup(f.server.Close)

	f.client, err = carddav.NewClient(webdav.HTTPClientWithBasicAuth(f.server.Client(), testUser, testPass), f.server.URL)
	if err != nil {
		t.Fatal(err)
	}

	return f
}

func TestDiscoveryFindsBothBooks(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	principal, err := f.client.FindCurrentUserPrincipal(ctx)
	if err != nil {
		t.Fatal(err)
	}
	homeSet, err := f.client.FindAddressBookHomeSet(ctx, principal)
	if err != nil {
		t.Fatal(err)
	}
	books, err := f.client.FindAddressBooks(ctx, homeSet)
	if err != nil {
		t.Fatal(err)
	}

	if len(books) != 2 {
		t.Fatalf("got %d books, want 2", len(books))
	}
	names := map[string]bool{}
	for _, b := range books {
		names[b.Name] = true
		if !b.ReadOnly {
			t.Errorf("book %q is not reported read-only", b.Name)
		}
	}
	if !names["First"] || !names["Second"] {
		t.Errorf("book names = %v", names)
	}
}

func TestQueryReturnsDecodedCards(t *testing.T) {
	f := newFixture(t)

	aos, err := f.client.QueryAddressBook(context.Background(), "/principal/books/first/", &carddav.AddressBookQuery{
		DataRequest: carddav.AddressDataRequest{AllProp: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(aos) != 2 {
		t.Fatalf("got %d objects, want 2", len(aos))
	}

	byName := map[string]carddav.AddressObject{}
	for _, ao := range aos {
		byName[ao.Card.Value(vcard.FieldFormattedName)] = ao
		if ao.ETag == "" {
			t.Errorf("%s has no ETag", ao.Path)
		}
	}
	ada, ok := byName["Ada Example"]
	if !ok {
		t.Fatalf("Ada missing: %v", byName)
	}
	if v := ada.Card.Value(vcard.FieldTelephone); v != "+1 555 0100" {
		t.Errorf("encrypted field not served: telephone = %q", v)
	}
	if len(f.probs) != 0 {
		t.Errorf("unexpected problems: %+v", f.probs)
	}
}

func TestQueryWithAFilterReturnsOnlyMatches(t *testing.T) {
	f := newFixture(t)

	aos, err := f.client.QueryAddressBook(context.Background(), "/principal/books/first/", &carddav.AddressBookQuery{
		DataRequest: carddav.AddressDataRequest{AllProp: true},
		PropFilters: []carddav.PropFilter{{
			Name:        vcard.FieldEmail,
			TextMatches: []carddav.TextMatch{{Text: "bob@"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(aos) != 1 || aos[0].Card.Value(vcard.FieldFormattedName) != "Bob Example" {
		t.Fatalf("got %d objects, want Bob only", len(aos))
	}
}

func TestGetOneContactAndItsETag(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()

	ao, err := f.client.GetAddressObject(ctx, "/principal/books/first/"+f.ids[0]+".vcf")
	if err != nil {
		t.Fatal(err)
	}
	if v := ao.Card.Value(vcard.FieldEmail); v != "ada@example.com" {
		t.Errorf("email = %q", v)
	}

	contact, err := f.fake.GetContact(ctx, f.ids[0])
	if err != nil {
		t.Fatal(err)
	}
	if want := core.ETag(contact.ContactMetadata); ao.ETag != want {
		t.Errorf("ETag = %q, want %q", ao.ETag, want)
	}
}

func TestEmptyBookListsNothing(t *testing.T) {
	f := newFixture(t)

	aos, err := f.client.QueryAddressBook(context.Background(), "/principal/books/second/", &carddav.AddressBookQuery{
		DataRequest: carddav.AddressDataRequest{AllProp: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(aos) != 0 {
		t.Fatalf("got %d objects, want 0", len(aos))
	}
}

// do sends a raw request and returns the status code.
func do(t *testing.T, f *fixture, method, path, user, pass, body string) int {
	t.Helper()

	req, err := http.NewRequest(method, f.server.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if user != "" {
		req.SetBasicAuth(user, pass)
	}
	if body != "" {
		req.Header.Set("Content-Type", vcard.MIMEType)
	}

	res, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()

	return res.StatusCode
}

func TestRequestsWithoutTheLocalPasswordAreRefused(t *testing.T) {
	f := newFixture(t)
	path := "/principal/books/first/" + f.ids[0] + ".vcf"

	cases := []struct{ name, user, pass string }{
		{"no credentials", "", ""},
		{"wrong password", testUser, "nope"},
		{"wrong user", "someone", testPass},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := do(t, f, http.MethodGet, path, tc.user, tc.pass, ""); got != http.StatusUnauthorized {
				t.Errorf("status = %d, want 401", got)
			}
		})
	}

	if got := do(t, f, http.MethodGet, path, testUser, testPass, ""); got != http.StatusOK {
		t.Errorf("with the right password: status = %d, want 200", got)
	}
}

func TestUnknownContactIsNotFound(t *testing.T) {
	f := newFixture(t)

	for _, path := range []string{
		"/principal/books/first/missing.vcf",
		"/principal/books/nobook/" + f.ids[0] + ".vcf",
		"/principal/books/first/" + f.ids[0], // no .vcf suffix
	} {
		if got := do(t, f, http.MethodGet, path, testUser, testPass, ""); got != http.StatusNotFound {
			t.Errorf("GET %s: status = %d, want 404", path, got)
		}
	}
}

func TestWritesAreRefused(t *testing.T) {
	f := newFixture(t)
	card := "BEGIN:VCARD\r\nVERSION:4.0\r\nUID:new\r\nFN:New Person\r\nEND:VCARD\r\n"

	if got := do(t, f, http.MethodPut, "/principal/books/first/new.vcf", testUser, testPass, card); got != http.StatusForbidden {
		t.Errorf("PUT new: status = %d, want 403", got)
	}
	if got := do(t, f, http.MethodPut, "/principal/books/first/"+f.ids[0]+".vcf", testUser, testPass, card); got != http.StatusForbidden {
		t.Errorf("PUT existing: status = %d, want 403", got)
	}
	if got := do(t, f, http.MethodDelete, "/principal/books/first/"+f.ids[0]+".vcf", testUser, testPass, ""); got != http.StatusForbidden {
		t.Errorf("DELETE: status = %d, want 403", got)
	}

	// The contact is untouched.
	if _, err := f.fake.GetContact(context.Background(), f.ids[0]); err != nil {
		t.Errorf("contact gone after a refused DELETE: %v", err)
	}
}

func TestBookSlugsAreValidated(t *testing.T) {
	userKR := mustKeyRing(t, "user")
	acc := core.NewAccount(coretest.NewFakeContacts(), &core.Keys{User: userKR, Decrypt: userKR})

	for _, slug := range []string{"", "a/b", "a.b"} {
		if _, err := service.NewBackend(&service.Book{Slug: slug, Account: acc}); err == nil {
			t.Errorf("slug %q accepted", slug)
		}
	}
	if _, err := service.NewBackend(
		&service.Book{Slug: "x", Account: acc},
		&service.Book{Slug: "x", Account: acc},
	); err == nil {
		t.Error("duplicate slug accepted")
	}
}

// TestMultigetWithEmptyAddressData sends the request Thunderbird sends: an
// empty <address-data/>, which asks for the whole card (RFC 6352, 10.4).
func TestMultigetWithEmptyAddressData(t *testing.T) {
	f := newFixture(t)

	body := `<?xml version="1.0" encoding="utf-8"?>
<C:addressbook-multiget xmlns:D="DAV:" xmlns:C="urn:ietf:params:xml:ns:carddav">
  <D:prop><D:getetag/><C:address-data/></D:prop>
  <D:href>/principal/books/first/` + f.ids[0] + `.vcf</D:href>
  <D:href>/principal/books/first/` + f.ids[1] + `.vcf</D:href>
</C:addressbook-multiget>`

	req, err := http.NewRequest("REPORT", f.server.URL+"/principal/books/first/", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(testUser, testPass)
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	req.Header.Set("Depth", "1")

	res, err := f.server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	out, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatal(err)
	}

	if res.StatusCode != http.StatusMultiStatus {
		t.Fatalf("status = %d, want 207; body: %s", res.StatusCode, out)
	}
	for _, want := range []string{"FN:Ada Example", "FN:Bob Example", "TEL:+1 555 0100"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("response lacks %q", want)
		}
	}

	f.logMu.Lock()
	defer f.logMu.Unlock()
	found := false
	for _, l := range f.logs {
		if strings.Contains(l, "REPORT /principal/books/first/") && strings.Contains(l, "report=addressbook-multiget") && strings.Contains(l, "status=207") {
			found = true
		}
		if strings.Contains(l, "Ada") || strings.Contains(l, "example.com") {
			t.Errorf("contact data in the log: %s", l)
		}
	}
	if !found {
		t.Errorf("multiget not logged as expected: %q", f.logs)
	}
}
