package main

import (
	"errors"

	"github.com/lafontaj/carddav-for-proton/ui"
)

// Installation on Windows is not written yet: the program runs from the
// folder it was put in, and the window has no Settings tab. The service
// is started by hand, with the command the window shows.
func newInstaller() (ui.Installer, error) {
	return nil, errors.New("installation is not available on Windows yet")
}
