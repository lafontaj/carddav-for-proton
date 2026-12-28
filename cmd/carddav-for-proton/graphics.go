package main

import (
	"strconv"
	"strings"
)

// The window draws itself with OpenGL, at version 2.1 at least. Linux
// desktops always offer it; Windows offers only 1.1 without the driver of
// a graphics card, as in virtual machines and over remote desktop. What
// the program does then is in graphics_windows.go.

// openGLAtLeast tells whether a version as OpenGL words it, such as
// "1.1.0" or "4.6.0 NVIDIA 560.94", is at least major.minor.
func openGLAtLeast(version string, major, minor int) bool {
	fields := strings.Fields(version)
	if len(fields) == 0 {
		return false
	}
	parts := strings.Split(fields[0], ".")
	if len(parts) < 2 {
		return false
	}
	maj, err := strconv.Atoi(parts[0])
	if err != nil {
		return false
	}
	min, err := strconv.Atoi(parts[1])
	if err != nil {
		return false
	}
	return maj > major || (maj == major && min >= minor)
}
