#!/bin/sh
# Builds the Windows program on Linux, with MinGW-w64, into dist/windows/:
#
#   carddav-for-proton.exe          the commands (login, status, serve…), the
#                                   name the program's messages give; a
#                                   console program, to show what they write
#   carddav-for-proton-window.exe   the window and the tray icon; it opens no
#                                   console
#
# Both come from the same code; only the way Windows starts them differs.
#
# Needs: Go and MinGW-w64 (sudo apt install gcc-mingw-w64-x86-64).
set -e
repo=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo"

export GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc
export GOMODCACHE="$repo/.outils/mod" GOCACHE="$repo/.outils/cache" GOFLAGS=-modcacherw

mkdir -p dist/windows
# -s -w leave out the tables of debuggers, half of the file; a crash still
# names the function, file and line, from Go's own tables.
go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/windows/carddav-for-proton-window.exe ./cmd/carddav-for-proton
go build -trimpath -ldflags "-s -w" -o dist/windows/carddav-for-proton.exe ./cmd/carddav-for-proton
(cd dist/windows && sha256sum carddav-for-proton.exe carddav-for-proton-window.exe)
