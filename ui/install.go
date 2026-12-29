package ui

import (
	"context"
	"errors"
	"net"
	"runtime"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

// InstallState says what is installed for the session.
type InstallState struct {
	// ProgramPath is where the program is installed.
	ProgramPath      string
	ProgramInstalled bool
	// ProgramCurrent is true when the installed program is the one
	// running this window.
	ProgramCurrent bool
	// ProgramVersion is how the installed program words its version.
	ProgramVersion string

	// Service: systemd runs the service; ServiceActive: it runs now.
	Service       bool
	ServiceActive bool
	// Linger: systemd starts the service before the session opens.
	Linger        bool
	LingerKnown   bool
	LingerCommand string

	Autostart bool
	Menu      bool
	Desktop   bool
}

// Installer puts the program in place on the platform.
type Installer interface {
	State() InstallState
	InstallProgram() error
	SetService(on bool) error
	StartService() error
	RestartService() error
	SetAutostart(on bool) error
	SetMenu(on bool) error
	SetDesktop(on bool) error
	// Uninstall stops the service and removes what installation put in
	// place, and with withData the user's data. It returns notes on what
	// did not go as it should without stopping the rest.
	Uninstall(withData bool) ([]string, error)
}

// installTab shows and changes what is installed.
type installTab struct {
	w  *window
	in Installer

	program    *widget.Label
	installBtn *widget.Button
	service    *widget.Check
	linger     *widget.Label
	lingerCmd  *widget.Entry
	lingerCopy *widget.Button
	autostart  *widget.Check
	menu       *widget.Check
	desktop    *widget.Check
	port       *widget.Entry
	portShown  string
	host       string
	language   *widget.Select
	langCodes  []string // language codes, in the order of the list
	inner      *fyne.Container
	scroll     *container.Scroll

	// updating is true while the boxes are set from the state, so that
	// their callbacks do nothing.
	updating bool
}

func newInstallTab(w *window, in Installer) *installTab {
	t := &installTab{w: w, in: in}

	t.program = widget.NewLabel("")
	t.program.Wrapping = fyne.TextWrapWord
	t.installBtn = widget.NewButton(i18n.T("Install this version"), t.installProgram)

	serviceLabel := i18n.T("Run the service in the background, started by systemd")
	menuLabel := i18n.T("Entry in the menu (Internet)")
	if runtime.GOOS == "windows" {
		serviceLabel = i18n.T("Run the service in the background, started when you sign in")
		menuLabel = i18n.T("Entry in the Start menu")
	}
	t.service = widget.NewCheck(serviceLabel, func(on bool) {
		t.change(on, in.SetService)
	})
	t.linger = widget.NewLabel("")
	t.linger.Wrapping = fyne.TextWrapWord
	t.lingerCmd = widget.NewEntry()
	t.lingerCopy = widget.NewButton(i18n.T("Copy"), func() {
		w.app.Clipboard().SetContent(t.lingerCmd.Text)
	})

	t.autostart = widget.NewCheck(i18n.T("Show the icon in the system tray when the session opens"), func(on bool) {
		t.change(on, in.SetAutostart)
	})
	t.menu = widget.NewCheck(menuLabel, func(on bool) {
		t.change(on, in.SetMenu)
	})
	t.desktop = widget.NewCheck(i18n.T("Shortcut on the desktop"), func(on bool) {
		t.change(on, in.SetDesktop)
	})

	t.port = widget.NewEntry()

	// The list names each language in itself, so that anyone finds
	// their own; Auto follows the session.
	names := []string{i18n.T("Automatic (language of the session)")}
	t.langCodes = []string{i18n.Auto}
	for _, l := range i18n.Languages {
		names = append(names, l.Name)
		t.langCodes = append(t.langCodes, l.Code)
	}
	t.language = &widget.Select{Options: names, PlaceHolder: i18n.T("Language"), OnChanged: t.chooseLanguage}
	t.language.ExtendBaseWidget(t.language)
	return t
}

// languageBox gives the list the width of its longest name, so that the
// choice shows whole; Fyne would otherwise size it to its placeholder.
func (t *installTab) languageBox() fyne.CanvasObject {
	var widest float32
	size := theme.TextSize()
	for _, name := range t.language.Options {
		if w := fyne.MeasureText(name, size, fyne.TextStyle{}).Width; w > widest {
			widest = w
		}
	}
	// Room for the padding and the arrow of the list.
	width := widest + 4*theme.Padding() + theme.IconInlineSize() + 16
	return container.NewGridWrap(fyne.NewSize(width, t.language.MinSize().Height), t.language)
}

// setLanguage shows the language of the settings, as the service reports
// it.
func (t *installTab) setLanguage(code string) {
	if code == "" {
		code = i18n.Auto
	}
	for i, c := range t.langCodes {
		if c == code && t.language.SelectedIndex() != i {
			t.updating = true
			t.language.SetSelectedIndex(i)
			t.updating = false
		}
	}
}

// chooseLanguage saves the language, then draws the window again in it.
func (t *installTab) chooseLanguage(string) {
	if t.updating {
		return
	}
	i := t.language.SelectedIndex()
	if i < 0 || i >= len(t.langCodes) {
		return
	}
	code := t.langCodes[i]
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := t.w.opts.Client.SetLanguage(ctx, code)
		fyne.Do(func() {
			if err != nil {
				t.w.inform(i18n.T("Not changed"), err.Error())
				return
			}
			i18n.SetLanguage(code)
			t.w.rebuild()
		})
	}()
}

