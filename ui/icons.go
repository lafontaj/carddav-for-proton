package ui

import (
	_ "embed"

	"fyne.io/fyne/v2"
)

// The icon of the application: an address book with a person on it, an
// original drawing (assets/carddav-for-proton.svg). The alert variant
// carries an orange badge, for the system tray when something needs
// attention.
var (
	//go:embed icons/icon.png
	iconPNG []byte
	//go:embed icons/icon-alert.png
	iconAlertPNG []byte

	iconResource      = fyne.NewStaticResource("carddav-for-proton.png", iconPNG)
	iconAlertResource = fyne.NewStaticResource("carddav-for-proton-alert.png", iconAlertPNG)
)

// IconPNG returns the icon, for the program to install it for the
// desktop.
func IconPNG() []byte { return iconPNG }
