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
# Mesa is not built here: the release adds it to the zip (see release.yml).
#
# Needs: Go and MinGW-w64 (sudo apt install gcc-mingw-w64-x86-64).
set -e
repo=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo"

export GOOS=windows GOARCH=amd64 CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc
# On the author's computer the caches live in the project; a build
# service (CI set) keeps its own.
if [ -z "$CI" ]; then
    export GOMODCACHE="$repo/.outils/mod" GOCACHE="$repo/.outils/cache" GOFLAGS=-modcacherw
fi

# The icon, the description and the manifest, which Go links into both
# programs from the .syso file; the version is the code's.
version=$(sed -n 's/^const Number = "\(.*\)"$/\1/p' version/version.go)
number=$(echo "${version%%-*}" | tr . ,),0
printf '#define VER_NUMBER %s\n#define VER_STRING "%s"\n' "$number" "$version" \
    > cmd/carddav-for-proton/winres/version.h
(cd cmd/carddav-for-proton/winres &&
    x86_64-w64-mingw32-windres -O coff -o ../rsrc_windows_amd64.syso carddav-for-proton.rc)

rm -rf dist/windows
mkdir -p dist/windows
# -s -w leave out the tables of debuggers, half of the file; a crash still
# names the function, file and line, from Go's own tables.
go build -trimpath -ldflags "-s -w -H=windowsgui" -o dist/windows/carddav-for-proton-window.exe ./cmd/carddav-for-proton
go build -trimpath -ldflags "-s -w" -o dist/windows/carddav-for-proton.exe ./cmd/carddav-for-proton
(cd dist/windows && sha256sum carddav-for-proton.exe carddav-for-proton-window.exe)
