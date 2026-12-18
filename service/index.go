package service

import (
	"context"
	"regexp"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/emersion/go-vcard"

	"github.com/lafontaj/carddav-for-proton/core"
)

// IndexEntry is what the index keeps about one contact: no name, no
// address, only identifiers.
type IndexEntry struct {
	ETag string `json:"etag"`
	UID  string `json:"uid"`
}

// IndexStore keeps a book's index between runs. Losing it is harmless:
// the index is rebuilt, more slowly, once.
type IndexStore interface {
	Load(book string) (map[string]IndexEntry, error)
	Save(book string, entries map[string]IndexEntry) error
}

// safeName matches the UIDs usable as a file name as they are.
var safeName = regexp.MustCompile(`^[A-Za-z0-9._@:+=~-]{1,200}$`)

// fallbackPrefix names a contact whose UID cannot be a file name. Proton
// IDs only use URL-safe characters.
const fallbackPrefix = "pid-"

// cachedCard is a decoded card kept in memory only, never on disk.
type cachedCard struct {
	etag string
	card vcard.Card
}

// bookMeta is what can change about a served book without losing its
// index.
type bookMeta struct {
	name     string
	writable bool
}

// bookState is a served book with its index and its card cache. Its slug
// and account never change; read its name and writability through name()
// and writable(), never through the embedded Book.
type bookState struct {
	*Book
	meta atomic.Pointer[bookMeta]

	// mu guards the index; it is held during a refresh, so that a request
	// arriving meanwhile waits for a complete index.
	mu     sync.Mutex
	loaded bool
	byID   map[string]IndexEntry
	byName map[string]string // file name without .vcf -> Proton ID
	nameOf map[string]string // Proton ID -> file name

	cardMu sync.Mutex
	cards  map[string]cachedCard

	// fetches counts the contacts read from Proton, for the log.
	fetches atomic.Int64
}

func newBookState(b *Book) *bookState {
	bs := &bookState{
		Book:   b,
		byID:   map[string]IndexEntry{},
		byName: map[string]string{},
		nameOf: map[string]string{},
		cards:  map[string]cachedCard{},
	}
	bs.setMeta(b.Name, b.Writable)
	return bs
}

func (bs *bookState) setMeta(name string, writable bool) {
	bs.meta.Store(&bookMeta{name: name, writable: writable})
}

func (bs *bookState) name() string   { return bs.meta.Load().name }
func (bs *bookState) writable() bool { return bs.meta.Load().writable }

// refresh brings the index up to date with Proton. Only the contacts whose
// version tag changed are fetched, several at a time. The caller holds
// bs.mu.
func (b *Backend) refresh(ctx context.Context, bs *bookState) error {
	if !bs.loaded {
		if b.Store != nil {
			if saved, err := b.Store.Load(bs.Slug); err == nil && saved != nil {
				bs.byID = saved
			} else if err != nil {
				b.logf("book %s: index cache unreadable, rebuilding it: %v", bs.Slug, err)
			}
		}
		bs.loaded = true
	}

	entries, err := bs.Account.List(ctx)
	if err != nil {
		return err
	}

	var todo []string
	for _, e := range entries {
		if known, ok := bs.byID[e.ID]; !ok || known.ETag != e.ETag {
			todo = append(todo, e.ID)
		}
	}

	// Each changed contact is fetched once: its card gives the UID and
	// stays in memory, so that it is not fetched again to be served.
	fetched := make([]*core.Fetched, len(todo))
	errs := make([]error, len(todo))
	b.parallel(len(todo), func(i int) {
		fetched[i], errs[i] = b.card(ctx, bs, todo[i], "")
	})

	changed := len(todo) > 0 || len(entries) != len(bs.byID)
	fresh := make(map[string]IndexEntry, len(entries))
	for _, e := range entries {
		fresh[e.ID] = bs.byID[e.ID]
	}
	for i, got := range fetched {
		switch {
		case errs[i] == nil:
			fresh[got.ID] = IndexEntry{ETag: got.ETag, UID: got.Card.Value(vcard.FieldUID)}
		case core.IsNotFound(errs[i]):
			// Deleted between the listing and the fetch.
			delete(fresh, todo[i])
		default:
			return errs[i]
		}
	}

	bs.byID = fresh
	bs.rebuildNames()

	bs.cardMu.Lock()
	for id, c := range bs.cards {
		if e, ok := fresh[id]; !ok || e.ETag != c.etag {
			delete(bs.cards, id)
		}
	}
	bs.cardMu.Unlock()

	if changed && b.Store != nil {
		if err := b.Store.Save(bs.Slug, fresh); err != nil {
			b.logf("book %s: index cache not saved: %v", bs.Slug, err)
		}
	}

	return nil
}

