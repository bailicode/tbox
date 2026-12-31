#!/bin/sh
# Tbox installer for macOS and Linux.
#
#   curl -fsSL https://raw.githubusercontent.com/bailicode/tbox/main/install.sh | sh
#   TBOX_VERSION=2.0.0 TBOX_INSTALL_DIR="$HOME/.local/bin" sh install.sh
#
# Environment variables:
#   TBOX_VERSION      Release version (default: latest)
#   TBOX_INSTALL_DIR  Install directory (default: /usr/local/bin, falls back to ~/.local/bin)

set -eu

REPO="bailicode/tbox"
APP="tbox"
INSTALL_DIR="${TBOX_INSTALL_DIR:-/usr/local/bin}"
VERSION="${TBOX_VERSION:-latest}"
RELEASES="https://github.com/${REPO}/releases"

die() {
    printf 'tbox-install: %s\n' "$*" >&2
    exit 1
}

info() {
    printf 'tbox-install: %s\n' "$*"
}

case "$(uname -s)" in
    Darwin) GOOS="darwin" ;;
    Linux)  GOOS="linux" ;;
    MINGW*|MSYS*|CYGWIN*)
        die "Windows is not supported by install.sh; use: winget install --id bailicode.tbox --exact"
        ;;
    *) die "unsupported OS: $(uname -s)" ;;
esac

case "$(uname -m)" in
    x86_64|amd64) GOARCH="amd64" ;;
    arm64|aarch64) GOARCH="arm64" ;;
    *) die "unsupported architecture: $(uname -m)" ;;
esac

ASSET="${APP}-${GOOS}-${GOARCH}.tar.gz"
TAG="latest"
if [ "$VERSION" != "latest" ]; then
    TAG="v${VERSION#v}"
fi

ARCHIVE_URL="${RELEASES}/${TAG}/download/${ASSET}"
CHECKSUMS_URL="${RELEASES}/${TAG}/download/checksums.txt"

command -v curl >/dev/null 2>&1 || die "curl is required"
command -v tar >/dev/null 2>&1 || die "tar is required"

tmp="$(mktemp -d 2>/dev/null || mktemp -d -t tbox-install)"
trap 'rm -rf "$tmp"' EXIT HUP INT TERM

info "downloading ${ARCHIVE_URL}"
curl -fsSL "$ARCHIVE_URL" -o "$tmp/$ASSET" || die "download failed: $ARCHIVE_URL"
curl -fsSL "$CHECKSUMS_URL" -o "$tmp/checksums.txt" || die "download failed: $CHECKSUMS_URL"

info "verifying SHA256 checksum"
expected="$(awk -v f="$ASSET" '{ n = $2; sub(/^[\\*]/, "", n); if (n == f) { h = $1; sub(/^[\\*]/, "", h); print h; exit } }' "$tmp/checksums.txt")"
[ -n "$expected" ] || die "no checksum entry for $ASSET in checksums.txt"

if command -v sha256sum >/dev/null 2>&1; then
    raw="$(sha256sum "$tmp/$ASSET")"
elif command -v shasum >/dev/null 2>&1; then
    raw="$(shasum -a 256 "$tmp/$ASSET")"
elif command -v openssl >/dev/null 2>&1; then
    raw="$(openssl dgst -sha256 -r "$tmp/$ASSET")"
else
    die "no SHA256 tool found (sha256sum, shasum, or openssl required)"
fi
actual="$(printf '%s\n' "$raw" | awk '{ sub(/^[\\*]/, "", $1); print $1 }')"
[ "$actual" = "$expected" ] || die "checksum mismatch: expected $expected, got $actual"

tar -xzf "$tmp/$ASSET" -C "$tmp" || die "failed to extract $ASSET"
[ -f "$tmp/$APP" ] || die "archive does not contain $APP"

if [ ! -d "$INSTALL_DIR" ]; then
    if ! mkdir -p "$INSTALL_DIR" 2>/dev/null; then
        INSTALL_DIR="$HOME/.local/bin"
        mkdir -p "$INSTALL_DIR" || die "cannot create $INSTALL_DIR"
        info "$INSTALL_DIR is not writable, falling back to $INSTALL_DIR"
    fi
fi

if [ -w "$INSTALL_DIR" ]; then
    install -m 0755 "$tmp/$APP" "$INSTALL_DIR/$APP" 2>/dev/null || {
        cp "$tmp/$APP" "$INSTALL_DIR/$APP" || die "cannot copy to $INSTALL_DIR/$APP"
        chmod 0755 "$INSTALL_DIR/$APP" || die "cannot chmod $INSTALL_DIR/$APP"
    }
elif command -v sudo >/dev/null 2>&1; then
    info "elevating to install into $INSTALL_DIR"
    sudo install -m 0755 "$tmp/$APP" "$INSTALL_DIR/$APP" || die "sudo install failed"
else
    die "$INSTALL_DIR is not writable; set TBOX_INSTALL_DIR to a writable directory"
fi

info "installed ${APP} -> ${INSTALL_DIR}/${APP}"
case ":$PATH:" in
    *":$INSTALL_DIR:"*) ;;
    *) info "add to PATH: export PATH=\"$INSTALL_DIR:\$PATH\"" ;;
esac
