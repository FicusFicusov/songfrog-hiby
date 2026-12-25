#!/bin/sh
# Run on macOS with Go, Xcode Command Line Tools, and the project modules.
set -eu
cd "$(dirname "$0")/../.."
output=${1:-"build/SongFrog USB.app"}
case "$output" in /*.app|*.app) ;; *) echo 'Expected an .app destination' >&2;exit 2;; esac
if [ -e "$output" ]; then echo "Choose a new output path." >&2;exit 1;fi
stage="$(mktemp -d "${TMPDIR:-/tmp}/songfrog-usb.XXXXXXXX")"
trap 'rm -rf "$stage"' EXIT
app="$stage/SongFrog USB.app"
bin="$app/Contents/MacOS"
res="$app/Contents/Resources"
mkdir -p "$bin" "$res" "$stage/icon.iconset"
export COPYFILE_DISABLE=1 CGO_ENABLED=0
cp tools/macusb/Info.plist "$app/Contents/"
cp docs/frog.png docs/InterTight-OFL.txt "$res/"
cp docs/app-icon.png "$stage/icon.iconset/icon_512x512.png"
for n in 16 32 128 256;do
  sips -s format png -z "$n" "$n" docs/app-icon.png --out "$stage/icon.iconset/icon_${n}x${n}.png" >/dev/null
  sips -s format png -z "$((2*n))" "$((2*n))" docs/app-icon.png --out "$stage/icon.iconset/icon_${n}x${n}@2x.png" >/dev/null
done
iconutil -c icns "$stage/icon.iconset" -o "$res/SongFrog.icns"
GOOS=linux GOARCH=mipsle GOMIPS=softfloat go build -tags songfrogusb -buildvcs=false -trimpath -ldflags="-s -w" -o "$res/sfusb" .
chmod 644 "$res/sfusb"
for arch in arm64 amd64; do
  GOOS=darwin GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags="-s -w" -o "$stage/bridge-$arch" .
done
xcrun lipo -create "$stage/bridge-arm64" "$stage/bridge-amd64" -output "$bin/bridge"
xcrun clang -arch arm64 -arch x86_64 -mmacosx-version-min=13.0 -framework Cocoa -framework IOKit -framework ServiceManagement -fobjc-arc -O2 -Wall tools/macusb/App.m -o "$bin/SongFrog USB"
codesign --force --sign - --identifier io.github.ficusficusov.songfrog.bridge "$bin/bridge"
codesign --force --sign - "$app"
codesign --verify --deep --strict "$app"
mkdir -p "$(dirname "$output")"
ditto --norsrc --noextattr "$app" "$output"
codesign --verify --deep --strict "$output"
printf '%s\n' "$output"
