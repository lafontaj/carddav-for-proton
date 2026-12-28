package main

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"

	"github.com/lafontaj/carddav-for-proton/engine"
)

// What this file supplies to the engine serves every desktop: the
// keyring of the session (the Secret Service on Linux, the Credential
// Manager on Windows) and the settings and cache folders Go knows for
// the system. What differs from one system to the next is in
// platform_<system>.go: the folder of the trash, and the socket through
// which the window speaks to the service.

// keyringService groups this program's entries in the keyring.
const keyringService = "carddav-for-proton"

// KeyringStore uses the keyring of the session.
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

// newEngine builds the engine with the desktop keyring and the usual
// folders; on Linux, those of the XDG conventions:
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
