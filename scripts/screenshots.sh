#!/bin/sh
# Takes the screenshots of the README, in English and French, into
# docs/images.
#
# The real window and the real service run with made-up contacts, in a
# namespace of their own: there, /home and /tmp are empty, /home/myuser
# exists and the network is the namespace's own loopback. The real home,
# the running service and its port are not touched.
#
# Needs: Go, xvfb-run, ImageMagick (import), unshare and ip (util-linux, iproute2), and user
# namespaces, which most distributions allow.
set -e
repo=$(cd "$(dirname "$0")/.." && pwd)
cd "$repo"
mkdir -p bin docs/images
go build -o bin/demo-screens ./cmd/demo-screens

unshare --user --map-root-user --mount --net sh -c '
  set -e
  ip link set lo up
  mount --bind "$1" /mnt
  mount -t tmpfs none /home
  mount -t tmpfs none /tmp
  mkdir -p /home/myuser/run
  chmod 700 /home/myuser/run
  for lang in en fr; do
    env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin HOME=/home/myuser LANG=C.UTF-8 \
      XDG_RUNTIME_DIR=/home/myuser/run FYNE_THEME=light \
      xvfb-run -a -s "-screen 0 1920x1080x24" \
      /mnt/bin/demo-screens -lang "$lang" -out /mnt/docs/images
  done
' sh "$repo"

ls -l docs/images
