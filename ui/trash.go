package ui

import (
	"context"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"github.com/lafontaj/carddav-for-proton/control"
	"github.com/lafontaj/carddav-for-proton/i18n"
)

// trashTab shows the copies of deleted contacts, book by book.
type trashTab struct {
	w *window

	book      *widget.Select
	slugs     map[string]string // displayed name -> slug
	list      *fyne.Container
	folder    *widget.Label
	folderAt  string
	keep      *widget.Entry
	keepShown string // the delay last written in keep
	older     *widget.Entry
	removeB   *widget.Button
	emptyB    *widget.Button
	olderB    *widget.Button

	items   []control.TrashItem
	checked map[string]bool
}

func newTrashTab(w *window) *trashTab {
	t := &trashTab{w: w, slugs: map[string]string{}, checked: map[string]bool{}}

	// Built directly with our text: NewSelect would first look up its
	// own default text in Fyne's translations.
	t.book = &widget.Select{PlaceHolder: i18n.T("Choose a book"), OnChanged: func(string) { t.reload() }}
	t.book.ExtendBaseWidget(t.book)

	t.list = container.NewVBox()
	t.folder = widget.NewLabel("")
	t.folder.Wrapping = fyne.TextWrapWord

	t.removeB = widget.NewButton(i18n.T("Remove the selected copies…"), t.confirmRemove)
	t.emptyB = widget.NewButton(i18n.T("Empty the trash…"), t.confirmEmpty)

	t.older = widget.NewEntry()
	t.olderB = widget.NewButton(i18n.T("Remove…"), t.confirmOlder)

	t.keep = widget.NewEntry()

	t.setButtons(false)
	return t
}

// content lays the tab out.
func (t *trashTab) content() fyne.CanvasObject {
	top := container.NewVBox(
		container.NewBorder(nil, nil, widget.NewLabel(i18n.T("Book:")), nil, t.book),
		widget.NewSeparator(),
	)
	bottom := container.NewVBox(
		widget.NewSeparator(),
		container.NewBorder(nil, nil, container.NewHBox(t.removeB, t.emptyB), widget.NewButton(i18n.T("Refresh"), t.reload)),
		container.NewHBox(widget.NewLabel(i18n.T("Remove the copies older than")), daysField(t.older),
			widget.NewLabel(i18n.T("days")), t.olderB),
		container.NewHBox(widget.NewLabel(i18n.T("Remove copies automatically after")), daysField(t.keep),
			widget.NewLabel(i18n.T("days (0 = never)")), widget.NewButton(i18n.T("Apply"), t.applyKeep)),
		widget.NewSeparator(),
		container.NewBorder(nil, nil, nil, widget.NewButton(i18n.T("Open the folder"), t.openFolder), t.folder),
		t.restoreHelp(),
	)
	return container.NewBorder(top, bottom, nil, nil, container.NewVScroll(t.list))
}

func (t *trashTab) restoreHelp() fyne.CanvasObject {
	l := widget.NewLabel(i18n.T("To restore a contact, import its copy into the book in Thunderbird: it goes back to Proton."))
	l.Wrapping = fyne.TextWrapWord
	return l
}

func (t *trashTab) openFolder() {
	if t.folderAt == "" {
		return
	}
	u := &url.URL{Scheme: "file", Path: t.folderAt}
	if err := t.w.app.OpenURL(u); err != nil {
		t.w.inform(i18n.T("Folder not opened"), err.Error())
	}
}

// setBooks follows the books of the service in the selector.
func (t *trashTab) setBooks(books []control.Book, trashDays int) {
	names := make([]string, 0, len(books))
	t.slugs = map[string]string{}
	for _, b := range books {
		label := b.Name + " (" + b.Slug + ")"
		names = append(names, label)
		t.slugs[label] = b.Slug
	}
	t.book.Options = names
	if _, ok := t.slugs[t.book.Selected]; !ok {
		t.book.ClearSelected()
		t.items = nil
		t.showItems()
	}
	t.book.Refresh()

	// Show the delay in force, unless the user is typing another.
	shown := strconv.Itoa(trashDays)
	if t.keep.Text == "" || t.keep.Text == t.keepShown {
		t.keep.SetText(shown)
	}
	t.keepShown = shown
}

func (t *trashTab) slug() string { return t.slugs[t.book.Selected] }

func (t *trashTab) setButtons(on bool) {
	for _, b := range []*widget.Button{t.removeB, t.emptyB, t.olderB} {
		if on {
			b.Enable()
		} else {
			b.Disable()
		}
	}
}

// reload reads the trash of the chosen book.
func (t *trashTab) reload() {
	slug := t.slug()
	if slug == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		page, err := t.w.opts.Client.Trash(ctx, slug)
		fyne.Do(func() {
			if slug != t.slug() {
				return // another book was chosen meanwhile
			}
			if err != nil {
				t.w.inform(i18n.T("Trash not read"), err.Error())
				return
			}
			t.items = page.Items
			t.folderAt = page.Folder
			t.folder.SetText(i18n.T("Folder of the copies: %s", page.Folder))
			t.showItems()
		})
	}()
}

