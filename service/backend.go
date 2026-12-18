// Package service serves Proton contacts over CardDAV, on top of the core
// package.
//
// Each contact is published under a file name taken from its UID, the
// name a CardDAV client such as Thunderbird gives a contact it creates;
// both sides thus agree on names without a mapping table. An index per
// book links names to Proton IDs; it is kept in a cache that can be lost
// without harm.
//
// A book is read-only unless it is marked writable. In a writable book,
// clients can create and change contacts, and delete them when a trash
// keeps a copy of each deleted contact.
package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-vcard"
	"github.com/emersion/go-webdav"
	"github.com/emersion/go-webdav/carddav"

	"github.com/lafontaj/carddav-for-proton/core"
)

// go-webdav infers what a path names from its depth: one segment is the
// user principal, two the address book home set, three an address book,
// four an address object. The layout below follows that rule.
const (
	principalPath = "/principal/"
	homeSetPath   = principalPath + "books/"
	objectSuffix  = ".vcf"
)

// DefaultWorkers is how many contacts are fetched from Proton at a time.
const DefaultWorkers = 6

// Book is one address book, backed by one Proton account.
type Book struct {
	// Slug is the path segment of the book, such as "personal".
	Slug string
	// Name is what the CardDAV client displays.
	Name string
	// Account reads the contacts.
	Account *core.Account
	// Writable lets clients create, change and delete contacts. A
	// deletion goes through only when the backend has a Trash to keep a
	// copy in.
	Writable bool
}

// Trash keeps a copy of every contact deleted through the service, so
// that it can be restored by importing the copy. Save must have written
// the copy for good when it returns without error.
type Trash interface {
	Save(book string, card vcard.Card, deletedAt time.Time) (string, error)
	Discard(path string) error
}

// ProblemFunc receives the problems found while decoding a contact. The
// contact is still served; the callback lets the caller log them.
type ProblemFunc func(book, contactID string, problems []core.Problem)

// Backend implements carddav.Backend for a set of address books, which
// SetBooks can change while requests are being served.
type Backend struct {
	// mu guards books and order.
	mu    sync.RWMutex
	books map[string]*bookState
	order []string

	// OnProblem, when set, receives decoding problems.
	OnProblem ProblemFunc
	// Logf, when set, receives the backend's own notes.
	Logf LogFunc
	// Store, when set, keeps the indexes between runs.
	Store IndexStore
	// Workers is how many contacts are fetched at a time; 0 means
	// DefaultWorkers.
	Workers int
	// Trash, when set, lets writable books delete contacts.
	Trash Trash
	// OnWarm, when set, learns that Warm finished with a book: err is
	// nil when its index is built.
	OnWarm func(book string, err error)
}

var _ carddav.Backend = (*Backend)(nil)

// NewBackend checks the books and builds the backend. It may serve no
// book at all, until SetBooks gives it some.
func NewBackend(books ...*Book) (*Backend, error) {
	b := &Backend{books: make(map[string]*bookState)}
	if _, err := b.SetBooks(books...); err != nil {
		return nil, err
	}
	return b, nil
}

// checkBooks refuses empty or unsafe slugs, duplicates, and books without
// an account.
func checkBooks(books []*Book) error {
	seen := map[string]bool{}
	for _, book := range books {
		if book.Slug == "" || strings.ContainsAny(book.Slug, "/.") {
			return fmt.Errorf("invalid book slug %q", book.Slug)
		}
		if seen[book.Slug] {
			return fmt.Errorf("duplicate book slug %q", book.Slug)
		}
		seen[book.Slug] = true
		if book.Account == nil {
			return fmt.Errorf("book %q has no account", book.Slug)
		}
	}
	return nil
}

// SetBooks replaces the served books and returns the slugs of those that
// are new, which the caller may warm. A book keeping its slug and its
// account keeps its index and its cards in memory; only its name and
// whether it is writable change. A book given another account starts
// afresh. On error, nothing changes.
func (b *Backend) SetBooks(books ...*Book) ([]string, error) {
	if err := checkBooks(books); err != nil {
		return nil, err
	}

	b.mu.Lock()
	defer b.mu.Unlock()

	next := make(map[string]*bookState, len(books))
	order := make([]string, 0, len(books))
	var fresh []string
	for _, book := range books {
		if old, ok := b.books[book.Slug]; ok && old.Account == book.Account {
			old.setMeta(book.Name, book.Writable)
			next[book.Slug] = old
		} else {
			next[book.Slug] = newBookState(book)
			fresh = append(fresh, book.Slug)
		}
		order = append(order, book.Slug)
	}
	b.books, b.order = next, order
	return fresh, nil
}

