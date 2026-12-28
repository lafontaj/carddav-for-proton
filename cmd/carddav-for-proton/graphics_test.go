package main

import "testing"

func TestOpenGLAtLeast(t *testing.T) {
	for version, want := range map[string]bool{
		"1.1.0":                                 false, // Windows without a graphics driver
		"2.0":                                   false,
		"2.1":                                   true,
		"2.1 Mesa 26.3.1":                       true,
		"3.3.0 - Build 31.0.101.4502":           true,
		"4.6.0 NVIDIA 560.94":                   true,
		"4.5 (Compatibility Profile) Mesa 26.2": true,
		"10.0":                                  true,
		"":                                      false,
		"OpenGL":                                false,
		"4":                                     false,
	} {
		if got := openGLAtLeast(version, 2, 1); got != want {
			t.Errorf("openGLAtLeast(%q, 2, 1) = %v, want %v", version, got, want)
		}
	}
}
