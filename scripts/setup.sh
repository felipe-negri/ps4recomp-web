#!/usr/bin/env bash
# Recompendium "web-recomp" contract: prepares a fresh checkout (Go toolchain, Emscripten SDK,
# the ps4-recomp binary). Safe to run again.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
GO_VERSION="1.27.4"
EMSDK="${EMSDK:-$root/tools/emsdk}"
EMSDK_VERSION="7.0.1"
GOROOT_DIR="$root/tools/go"
arch=$(uname -m); case "$arch" in x86_64) garch=amd64 ;; aarch64|arm64) garch=arm64 ;; *) echo "unsupported host $arch" >&2; exit 1 ;; esac
if ! command -v go >/dev/null 2>&1 || ! go version | grep -qE 'go1\.(2[7-9]|[3-9][0-9])'; then
  if [ ! -x "$GOROOT_DIR/bin/go" ]; then
    echo "== installing Go $GO_VERSION in $GOROOT_DIR"
    mkdir -p "$root/tools"
    curl -fsSL "https://go.dev/dl/go$GO_VERSION.linux-$garch.tar.gz" | tar -xz -C "$root/tools"
  fi
  export PATH="$GOROOT_DIR/bin:$PATH"
fi
if [ ! -f "$EMSDK/emsdk_env.sh" ]; then
  echo "== installing the Emscripten SDK $EMSDK_VERSION in $EMSDK"
  git clone -q https://github.com/emscripten-core/emsdk.git "$EMSDK"
  "$EMSDK/emsdk" install "$EMSDK_VERSION"
  "$EMSDK/emsdk" activate "$EMSDK_VERSION"
fi
mkdir -p "$root/bin"
(cd "$root" && GOFLAGS=-mod=vendor go build -o bin/ps4-recomp ./cmd/ps4-recomp)
echo "== ready"
