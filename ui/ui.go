// Package ui is the window of the program, on Linux and Windows. It
// shows the books of the running service and drives it through the
// control channel; it never reads the settings or the keyring itself.
//
// Every text goes through i18n, like the rest of the program; Fyne's own
// translations are not used.
package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/widget"

	"github.com/lafontaj/carddav-for-proton/control"
	"github.com/lafontaj/carddav-for-proton/engine"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/version"
)

// AppID names the application to the desktop.
const AppID = "io.github.lafontaj.carddav-for-proton"

// How often the window asks the service where it stands.
const (
	statusEvery = 3 * time.Second
	loginEvery  = time.Second
)

// maxLogLines is how many lines of the service's journal the window keeps.
const maxLogLines = 400

// slugPattern is the rule of engine.ValidSlug, checked before asking.
var slugPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

// Options are what the program gives the window.
type Options struct {
	// Client reaches the running service.
	Client *control.Client
	// StartCommand is what to run to start the service, shown when it
	// does not answer.
	StartCommand string
	// TrayOnly starts with the icon in the system tray and the window
	// hidden, as at the opening of the session.
	TrayOnly bool
	// Show receives a value when another launch of the program asks
	// this one to show its window.
	Show <-chan struct{}
	// Installer puts the program in place; nil hides the Settings tab.
	Installer Installer
	// ServiceVersion is how the service words its version when it runs
	// the same code as this window from another file: on Windows, the
	// console program next to it, which has its own fingerprint. Empty
	// where one file serves both, as on Linux.
	ServiceVersion string
	// Shots, when set, runs once the window shows: the program that
	// takes the screenshots of the documentation drives the window with
	// it. The program for users leaves it nil.
	Shots func(Shooter)
}

// window holds the widgets and the last state shown.
type window struct {
	opts Options
	app  fyne.App
	win  fyne.Window

	banner *widget.Label
	// firstInstallBt installs the program from the banner, when it is
	// not installed yet.
	firstInstallBt *widget.Button
	bannerBox      *fyne.Container
	books          *fyne.Container
	addButton      *widget.Button
	serviceTxt     *widget.Label
	logList        *widget.List
	showRequests   *widget.Check

	tabs    *container.AppTabs
	trash   *trashTab
	tb      *thunderbirdTab
	install *installTab
	startBt *widget.Button

	// Versions of the components, in the State tab.
	versionsTxt *widget.Label
	versionWarn *widget.Label
	restartBt   *widget.Button
	upgradeBt   *widget.Button
	serviceVer  string
	started     time.Time // start of the service whose journal is shown
	installed   InstallState
	haveInstall bool

	desk      desktop.App // nil when the desktop has no system tray
	alertIcon bool

	mu      sync.Mutex
	lastKey string
	lastSeq int64
	// logAll keeps every line of the journal; logUseful leaves out the
	// lines of Thunderbird's requests ("http …"), which can be hundreds
	// during an import. The window shows one or the other.
	logAll    []string
	logUseful []string
	running   bool
}

