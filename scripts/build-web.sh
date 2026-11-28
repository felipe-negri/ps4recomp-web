#!/bin/bash
# Builds the output of `ps4-recomp build -web <game> -o <dir>` into a browser page with
# Emscripten (wasm64 + pthreads): <dir>/web/ps4.html, ps4.js, ps4.wasm, ps4.data.
#
# Usage: build-web.sh <dir> [-O2]
# Needs emcc on PATH (source emsdk_env.sh). JOBS (default nproc) bounds parallel compiles.
# NATIVE=1 builds the same C with the host clang into <dir>/native/ps4_app instead (Linux x86-64
# or arm64): the C backend and the non-Darwin runtime debugged with gdb.
# PRELOAD_APP=<game folder> packs it as /app0 into ps4.data.
set -euo pipefail
DIR=$(cd "$1" && pwd); OPT=${2:--O2}
cd "$DIR"
OBJ="$DIR/obj"; OUT="$DIR/web"
CC=emcc; TFLAGS="-sMEMORY64=1 -pthread -sUSE_ZLIB=1"
if [ "${NATIVE:-0}" = 1 ]; then OBJ="$DIR/obj-native"; OUT="$DIR/native"; CC=clang; TFLAGS="-pthread -g"; fi
mkdir -p "$OBJ" "$OUT"

# Runtime sources that need a Darwin framework or host feature the web build does not have yet.
# Their shims fall back to the weak "unimplemented" stubs of guest_modules.c.
EXCLUDE='libSceAjm/|libSceAudiodec/|libSceAudioIn/|libSceFiber/|libSceFont/|libSceFreeType/|libSceHttp/ps4_http_transport|libSceJpegDec/|libSceJpegEnc/|libSceMusicPlayerService/ps4_music_player_audio|libSceNetCtl/|ps4_net[.]c|ps4_net_host|ps4_net_p2p_crypto|ps4_net_p2p_transport|ps4_net_resolver|ps4_net_translate|libSceVideodec/ps4_h264_vt|libSceVideoOut/ps4_vblank_clock|libSceAppContent/'

INC="-I$DIR -I$DIR/runtime/web/compat $(find runtime -type d | grep -v /compat | sed "s|^|-I$DIR/|" | tr '\n' ' ')"
CFLAGS="$OPT $TFLAGS -ffp-contract=off -fno-strict-aliasing -w -Wno-error=int-conversion -Wno-error=incompatible-pointer-types -include $DIR/runtime/web/ps4_web_compat.h -DRECOMP_WEB=1"

SRCS=$( (ls *.c; find runtime -name '*.c') | grep -Ev "$EXCLUDE" | sort)
compile() {
  local src=$1 o="$OBJ/$(echo "$1" | tr / _).o"
  if [ ! -f "$o" ] || [ "$src" -nt "$o" ]; then
    $CC $CFLAGS $INC -c "$src" -o "$o" || { echo "FAILED: $src" >&2; return 1; }
  fi
}
export -f compile; export OBJ CFLAGS INC CC
echo "$SRCS" | xargs -P "${JOBS:-$(nproc)}" -I{} bash -c 'compile {}'

OBJS=$(echo "$SRCS" | while read -r s; do echo "$OBJ/$(echo "$s" | tr / _).o"; done)
if [ "${NATIVE:-0}" = 1 ]; then
  # The native build is for debugging the C backend: the net/p2p internals the web build drops get
  # aborting definitions so the link closes.
  UNDEF=$(LC_ALL=C clang -pthread $OBJS -o /dev/null -lz -lm 2>&1 | grep -oE "undefined reference to \`[A-Za-z0-9_]+" | sed 's/.*`//' | sort -u || true)
  { echo '#include <stdio.h>'; echo '#include <stdlib.h>'; for u in $UNDEF; do echo "void $u(void) { fprintf(stderr, \"native: $u not linked\\n\"); abort(); }"; done; } > "$OBJ/native_undef.c"
  clang -c "$OBJ/native_undef.c" -o "$OBJ/native_undef.o"
  clang $OPT -g -pthread $OBJS "$OBJ/native_undef.o" -o "$OUT/ps4_app" -lz -lm
  cp "$DIR/guest_image.bin" "$OUT/"
  echo "Built $OUT/ps4_app (run it from $OUT)"
  exit 0
fi
emcc $OPT $TFLAGS $OBJS -o "$OUT/ps4.html" \
  -sPROXY_TO_PTHREAD=1 -sEXIT_RUNTIME=1 -sALLOW_MEMORY_GROWTH=1 -sINITIAL_MEMORY=256MB -sMAXIMUM_MEMORY=8GB \
  -sSTACK_SIZE=8MB -sDEFAULT_PTHREAD_STACK_SIZE=4MB -sPTHREAD_POOL_SIZE=8 \
  -sERROR_ON_UNDEFINED_SYMBOLS=1 -Wl,--error-limit=0 \
  --preload-file "$DIR/guest_image.bin@/guest_image.bin" \
  ${PRELOAD_APP:+--preload-file "$PRELOAD_APP@/app0"} \
  ${SHELL_FILE:+--shell-file "$SHELL_FILE"}
echo "Built $OUT/ps4.html"
