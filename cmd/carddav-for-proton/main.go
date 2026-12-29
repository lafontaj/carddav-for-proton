// Command carddav-for-proton serves the contacts of Proton accounts to
// Thunderbird, or any CardDAV client, on this machine only.
//
// Usage:
//
//	carddav-for-proton [--tray]
//	carddav-for-proton login <book> ["Display name"]
//	carddav-for-proton serve
//	carddav-for-proton status
//	carddav-for-proton info
//	carddav-for-proton write <book> on|off
//	carddav-for-proton trash list|remove|empty|keep ...
//	carddav-for-proton password change
//	carddav-for-proton version
//	carddav-for-proton logout <book>
//
// Without arguments, it opens the window, which drives the running
// service; with --tray, it only puts its icon in the system tray, as at
// the opening of the session. The program runs once: launched again, it
// shows the window already running. login signs in through Proton's web page and keeps the session in the
// desktop keyring; serve runs the service; status asks the running
// service, through its control socket, what it serves; info prints what
// Thunderbird
// needs; write lets Thunderbird change the contacts of a book, or stops
// it; logout closes the session at Proton and forgets it.
//
// Books are read-only until writing is turned on. A contact deleted in a
// writable book is first copied to a trash folder, from which it can be
// restored by importing the copy.
//
// The operations themselves live in the engine package; this program
// supplies what is proper to a Linux desktop (see platform.go) and turns
// the command line into calls. Every text meant for the user goes through
// i18n.T or i18n.N, so that it can be translated later.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/lafontaj/carddav-for-proton/control"
	"github.com/lafontaj/carddav-for-proton/engine"
	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/ui"
	"github.com/lafontaj/carddav-for-proton/version"
)

func usage() {
	fmt.Fprint(os.Stderr, i18n.T(`usage:
  carddav-for-proton                                  open the window
  carddav-for-proton --tray                           only show the icon in the system tray
  carddav-for-proton login <book> ["Display name"]   sign in through the browser
  carddav-for-proton serve                            run the service
  carddav-for-proton status                           ask the running service what it serves
  carddav-for-proton info                             show the Thunderbird settings
  carddav-for-proton write <book> on|off              let Thunderbird change contacts, or not
  carddav-for-proton trash list <book>                show the copies of deleted contacts
  carddav-for-proton trash remove <book> <n>...       remove the copies numbered n
  carddav-for-proton trash empty <book> [days]        remove every copy, or those older than days
  carddav-for-proton trash keep <days>                remove copies after days (0: never)
  carddav-for-proton password change                  replace the password Thunderbird uses
  carddav-for-proton logout <book>                    sign out and forget the book
  carddav-for-proton uninstall [--data]               remove the program; with --data, your data too
  carddav-for-proton version                          show the version of this program
`))
	os.Exit(2)
}

func main() {
	// Speak the language of the settings from the first word.
	if e, err := newEngine(); err == nil {
		if cfg, err := e.Config(); err == nil {
			i18n.SetLanguage(cfg.Language)
		} else {
			i18n.SetLanguage(i18n.Auto)
		}
	} else {
		i18n.SetLanguage(i18n.Auto)
	}

	if len(os.Args) < 2 || (len(os.Args) == 2 && os.Args[1] == "--tray") {
		cmdWindow(len(os.Args) == 2)
		return
	}

	e, err := newEngine()
	if err != nil {
		log.Fatal(i18n.T("cannot locate the settings: %v", err))
	}

	args := os.Args[2:]
	switch os.Args[1] {
	case "login":
		if len(args) < 1 || len(args) > 2 {
			usage()
		}
		name := ""
		if len(args) == 2 {
			name = args[1]
		}
		err = cmdLogin(e, args[0], name)
	case "serve":
		if len(args) != 0 {
			usage()
		}
		err = cmdServe(e)
	case "status":
		if len(args) != 0 {
			usage()
		}
		err = cmdStatus()
	case "info":
		if len(args) != 0 {
			usage()
		}
		err = cmdInfo(e, true)
	case "write":
		if len(args) != 2 || (args[1] != "on" && args[1] != "off") {
			usage()
		}
		err = cmdWrite(e, args[0], args[1] == "on")
	case "trash":
		err = cmdTrash(e, args)
	case "password":
		if len(args) != 1 || args[0] != "change" {
			usage()
		}
		err = cmdPasswordChange(e)
	case "logout":
		if len(args) != 1 {
			usage()
		}
		err = cmdLogout(e, args[0])
	case "uninstall":
		err = cmdUninstall(args)
	case "version":
		if len(args) != 0 {
			usage()
		}
		fmt.Println(version.String())
	default:
		usage()
	}

	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("error: %v", err))
		os.Exit(1)
	}
}

