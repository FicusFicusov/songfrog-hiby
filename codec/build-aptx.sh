#!/bin/sh
set -eu
zig=${ZIG:-zig}
mkdir -p build/codec/freestanding build/songfrog
# No host libc in the decoder. A single static context uses fixed buffers.
: > build/codec/freestanding/stdlib.h
: > build/codec/freestanding/string.h
build_decoder() {
  module=$1
  shift
  "$zig" cc "$@" -target wasm32-freestanding -O3 -fwrapv -ffreestanding -fno-builtin -nostdlib -s \
  -Ibuild/codec/freestanding -Icodec/open -Wl,--no-entry -Wl,--export-memory \
  codec/unpack.c -o "$module"
}
if [ "${1:-}" = "--reference" ]; then
  build_decoder build/codec/reference.wasm -DSONGFROG_FULL_SCAN
  exit 0
fi
build_decoder build/codec/aptx.wasm
"$zig" cc -target mipsel-linux-musl -mcpu=mips32r2 -O3 -static -s -fwrapv -fno-strict-aliasing \
  -ffunction-sections -fdata-sections -Wl,--gc-sections -Wl,--image-base=0x400000 \
  -Ibuild/codec -Icodec/open codec/aptx.c codec/encode.c -lm -o build/songfrog/stream-aptx
