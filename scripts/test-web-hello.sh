#!/bin/bash
# End-to-end check of the C backend: recompiles hello_world.elf with -web, builds it natively
# (NATIVE=1 build-web.sh) and checks the guest's output.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
OUT=$(mktemp -d)
trap 'rm -rf "$OUT"' EXIT
cd "$ROOT"
go build -o "$OUT/ps4-recomp" ./cmd/ps4-recomp
"$OUT/ps4-recomp" build -web hello_world.elf -o "$OUT/build" >/dev/null
NATIVE=1 "$ROOT/scripts/build-web.sh" "$OUT/build" -O1 >/dev/null
cd "$OUT/build/native"
LOG=$(PS4_RECOMP_MEM=1G timeout 10 ./ps4_app 2>&1 || true)
echo "$LOG" | grep -q "main: Hello world! Waiting 2 seconds!" && echo "$LOG" | grep -q "main: Done." \
  && echo "PASS: hello_world prints through the C backend" || { echo "$LOG" | tail -20; echo FAIL; exit 1; }