// book returns the served book with this slug.
func (b *Backend) book(slug string) (*bookState, bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	bs, ok := b.books[slug]
	return bs, ok
}

// Contacts returns how many contacts a book holds, and false while its
// index is being built or the book is not served. It never waits for
// a refresh in progress.
func (b *Backend) Contacts(slug string) (int, bool) {
	bs, ok := b.book(slug)
	if !ok {
		return 0, false
	}
	if !bs.mu.TryLock() {
		return 0, false
	}
	defer bs.mu.Unlock()
	if !bs.loaded {
		return 0, false
	}
	return len(bs.byID), true
}

// served returns the served books in order.
func (b *Backend) served() []*bookState {
	b.mu.RLock()
	defer b.mu.RUnlock()
	out := make([]*bookState, 0, len(b.order))
	for _, slug := range b.order {
		out = append(out, b.books[slug])
	}
	return out
}

func (b *Backend) logf(format string, args ...any) {
	if b.Logf != nil {
		b.Logf(format, args...)
	}
}

var (
	errNotFound  = webdav.NewHTTPError(http.StatusNotFound, errors.New("not found"))
	errReadOnly  = webdav.NewHTTPError(http.StatusForbidden, errors.New("this address book is read-only"))
	errNoDelete  = webdav.NewHTTPError(http.StatusForbidden, errors.New("deleting contacts is not supported yet"))
	errCondition = webdav.NewHTTPError(http.StatusPreconditionFailed, errors.New("the contact changed; read it again"))
)

// httpError maps a core error to an HTTP status.
func httpError(err error) error {
	if core.IsNotFound(err) {
		return webdav.NewHTTPError(http.StatusNotFound, err)
	}
	return webdav.NewHTTPError(http.StatusBadGateway, err)
}

func bookPath(slug string) string { return homeSetPath + slug + "/" }

func objectPath(slug, name string) string {
	return bookPath(slug) + name + objectSuffix
}

// bookAt returns the book whose path is p.
func (b *Backend) bookAt(p string) (*bookState, bool) {
	rest, ok := strings.CutPrefix(p, homeSetPath)
	if !ok {
		return nil, false
	}
	slug, ok := strings.CutSuffix(rest, "/")
	if !ok || strings.Contains(slug, "/") {
		return nil, false
	}
	return b.book(slug)
}

// objectAt returns the book and file name of an address object path.
func (b *Backend) objectAt(p string) (*bookState, string, bool) {
	rest, ok := strings.CutPrefix(p, homeSetPath)
	if !ok {
		return nil, "", false
	}
	slug, file, ok := strings.Cut(rest, "/")
	if !ok {
		return nil, "", false
	}
	name, ok := strings.CutSuffix(file, objectSuffix)
	if !ok || name == "" || strings.Contains(name, "/") {
		return nil, "", false
	}
	bs, ok := b.book(slug)
	return bs, name, ok
}

func (b *Backend) addressBook(bs *bookState) carddav.AddressBook {
	return carddav.AddressBook{
		Path:     bookPath(bs.Slug),
		Name:     bs.name(),
		ReadOnly: !bs.writable(),
		SupportedAddressData: []carddav.AddressDataType{
			{ContentType: vcard.MIMEType, Version: "4.0"},
		},
	}
}

// needCard tells whether a listing must carry the vCards. go-webdav hands
// an empty request both when no card is wanted (PROPFIND for ETags) and
// when an empty <address-data/> asks for the whole card (RFC 6352,
// section 10.4), so it is only trusted for listings, where clients ask for
// ETags; fetching one contact always returns its card.
func needCard(req *carddav.AddressDataRequest) bool {
	return req != nil && (req.AllProp || len(req.Props) > 0)
}

func (b *Backend) CurrentUserPrincipal(context.Context) (string, error) {
	return principalPath, nil
}

func (b *Backend) AddressBookHomeSetPath(context.Context) (string, error) {
	return homeSetPath, nil
}

func (b *Backend) ListAddressBooks(context.Context) ([]carddav.AddressBook, error) {
	books := b.served()
	out := make([]carddav.AddressBook, 0, len(books))
	for _, bs := range books {
		out = append(out, b.addressBook(bs))
	}
	return out, nil
}

func (b *Backend) GetAddressBook(_ context.Context, p string) (*carddav.AddressBook, error) {
	bs, ok := b.bookAt(p)
	if !ok {
		return nil, errNotFound
	}
	ab := b.addressBook(bs)
	return &ab, nil
}

func (b *Backend) CreateAddressBook(context.Context, *carddav.AddressBook) error {
	return errReadOnly
}

