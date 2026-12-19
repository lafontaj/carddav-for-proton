package ui

import "testing"

func TestParseScreenHeight(t *testing.T) {
	out := "Screen 0: minimum 320 x 200, current 1920 x 1080, maximum 16384 x 16384\nHDMI-1 connected"
	if h := parseScreenHeight(out); h != 1080 {
		t.Errorf("got %v", h)
	}
	if h := parseScreenHeight("nothing"); h != 0 {
		t.Errorf("got %v", h)
	}
}

func TestWindowHeight(t *testing.T) {
	for _, tc := range []struct{ wanted, screen, want float32 }{
		{700, 1080, 700},
		{1200, 1080, 900}, // never above maxHeight
		{1000, 900, 750},  // 90 % of 900, less the title bar
		{800, 600, 480},   // 90 % of 600, less the title bar
		{800, 0, 500},     // screen unknown
		{300, 1080, 520},  // never below minHeight
	} {
		if got := windowHeight(tc.wanted, tc.screen); got != tc.want {
			t.Errorf("windowHeight(%v, %v) = %v, want %v", tc.wanted, tc.screen, got, tc.want)
		}
	}
}
