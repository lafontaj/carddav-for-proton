package service_test

import (
	"context"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/core/coretest"
	"github.com/lafontaj/carddav-for-proton/service"
)

// liveFixture serves a backend whose books the test changes.
type liveFixture struct {
	backend *service.Backend
	client  *carddav.Client
	fake    *coretest.FakeContacts
	account *core.Account
	keys    *core.Keys
}

func newLiveFixture(t *testing.T) *liveFixture {
	t.Helper()
	kr := mustKeyRing(t, "user")
	keys := &core.Keys{User: kr, Decrypt: kr}
	fake := coretest.NewFakeContacts()
	fake.Add(contactCards(t, kr, kr, "Ada Example", "ada@example.com", "+1 555 0100"))

	backend, err := service.NewBackend()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(service.Handler(backend, testUser, testPass, nil))
	t.Cleanup(server.Close)
	client, err := carddav.NewClient(webdav.HTTPClientWithBasicAuth(server.Client(), testUser, testPass), server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &liveFixture{backend: backend, client: client, fake: fake, account: core.NewAccount(fake, keys), keys: keys}
}

// books returns the served books as a client sees them: name and whether
// they are read-only, by path.
func (l *liveFixture) books(t *testing.T) map[string]carddav.AddressBook {
	t.Helper()
	got, err := l.client.FindAddressBooks(context.Background(), "/principal/books/")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]carddav.AddressBook{}
	for _, b := range got {
		out[b.Path] = b
	}
	return out
}

func TestServingNoBookIsAllowed(t *testing.T) {
	l := newLiveFixture(t)
	if got := l.books(t); len(got) != 0 {
		t.Fatalf("books: %v", got)
	}
}

func TestBookAddedWhileServing(t *testing.T) {
	l := newLiveFixture(t)
	fresh, err := l.backend.SetBooks(&service.Book{Slug: "first", Name: "First", Account: l.account})
	if err != nil || len(fresh) != 1 || fresh[0] != "first" {
		t.Fatalf("fresh %v, err %v", fresh, err)
	}
	b, ok := l.books(t)["/principal/books/first/"]
	if !ok || b.Name != "First" {
		t.Fatalf("book not served: %v", l.books(t))
	}
	if _, err := l.client.GetAddressObject(context.Background(), "/principal/books/first/uid-ada@example.com.vcf"); err != nil {
		t.Fatal(err)
	}
}

// Renaming a book or turning writing on keeps what it holds in memory:
// no contact is read from Proton again.
func TestChangingABookKeepsItsCards(t *testing.T) {
	l := newLiveFixture(t)
	ctx := context.Background()
	if _, err := l.backend.SetBooks(&service.Book{Slug: "first", Name: "First", Account: l.account}); err != nil {
		t.Fatal(err)
	}
	l.backend.Warm(ctx)
	before := l.fake.GetContactCalls

	fresh, err := l.backend.SetBooks(&service.Book{Slug: "first", Name: "Renamed", Writable: true, Account: l.account})
	if err != nil || len(fresh) != 0 {
		t.Fatalf("fresh %v, err %v", fresh, err)
	}
	b := l.books(t)["/principal/books/first/"]
	if b.Name != "Renamed" {
		t.Fatalf("name %q", b.Name)
	}
	if _, err := l.client.GetAddressObject(ctx, "/principal/books/first/uid-ada@example.com.vcf"); err != nil {
		t.Fatal(err)
	}
	if after := l.fake.GetContactCalls; after != before {
		t.Fatalf("%d contacts read again", after-before)
	}
}

// A book given another account, after signing in again, starts afresh.
func TestNewAccountStartsAfresh(t *testing.T) {
	l := newLiveFixture(t)
	if _, err := l.backend.SetBooks(&service.Book{Slug: "first", Name: "First", Account: l.account}); err != nil {
		t.Fatal(err)
	}
	other := core.NewAccount(l.fake, l.keys)
	fresh, err := l.backend.SetBooks(&service.Book{Slug: "first", Name: "First", Account: other})
	if err != nil || len(fresh) != 1 {
		t.Fatalf("fresh %v, err %v", fresh, err)
	}
}

func TestBookRemovedWhileServing(t *testing.T) {
	l := newLiveFixture(t)
	if _, err := l.backend.SetBooks(
		&service.Book{Slug: "first", Name: "First", Account: l.account},
		&service.Book{Slug: "second", Name: "Second", Account: l.account},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := l.backend.SetBooks(&service.Book{Slug: "second", Name: "Second", Account: l.account}); err != nil {
		t.Fatal(err)
	}
	got := l.books(t)
	if _, ok := got["/principal/books/first/"]; ok || len(got) != 1 {
		t.Fatalf("books: %v", got)
	}
	if _, err := l.client.GetAddressObject(context.Background(), "/principal/books/first/uid-ada@example.com.vcf"); err == nil {
		t.Fatal("a removed book still answers")
	}
}

func TestInvalidBooksChangeNothing(t *testing.T) {
	l := newLiveFixture(t)
	if _, err := l.backend.SetBooks(&service.Book{Slug: "first", Name: "First", Account: l.account}); err != nil {
		t.Fatal(err)
	}
	if _, err := l.backend.SetBooks(
		&service.Book{Slug: "a", Account: l.account},
		&service.Book{Slug: "a", Account: l.account},
	); err == nil {
		t.Fatal("duplicate accepted")
	}
	if _, ok := l.books(t)["/principal/books/first/"]; !ok {
		t.Fatal("a refused change removed a book")
	}
}

// Requests keep being answered while the books change; run with -race.
func TestRequestsDuringChanges(t *testing.T) {
	l := newLiveFixture(t)
	ctx := context.Background()
	book := &service.Book{Slug: "first", Name: "First", Account: l.account}
	if _, err := l.backend.SetBooks(book); err != nil {
		t.Fatal(err)
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 50; i++ {
			_, _ = l.backend.SetBooks(&service.Book{Slug: "first", Name: "First", Writable: i%2 == 0, Account: l.account})
		}
	}()
	for i := 0; i < 20; i++ {
		if _, err := l.client.FindAddressBooks(ctx, "/principal/books/"); err != nil {
			t.Fatal(err)
		}
	}
	wg.Wait()
}
