#!/bin/sh
set -eu
# Run from the repository root. Dependencies stay out of the source tree.
mkdir -p build/codec build/songfrog
out="$PWD/build/songfrog/stream-aac"
src="$PWD/codec/relay.c"
cd build/codec
fetch() {
  if [ ! -f "$1" ]; then
    curl -fLsS --retry 2 "$2" -o "$1.part"
    printf '%s  %s\n' "$3" "$1.part" | shasum -a 256 -c -
    mv "$1.part" "$1"
  fi
  printf '%s  %s\n' "$3" "$1" | shasum -a 256 -c -
}
fetch fdk.tar.gz https://codeload.github.com/mstorsjo/fdk-aac/tar.gz/refs/tags/v2.0.3 e25671cd96b10bad896aa42ab91a695a9e573395262baed4e4a2ff178d6a3a78
fetch dr_flac.h https://raw.githubusercontent.com/mackron/dr_libs/dfbebc36e7a17a0f9511798c1bd77d96f0e74413/dr_flac.h bd569c910a7c465e481fd50af84e2871e81e2154e30ac510d98f953cc0d5a546
fetch jpg.tar.gz https://codeload.github.com/libjpeg-turbo/libjpeg-turbo/tar.gz/refs/tags/2.1.5.1 61846251941e5791005fb7face196eec24541fce04f12570c308557529e92c75
tar xzf jpg.tar.gz
j=libjpeg-turbo-2.1.5.1
cat > "$j/jconfig.h" <<'HEADER'
#define JPEG_LIB_VERSION 62
#define LIBJPEG_TURBO_VERSION 2.1.5.1
#define LIBJPEG_TURBO_VERSION_NUMBER 2001005
#define BITS_IN_JSAMPLE 8
HEADER
cat > "$j/jconfigint.h" <<'HEADER'
#define BUILD "songfrog"
#define INLINE inline
#define THREAD_LOCAL __thread
#define PACKAGE_NAME "libjpeg-turbo"
#define VERSION "2.1.5.1"
#define SIZEOF_SIZE_T 4
#define FALLTHROUGH __attribute__((fallthrough));
#define HAVE_BUILTIN_CTZL 1
HEADER
sed 's/@COPYRIGHT_YEAR@/1991-2023/g' "$j/jversion.h.in" > "$j/jversion.h"
set --
for s in jcomapi jdapimin jdapistd jdatasrc jdcoefct jdcolor jddctmgr jdhuff jdicc jdinput jdmainct jdmarker jdmaster jdmerge jdphuff jdpostct jdsample jdtrans jerror jidctflt jidctfst jidctint jidctred jquant1 jquant2 jutils jmemmgr jmemnobs jsimd_none; do
  set -- "$@" "$j/$s.c"
done
tar xzf fdk.tar.gz
v=fdk-aac-2.0.3
zig=${ZIG:-zig}
# Compile the unmodified AAC encoder and its support libraries. No
# device-side dynamic loader or C++ runtime is needed.
mkdir -p fdk-objects
inc=
for folder in "$v"/lib*/include; do inc="$inc -I$folder"; done
for module in AACenc FDK SYS MpegTPEnc SBRenc SACenc PCMutils; do
  for unit in "$v/lib$module/src/"*.cpp; do
    "$zig" c++ -target mipsel-linux-musl -mcpu=mips32r2 -std=c++11 -O3 -DNDEBUG \
      -DSUPPRESS_BUILD_DATE_INFO -ffunction-sections -fdata-sections -fno-exceptions \
      -fno-rtti -fwrapv -fno-strict-aliasing -Wno-everything $inc -c "$unit" \
      -o "fdk-objects/lib$module-${unit##*/}.o"
  done
done
"$zig" ar rcs fdk.a fdk-objects/*.o
"$zig" cc -target mipsel-linux-musl -mcpu=mips32r2 -O3 -static -s -fwrapv -fno-strict-aliasing \
  -ffunction-sections -fdata-sections -Wl,--gc-sections -Wl,--image-base=0x400000 \
  -I. -I$j "$@" ../../codec/thumbnail.c -I"$v/libAACenc/include" -I"$v/libSYS/include" \
  "$src" fdk.a -o "$out"