// cmdLogin signs in through the browser, then prints what Thunderbird
// needs.
func cmdLogin(e *engine.Engine, slug, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()

	login, err := e.BeginLogin(ctx, slug, name)
	if err != nil {
		return err
	}

	fmt.Println(i18n.T("Sign in on Proton's page in your browser. Keep this terminal open."))
	fmt.Println(i18n.T("If the browser did not open, open this address (it also works from another device):"))
	fmt.Println()
	fmt.Println(login.URL)
	fmt.Println()
	openBrowser(login.URL)

	res, err := login.Finish(ctx)
	if err != nil {
		return err
	}

	if res.Account != "" {
		fmt.Println(i18n.N("Signed in to %s. %d contact can be read.", "Signed in to %s. %d contacts can be read.",
			res.Contacts, res.Account, res.Contacts))
	} else {
		fmt.Println(i18n.N("Signed in. %d contact can be read.", "Signed in. %d contacts can be read.",
			res.Contacts, res.Contacts))
	}
	fmt.Println(i18n.T("Book %q (%s) added.", res.Slug, res.Name))
	fmt.Println()
	return cmdInfo(e, false)
}

// cmdInfo prints what Thunderbird needs; the password only when asked.
func cmdInfo(e *engine.Engine, showPassword bool) error {
	cfg, err := e.Config()
	if err != nil {
		return err
	}
	if len(cfg.Books) == 0 {
		fmt.Println(i18n.T("No book yet. Add one with: carddav-for-proton login <book>"))
		return nil
	}

	password, err := e.LocalPassword()
	if err != nil {
		return err
	}

	fmt.Println(i18n.T("Thunderbird settings (new address book > Add Remote Address Book):"))
	fmt.Println(i18n.T("  User name: %s", engine.LocalUser))
	fmt.Println(i18n.T("  Location:  http://%s/", cfg.Listen))
	if showPassword {
		fmt.Println(i18n.T("  Password:  %s", password))
	} else {
		fmt.Println(i18n.T("  Password:  shown by: carddav-for-proton info"))
	}
	fmt.Println(i18n.T("Books:"))
	for _, b := range cfg.Books {
		state := i18n.T("read-only")
		if b.Writable {
			state = i18n.T("writable")
		}
		fmt.Printf("  %-12s %-24s %-10s %s\n", b.Slug, b.Name, state, b.Account)
	}
	fmt.Println(i18n.T("Settings file: %s", e.ConfigPath))
	return nil
}

// cmdPasswordChange replaces the password Thunderbird uses.
func cmdPasswordChange(e *engine.Engine) error {
	if err := e.ChangeLocalPassword(); err != nil {
		return err
	}
	fmt.Println(i18n.T("The password is changed. A running service checks the new one within a few seconds."))
	listen := engine.DefaultListen
	if cfg, err := e.Config(); err == nil {
		listen = cfg.Listen
	}
	fmt.Println(i18n.T("Thunderbird does not ask for it: in Thunderbird's Settings, Privacy & Security, Saved Passwords, replace the password of the entry http://%s (carddav-for-proton), user name carddav. See the new one with: carddav-for-proton info", listen))
	return nil
}

// cmdWrite turns writing on or off for a book.
func cmdWrite(e *engine.Engine, slug string, on bool) error {
	if err := e.SetWritable(slug, on); err != nil {
		return err
	}
	if on {
		fmt.Println(i18n.T("Book %q is now writable: Thunderbird can create, change and delete its contacts. A deleted contact is first copied to the trash.", slug))
	} else {
		fmt.Println(i18n.T("Book %q is now read-only.", slug))
	}
	fmt.Println(i18n.T("A running service applies the change within a few seconds."))
	return nil
}

