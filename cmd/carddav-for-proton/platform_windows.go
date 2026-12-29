package main

import (
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/lafontaj/carddav-for-proton/i18n"
	"github.com/lafontaj/carddav-for-proton/version"
)

// What is proper to Windows. Everything the program keeps, apart from
// its settings, is in the user's local application folder, which only
// this account and the administrators can open:
//
//	%LOCALAPPDATA%\carddav-for-proton\cache\         the index
//	%LOCALAPPDATA%\carddav-for-proton\trash\         the copies of deleted contacts
//	%LOCALAPPDATA%\carddav-for-proton\control.sock   the socket of the service
//	%LOCALAPPDATA%\carddav-for-proton\window.sock    the socket of the window
//
// The program comes as two files, built from the same code:
// carddav-for-proton.exe for the commands and the service, a console
// program, the name the program's messages give; and
// carddav-for-proton-window.exe for the window and the tray icon, which
// opens no console.

// cliName is the file of the program built for the commands.
const cliName = "carddav-for-proton.exe"

// localHome returns %LOCALAPPDATA%\carddav-for-proton.
func localHome() (string, error) {
	dir := os.Getenv("LOCALAPPDATA")
	if dir == "" {
		return "", errors.New("LOCALAPPDATA is not set")
	}
	return filepath.Join(dir, "carddav-for-proton"), nil
}

// appFolders returns the folders of the index and of the trash.
func appFolders() (index, trash string, err error) {
	home, err := localHome()
	if err != nil {
		return "", "", err
	}
	return filepath.Join(home, "cache"), filepath.Join(home, "trash"), nil
}

// controlSocketPath is where the running service listens for the window.
// Windows 10 and 11 know Unix sockets; the file lives in the user's own
// folder. Without that folder, the user's temporary folder is used,
// which is the user's own too.
func controlSocketPath() string {
	home, err := localHome()
	if err != nil {
		home = filepath.Join(os.TempDir(), "carddav-for-proton")
	}
	return filepath.Join(home, "control.sock")
}

// uiSocketPath is where a running window listens, so that a second
// launch of the program shows it instead of opening another.
func uiSocketPath() string {
	return filepath.Join(filepath.Dir(controlSocketPath()), "window.sock")
}

// listenControl opens the socket. Windows has no Unix permission bits to
// check: the folder is protected by the rights of the user's profile. A
// socket left by a service that stopped abruptly is replaced; a socket
// that answers means a service is already running, and nothing is
// touched.
func listenControl(path string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(path); err == nil {
		if c, err := net.DialTimeout("unix", path, time.Second); err == nil {
			c.Close()
			return nil, errors.New(i18n.T("a service is already running for this account"))
		}
		if err := os.Remove(path); err != nil {
			return nil, err
		}
	}
	return net.Listen("unix", path)
}

// openBrowser opens an address in the user's browser; a failure is left
// to the user, who is shown the address.
func openBrowser(url string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// startCommand is the command that starts the service, shown when it
// does not run: the program of the commands, next to this one, which
// keeps the service in its console.
func startCommand(self string) string {
	return `"` + filepath.Join(programDir(self), cliName) + `" serve`
}

// serviceVersion is how the service words its version when the console
// program next to the window runs it, as when started by hand in a
// terminal; installed, the service runs the window's own file.
func serviceVersion(self string) string {
	return version.Describe(version.ReadBuild(), version.FileFingerprint(filepath.Join(programDir(self), cliName)))
}

// dataFolders are the folders the program keeps for the user, removed
// with the user's data: the settings in %APPDATA%, and the index, the
// trash and the sockets in %LOCALAPPDATA%.
func dataFolders() ([]string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	home, err := localHome()
	if err != nil {
		return nil, err
	}
	return []string{filepath.Join(config, "carddav-for-proton"), home}, nil
}