func (t *installTab) content() fyne.CanvasObject {
	lingerHelp := widget.NewLabel(i18n.T("Linger lets systemd start the service when the computer starts, before you sign in; the service then waits for your keyring. Turning it on needs the administrator password, in a terminal:"))
	lingerHelp.Wrapping = fyne.TextWrapWord
	// Linger belongs to systemd: Windows has nothing like it.
	lingerBox := container.NewVBox(t.linger, lingerHelp, container.NewBorder(nil, nil, nil, t.lingerCopy, t.lingerCmd))
	if runtime.GOOS == "windows" {
		lingerBox.Hide()
	}
	uninstallHelp := widget.NewLabel(i18n.T("Uninstalling stops the service and removes the program, what starts it at sign-in and its shortcuts. Your Proton sessions, the settings and the trash are kept unless you ask: installing again then finds them."))
	uninstallHelp.Wrapping = fyne.TextWrapWord
	portHelp := widget.NewLabel(i18n.T("Each account of this computer needs its own port. The new port applies when the service restarts; Thunderbird's books must then be given the new location."))
	portHelp.Wrapping = fyne.TextWrapWord

	t.inner = container.NewVBox(
		widget.NewLabelWithStyle(i18n.T("Language"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewHBox(widget.NewLabel(i18n.T("Language of the window, the journal and the commands:")), t.languageBox()),
		widget.NewSeparator(),
		widget.NewLabelWithStyle(i18n.T("Program"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		t.program,
		container.NewHBox(t.installBtn),
		widget.NewSeparator(),
		widget.NewLabelWithStyle(i18n.T("Service"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		t.service,
		lingerBox,
		widget.NewSeparator(),
		widget.NewLabelWithStyle(i18n.T("Session and desktop"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		t.autostart,
		t.menu,
		t.desktop,
		widget.NewSeparator(),
		widget.NewLabelWithStyle(i18n.T("Port"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		container.NewHBox(widget.NewLabel(i18n.T("Port of the service:")),
			container.NewGridWrap(fyne.NewSize(90, t.port.MinSize().Height), t.port),
			widget.NewButton(i18n.T("Apply"), t.applyPort)),
		portHelp,
		widget.NewSeparator(),
		widget.NewLabelWithStyle(i18n.T("Uninstall"), fyne.TextAlignLeading, fyne.TextStyle{Bold: true}),
		uninstallHelp,
		container.NewHBox(widget.NewButton(i18n.T("Uninstall…"), t.uninstall)),
	)
	t.scroll = container.NewVScroll(t.inner)
	return t.scroll
}

// reload reads the state; the state is read outside the window's thread,
// since it runs systemctl and loginctl.
func (t *installTab) reload() {
	go func() {
		st := t.in.State()
		fyne.Do(func() { t.show(st) })
	}()
}

func (t *installTab) show(st InstallState) {
	switch {
	case !st.ProgramInstalled:
		t.program.SetText(i18n.T("Not installed yet. Installing copies this program to %s, where the service, the menu and the shortcuts find it.", st.ProgramPath))
	case st.ProgramCurrent:
		t.program.SetText(i18n.T("Installed in %s: the version running this window.", st.ProgramPath))
	default:
		t.program.SetText(i18n.T("Installed in %s, but another version than the one running this window. Install this version to replace it.", st.ProgramPath))
	}
	if st.ProgramInstalled && st.ProgramCurrent {
		t.installBtn.Disable()
	} else {
		t.installBtn.Enable()
	}

	t.updating = true
	t.service.SetChecked(st.Service)
	t.autostart.SetChecked(st.Autostart)
	t.menu.SetChecked(st.Menu)
	t.desktop.SetChecked(st.Desktop)
	t.updating = false
	for _, c := range []*widget.Check{t.service, t.autostart, t.menu, t.desktop} {
		if st.ProgramInstalled || c.Checked {
			c.Enable()
		} else {
			c.Disable()
		}
	}

	switch {
	case !st.LingerKnown:
		t.linger.SetText(i18n.T("Whether the service starts before you sign in (linger) cannot be read."))
	case st.Linger:
		t.linger.SetText(i18n.T("Linger is on: the service starts with the computer and waits for your keyring."))
	default:
		t.linger.SetText(i18n.T("Linger is off: the service starts when you sign in."))
	}
	t.lingerCmd.SetText(st.LingerCommand)
	if st.Linger {
		t.lingerCmd.Disable()
		t.lingerCopy.Disable()
	} else {
		t.lingerCmd.Enable()
		t.lingerCopy.Enable()
	}

	// A wrapped label that grows by a line does not make room for it on
	// its own: the tab is laid out again, or the next row covers the new
	// line.
	if t.inner != nil {
		t.inner.Refresh()
		t.scroll.Refresh()
	}
}

// setListen follows the address of the service from its status.
func (t *installTab) setListen(listen string) {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return
	}
	t.host = host
	if t.port.Text == "" || t.port.Text == t.portShown {
		t.port.SetText(port)
	}
	t.portShown = port
}

// change applies a box, then reads the state again, so that a refused
// change shows as it really is.
func (t *installTab) change(on bool, set func(bool) error) {
	if t.updating {
		return
	}
	go func() {
		err := set(on)
		st := t.in.State()
		fyne.Do(func() {
			if err != nil {
				t.w.inform(i18n.T("Not changed"), err.Error())
			}
			t.show(st)
			t.w.forceRefresh()
			t.w.readInstalled()
		})
	}()
}

// installAndSetUp installs the program running this window. On a first
// installation it also turns on what a new user expects: the service
// under systemd, the icon at login and the menu entry. The desktop
// shortcut stays off; each can be changed afterwards in Settings.
func installAndSetUp(in Installer) error {
	first := !in.State().ProgramInstalled
	if err := in.InstallProgram(); err != nil {
		return err
	}
	if !first {
		return nil
	}
	for _, turnOn := range []func(bool) error{in.SetService, in.SetAutostart, in.SetMenu} {
		if err := turnOn(true); err != nil {
			return err
		}
	}
	return nil
}

func (t *installTab) installProgram() {
	t.installBtn.Disable()
	go func() {
		err := installAndSetUp(t.in)
		st := t.in.State()
		fyne.Do(func() {
			t.show(st)
			t.w.readInstalled()
			if err != nil {
				t.w.inform(i18n.T("Not installed"), err.Error())
				return
			}
			msg := i18n.T("The program is installed in %s.", st.ProgramPath)
			if st.ServiceActive {
				msg += "\n" + i18n.T("The service was restarted with it.")
			}
			t.w.inform(i18n.T("Installed"), msg)
		})
	}()
}

func (t *installTab) applyPort() {
	port, err := strconv.Atoi(strings.TrimSpace(t.port.Text))
	if err != nil || port < 1024 || port > 65535 {
		t.w.inform(i18n.T("Not changed"), errors.New(i18n.T("%q is not a port between 1024 and 65535", t.port.Text)).Error())
		return
	}
	host := t.host
	if host == "" {
		host = "127.0.0.1"
	}
	addr := net.JoinHostPort(host, strconv.Itoa(port))
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		err := t.w.opts.Client.SetListen(ctx, addr)
		st := t.in.State()
		fyne.Do(func() {
			if err != nil {
				t.w.inform(i18n.T("Not changed"), err.Error())
				return
			}
			if !st.ServiceActive {
				t.w.inform(i18n.T("Port changed"), i18n.T("The service uses %s from its next start.", addr))
				return
			}
			l := widget.NewLabel(i18n.T("The service uses %s from its next start. Restart it now? Thunderbird's books must then be given the new location.", addr))
			l.Wrapping = fyne.TextWrapWord
			d := dialog.NewCustomConfirm(i18n.T("Port changed"), i18n.T("Restart"), i18n.T("Later"), l, func(ok bool) {
				if !ok {
					return
				}
				go func() {
					err := t.in.RestartService()
					fyne.Do(func() {
						if err != nil {
							t.w.inform(i18n.T("Not restarted"), err.Error())
						}
						t.w.forceRefresh()
					})
				}()
			}, t.w.win)
			d.Resize(fyne.NewSize(480, 0))
			d.Show()
		})
	}()
}

// uninstall asks what to remove, and whether to remove the user's data
// too, which a second question confirms.
func (t *installTab) uninstall() {
	text := widget.NewLabel(i18n.T("Uninstalling stops the service and removes the program, what starts it at sign-in and its shortcuts. Your Proton sessions, the settings and the trash are kept unless you ask: installing again then finds them."))
	text.Wrapping = fyne.TextWrapWord
	data := widget.NewCheck(i18n.T("Also remove my data: Proton sessions, settings, index and trash"), nil)
	d := dialog.NewCustomConfirm(i18n.T("Uninstall"), i18n.T("Uninstall"), i18n.T("Cancel"), container.NewVBox(text, data), func(ok bool) {
		switch {
		case !ok:
		case data.Checked:
			t.confirmDataRemoval()
		default:
			t.runUninstall(false)
		}
	}, t.w.win)
	d.Resize(fyne.NewSize(520, 0))
	d.Show()
}

// confirmDataRemoval says exactly what is lost before removing the data.
func (t *installTab) confirmDataRemoval() {
	l := widget.NewLabel(i18n.T("This signs every book out at Proton and removes, on this computer, the program's settings, the index and the trash: the copies of deleted contacts kept in the trash are lost. The contacts themselves stay at Proton, untouched."))
	l.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm(i18n.T("Remove your data?"), i18n.T("Remove my data and uninstall"), i18n.T("Cancel"), l, func(ok bool) {
		if ok {
			t.runUninstall(true)
		}
	}, t.w.win)
	d.Resize(fyne.NewSize(520, 0))
	d.Show()
}

// runUninstall uninstalls, then closes the program, which is gone.
func (t *installTab) runUninstall(withData bool) {
	go func() {
		notes, err := t.in.Uninstall(withData)
		fyne.Do(func() {
			if err != nil {
				t.w.inform(i18n.T("Not uninstalled"), err.Error())
				t.reload()
				return
			}
			msg := i18n.T("The program is uninstalled. It closes when you close this message.")
			if len(notes) > 0 {
				msg += "\n\n" + strings.Join(notes, "\n")
			}
			l := widget.NewLabel(msg)
			l.Wrapping = fyne.TextWrapWord
			d := dialog.NewCustom(i18n.T("Uninstalled"), i18n.T("Close"), l, t.w.win)
			d.SetOnClosed(t.w.app.Quit)
			d.Resize(fyne.NewSize(460, 0))
			d.Show()
		})
	}()
}
