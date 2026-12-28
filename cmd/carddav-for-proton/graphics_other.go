//go:build !windows

package main

// prepareGraphics has nothing to do where OpenGL is always offered: the
// window can open.
func prepareGraphics() bool { return true }
