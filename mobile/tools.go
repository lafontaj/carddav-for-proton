//go:build tools

// gomobile bind needs golang.org/x/mobile in go.mod; this import, never
// compiled, keeps it there through go mod tidy.
package mobile

import _ "golang.org/x/mobile/bind"
