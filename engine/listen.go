package engine

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/lafontaj/carddav-for-proton/i18n"
)

// listenTries is how many ports FreeListen tries after the first.
const listenTries = 20

// FreeListen returns the first address, from start upward, on which
// nothing listens yet. Two accounts of a machine thus get two ports, as
// with Proton Mail Bridge.
func FreeListen(start string) (string, error) {
	host, portText, err := net.SplitHostPort(start)
	if err != nil {
		return "", err
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		return "", err
	}
	for i := 0; i <= listenTries; i++ {
		addr := net.JoinHostPort(host, strconv.Itoa(port+i))
		if portFree(addr) {
			return addr, nil
		}
	}
	return "", errors.New(i18n.T("no free port from %s to %d", start, port+listenTries))
}

func portFree(addr string) bool {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return false
	}
	ln.Close()
	return true
}

// ensureConfig reads the settings, creating them the first time with the
// first free port from DefaultListen.
func (e *Engine) ensureConfig() (*Config, error) {
	e.mu.Lock()
	defer e.mu.Unlock()

	if _, err := os.Stat(e.ConfigPath); err == nil || !errors.Is(err, os.ErrNotExist) {
		return LoadConfig(e.ConfigPath)
	}
	listen, err := FreeListen(DefaultListen)
	if err != nil {
		return nil, err
	}
	cfg := &Config{Listen: listen}
	if err := cfg.Save(e.ConfigPath); err != nil {
		return nil, err
	}
	return cfg, nil
}

// SetListen changes the address of the service. It must be a loopback
// address on which nothing listens yet, unless it is the current one. The
// running service keeps its address until it is restarted.
func (e *Engine) SetListen(addr string) error {
	if err := CheckLoopback(addr); err != nil {
		return errors.New(i18n.T("%s is not an address of this computer only, such as 127.0.0.1:1086", addr))
	}
	return e.update(func(cfg *Config) error {
		if cfg.Listen == addr {
			return nil
		}
		if !portFree(addr) {
			return errors.New(i18n.T("%s is already in use; choose another port", addr))
		}
		cfg.Listen = addr
		return nil
	})
}

// listenError words the failure to listen, with what to do.
func listenError(addr string, err error) error {
	return fmt.Errorf("%s: %w", i18n.T("cannot listen on %s; if another account of this computer uses this port, choose another one in the Installation tab", addr), err)
}
