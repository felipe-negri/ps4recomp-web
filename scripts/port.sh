#!/usr/bin/env bash
# Recompendium "web-recomp" contract: scripts/port.sh <name> <eboot.bin | game.elf>
# Builds the page in build/web-<name>/ (index.html + ps4.js/.wasm/.data).
#
# Input: the eboot.bin of a decrypted, extracted game folder (sce_sys/param.sfo next to it) or a
# homebrew ELF. The whole program is recompiled ahead of time to C (C backend, pkg/clifter) and
# then to wasm64; the game folder becomes /app0 inside the page's preloaded data.
# Exit 2: not something this project can recompile (see the log). The "== [i/n]" stage lines
# are shown by the hub as they are (Portuguese, like the other ports).
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
name="$1"; input="$(realpath "$2")"
EMSDK="${EMSDK:-$root/tools/emsdk}"
# shortcut: the game folder is preloaded whole into the page; above this size the build stops
# (large games need files streamed over HTTP, not implemented yet)
MAX_APP_MB="${PS4WEB_MAX_APP_MB:-512}"
work="$root/games/$name"
out="$root/build/web-$name"
bin="$root/bin/ps4-recomp"
[ -x "$bin" ] || { echo "error: run scripts/setup.sh first" >&2; exit 1; }

magic=$(head -c 4 "$input" | od -An -tx1 | tr -d ' \n')
case "$magic" in
  7f454c46) ;;                    # ELF (decrypted eboot or homebrew)
  4f153d1d) echo "error: $input is an encrypted SELF; PS4Recomp needs the decrypted eboot.bin" >&2; exit 2 ;;
  *) echo "error: $input is not a PS4 executable (ELF)" >&2; exit 2 ;;
esac
app=""
if [ -f "$(dirname "$input")/sce_sys/param.sfo" ]; then
  app="$(dirname "$input")"
  mb=$(du -sm "$app" | cut -f1)
  if [ "$mb" -gt "$MAX_APP_MB" ]; then
    echo "error: game folder has $mb MB; the web build preloads it whole and stops above $MAX_APP_MB MB for now" >&2
    exit 2
  fi
fi

rm -rf "$work"; mkdir -p "$work"
echo "== [1/3] recompilando x86-64 para C"
args=(build -web "$input" -o "$work/build")
[ -n "$app" ] && args+=(--app-dir "$app")
"$bin" "${args[@]}" 2>&1 | tee "$work/recomp.log" | grep -E '^\[ps4-recomp\]|C backend|Discovered|Error' || true
[ "${PIPESTATUS[0]}" = 0 ] || { tail -20 "$work/recomp.log" >&2; exit 1; }

echo "== [2/3] compilando WASM (wasm64)"
# shellcheck disable=SC1091
source "$EMSDK/emsdk_env.sh" > /dev/null 2>&1
PRELOAD_APP="$app" "$root/scripts/build-web.sh" "$work/build" -O2 > "$work/web.log" 2>&1 || { tail -30 "$work/web.log" >&2; exit 1; }

echo "== [3/3] publicando"
rm -rf "$out"; mkdir -p "$out"
cp "$work/build/web/ps4.js" "$work/build/web/ps4.wasm" "$work/build/web/ps4.data" "$out/"
cp "$work/build/web/ps4.html" "$out/index.html"
# the generated C and the objects are large and are produced again by every build
rm -rf "$work/build/obj" "$work/build"/code_*.c
echo "== done: $out"