func (t *trashTab) showItems() {
	t.checked = map[string]bool{}
	t.list.Objects = nil
	if t.slug() == "" {
		t.list.Add(widget.NewLabel(i18n.T("Choose a book to see the copies of its deleted contacts.")))
	} else if len(t.items) == 0 {
		t.list.Add(widget.NewLabel(i18n.T("The trash of this book is empty.")))
	}
	// Newest first: the copy just made is the one most often wanted.
	items := append([]control.TrashItem(nil), t.items...)
	sort.SliceStable(items, func(i, j int) bool { return items[i].DeletedAt.After(items[j].DeletedAt) })
	for _, it := range items {
		id := it.ID
		label := it.DeletedAt.Format("2006-01-02 15:04") + "   " + it.Name
		t.list.Add(widget.NewCheck(label, func(on bool) { t.checked[id] = on }))
	}
	t.list.Refresh()
	t.setButtons(t.slug() != "" && len(t.items) > 0)
}

func (t *trashTab) selected() []string {
	var ids []string
	for id, on := range t.checked {
		if on {
			ids = append(ids, id)
		}
	}
	return ids
}

// confirm asks before removing copies; removed copies cannot be
// restored any more.
func (t *trashTab) confirm(title, message, action string, do func(ctx context.Context) (string, error)) {
	l := widget.NewLabel(message)
	l.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm(title, action, i18n.T("Cancel"), l, func(ok bool) {
		if !ok {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			done, err := do(ctx)
			fyne.Do(func() {
				if err != nil {
					t.w.inform(title, err.Error())
				} else if done != "" {
					t.w.inform(title, done)
				}
				t.reload()
			})
		}()
	}, t.w.win)
	d.Resize(fyne.NewSize(480, 0))
	d.Show()
}

func (t *trashTab) confirmRemove() {
	ids := t.selected()
	if len(ids) == 0 {
		t.w.inform(i18n.T("Nothing selected"), i18n.T("Tick the copies to remove first."))
		return
	}
	slug := t.slug()
	t.confirm(i18n.T("Remove copies"),
		i18n.N("Remove %d copy from the trash? The contact it holds can then no longer be restored.",
			"Remove %d copies from the trash? The contacts they hold can then no longer be restored.", len(ids), len(ids)),
		i18n.T("Remove"),
		func(ctx context.Context) (string, error) {
			removed, err := t.w.opts.Client.TrashRemove(ctx, slug, ids)
			if err != nil {
				return "", err
			}
			return i18n.N("%d copy removed.", "%d copies removed.", len(removed), len(removed)), nil
		})
}

func (t *trashTab) confirmEmpty() {
	slug := t.slug()
	n := len(t.items)
	t.confirm(i18n.T("Empty the trash"),
		i18n.N("Remove the %d copy of this book's trash? The contact it holds can then no longer be restored.",
			"Remove all %d copies of this book's trash? The contacts they hold can then no longer be restored.", n, n),
		i18n.T("Empty"),
		func(ctx context.Context) (string, error) {
			removed, err := t.w.opts.Client.TrashEmpty(ctx, slug, 0)
			if err != nil {
				return "", err
			}
			return i18n.N("%d copy removed; the trash is empty.", "%d copies removed; the trash is empty.", removed, removed), nil
		})
}

// daysField gives an entry the width of a few digits.
func daysField(e *widget.Entry) fyne.CanvasObject {
	return container.NewGridWrap(fyne.NewSize(70, e.MinSize().Height), e)
}

// days reads a number of days typed by the user.
func days(s string, min int) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil || n < min {
		return 0, errors.New(i18n.T("%q is not a number of days", s))
	}
	return n, nil
}

func (t *trashTab) confirmOlder() {
	n, err := days(t.older.Text, 1)
	if err != nil {
		t.w.inform(i18n.T("Not removed"), err.Error())
		return
	}
	slug := t.slug()
	t.confirm(i18n.T("Remove older copies"),
		i18n.N("Remove the copies deleted more than %d day ago? The contacts they hold can then no longer be restored.",
			"Remove the copies deleted more than %d days ago? The contacts they hold can then no longer be restored.", n, n),
		i18n.T("Remove"),
		func(ctx context.Context) (string, error) {
			removed, err := t.w.opts.Client.TrashEmpty(ctx, slug, n)
			if err != nil {
				return "", err
			}
			return i18n.N("%d copy removed.", "%d copies removed.", removed, removed), nil
		})
}

func (t *trashTab) applyKeep() {
	n, err := days(t.keep.Text, 0)
	if err != nil {
		t.w.inform(i18n.T("Not changed"), err.Error())
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := t.w.opts.Client.SetTrashKeepDays(ctx, n)
		fyne.Do(func() {
			if err != nil {
				t.w.inform(i18n.T("Not changed"), err.Error())
				return
			}
			t.w.forceRefresh()
		})
	}()
}
