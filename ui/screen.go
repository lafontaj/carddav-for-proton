package ui

import (
	"context"
	"os/exec"
	"regexp"
	"strconv"
	"time"
)

// Fyne does not tell the size of the screen. On X11, xrandr does: its
// first line reads "Screen 0: minimum …, current 1920 x 1080, maximum …".
var currentSize = regexp.MustCompile(`current (\d+) x (\d+)`)

// screenHeight returns the height of the screen in pixels, or 0 when it
// cannot be read (no xrandr, Wayland without XWayland, unexpected output).
func screenHeight() float32 {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "xrandr", "--current").Output()
	if err != nil {
		return 0
	}
	return parseScreenHeight(string(out))
}

func parseScreenHeight(xrandr string) float32 {
	m := currentSize.FindStringSubmatch(xrandr)
	if m == nil {
		return 0
	}
	h, err := strconv.Atoi(m[2])
	if err != nil || h <= 0 {
		return 0
	}
	return float32(h)
}

// windowHeight chooses the height of the window: the height its fullest
// tab needs, kept within 90 % of the screen and at most maxHeight; when
// the screen cannot be read, a height that fits a 1024 × 600 screen.
func windowHeight(wanted, screen float32) float32 {
	limit := float32(maxHeight)
	if screen <= 0 {
		limit = fallbackHeight
	} else if s := screen * 0.9; s < limit {
		limit = s - 60 // the title bar is drawn outside the window
	}
	if wanted > limit {
		return limit
	}
	if wanted < minHeight && minHeight < limit {
		return minHeight
	}
	return wanted
}