func (b *Backend) DeleteAddressBook(context.Context, string) error {
	return errReadOnly
}

// lookup finds the Proton ID and version tag behind a file name,
// refreshing the index once if the name is unknown.
func (b *Backend) lookup(ctx context.Context, bs *bookState, name string) (string, string, error) {
	bs.mu.Lock()
	defer bs.mu.Unlock()

	if !bs.loaded {
		if err := b.refresh(ctx, bs); err != nil {
			return "", "", httpError(err)
		}
	}

	id, ok := bs.byName[name]
	if !ok {
		if err := b.refresh(ctx, bs); err != nil {
			return "", "", httpError(err)
		}
		if id, ok = bs.byName[name]; !ok {
			return "", "", errNotFound
		}
	}

	return id, bs.byID[id].ETag, nil
}

func (b *Backend) GetAddressObject(ctx context.Context, p string, _ *carddav.AddressDataRequest) (*carddav.AddressObject, error) {
	bs, name, ok := b.objectAt(p)
	if !ok {
		return nil, errNotFound
	}

	id, etag, err := b.lookup(ctx, bs, name)
	if err != nil {
		return nil, err
	}

	// Always with the card: see needCard.
	got, err := b.card(ctx, bs, id, etag)
	if err != nil {
		return nil, httpError(err)
	}

	return &carddav.AddressObject{Path: objectPath(bs.Slug, name), ETag: got.ETag, Card: got.Card}, nil
}

func (b *Backend) listObjects(ctx context.Context, p string, withCard bool) ([]carddav.AddressObject, error) {
	bs, ok := b.bookAt(p)
	if !ok {
		return nil, errNotFound
	}

	bs.mu.Lock()
	if err := b.refresh(ctx, bs); err != nil {
		bs.mu.Unlock()
		return nil, httpError(err)
	}
	type item struct{ id, name, etag string }
	items := make([]item, 0, len(bs.byID))
	for id, e := range bs.byID {
		items = append(items, item{id, bs.nameOf[id], e.ETag})
	}
	bs.mu.Unlock()

	if !withCard {
		out := make([]carddav.AddressObject, 0, len(items))
		for _, it := range items {
			out = append(out, carddav.AddressObject{Path: objectPath(bs.Slug, it.name), ETag: it.etag})
		}
		return out, nil
	}

	objects := make([]*carddav.AddressObject, len(items))
	errs := make([]error, len(items))
	b.parallel(len(items), func(i int) {
		got, err := b.card(ctx, bs, items[i].id, items[i].etag)
		if err != nil {
			errs[i] = err
			return
		}
		objects[i] = &carddav.AddressObject{Path: objectPath(bs.Slug, items[i].name), ETag: got.ETag, Card: got.Card}
	})

	out := make([]carddav.AddressObject, 0, len(items))
	for i, ao := range objects {
		switch {
		case errs[i] == nil:
			out = append(out, *ao)
		case core.IsNotFound(errs[i]):
			// Deleted elsewhere between the listing and the fetch.
		default:
			return nil, httpError(errs[i])
		}
	}
	return out, nil
}

func (b *Backend) ListAddressObjects(ctx context.Context, p string, req *carddav.AddressDataRequest) ([]carddav.AddressObject, error) {
	return b.listObjects(ctx, p, needCard(req))
}

func (b *Backend) QueryAddressObjects(ctx context.Context, p string, query *carddav.AddressBookQuery) ([]carddav.AddressObject, error) {
	// Filtering looks inside the cards, so every card has to be decoded.
	aos, err := b.listObjects(ctx, p, true)
	if err != nil {
		return nil, err
	}

	// RFC 6352, section 10.5: a query without any property filter matches
	// every object. go-webdav's default "any of" test matches nothing on
	// an empty list, so an empty query is evaluated as "all of", which
	// matches everything while still honouring the limit and the
	// requested properties.
	if query != nil && len(query.PropFilters) == 0 {
		q := *query
		q.FilterTest = carddav.FilterAllOf
		query = &q
	}

	return carddav.Filter(query, aos)
}

// writeHTTPError maps a core error from a write to an HTTP status.
func writeHTTPError(err error) error {
	var coreErr *core.Error
	if errors.As(err, &coreErr) {
		switch coreErr.Code {
		case core.CodeConflict:
			return webdav.NewHTTPError(http.StatusPreconditionFailed, err)
		case core.CodeRefused:
			return webdav.NewHTTPError(http.StatusUnprocessableEntity, err)
		case core.CodeUnsafe:
			return webdav.NewHTTPError(http.StatusConflict, err)
		}
	}
	return httpError(err)
}

