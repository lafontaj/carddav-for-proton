package ui

import (
	"context"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"github.com/lafontaj/carddav-for-proton/control"
	"github.com/lafontaj/carddav-for-proton/i18n"
)

// thunderbirdTab gives what to enter in Thunderbird. The password is
// never shown: it can only be copied.
type thunderbirdTab struct {
	w        *window
	user     *widget.Label
	location *widget.Label
	settings *control.Thunderbird
}

func newThunderbirdTab(w *window) *thunderbirdTab {
	return &thunderbirdTab{w: w, user: widget.NewLabel("…"), location: widget.NewLabel("…")}
}

func (t *thunderbirdTab) content() fyne.CanvasObject {
	steps := widget.NewLabel(i18n.T("To add the books in Thunderbird: in the address book, create a new address book and choose Add Remote Address Book. " +
		"Enter the user name below, and the location in the URL/Hostname field, then the password when Thunderbird asks for it. " +
		"Thunderbird then offers the books of this service: tick those to add."))
	steps.Wrapping = fyne.TextWrapWord

	copyText := func(get func(*control.Thunderbird) string, done string) *widget.Button {
		return widget.NewButton(i18n.T("Copy"), func() {
			if t.settings == nil {
				return
			}
			t.w.app.Clipboard().SetContent(get(t.settings))
			t.w.inform(i18n.T("Copied"), done)
		})
	}

	form := container.New(layout.NewFormLayout(),
		widget.NewLabel(i18n.T("User name:")), container.NewBorder(nil, nil, nil,
			copyText(func(s *control.Thunderbird) string { return s.User }, i18n.T("The user name is in the clipboard.")), t.user),
		widget.NewLabel(i18n.T("Location:")), container.NewBorder(nil, nil, nil,
			copyText(func(s *control.Thunderbird) string { return s.Location }, i18n.T("The location is in the clipboard.")), t.location),
		widget.NewLabel(i18n.T("Password:")), container.NewBorder(nil, nil, nil,
			copyText(func(s *control.Thunderbird) string { return s.Password }, i18n.T("The password is in the clipboard. Paste it in Thunderbird, then copy something else so that it does not stay there.")),
			widget.NewLabel(i18n.T("(never shown; copy it)"))),
	)

	change := widget.NewButton(i18n.T("Change the password…"), t.confirmChange)
	note := widget.NewLabel(i18n.T("The password only protects your books from the other accounts of this computer; it is not your Proton password."))
	note.Wrapping = fyne.TextWrapWord

	return container.NewVScroll(container.NewVBox(steps, widget.NewSeparator(), form, widget.NewSeparator(), note, container.NewHBox(change)))
}

// reload reads the settings from the service.
func (t *thunderbirdTab) reload() {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		s, err := t.w.opts.Client.Thunderbird(ctx)
		fyne.Do(func() {
			if err != nil {
				t.settings = nil
				t.user.SetText("…")
				t.location.SetText("…")
				return
			}
			t.settings = s
			t.user.SetText(s.User)
			t.location.SetText(s.Location)
		})
	}()
}

func (t *thunderbirdTab) confirmChange() {
	l := widget.NewLabel(i18n.T("Replace the password Thunderbird uses?\n\n" +
		"The service checks the new password at once. Thunderbird does not ask for it: it stops synchronising the books without saying so, " +
		"until its saved password is replaced by hand.\n\n" +
		"Your Proton password and sessions are not affected."))
	l.Wrapping = fyne.TextWrapWord
	d := dialog.NewCustomConfirm(i18n.T("Change the password"), i18n.T("Change"), i18n.T("Cancel"), l, func(ok bool) {
		if !ok {
			return
		}
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			err := t.w.opts.Client.ChangePassword(ctx)
			fyne.Do(func() {
				if err != nil {
					t.w.inform(i18n.T("Password not changed"), err.Error())
					return
				}
				t.reload()
				// The text is written in the call, where the extraction of
				// the strings to translate can find it.
				entry := "http://127.0.0.1"
				if t.settings != nil {
					entry = strings.TrimSuffix(t.settings.Location, "/")
				}
				t.w.inform(i18n.T("Password changed"), i18n.T("Thunderbird does not ask for the new password. To give it:\n"+
					"1. copy it with the Copy button of the Password line;\n"+
					"2. in Thunderbird, open Settings, then Privacy & Security, then Saved Passwords;\n"+
					"3. find the entry %s (carddav-for-proton), user name carddav;\n"+
					"4. click in its password field, erase it and paste the new one.\n"+
					"The books of this service share this entry.", entry))
			})
		}()
	}, t.w.win)
	d.Resize(fyne.NewSize(480, 0))
	d.Show()
}
