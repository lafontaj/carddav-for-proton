package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

// What is proper to Linux: the folders of the XDG conventions, the
// socket of the service in the session's own folder, xdg-open for the
// browser.

// appFolders returns the folders of the index and of the trash:
// ~/.cache/carddav-for-proton and ~/.local/share/carddav-for-proton/trash.
func appFolders() (index, trash string, err error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", "", err
	}
	data, err := dataHome()
	if err != nil {
		return "", "", err
	}
	return filepath.Join(cache, "carddav-for-proton"), filepath.Join(data, "carddav-for-proton", "trash"), nil
}

// openBrowser opens an address in the user's browser; a failure is left
// to the user, who is shown the address.
func openBrowser(url string) {
	_ = exec.Command("xdg-open", url).Start()
}

// startCommand is the command that starts the service, shown when it
// does not run and no installation is known.
func startCommand(self string) string {
	return self + " serve"
}

// dataHome returns XDG_DATA_HOME, or ~/.local/share.
func dataHome() (string, error) {
	if base := os.Getenv("XDG_DATA_HOME"); base != "" {
		return base, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share"), nil
}

// controlSocketPath is where the running service listens for the window:
// $XDG_RUNTIME_DIR/carddav-for-proton/control.sock, a folder of the
// session that only this account can open.
func controlSocketPath() string {
	if dir := os.Getenv("XDG_RUNTIME_DIR"); dir != "" {
		return filepath.Join(dir, "carddav-for-proton", "control.sock")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("carddav-for-proton-%d", os.Getuid()), "control.sock")
}

// uiSocketPath is where a running window listens, so that a second
// launch of the program shows it instead of opening another.
func uiSocketPath() string {
	return filepath.Join(filepath.Dir(controlSocketPath()), "window.sock")
}

// listenControl opens the socket, in a folder only this account can
// open. A socket left by a service that stopped abruptly is replaced; a
// socket that answers means a service is already running, and nothing
// is touched.
func listenControl(path string) (net.Listener, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode().Perm()&0o077 != 0 {
		return nil, errors.New(i18n.T("%s must be a folder that only this account can open", dir))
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

	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		ln.Close()
		return nil, err
	}
	return ln, nil
}

// serviceVersion is how the service words its version when it runs the
// same program as the window: on Linux, one file serves both.
func serviceVersion(string) string { return "" }

// dataFolders are the folders the program keeps for the user, removed
// with the user's data: the settings, the index and the trash.
func dataFolders() ([]string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	data, err := dataHome()
	if err != nil {
		return nil, err
	}
	return []string{
		filepath.Join(config, "carddav-for-proton"),
		filepath.Join(cache, "carddav-for-proton"),
		filepath.Join(data, "carddav-for-proton"),
	}, nil
}