// rebuildNames gives every contact its file name: its UID when that is a
// safe, unshared name, otherwise a name built from its Proton ID. Contacts
// are taken in ID order so that names do not move between runs.
func (bs *bookState) rebuildNames() {
	ids := make([]string, 0, len(bs.byID))
	for id := range bs.byID {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	bs.byName = make(map[string]string, len(ids))
	bs.nameOf = make(map[string]string, len(ids))

	for _, id := range ids {
		name := bs.byID[id].UID
		if !safeName.MatchString(name) || len(name) >= len(fallbackPrefix) && name[:len(fallbackPrefix)] == fallbackPrefix {
			name = ""
		}
		if _, taken := bs.byName[name]; name == "" || taken {
			name = fallbackPrefix + id
		}
		bs.byName[name] = id
		bs.nameOf[id] = name
	}
}

// card returns the decoded card of a contact, from memory when the
// version tag still matches.
func (b *Backend) card(ctx context.Context, bs *bookState, id, etag string) (*core.Fetched, error) {
	bs.cardMu.Lock()
	c, ok := bs.cards[id]
	bs.cardMu.Unlock()
	if ok && c.etag == etag {
		return &core.Fetched{Entry: core.Entry{ID: id, ETag: etag}, Card: c.card}, nil
	}

	bs.fetches.Add(1)
	got, err := bs.Account.Get(ctx, id)
	if err != nil {
		return nil, err
	}
	if len(got.Problems) > 0 && b.OnProblem != nil {
		b.OnProblem(bs.Slug, got.ID, got.Problems)
	}

	bs.cardMu.Lock()
	bs.cards[id] = cachedCard{etag: got.ETag, card: got.Card}
	bs.cardMu.Unlock()

	return got, nil
}

// prefetch decodes every card not yet in memory, several at a time.
func (b *Backend) prefetch(ctx context.Context, bs *bookState) {
	bs.mu.Lock()
	type item struct{ id, etag string }
	var todo []item
	bs.cardMu.Lock()
	for id, e := range bs.byID {
		if c, ok := bs.cards[id]; !ok || c.etag != e.ETag {
			todo = append(todo, item{id, e.ETag})
		}
	}
	bs.cardMu.Unlock()
	bs.mu.Unlock()

	b.parallel(len(todo), func(i int) {
		if _, err := b.card(ctx, bs, todo[i].id, todo[i].etag); err != nil && !core.IsNotFound(err) {
			b.logf("book %s: contact %s not prefetched: %v", bs.Slug, todo[i].id, err)
		}
	})
}

// Warm builds the index and loads every card into memory for the books
// named, or for every served book when none is named, so that the first
// requests of a CardDAV client are answered quickly. A book no longer
// served is skipped.
func (b *Backend) Warm(ctx context.Context, slugs ...string) {
	var books []*bookState
	if len(slugs) == 0 {
		books = b.served()
	} else {
		for _, slug := range slugs {
			if bs, ok := b.book(slug); ok {
				books = append(books, bs)
			}
		}
	}

	for _, bs := range books {
		slug := bs.Slug
		start := time.Now()
		before := bs.fetches.Load()

		bs.mu.Lock()
		err := b.refresh(ctx, bs)
		n := len(bs.byID)
		bs.mu.Unlock()

		if err != nil {
			b.logf("book %s: index not built: %v", slug, err)
			if b.OnWarm != nil {
				b.OnWarm(slug, err)
			}
			continue
		}
		indexed := time.Since(start).Round(100 * time.Millisecond)
		indexFetches := bs.fetches.Load() - before

		b.prefetch(ctx, bs)
		total := time.Since(start).Round(100 * time.Millisecond)

		b.logf("book %s: %d contacts ready in %s (index %s, %d read from Proton in all, %d for the index)",
			slug, n, total, indexed, bs.fetches.Load()-before, indexFetches)
		if b.OnWarm != nil {
			b.OnWarm(slug, nil)
		}
	}
}

// parallel runs fn for 0..n-1 on at most b.workers goroutines.
func (b *Backend) parallel(n int, fn func(i int)) {
	workers := b.Workers
	if workers <= 0 {
		workers = DefaultWorkers
	}
	if workers > n {
		workers = n
	}

	next := make(chan int)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				fn(i)
			}
		}()
	}
	for i := 0; i < n; i++ {
		next <- i
	}
	close(next)
	wg.Wait()
}
