package service_test

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/ProtonMail/go-proton-api"
	"github.com/ProtonMail/gopenpgp/v2/crypto"
	"github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav/carddav"

	"github.com/lafontaj/carddav-for-proton/core"
	"github.com/lafontaj/carddav-for-proton/core/coretest"
	"github.com/lafontaj/carddav-for-proton/service"
)

const bookPath = "/principal/books/first/"

// memStore is an IndexStore in memory that remembers what it was given.
type memStore struct {
	mu    sync.Mutex
	saved map[string]map[string]service.IndexEntry
	saves int
}

func (m *memStore) Load(book string) (map[string]service.IndexEntry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	src := m.saved[book]
	if src == nil {
		return nil, nil
	}
	out := make(map[string]service.IndexEntry, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out, nil
}

func (m *memStore) Save(book string, entries map[string]service.IndexEntry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.saved == nil {
		m.saved = map[string]map[string]service.IndexEntry{}
	}
	cp := make(map[string]service.IndexEntry, len(entries))
	for k, v := range entries {
		cp[k] = v
	}
	m.saved[book] = cp
	m.saves++
	return nil
}

type bench struct {
	fake    *coretest.FakeContacts
	kr      *crypto.KeyRing
	account *core.Account
}

func newBench(t *testing.T) *bench {
	t.Helper()
	kr := mustKeyRing(t, "user")
	fake := coretest.NewFakeContacts()
	return &bench{fake: fake, kr: kr, account: core.NewAccount(fake, &core.Keys{User: kr, Decrypt: kr})}
}

func (b *bench) add(t *testing.T, name, email string) string {
	t.Helper()
	return b.fake.Add(contactCards(t, b.kr, b.kr, name, email, "+1 555 0199"))
}

// addWithUID adds a contact whose signed card carries the given UID.
func (b *bench) addWithUID(t *testing.T, uid, name string) string {
	t.Helper()
	c := make(vcard.Card)
	c.SetValue(vcard.FieldVersion, "4.0")
	c.SetValue(vcard.FieldUID, uid)
	c.SetValue(vcard.FieldFormattedName, name)
	card, err := coretest.MakeCard(proton.CardTypeSigned, c, b.kr, nil)
	if err != nil {
		t.Fatal(err)
	}
	return b.fake.Add(proton.Cards{card})
}

func (b *bench) backend(t *testing.T, store service.IndexStore) *service.Backend {
	t.Helper()
	be, err := service.NewBackend(&service.Book{Slug: "first", Name: "First", Account: b.account})
	if err != nil {
		t.Fatal(err)
	}
	be.Store = store
	return be
}

func paths(t *testing.T, be *service.Backend) map[string]bool {
	t.Helper()
	aos, err := be.ListAddressObjects(context.Background(), bookPath, &carddav.AddressDataRequest{})
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, ao := range aos {
		out[ao.Path] = true
	}
	return out
}

func TestPathsComeFromUIDs(t *testing.T) {
	b := newBench(t)
	b.add(t, "Ada Example", "ada@example.com")

	got := paths(t, b.backend(t, nil))
	if !got[bookPath+"uid-ada@example.com.vcf"] || len(got) != 1 {
		t.Fatalf("paths = %v", got)
	}
}

func TestUnsafeOrSharedUIDsFallBackToTheProtonID(t *testing.T) {
	b := newBench(t)
	first := b.addWithUID(t, "same-uid", "First")
	second := b.addWithUID(t, "same-uid", "Second")
	slashed := b.addWithUID(t, "a/b", "Slashed")
	empty := b.addWithUID(t, "", "No UID")
	spoof := b.addWithUID(t, "pid-"+first, "Spoof")

	got := paths(t, b.backend(t, nil))

	// IDs are handed out in order: the first contact keeps the shared UID.
	want := []string{
		bookPath + "same-uid.vcf",
		bookPath + "pid-" + second + ".vcf",
		bookPath + "pid-" + slashed + ".vcf",
		bookPath + "pid-" + empty + ".vcf",
		bookPath + "pid-" + spoof + ".vcf",
	}
	for _, p := range want {
		if !got[p] {
			t.Errorf("missing %s in %v", p, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("got %d paths, want %d", len(got), len(want))
	}
}

func TestIndexIsKeptAndReusedAcrossRuns(t *testing.T) {
	b := newBench(t)
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		b.add(t, n, n+"@example.com")
	}
	store := &memStore{}

	paths(t, b.backend(t, store))
	if store.saves != 1 {
		t.Fatalf("index saved %d times, want 1", store.saves)
	}

	// A new run with the same store: nothing to fetch again.
	before := b.fake.Calls()
	got := paths(t, b.backend(t, store))
	if n := b.fake.Calls() - before; n != 0 {
		t.Errorf("second run fetched %d contacts, want 0", n)
	}
	if len(got) != 8 {
		t.Errorf("second run lists %d contacts, want 8", len(got))
	}
	if store.saves != 1 {
		t.Errorf("unchanged index saved again (%d saves)", store.saves)
	}
}

func TestIndexHoldsNoContactData(t *testing.T) {
	b := newBench(t)
	b.add(t, "Ada Example", "ada@example.com")
	store := &memStore{}

	be := b.backend(t, store)
	be.Warm(context.Background())

	raw, err := json.Marshal(store.saved)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"Ada", "555", "TEL", "FN"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("index cache holds %q: %s", secret, raw)
		}
	}
}

