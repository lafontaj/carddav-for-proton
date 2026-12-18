package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/lafontaj/carddav-for-proton/engine"
	"github.com/lafontaj/carddav-for-proton/i18n"
)

// What this file supplies to the engine is proper to a Linux desktop:
// the session's keyring and the usual folders. Another platform supplies
// its own.

// keyringService groups this program's entries in the keyring.
const keyringService = "carddav-for-proton"

// KeyringStore uses the desktop keyring through the Secret Service.
type KeyringStore struct{}

func (KeyringStore) Get(key string) (string, error) {
	v, err := keyring.Get(keyringService, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", engine.ErrNoSecret
	}
	return v, err
}

func (KeyringStore) Set(key, value string) error {
	return keyring.Set(keyringService, key, value)
}

func (KeyringStore) Delete(key string) error {
	err := keyring.Delete(keyringService, key)
	if errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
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

// newEngine builds the engine with the desktop keyring and the folders of
// the XDG conventions:
//
//	settings  ~/.config/carddav-for-proton/config.json
//	index     ~/.cache/carddav-for-proton/
//	trash     ~/.local/share/carddav-for-proton/trash/
func newEngine() (*engine.Engine, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	data, err := dataHome()
	if err != nil {
		return nil, err
	}

	return &engine.Engine{
		ConfigPath: filepath.Join(configDir, "carddav-for-proton", "config.json"),
		Secrets:    &engine.Secrets{Store: KeyringStore{}},
		Trash:      &engine.FileTrash{Dir: filepath.Join(data, "carddav-for-proton", "trash")},
		Index:      &engine.FileIndexStore{Dir: filepath.Join(cacheDir, "carddav-for-proton")},
	}, nil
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
