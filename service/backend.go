// Package service serves Proton contacts over CardDAV, on top of the core
// package.
//
// This first version is read-only: every write is refused.
package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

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

// Book is one address book, backed by one Proton account.
type Book struct {
	// Slug is the path segment of the book, such as "personal".
	Slug string
	// Name is what the CardDAV client displays.
	Name string
	// Account reads the contacts.
	Account *core.Account
}

// ProblemFunc receives the problems found while decoding a contact. The
// contact is still served; the callback lets the caller log them.
type ProblemFunc func(book, contactID string, problems []core.Problem)

// Backend implements carddav.Backend for a fixed set of address books.
type Backend struct {
	books     map[string]*Book
	order     []string
	OnProblem ProblemFunc
}

var _ carddav.Backend = (*Backend)(nil)

// NewBackend checks the books and builds the backend.
func NewBackend(books ...*Book) (*Backend, error) {
	b := &Backend{books: make(map[string]*Book)}

	for _, book := range books {
		if book.Slug == "" || strings.ContainsAny(book.Slug, "/.") {
			return nil, fmt.Errorf("invalid book slug %q", book.Slug)
		}
		if _, dup := b.books[book.Slug]; dup {
			return nil, fmt.Errorf("duplicate book slug %q", book.Slug)
		}
		if book.Account == nil {
			return nil, fmt.Errorf("book %q has no account", book.Slug)
		}
		b.books[book.Slug] = book
		b.order = append(b.order, book.Slug)
	}

	return b, nil
}

var (
	errNotFound = webdav.NewHTTPError(http.StatusNotFound, errors.New("not found"))
	errReadOnly = webdav.NewHTTPError(http.StatusForbidden, errors.New("address books are read-only"))
)

// httpError maps a core error to an HTTP status.
func httpError(err error) error {
	if core.IsNotFound(err) {
		return webdav.NewHTTPError(http.StatusNotFound, err)
	}
	return webdav.NewHTTPError(http.StatusBadGateway, err)
}

func bookPath(slug string) string { return homeSetPath + slug + "/" }

func objectPath(slug, contactID string) string {
	return bookPath(slug) + contactID + objectSuffix
}

// bookAt returns the book whose path is p.
func (b *Backend) bookAt(p string) (*Book, bool) {
	rest, ok := strings.CutPrefix(p, homeSetPath)
	if !ok {
		return nil, false
	}
	slug, ok := strings.CutSuffix(rest, "/")
	if !ok || strings.Contains(slug, "/") {
		return nil, false
	}
	book, ok := b.books[slug]
	return book, ok
}

// objectAt returns the book and contact ID of an address object path.
func (b *Backend) objectAt(p string) (*Book, string, bool) {
	rest, ok := strings.CutPrefix(p, homeSetPath)
	if !ok {
		return nil, "", false
	}
	slug, file, ok := strings.Cut(rest, "/")
	if !ok {
		return nil, "", false
	}
	id, ok := strings.CutSuffix(file, objectSuffix)
	if !ok || id == "" || strings.Contains(id, "/") {
		return nil, "", false
	}
	book, ok := b.books[slug]
	return book, id, ok
}

func (b *Backend) addressBook(book *Book) carddav.AddressBook {
	return carddav.AddressBook{
		Path:     bookPath(book.Slug),
		Name:     book.Name,
		ReadOnly: true,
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
	out := make([]carddav.AddressBook, 0, len(b.order))
	for _, slug := range b.order {
		out = append(out, b.addressBook(b.books[slug]))
	}
	return out, nil
}

func (b *Backend) GetAddressBook(_ context.Context, p string) (*carddav.AddressBook, error) {
	book, ok := b.bookAt(p)
	if !ok {
		return nil, errNotFound
	}
	ab := b.addressBook(book)
	return &ab, nil
}

func (b *Backend) CreateAddressBook(context.Context, *carddav.AddressBook) error {
	return errReadOnly
}

func (b *Backend) DeleteAddressBook(context.Context, string) error {
	return errReadOnly
}

// fetch builds an address object, decoding the card only when needed.
func (b *Backend) fetch(ctx context.Context, book *Book, id string, withCard bool) (*carddav.AddressObject, error) {
	if !withCard {
		entry, err := book.Account.Stat(ctx, id)
		if err != nil {
			return nil, httpError(err)
		}
		return &carddav.AddressObject{Path: objectPath(book.Slug, entry.ID), ETag: entry.ETag}, nil
	}

	got, err := book.Account.Get(ctx, id)
	if err != nil {
		return nil, httpError(err)
	}
	if len(got.Problems) > 0 && b.OnProblem != nil {
		b.OnProblem(book.Slug, got.ID, got.Problems)
	}

	return &carddav.AddressObject{
		Path: objectPath(book.Slug, got.ID),
		ETag: got.ETag,
		Card: got.Card,
	}, nil
}

func (b *Backend) GetAddressObject(ctx context.Context, p string, _ *carddav.AddressDataRequest) (*carddav.AddressObject, error) {
	book, id, ok := b.objectAt(p)
	if !ok {
		return nil, errNotFound
	}
	// Always with the card: see needCard.
	return b.fetch(ctx, book, id, true)
}

func (b *Backend) listObjects(ctx context.Context, p string, withCard bool) ([]carddav.AddressObject, error) {
	book, ok := b.bookAt(p)
	if !ok {
		return nil, errNotFound
	}

	entries, err := book.Account.List(ctx)
	if err != nil {
		return nil, httpError(err)
	}

	out := make([]carddav.AddressObject, 0, len(entries))
	for _, e := range entries {
		if !withCard {
			out = append(out, carddav.AddressObject{Path: objectPath(book.Slug, e.ID), ETag: e.ETag})
			continue
		}

		ao, err := b.fetch(ctx, book, e.ID, true)
		if core.IsNotFound(err) {
			// Deleted elsewhere between the listing and the fetch.
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, *ao)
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

func (b *Backend) PutAddressObject(context.Context, string, vcard.Card, *carddav.PutAddressObjectOptions) (*carddav.AddressObject, error) {
	return nil, errReadOnly
}

func (b *Backend) DeleteAddressObject(context.Context, string) error {
	return errReadOnly
}
