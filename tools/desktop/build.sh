#!/bin/sh
# Cross-compile the self-contained USB companion. The HiBy program is
# included as data, and is used only for a verified wired ADB session.
set -eu
cd "$(dirname "$0")/../.."
out="${1:-build/desktop}"
mkdir -p build/usb "$out"
export CGO_ENABLED=0
GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -buildvcs=false -trimpath -tags songfrogusb -ldflags='-s -w' -o build/usb/sfusb .
for arch in amd64 arm64; do
 case "$arch" in amd64) cpu=x64;; arm64) cpu=ARM64;; esac
 # Add Windows Explorer icons and product metadata while linking this architecture.
 winres="${WINRES:-go-winres}"
 "$winres" simply --arch "$arch" --out build/usb/icon --manifest gui --icon docs/app-icon.png \
  --file-description 'SongFrog USB' --product-name 'SongFrog USB' \
  --original-filename "SongFrog USB.exe" --product-version 1.1.0.0 --file-version 1.1.0.0
 syso=icon_windows_$arch.syso
 test -s "build/usb/$syso"
 # The Go linker resolves .syso files on disk, outside Go's overlay.
 test ! -e "$syso"
 mv "build/usb/$syso" "$syso"
 trap 'mv "$syso" "build/usb/$syso"' EXIT
 GOOS=windows GOARCH=$arch go build -buildvcs=false -trimpath \
   -tags 'songfrogdesktop songfrogbundle' -ldflags='-s -w -H windowsgui' -o "$out/SongFrog-USB-1.1-Windows-$cpu.exe" .
 mv "$syso" "build/usb/$syso"
 trap - EXIT
 GOOS=linux GOARCH=$arch go build -buildvcs=false -trimpath \
   -tags 'songfrogdesktop songfrogbundle' -ldflags='-s -w' -o "$out/SongFrog-USB-1.1-Linux-$cpu" .
done
