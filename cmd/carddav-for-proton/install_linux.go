package main

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strings"

	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/ui"
)

// What installation writes, all in the user's own folders:
//
//	~/.local/bin/carddav-for-proton                              the program
//	~/.config/systemd/user/carddav-for-proton.service            the service
//	~/.config/autostart/carddav-for-proton.desktop               the tray icon at login
//	~/.local/share/applications/carddav-for-proton.desktop       the menu entry
//	~/.local/share/icons/hicolor/256x256/apps/carddav-for-proton.png
//	<Desktop folder>/carddav-for-proton.desktop                  the shortcut

const (
	unitName    = "carddav-for-proton.service"
	desktopName = "carddav-for-proton.desktop"
	iconName    = "carddav-for-proton"
)

// installer puts the program in place for the session. run executes a
// command and returns its output; tests replace it.
type installer struct {
	home, configHome, dataHome string
	desktopDir                 string
	userName                   string
	self                       string
	icon                       []byte
	run                        func(name string, args ...string) (string, error)
}

func runCommand(name string, args ...string) (string, error) {
	out, err := exec.Command(name, args...).CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// newInstaller locates the folders of the XDG conventions.
func newInstaller() (*installer, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	configHome, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	data, err := dataHome()
	if err != nil {
		return nil, err
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	name := os.Getenv("USER")
	if u, err := user.Current(); err == nil {
		name = u.Username
	}

	in := &installer{home: home, configHome: configHome, dataHome: data, userName: name,
		self: self, icon: ui.IconPNG(), run: runCommand}
	in.desktopDir = filepath.Join(home, "Desktop")
	if out, err := in.run("xdg-user-dir", "DESKTOP"); err == nil && out != "" && out != home {
		in.desktopDir = out
	}
	return in, nil
}

func (in *installer) programPath() string {
	return filepath.Join(in.home, ".local", "bin", "carddav-for-proton")
}
func (in *installer) unitPath() string {
	return filepath.Join(in.configHome, "systemd", "user", unitName)
}
func (in *installer) autostartPath() string {
	return filepath.Join(in.configHome, "autostart", desktopName)
}
func (in *installer) menuPath() string {
	return filepath.Join(in.dataHome, "applications", desktopName)
}
func (in *installer) iconPath() string {
	return filepath.Join(in.dataHome, "icons", "hicolor", "256x256", "apps", iconName+".png")
}
func (in *installer) shortcutPath() string {
	return filepath.Join(in.desktopDir, desktopName)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func fileHash(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return nil, err
	}
	return h.Sum(nil), nil
}

// State tells what is installed.
func (in *installer) State() ui.InstallState {
	st := ui.InstallState{
		ProgramPath:   in.programPath(),
		Service:       exists(in.unitPath()),
		Autostart:     exists(in.autostartPath()),
		Menu:          exists(in.menuPath()),
		Desktop:       exists(in.shortcutPath()),
		LingerCommand: "sudo loginctl enable-linger " + in.userName,
	}
	if exists(in.programPath()) {
		st.ProgramInstalled = true
		a, errA := fileHash(in.programPath())
		b, errB := fileHash(in.self)
		st.ProgramCurrent = errA == nil && errB == nil && bytes.Equal(a, b)
		// The installed program words its own version.
		if out, err := in.run(in.programPath(), "version"); err == nil {
			st.ProgramVersion = out
		}
	}
	if st.Service {
		out, _ := in.run("systemctl", "--user", "is-active", unitName)
		st.ServiceActive = out == "active"
	}
	if out, err := in.run("loginctl", "show-user", in.userName, "-p", "Linger", "--value"); err == nil {
		st.LingerKnown = true
		st.Linger = out == "yes"
	}
	return st
}

// writeFile writes atomically: a temporary file in the same folder, then
// a rename. Renaming over a program that runs is allowed, where writing
// into it is not.
func writeFile(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// InstallProgram copies the running program into ~/.local/bin, then
// restarts the service if systemd runs it.
func (in *installer) InstallProgram() error {
	if in.self == in.programPath() {
		return nil
	}
	data, err := os.ReadFile(in.self)
	if err != nil {
		return err
	}
	if err := writeFile(in.programPath(), data, 0o755); err != nil {
		return err
	}
	// The launchers show the icon copied when they were made: bring it
	// up to date with this version.
	if exists(in.autostartPath()) || exists(in.menuPath()) || exists(in.shortcutPath()) {
		if err := in.installIcon(); err != nil {
			return err
		}
	}
	if exists(in.unitPath()) {
		if out, _ := in.run("systemctl", "--user", "is-active", unitName); out == "active" {
			return in.RestartService()
		}
	}
	return nil
}

func (in *installer) requireProgram() error {
	if !exists(in.programPath()) {
		return errors.New(i18n.T("install the program first"))
	}
	return nil
}

func (in *installer) systemctl(args ...string) error {
	out, err := in.run("systemctl", append([]string{"--user"}, args...)...)
	if err != nil {
		return fmt.Errorf("systemctl --user %s: %v: %s", strings.Join(args, " "), err, out)
	}
	return nil
}

func (in *installer) unitText() string {
	return "[Unit]\n" +
		"Description=Proton contacts for Thunderbird (CardDAV service)\n" +
		"\n" +
		"[Service]\n" +
		"ExecStart=%h/.local/bin/carddav-for-proton serve\n" +
		"Restart=on-failure\n" +
		"RestartSec=10\n" +
		"\n" +
		"[Install]\n" +
		"WantedBy=default.target\n"
}

// SetService runs the service with systemd, from the opening of the
// session (or from the start of the machine, with linger), or stops it.
func (in *installer) SetService(on bool) error {
	if !on {
		if exists(in.unitPath()) {
			if err := in.systemctl("disable", "--now", unitName); err != nil {
				return err
			}
		}
		if err := removeFile(in.unitPath()); err != nil {
			return err
		}
		return in.systemctl("daemon-reload")
	}
	if err := in.requireProgram(); err != nil {
		return err
	}
	if err := writeFile(in.unitPath(), []byte(in.unitText()), 0o644); err != nil {
		return err
	}
	if err := in.systemctl("daemon-reload"); err != nil {
		return err
	}
	return in.systemctl("enable", "--now", unitName)
}

// StartService starts the service under systemd.
func (in *installer) StartService() error {
	if !exists(in.unitPath()) {
		return errors.New(i18n.T("the service is not installed: tick it in the Settings tab"))
	}
	return in.systemctl("start", unitName)
}

// RestartService restarts the service under systemd.
func (in *installer) RestartService() error {
	if !exists(in.unitPath()) {
		return errors.New(i18n.T("the service is not installed: tick it in the Settings tab"))
	}
	return in.systemctl("restart", unitName)
}

// desktopEntry is the launcher of the window; tray adds --tray.
func (in *installer) desktopEntry(tray bool, icon string) string {
	exec := in.programPath()
	extra := ""
	if tray {
		exec += " --tray"
		extra = "X-GNOME-Autostart-enabled=true\nNoDisplay=true\n"
	}
	return "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=" + i18n.T("Proton contacts for Thunderbird") + "\n" +
		"Comment=" + i18n.T("Proton contacts in Thunderbird, through a local CardDAV service") + "\n" +
		"Exec=" + exec + "\n" +
		"Icon=" + icon + "\n" +
		"Terminal=false\n" +
		"Categories=Network;ContactManagement;\n" +
		extra
}

func (in *installer) installIcon() error {
	return writeFile(in.iconPath(), in.icon, 0o644)
}

// SetAutostart puts the tray icon at the opening of the session.
func (in *installer) SetAutostart(on bool) error {
	if !on {
		return removeFile(in.autostartPath())
	}
	if err := in.requireProgram(); err != nil {
		return err
	}
	if err := in.installIcon(); err != nil {
		return err
	}
	return writeFile(in.autostartPath(), []byte(in.desktopEntry(true, in.iconPath())), 0o644)
}

// SetMenu adds the entry to the menu, in the Internet category.
func (in *installer) SetMenu(on bool) error {
	if !on {
		return removeFile(in.menuPath())
	}
	if err := in.requireProgram(); err != nil {
		return err
	}
	if err := in.installIcon(); err != nil {
		return err
	}
	return writeFile(in.menuPath(), []byte(in.desktopEntry(false, iconName)), 0o644)
}

// SetDesktop puts a shortcut on the desktop. File managers run a
// launcher only once it is executable and, for some, marked trusted.
func (in *installer) SetDesktop(on bool) error {
	if !on {
		return removeFile(in.shortcutPath())
	}
	if err := in.requireProgram(); err != nil {
		return err
	}
	if err := in.installIcon(); err != nil {
		return err
	}
	if err := writeFile(in.shortcutPath(), []byte(in.desktopEntry(false, in.iconPath())), 0o755); err != nil {
		return err
	}
	// Not every desktop knows this mark; a refusal changes nothing.
	_, _ = in.run("gio", "set", in.shortcutPath(), "metadata::trusted", "true")
	return nil
}

// Uninstall stops the service and removes what installation put in
// place: the service, the icon at login, the menu entry, the shortcut,
// the icon and the program; with withData, the user's data too. Linger,
// a setting of the account, is left as it is.
func (in *installer) Uninstall(withData bool) ([]string, error) {
	for _, off := range []func(bool) error{in.SetService, in.SetAutostart, in.SetMenu, in.SetDesktop} {
		if err := off(false); err != nil {
			return nil, err
		}
	}
	var notes []string
	if withData {
		n, err := removeData()
		notes = n
		if err != nil {
			return notes, err
		}
	}
	if err := removeFile(in.iconPath()); err != nil {
		return notes, err
	}
	return notes, removeFile(in.programPath())
}
