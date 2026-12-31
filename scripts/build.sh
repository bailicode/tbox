#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."

APP_NAME="tbox"
OUT_DIR="output"
PKG="github.com/bailicode/tbox/internal/cli"
GIT_COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo "dev")"
BUILD_DATE="$(date -u +"%Y-%m-%dT%H:%M:%SZ" 2>/dev/null || echo "unknown")"
LDFLAGS="-s -w -X ${PKG}.Commit=${GIT_COMMIT} -X ${PKG}.BuildDate=${BUILD_DATE}"

do_build() {
  mkdir -p "$OUT_DIR"
  local ext=""
  if [ "$(go env GOOS)" = "windows" ]; then
    ext=".exe"
  fi
  echo "[BUILD] Building ${OUT_DIR}/${APP_NAME}${ext} (CGO_ENABLED=0)..."
  CGO_ENABLED=0 go build -trimpath -ldflags "$LDFLAGS" -o "${OUT_DIR}/${APP_NAME}${ext}" ./cmd/tbox
  echo "[OK] Built ${OUT_DIR}/${APP_NAME}${ext}"
}

do_all() {
  mkdir -p "$OUT_DIR"
  local targets=(
    "windows/amd64/.exe"
    "windows/arm64/.exe"
    "linux/amd64/"
    "linux/arm64/"
    "darwin/amd64/"
    "darwin/arm64/"
  )
  for item in "${targets[@]}"; do
    IFS='/' read -r goos goarch ext <<< "$item"
    local target_bin="${OUT_DIR}/${APP_NAME}-${goos}-${goarch}${ext}"
    echo "[BUILD] ${goos}/${goarch} -> ${target_bin}"
    CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
      go build -trimpath -ldflags "$LDFLAGS" -o "$target_bin" ./cmd/tbox
  done
  echo "[OK] All 6 platform binaries written to ${OUT_DIR}/"
}

do_test() {
  echo "[TEST] Running go vet and unit tests..."
  go vet ./...
  go test -v -count=1 ./...
  echo "[OK] Tests passed."
}

do_fmt() {
  echo "[FMT] Running gofmt -w ."
  gofmt -w .
  echo "[OK] Formatting complete."
}

do_clean() {
  if [ -d "$OUT_DIR" ]; then
    echo "[CLEAN] Removing ${OUT_DIR}/..."
    rm -rf "$OUT_DIR"
  else
    echo "[CLEAN] ${OUT_DIR}/ does not exist."
  fi
}

dispatch() {
  case "$1" in
    build) do_build ;;
    all)   do_all ;;
    test)  do_test ;;
    fmt)   do_fmt ;;
    clean) do_clean ;;
    *)
      echo "Unknown command: $1" >&2
      echo "Usage: ./scripts/build.sh [build|all|test|fmt|clean]" >&2
      exit 2
      ;;
  esac
}

if [ $# -gt 0 ]; then
  dispatch "$1"
  exit 0
fi

while true; do
  echo ""
  echo "============================================"
  echo "  Tbox v2 Build Tool"
  echo "============================================"
  echo "  [1] build  - Build native binary to ${OUT_DIR}/"
  echo "  [2] all    - Cross-build all 6 platforms to ${OUT_DIR}/"
  echo "  [3] test   - Run vet and unit tests"
  echo "  [4] fmt    - Format all Go source files"
  echo "  [5] clean  - Clean ${OUT_DIR}/ directory"
  echo "  [0] exit   - Exit"
  echo "============================================"
  read -r -p "Select task [0-5]: " choice
  case "$choice" in
    1) do_build ;;
    2) do_all ;;
    3) do_test ;;
    4) do_fmt ;;
    5) do_clean ;;
    0) exit 0 ;;
    *) echo "Invalid selection: $choice" ;;
  esac
done