// cmdLogout closes the session at Proton, forgets it and drops the book.
func cmdLogout(e *engine.Engine, slug string) error {
	res, err := e.Logout(context.Background(), slug)
	if err != nil {
		return err
	}

	switch {
	case !res.HadSession:
		fmt.Println(i18n.T("No stored session for this book."))
	case res.ProtonErr != nil:
		fmt.Fprintln(os.Stderr, i18n.T("warning: Proton did not confirm the sign-out (%v); the session will expire on its own.", res.ProtonErr))
	default:
		fmt.Println(i18n.T("Session closed at Proton."))
	}
	if res.IndexErr != nil {
		fmt.Fprintln(os.Stderr, i18n.T("warning: the index cache of this book was not removed: %v", res.IndexErr))
	}

	fmt.Println(i18n.T("Book %q removed.", slug))
	return nil
}

// cmdServe runs the service until it is interrupted, logging its notes
// on the standard error with the time, and answering the window on the
// control socket.
func cmdServe(e *engine.Engine) error {
	ln, err := listenControl(controlSocketPath())
	if err != nil {
		return wrap(err, "control socket")
	}

	logs := control.NewLogBuffer(500)
	e.Logf = func(format string, args ...any) {
		log.Printf(format, args...)
		logs.Printf(format, args...)
	}

	signals, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// The window may stop the service too, where no system does.
	ctx, cancel := context.WithCancel(signals)
	defer cancel()

	srv := control.NewServer(e, logs)
	srv.OnStop(cancel)
	ctl := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = ctl.Serve(ln) }()
	defer ctl.Close()

	err = e.Serve(ctx)
	if errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// cmdWindow opens the window, or only the tray icon. When the program
// already runs, it asks it to show its window, and stops.
func cmdWindow(trayOnly bool) {
	path := uiSocketPath()
	if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
		if !trayOnly {
			_, _ = c.Write([]byte("show\n"))
		}
		c.Close()
		return
	}

	// Where the window cannot draw, another start of the program takes
	// over, or the user has been told why it does not open.
	if !prepareGraphics() {
		return
	}

	ln, err := listenControl(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, i18n.T("error: %v", err))
		os.Exit(1)
	}
	defer ln.Close()

	show := make(chan struct{}, 1)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			line, _ := bufio.NewReader(io.LimitReader(c, 64)).ReadString('\n')
			c.Close()
			if strings.TrimSpace(line) == "show" {
				select {
				case show <- struct{}{}:
				default:
				}
			}
		}
	}()

	self, err := os.Executable()
	if err != nil {
		self = "carddav-for-proton"
	}
	opts := ui.Options{
		Client:         control.NewClient(control.UnixDialer(controlSocketPath())),
		StartCommand:   startCommand(self),
		ServiceVersion: serviceVersion(self),
		TrayOnly:       trayOnly,
		Show:           show,
	}
	if in, err := newInstaller(); err == nil {
		opts.Installer = in
	}
	ui.Run(opts)
}

// cmdStatus asks the running service, through the control socket, what
// it serves.
func cmdStatus() error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	c := control.NewClient(control.UnixDialer(controlSocketPath()))
	st, err := c.Status(ctx)
	if errors.Is(err, control.ErrNotRunning) {
		fmt.Println(i18n.T("The service is not running."))
		return nil
	}
	if err != nil {
		return err
	}

	fmt.Println(i18n.T("The service is running (%s), on http://%s/.", st.Version, st.Listen))
	if len(st.Books) == 0 {
		fmt.Println(i18n.T("No book yet."))
	}
	for _, b := range st.Books {
		access := i18n.T("read-only")
		if b.Writable {
			access = i18n.T("writable")
		}
		fmt.Printf("  %-12s %-24s %-10s %s\n", b.Slug, b.Name, access, b.Account)
		switch b.State {
		case engine.BookReady:
			fmt.Println("      " + i18n.N("served, %d contact", "served, %d contacts", b.Contacts, b.Contacts))
		case engine.BookPreparing:
			fmt.Println("      " + i18n.T("preparing: loading the contacts"))
		case engine.BookFailed:
			fmt.Println("      " + i18n.T("not served: %s", b.Error))
		default:
			fmt.Println("      " + i18n.T("waiting for the service"))
		}
	}
	if st.TrashDays > 0 {
		fmt.Println(i18n.N("Copies of deleted contacts are removed after %d day.", "Copies of deleted contacts are removed after %d days.", st.TrashDays, st.TrashDays))
	} else {
		fmt.Println(i18n.T("Copies of deleted contacts are kept until you remove them."))
	}
	return nil
}

// wrap adds a translated explanation in front of an error.
func wrap(err error, msgid string, args ...any) error {
	return fmt.Errorf("%s: %w", i18n.T(msgid, args...), err)
}