func TestWarmLetsRequestsBeAnsweredFromMemory(t *testing.T) {
	b := newBench(t)
	b.add(t, "Ada Example", "ada@example.com")
	b.add(t, "Bob Example", "bob@example.com")

	be := b.backend(t, nil)
	be.Warm(context.Background())

	before := b.fake.Calls()
	ctx := context.Background()
	for _, p := range []string{bookPath + "uid-ada@example.com.vcf", bookPath + "uid-bob@example.com.vcf"} {
		ao, err := be.GetAddressObject(ctx, p, &carddav.AddressDataRequest{})
		if err != nil {
			t.Fatal(err)
		}
		if ao.Card.Value(vcard.FieldTelephone) == "" {
			t.Errorf("%s served without its encrypted fields", p)
		}
	}
	if n := b.fake.Calls() - before; n != 0 {
		t.Errorf("fetched %d contacts after warming, want 0", n)
	}
}

func TestEditMadeElsewhereIsServedAfresh(t *testing.T) {
	b := newBench(t)
	id := b.add(t, "Ada Example", "ada@example.com")
	be := b.backend(t, nil)
	be.Warm(context.Background())
	ctx := context.Background()
	p := bookPath + "uid-ada@example.com.vcf"

	before, err := be.GetAddressObject(ctx, p, &carddav.AddressDataRequest{})
	if err != nil {
		t.Fatal(err)
	}

	if err := b.fake.Replace(id, contactCards(t, b.kr, b.kr, "Ada Renamed", "ada@example.com", "+1 555 0199")); err != nil {
		t.Fatal(err)
	}

	// A client sync lists first, which refreshes the index.
	paths(t, be)

	after, err := be.GetAddressObject(ctx, p, &carddav.AddressDataRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if after.Card.Value(vcard.FieldFormattedName) != "Ada Renamed" {
		t.Errorf("stale card served: %q", after.Card.Value(vcard.FieldFormattedName))
	}
	if after.ETag == before.ETag {
		t.Error("ETag did not change after an edit made elsewhere")
	}
}

func TestContactAddedElsewhereIsFoundByName(t *testing.T) {
	b := newBench(t)
	b.add(t, "Ada Example", "ada@example.com")
	be := b.backend(t, nil)
	be.Warm(context.Background())

	b.add(t, "Carol Example", "carol@example.com")

	ao, err := be.GetAddressObject(context.Background(), bookPath+"uid-carol@example.com.vcf", &carddav.AddressDataRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if ao.Card.Value(vcard.FieldFormattedName) != "Carol Example" {
		t.Errorf("wrong card: %q", ao.Card.Value(vcard.FieldFormattedName))
	}
}

func TestContactDeletedElsewhereDisappears(t *testing.T) {
	b := newBench(t)
	id := b.add(t, "Ada Example", "ada@example.com")
	b.add(t, "Bob Example", "bob@example.com")
	be := b.backend(t, nil)
	be.Warm(context.Background())

	b.fake.Remove(id)

	got := paths(t, be)
	if got[bookPath+"uid-ada@example.com.vcf"] || len(got) != 1 {
		t.Fatalf("deleted contact still listed: %v", got)
	}
	if _, err := be.GetAddressObject(context.Background(), bookPath+"uid-ada@example.com.vcf", &carddav.AddressDataRequest{}); err == nil {
		t.Error("deleted contact still served")
	}
}

func TestWarmFetchesEachContactOnce(t *testing.T) {
	b := newBench(t)
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		b.add(t, n, n+"@example.com")
	}

	b.backend(t, nil).Warm(context.Background())

	if n := b.fake.Calls(); n != 5 {
		t.Errorf("warming fetched %d contacts, want 5 (one each)", n)
	}
}