// Run opens the window, or only the icon in the system tray, and
// returns when the user quits.
func Run(opts Options) {
	a := app.NewWithID(AppID)
	a.SetIcon(iconResource)
	w := &window{opts: opts, app: a, win: a.NewWindow(i18n.T("Proton contacts for Thunderbird"))}
	w.win.SetIcon(iconResource)
	w.build()

	// Open at the size of the fullest tab, so that every setting shows
	// without scrolling; on a smaller screen the content scrolls.
	wanted := float32(minHeight)
	if w.install != nil {
		wanted = w.install.inner.MinSize().Height + 150
	}
	w.win.Resize(fyne.NewSize(860, windowHeight(wanted, screenHeight())))
	// On Windows, centring moves the window once it shows, which is seen
	// as a jump; Windows places a new window well by itself.
	if runtime.GOOS != "windows" {
		w.win.CenterOnScreen()
	}

	// With a system tray, closing the window hides it and the icon
	// stays; without one, closing the window quits.
	if desk, ok := a.(desktop.App); ok {
		w.desk = desk
		desk.SetSystemTrayIcon(iconResource)
		w.setTrayMenu()
		desk.SetSystemTrayWindow(w.win)
		w.win.SetCloseIntercept(func() { w.win.Hide() })
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go w.poll(ctx)
	w.readInstalled()

	if opts.Show != nil {
		go func() {
			for {
				select {
				case <-ctx.Done():
					return
				case <-opts.Show:
					fyne.Do(w.showWindow)
				}
			}
		}()
	}

	if !opts.TrayOnly || w.desk == nil {
		w.win.Show()
	}
	if opts.Shots != nil {
		go opts.Shots(Shooter{w: w})
	}
	a.Run()
}

// Heights of the window: never above maxHeight, nor below minHeight
// when the screen allows it; fallbackHeight fits a 1024 × 600 screen
// when the size of the screen cannot be read.
const (
	maxHeight      = 900
	minHeight      = 520
	fallbackHeight = 500
)

// setTrayMenu words the menu of the tray icon in the language in use.
func (w *window) setTrayMenu() {
	if w.desk == nil {
		return
	}
	// Fyne adds a Quit entry on its own, but only on the first menu: when
	// the menu is replaced, as on a change of language, its entry is
	// left out. The menu therefore brings its own, in the language in
	// use.
	quit := fyne.NewMenuItem(i18n.T("Quit"), w.app.Quit)
	quit.IsQuit = true
	w.desk.SetSystemTrayMenu(fyne.NewMenu(i18n.T("Proton contacts for Thunderbird"),
		fyne.NewMenuItem(i18n.T("Open the window"), w.showWindow),
		fyne.NewMenuItemSeparator(),
		quit,
	))
}

// rebuild draws the window again in the language now in use, on the same
// tab.
func (w *window) rebuild() {
	selected := 0
	if w.tabs != nil {
		selected = w.tabs.SelectedIndex()
	}
	w.win.SetTitle(i18n.T("Proton contacts for Thunderbird"))
	w.build()
	if selected < len(w.tabs.Items) {
		w.tabs.SelectIndex(selected)
	}
	w.setTrayMenu()
	w.logList.Refresh()
	w.logList.ScrollToBottom()
	w.forceRefresh()
	w.readInstalled()
	if w.install != nil {
		w.install.reload()
	}
}

func (w *window) showWindow() {
	w.win.Show()
	w.win.RequestFocus()
}

// setAlert shows on the icon of the system tray whether something needs
// attention.
func (w *window) setAlert(alert bool) {
	if w.desk == nil || alert == w.alertIcon {
		return
	}
	w.alertIcon = alert
	if alert {
		w.desk.SetSystemTrayIcon(iconAlertResource)
	} else {
		w.desk.SetSystemTrayIcon(iconResource)
	}
}

func (w *window) build() {
	w.banner = widget.NewLabel("")
	w.banner.Wrapping = fyne.TextWrapWord
	w.startBt = widget.NewButton(i18n.T("Start the service"), w.startService)
	w.startBt.Hide()
	w.firstInstallBt = widget.NewButton(i18n.T("Install this version"), w.installFirst)
	w.firstInstallBt.Hide()
	w.bannerBox = container.NewVBox(w.banner, container.NewHBox(w.startBt, w.firstInstallBt), widget.NewSeparator())
	w.bannerBox.Hide()

	w.books = container.NewVBox()
	w.addButton = widget.NewButton(i18n.T("Add a book…"), func() { w.askNewBook() })
	booksTab := container.NewBorder(nil, container.NewHBox(w.addButton), nil, nil,
		container.NewVScroll(w.books))

	w.serviceTxt = widget.NewLabel("")
	w.serviceTxt.Wrapping = fyne.TextWrapWord
	// A list draws only the lines on screen, and nothing while the
	// window is hidden: a long journal costs nothing to keep up to date.
	w.logList = widget.NewList(
		func() int {
			w.mu.Lock()
			defer w.mu.Unlock()
			return len(w.shownLog())
		},
		func() fyne.CanvasObject {
			l := widget.NewLabel("")
			l.TextStyle = fyne.TextStyle{Monospace: true}
			l.Truncation = fyne.TextTruncateEllipsis
			return l
		},
		func(id widget.ListItemID, o fyne.CanvasObject) {
			w.mu.Lock()
			lines := w.shownLog()
			text := ""
			if id < len(lines) {
				text = lines[id]
			}
			w.mu.Unlock()
			o.(*widget.Label).SetText(text)
		})
	w.showRequests = widget.NewCheck(i18n.T("Show Thunderbird's requests"), func(bool) {
		w.logList.Refresh()
		w.logList.ScrollToBottom()
	})
	copyLog := widget.NewButton(i18n.T("Copy the journal"), func() {
		w.mu.Lock()
		text := strings.Join(w.shownLog(), "\n")
		w.mu.Unlock()
		w.app.Clipboard().SetContent(text)
		w.inform(i18n.T("Copied"), i18n.T("The lines of the journal are in the clipboard."))
	})
	w.versionsTxt = widget.NewLabel("")
	w.versionsTxt.Wrapping = fyne.TextWrapWord
	w.versionWarn = widget.NewLabel("")
	w.versionWarn.Wrapping = fyne.TextWrapWord
	w.versionWarn.TextStyle = fyne.TextStyle{Bold: true}
	w.restartBt = widget.NewButton(i18n.T("Restart the service"), w.restartService)
	w.upgradeBt = widget.NewButton(i18n.T("Install this version"), w.installThisVersion)
	w.versionWarn.Hide()
	w.restartBt.Hide()
	w.upgradeBt.Hide()
	stateTab := container.NewBorder(
		container.NewVBox(w.serviceTxt, w.versionsTxt, w.versionWarn,
			container.NewHBox(w.restartBt, w.upgradeBt), widget.NewSeparator(),
			container.NewBorder(nil, nil, nil, container.NewHBox(w.showRequests, copyLog), widget.NewLabel(i18n.T("Latest lines of the service's journal:")))),
		nil, nil, nil, w.logList)

	w.trash = newTrashTab(w)
	w.tb = newThunderbirdTab(w)
	trashItem := container.NewTabItem(i18n.T("Trash"), w.trash.content())
	tbItem := container.NewTabItem(i18n.T("Thunderbird"), w.tb.content())

	stateItem := container.NewTabItem(i18n.T("State"), stateTab)
	tabs := container.NewAppTabs(
		container.NewTabItem(i18n.T("Books"), booksTab),
		trashItem,
		tbItem,
		stateItem,
	)
	w.tabs = tabs
	var installItem *container.TabItem
	if w.opts.Installer != nil {
		w.install = newInstallTab(w, w.opts.Installer)
		installItem = container.NewTabItem(i18n.T("Settings"), w.install.content())
		tabs.Append(installItem)
	}
	tabs.OnSelected = func(item *container.TabItem) {
		switch item {
		case trashItem:
			w.trash.reload()
		case tbItem:
			w.tb.reload()
		case stateItem:
			w.readInstalled()
		case installItem:
			if installItem != nil {
				w.install.reload()
			}
		}
	}
	w.win.SetContent(container.NewBorder(w.bannerBox, nil, nil, nil, tabs))
	w.showNotRunning(false)
}

// poll asks the service where it stands, now and then regularly.
func (w *window) poll(ctx context.Context) {
	tick := time.NewTicker(statusEvery)
	defer tick.Stop()
	for {
		w.refresh(ctx)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// refresh reads the status and the new journal lines, then updates the
// window on its own thread.
func (w *window) refresh(ctx context.Context) {
	rctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	st, err := w.opts.Client.Status(rctx)
	if err != nil {
		fyne.Do(func() { w.showError(err) })
		return
	}

	// A restarted service numbers its notes from 1 again: start over.
	w.mu.Lock()
	// A start time that appears after lines were read also means a new
	// service: an older one did not give its start time.
	restarted := !st.Started.Equal(w.started) && (!w.started.IsZero() || w.lastSeq > 0)
	if restarted {
		w.lastSeq = 0
	}
	w.started = st.Started
	after := w.lastSeq
	w.mu.Unlock()
	lines, _ := w.opts.Client.Log(rctx, after)
	if restarted {
		lines = append([]control.LogLine{{Time: st.Started, Text: i18n.T("— service restarted —")}}, lines...)
	}

	fyne.Do(func() {
		w.showStatus(st)
		w.addLog(lines)
	})
}

// showError tells that the service does not answer, or why a status
// request failed.
func (w *window) showError(err error) {
	if errors.Is(err, control.ErrNotRunning) {
		w.showNotRunning(true)
		return
	}
	w.banner.SetText(i18n.T("The service does not answer as expected: %v", err))
	w.bannerBox.Show()
	w.setAlert(true)
}

func (w *window) showNotRunning(notRunning bool) {
	w.mu.Lock()
	w.running = !notRunning
	w.mu.Unlock()
	if !notRunning {
		w.bannerBox.Hide()
		w.startBt.Hide()
		w.firstInstallBt.Hide()
		return
	}
	w.setAlert(true)
	w.showStoppedBanner()
	w.addButton.Disable()
	w.books.Objects = nil
	w.books.Add(widget.NewLabel(i18n.T("Waiting for the service…")))
	w.books.Refresh()
	w.serviceTxt.SetText(i18n.T("The service is not running."))
	w.serviceVer = ""
	w.showVersions()
	w.mu.Lock()
	w.lastKey = ""
	w.mu.Unlock()
}

// showStoppedBanner says what to do while the service does not run:
// install the program, start the service, or turn it on in Settings.
// The command shown always names the installed program, never the file
// that runs this window, which may be a download.
func (w *window) showStoppedBanner() {
	w.startBt.Hide()
	w.firstInstallBt.Hide()
	switch {
	case w.opts.Installer != nil && !w.haveInstall:
		// What is installed is being read: the banner comes with it,
		// rather than a first one that would be replaced at once.
		return
	case w.opts.Installer == nil:
		w.banner.SetText(i18n.T("The service is not running, so Thunderbird cannot reach the contacts and nothing can be changed here. Start it in a terminal with:\n%s", w.opts.StartCommand))
	case !w.installed.ProgramInstalled:
		w.banner.SetText(i18n.T("This program is not installed yet. Install this version puts it in place with its service; you can then add your books."))
		w.firstInstallBt.Show()
	case !w.installed.Service:
		w.banner.SetText(i18n.T("The service is not set to run in the background. Tick it in the Settings tab, or start it in a terminal with:\n%s", w.installed.ProgramPath+" serve"))
	default:
		w.banner.SetText(i18n.T("The service is not running, so Thunderbird cannot reach the contacts and nothing can be changed here. Start it in a terminal with:\n%s", w.installed.ProgramPath+" serve"))
		w.startBt.Show()
	}
	w.bannerBox.Show()
}

// installFirst installs the program from the banner, as the Settings
// tab would, and sets up the service, the icon and the menu entry.
func (w *window) installFirst() {
	w.firstInstallBt.Disable()
	go func() {
		err := installAndSetUp(w.opts.Installer)
		fyne.Do(func() {
			w.firstInstallBt.Enable()
			if err != nil {
				w.inform(i18n.T("Not installed"), err.Error())
			}
			w.readInstalled()
			if w.install != nil {
				w.install.reload()
			}
			w.forceRefresh()
		})
	}()
}

func (w *window) showStatus(st *control.Status) {
	w.showNotRunning(false)
	if st.Note != "" {
		w.banner.SetText(st.Note)
		w.bannerBox.Show()
	}
	alert := st.Note != ""
	for _, b := range st.Books {
		if b.State == engine.BookFailed {
			alert = true
		}
	}
	w.setAlert(alert)
	w.addButton.Enable()
	w.serviceTxt.SetText(i18n.T("The service is running. Thunderbird reaches it at http://%s/.", st.Listen))
	w.serviceVer = st.Version
	w.showVersions()
	w.trash.setBooks(st.Books, st.TrashDays)
	if w.install != nil {
		w.install.setListen(st.Listen)
		w.install.setLanguage(st.Language)
	}

	// Rebuild the rows only when something shown changed, so that a
	// click is never lost under a refresh.
	key := fmt.Sprintf("%+v", st.Books)
	w.mu.Lock()
	same := key == w.lastKey
	w.lastKey = key
	w.mu.Unlock()
	if same {
		return
	}

	w.books.Objects = nil
	if len(st.Books) == 0 {
		w.books.Add(widget.NewLabel(i18n.T("No book yet. Add one to see the contacts of a Proton account in Thunderbird.")))
	}
	for i, b := range st.Books {
		if i > 0 {
			w.books.Add(widget.NewSeparator())
		}
		w.books.Add(w.bookRow(b))
	}
	w.books.Refresh()
}

// stateText words where a book stands.
func stateText(b control.Book) string {
	switch b.State {
	case engine.BookReady:
		return i18n.N("Served: %d contact.", "Served: %d contacts.", b.Contacts, b.Contacts)
	case engine.BookPreparing:
		return i18n.T("Loading the contacts…")
	case engine.BookFailed:
		return i18n.T("Not served: %s", b.Error)
	default:
		return i18n.T("Waiting for the service to take it up…")
	}
}

func (w *window) bookRow(b control.Book) fyne.CanvasObject {
	title := widget.NewLabelWithStyle(b.Name, fyne.TextAlignLeading, fyne.TextStyle{Bold: true})
	account := b.Account
	if account == "" {
		account = i18n.T("account not known yet")
	}
	ident := widget.NewLabel(i18n.T("Proton account: %s · short name: %s", account, b.Slug))
	ident.Wrapping = fyne.TextWrapWord
	state := widget.NewLabel(stateText(b))
	state.Wrapping = fyne.TextWrapWord

	write := widget.NewCheck(i18n.T("Thunderbird may change, add and delete contacts"), nil)
	write.SetChecked(b.Writable)
	write.OnChanged = func(on bool) {
		write.Disable()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := w.opts.Client.SetWritable(ctx, b.Slug, on)
			fyne.Do(func() {
				write.Enable()
				if err != nil {
					w.inform(i18n.T("Not changed"), err.Error())
					w.forceRefresh()
				}
			})
		}()
	}

	reconnect := widget.NewButton(i18n.T("Sign in again…"), func() { w.startLogin(b.Slug, b.Name, true) })
	logout := widget.NewButton(i18n.T("Disconnect…"), func() { w.confirmLogout(b) })

	return container.NewVBox(title, ident, state, write, container.NewHBox(reconnect, logout))
}

// readInstalled reads what is installed, outside the window's thread
// since it runs programs, then shows the versions again.
func (w *window) readInstalled() {
	if w.opts.Installer == nil {
		return
	}
	go func() {
		st := w.opts.Installer.State()
		fyne.Do(func() {
			w.installed, w.haveInstall = st, true
			w.showVersions()
			w.mu.Lock()
			running := w.running
			w.mu.Unlock()
			if !running {
				w.showStoppedBanner()
			}
		})
	}()
}

// showVersions shows the version of each component, and what to do when
// they differ.
func (w *window) showVersions() {
	mine := version.String()
	lines := []string{i18n.T("This window: %s", mine)}
	if w.serviceVer != "" {
		lines = append(lines, i18n.T("Service: %s", w.serviceVer))
	} else {
		lines = append(lines, i18n.T("Service: not running"))
	}
	if w.haveInstall {
		switch {
		case !w.installed.ProgramInstalled:
			lines = append(lines, i18n.T("Installed program: not installed"))
		case w.installed.ProgramVersion != "":
			lines = append(lines, i18n.T("Installed program: %s", w.installed.ProgramVersion))
		default:
			lines = append(lines, i18n.T("Installed program: version unknown"))
		}
	}
	w.versionsTxt.SetText(strings.Join(lines, "\n"))

	var warns []string
	// The service may run this window's own file, or, on Windows, the
	// console program next to it: both are the same code.
	serviceOther := w.serviceVer != "" && w.serviceVer != mine &&
		(w.opts.ServiceVersion == "" || w.serviceVer != w.opts.ServiceVersion)
	installedOther := w.haveInstall && w.installed.ProgramInstalled && !w.installed.ProgramCurrent
	if serviceOther {
		warns = append(warns, i18n.T("The service runs another version than this window."))
	}
	if installedOther {
		warns = append(warns, i18n.T("The installed program is another version than this window."))
	}
	if len(warns) == 0 {
		w.versionWarn.Hide()
	} else {
		w.versionWarn.SetText(strings.Join(warns, "\n"))
		w.versionWarn.Show()
	}
	if serviceOther && !installedOther && w.haveInstall && w.installed.Service {
		w.restartBt.Show()
	} else {
		w.restartBt.Hide()
	}
	if installedOther {
		w.upgradeBt.Show()
	} else {
		w.upgradeBt.Hide()
	}
}

// restartService restarts the service under systemd, so that it runs the
// installed program.
func (w *window) restartService() {
	w.restartBt.Disable()
	go func() {
		err := w.opts.Installer.RestartService()
		fyne.Do(func() {
			w.restartBt.Enable()
			if err != nil {
				w.inform(i18n.T("Not restarted"), err.Error())
			}
			w.forceRefresh()
			w.readInstalled()
		})
	}()
}

// installThisVersion installs the program running this window; the
// service, if systemd runs it, restarts with it.
func (w *window) installThisVersion() {
	w.upgradeBt.Disable()
	go func() {
		err := w.opts.Installer.InstallProgram()
		fyne.Do(func() {
			w.upgradeBt.Enable()
			if err != nil {
				w.inform(i18n.T("Not installed"), err.Error())
			}
			w.forceRefresh()
			w.readInstalled()
			if w.install != nil {
				w.install.reload()
			}
		})
	}()
}

// startService starts the service under systemd, or says how to.
func (w *window) startService() {
	w.startBt.Disable()
	go func() {
		err := w.opts.Installer.StartService()
		fyne.Do(func() {
			w.startBt.Enable()
			if err != nil {
				w.inform(i18n.T("Service not started"), err.Error())
				return
			}
			w.forceRefresh()
		})
	}()
}

// forceRefresh redraws the rows at the next status, even unchanged.
func (w *window) forceRefresh() {
	w.mu.Lock()
	w.lastKey = ""
	w.mu.Unlock()
	go w.refresh(context.Background())
}

func (w *window) addLog(lines []control.LogLine) {
	if len(lines) == 0 {
		return
	}
	w.mu.Lock()
	for _, l := range lines {
		line := l.Time.Format("2006-01-02 15:04:05") + "  " + l.Text
		w.logAll = append(w.logAll, line)
		if !strings.HasPrefix(l.Text, "http ") {
			w.logUseful = append(w.logUseful, line)
		}
		if l.Seq > 0 {
			w.lastSeq = l.Seq
		}
	}
	w.logAll = lastLines(w.logAll)
	w.logUseful = lastLines(w.logUseful)
	w.mu.Unlock()

	w.logList.Refresh()
	w.logList.ScrollToBottom()
}

// lastLines keeps the last maxLogLines lines.
func lastLines(lines []string) []string {
	if len(lines) > maxLogLines {
		return append([]string(nil), lines[len(lines)-maxLogLines:]...)
	}
	return lines
}

// shownLog returns the lines the window shows; w.mu is held.
func (w *window) shownLog() []string {
	if w.showRequests != nil && w.showRequests.Checked {
		return w.logAll
	}
	return w.logUseful
}

// inform shows a message with a button worded by us.
func (w *window) inform(title, message string) {
	l := widget.NewLabel(message)
	l.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustom(title, i18n.T("Close"), l, w.win)
	d.Resize(fyne.NewSize(460, 0))
	d.Show()
}

func (w *window) confirmLogout(b control.Book) {
	msg := i18n.T("Disconnect the book “%s” (%s)?\n\n"+
		"The session is closed at Proton and the service stops serving this book. "+
		"Thunderbird keeps the book in its list until you remove it there; it can no longer synchronise it.\n"+
		"The contacts stay as they are at Proton; nothing is deleted there.\n"+
		"The copies in this book's trash are kept.\n\n"+
		"To see this account again, add the book anew.", b.Name, b.Account)
	l := widget.NewLabel(msg)
	l.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm(i18n.T("Disconnect"), i18n.T("Disconnect"), i18n.T("Cancel"), l, func(ok bool) {
		if !ok {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			defer cancel()
			res, err := w.opts.Client.Logout(ctx, b.Slug)
			fyne.Do(func() {
				switch {
				case err != nil:
					w.inform(i18n.T("Not disconnected"), err.Error())
				case res.Warning != "":
					w.inform(i18n.T("Disconnected"), i18n.T("The book “%s” is removed.\n%s", b.Name, res.Warning))
				default:
					w.inform(i18n.T("Disconnected"), i18n.T("The book “%s” is removed, and its session is closed at Proton.", b.Name))
				}
				w.forceRefresh()
			})
		}()
	}, w.win)
	d.Resize(fyne.NewSize(500, 0))
	d.Show()
}

// askNewBook asks the short name and the displayed name of a new book.
func (w *window) askNewBook() {
	slug := widget.NewEntry()
	slug.SetPlaceHolder(i18n.T("such as: personal"))
	slug.Validator = func(s string) error {
		if !slugPattern.MatchString(s) {
			return errors.New(i18n.T("lower-case letters, digits and dashes"))
		}
		return nil
	}
	name := widget.NewEntry()
	name.SetPlaceHolder(i18n.T("such as: Proton personal"))

	items := []*widget.FormItem{
		widget.NewFormItem(i18n.T("Short name"), slug),
		widget.NewFormItem(i18n.T("Name shown in Thunderbird"), name),
	}
	items[0].HintText = i18n.T("Lower-case letters, digits and dashes; it names the book in the address.")
	d := dialog.NewForm(i18n.T("Add a book"), i18n.T("Continue"), i18n.T("Cancel"), items, func(ok bool) {
		if ok {
			w.startLogin(slug.Text, strings.TrimSpace(name.Text), false)
		}
	}, w.win)
	d.Resize(fyne.NewSize(500, 0))
	d.Show()
}

// startLogin asks the service for a sign-in, shows the address to open
// and follows the sign-in to its end. Nothing opens by itself: the
// address can go to any browser profile or another device.
func (w *window) startLogin(slug, name string, again bool) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		st, err := w.opts.Client.StartLogin(ctx, slug, name)
		cancel()
		fyne.Do(func() {
			if err != nil {
				w.inform(i18n.T("Sign-in not started"), err.Error())
				return
			}
			w.showLogin(st, again)
		})
	}()
}

