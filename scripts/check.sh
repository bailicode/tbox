#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

TMP_DIR="$(mktemp -d)"
cleanup() {
  rm -rf "$TMP_DIR"
}
trap cleanup EXIT

echo "==> [1/5] Guardrail scan: checking internal/ for forbidden os.Exit / log.Fatal..."
if [ -d "internal" ]; then
  VIOLATIONS="$(find internal -type f -name '*.go' ! -name '*_test.go' -exec grep -nE 'os\.Exit\(|log\.Fatal' {} + || true)"
  if [ -n "$VIOLATIONS" ]; then
    echo "[FAIL] Guardrail violation in internal/ (forbidden os.Exit or log.Fatal):" >&2
    echo "$VIOLATIONS" >&2
    exit 1
  fi
fi

echo "==> [2/5] Checking formatting (gofmt -l .)..."
UNFORMATTED="$(gofmt -l .)"
if [ -n "$UNFORMATTED" ]; then
  echo "[FAIL] Unformatted Go files detected:" >&2
  echo "$UNFORMATTED" >&2
  exit 1
fi

echo "==> [3/5] Running go vet ./..."
go vet ./...

echo "==> [4/5] Running go test -count=1 ./..."
go test -count=1 ./...

echo "==> [5/5] Verifying CGO_ENABLED=0 cross-compilation across 6 targets..."
TARGETS=(
  "windows/amd64/.exe"
  "windows/arm64/.exe"
  "linux/amd64/"
  "linux/arm64/"
  "darwin/amd64/"
  "darwin/arm64/"
)
for item in "${TARGETS[@]}"; do
  IFS='/' read -r goos goarch ext <<< "$item"
  echo "    Building ${goos}/${goarch}..."
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -ldflags "-s -w" -o "${TMP_DIR}/saber-${goos}-${goarch}${ext}" ./cmd/saber
done

echo "[PASS] All Saber strict checks passed."
