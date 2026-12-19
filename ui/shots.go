package ui

import "fyne.io/fyne/v2"

// Shooter drives the window for the program that takes the screenshots
// of the documentation. Its methods may be called from any goroutine.
type Shooter struct{ w *window }

// Tabs returns how many tabs the window has.
func (s Shooter) Tabs() int {
	n := 0
	fyne.DoAndWait(func() { n = len(s.w.tabs.Items) })
	return n
}

// ShowTab brings the tab numbered i, from 0, to the front.
func (s Shooter) ShowTab(i int) {
	fyne.DoAndWait(func() { s.w.tabs.SelectIndex(i) })
}

// ChooseTrashBook shows the trash of the book numbered i, from 0, in the
// order of the list.
func (s Shooter) ChooseTrashBook(i int) {
	fyne.DoAndWait(func() { s.w.trash.book.SetSelectedIndex(i) })
}

// Resize gives the window this size.
func (s Shooter) Resize(width, height float32) {
	fyne.DoAndWait(func() { s.w.win.Resize(fyne.NewSize(width, height)) })
}

// Title returns the title of the window, by which a screenshot tool
// finds it.
func (s Shooter) Title() string {
	var t string
	fyne.DoAndWait(func() { t = s.w.win.Title() })
	return t
}

// Quit ends the program.
func (s Shooter) Quit() {
	fyne.Do(s.w.app.Quit)
}