// PutAddressObject creates or changes a contact in a writable book.
//
// A contact the client read before is changed only if it is still the
// version the client read (If-Match); otherwise the client gets 412 and
// reads it again. Writes to one book are done one at a time.
func (b *Backend) PutAddressObject(ctx context.Context, p string, card vcard.Card, opts *carddav.PutAddressObjectOptions) (*carddav.AddressObject, error) {
	bs, name, ok := b.objectAt(p)
	if !ok {
		return nil, errNotFound
	}
	if !bs.writable() {
		return nil, errReadOnly
	}
	if opts == nil {
		opts = &carddav.PutAddressObjectOptions{}
	}

	bs.mu.Lock()
	defer bs.mu.Unlock()

	if err := b.refresh(ctx, bs); err != nil {
		return nil, httpError(err)
	}

	var (
		entry core.Entry
		err   error
	)
	id, exists := bs.byName[name]
	if exists {
		if opts.IfNoneMatch.IsSet() {
			return nil, errCondition
		}
		expected := ""
		if opts.IfMatch.IsSet() && !opts.IfMatch.IsWildcard() {
			if expected, err = opts.IfMatch.ETag(); err != nil {
				return nil, webdav.NewHTTPError(http.StatusBadRequest, err)
			}
		}
		entry, err = bs.Account.Update(ctx, id, expected, card)
		if err == nil {
			b.logf("book %s: contact %s changed", bs.Slug, id)
		}
	} else {
		if opts.IfMatch.IsSet() {
			return nil, errCondition
		}
		entry, err = bs.Account.Create(ctx, card)
		if err == nil {
			b.logf("book %s: contact %s created", bs.Slug, entry.ID)
		}
	}
	if err != nil {
		b.logf("book %s: change refused: %v", bs.Slug, err)
		return nil, writeHTTPError(err)
	}

	// Learn the new version tag and, for a new contact, its file name.
	if err := b.refresh(ctx, bs); err != nil {
		b.logf("book %s: index not refreshed after a change: %v", bs.Slug, err)
	}
	if n := bs.nameOf[entry.ID]; n != "" {
		name = n
	}
	etag := entry.ETag
	if e, ok := bs.byID[entry.ID]; ok {
		etag = e.ETag
	}

	return &carddav.AddressObject{Path: objectPath(bs.Slug, name), ETag: etag}, nil
}

// DeleteAddressObject deletes a contact in a writable book, after keeping
// a copy of its latest version in the trash. Nothing is deleted when the
// copy cannot be written, nor when a card of the contact cannot be read,
// since the copy would then be incomplete.
func (b *Backend) DeleteAddressObject(ctx context.Context, p string) error {
	bs, name, ok := b.objectAt(p)
	if !ok {
		return errNotFound
	}
	if !bs.writable() {
		return errReadOnly
	}
	if b.Trash == nil {
		return errNoDelete
	}

	bs.mu.Lock()
	defer bs.mu.Unlock()

	if err := b.refresh(ctx, bs); err != nil {
		return httpError(err)
	}
	id, ok := bs.byName[name]
	if !ok {
		return errNotFound
	}

	// The latest version, straight from Proton.
	got, err := bs.Account.Get(ctx, id)
	if err != nil {
		return httpError(err)
	}
	for _, pr := range got.Problems {
		if pr.Code == core.CodeDecrypt || pr.Code == core.CodeParse {
			b.logf("book %s: contact %s not deleted: a card cannot be read", bs.Slug, id)
			return webdav.NewHTTPError(http.StatusConflict, errors.New("a card of this contact cannot be read"))
		}
	}

	copyPath, err := b.Trash.Save(bs.Slug, got.Card, time.Now())
	if err != nil {
		b.logf("book %s: contact %s not deleted: no copy kept: %v", bs.Slug, id, err)
		return webdav.NewHTTPError(http.StatusInternalServerError, err)
	}

	if err := bs.Account.Delete(ctx, id); err != nil {
		// The contact is still at Proton: drop the copy, it would mislead.
		if derr := b.Trash.Discard(copyPath); derr != nil {
			b.logf("book %s: copy %s left in the trash: %v", bs.Slug, copyPath, derr)
		}
		b.logf("book %s: change refused: %v", bs.Slug, err)
		return writeHTTPError(err)
	}

	b.logf("book %s: contact %s deleted, copy kept in %s", bs.Slug, id, copyPath)

	if err := b.refresh(ctx, bs); err != nil {
		b.logf("book %s: index not refreshed after a change: %v", bs.Slug, err)
	}
	return nil
}