func (w *window) showLogin(st *control.LoginStatus, again bool) {
	intro := i18n.T("Open this address in the browser where the right Proton account can sign in, then sign in there. It also works in another browser profile or on another device.")
	if again {
		intro = i18n.T("Sign in again with the same Proton account. Open this address in the browser where that account can sign in.")
	}
	introLbl := widget.NewLabel(intro)
	introLbl.Wrapping = fyne.TextWrapWord
	warn := widget.NewLabel(i18n.T("If Proton offers several accounts, choose the one this book is for: the first account to sign in on this page gets the book."))
	warn.Wrapping = fyne.TextWrapWord

	addr := widget.NewEntry()
	addr.SetText(st.URL)
	addr.Disable()

	progress := widget.NewProgressBarInfinite()
	waiting := widget.NewLabel(i18n.T("Waiting for the sign-in…"))

	var d *dialog.CustomDialog
	done := make(chan struct{})
	var once sync.Once
	finish := func() { once.Do(func() { close(done) }) }

	copyBtn := widget.NewButton(i18n.T("Copy the address"), func() {
		w.app.Clipboard().SetContent(st.URL)
		waiting.SetText(i18n.T("Address copied. Waiting for the sign-in…"))
	})
	openBtn := widget.NewButton(i18n.T("Open in the default browser"), func() {
		if u, err := url.Parse(st.URL); err == nil {
			_ = w.app.OpenURL(u)
		}
	})
	cancelBtn := widget.NewButton(i18n.T("Cancel"), func() {
		finish()
		d.Hide()
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			_ = w.opts.Client.CancelLogin(ctx, st.ID)
		}()
	})

	content := container.NewVBox(introLbl, warn, addr, container.NewHBox(copyBtn, openBtn), progress, waiting)
	d = dialog.NewCustomWithoutButtons(i18n.T("Sign in to Proton"), content, w.win)
	d.SetButtons([]fyne.CanvasObject{cancelBtn})
	d.Resize(fyne.NewSize(560, 0))
	d.Show()

	go func() {
		tick := time.NewTicker(loginEvery)
		defer tick.Stop()
		for {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			cur, err := w.opts.Client.Login(ctx, st.ID)
			cancel()
			if err != nil {
				continue
			}
			switch cur.State {
			case control.LoginWaiting:
				continue
			case control.LoginDone:
				finish()
				fyne.Do(func() {
					d.Hide()
					account := cur.Account
					if account == "" {
						account = i18n.T("(account not given by Proton)")
					}
					w.inform(i18n.T("Signed in"), i18n.N(
						"Signed in to %s.\n%d contact can be read.\nThe book “%s” is ready in Thunderbird within a few seconds.",
						"Signed in to %s.\n%d contacts can be read.\nThe book “%s” is ready in Thunderbird within a few seconds.",
						cur.Contacts, account, cur.Contacts, cur.Name))
					w.forceRefresh()
				})
				return
			case control.LoginFailed:
				finish()
				fyne.Do(func() {
					d.Hide()
					w.inform(i18n.T("Sign-in failed"), cur.Error)
				})
				return
			default:
				finish()
				fyne.Do(func() { d.Hide() })
				return
			}
		}
	}()
}
