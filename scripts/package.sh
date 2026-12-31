#!/usr/bin/env bash
# Package Tbox releases: 6 static binaries -> archives -> checksums ->
# Homebrew Formula and winget manifests. Single source of truth for all install channels.
#
# Usage: ./scripts/package.sh v2.0.0
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

VERSION="${1:-}"
if [ -z "$VERSION" ]; then
  echo "Usage: scripts/package.sh <version|vversion>" >&2
  exit 2
fi
VERSION="${VERSION#v}"
if ! [[ "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
  echo "Invalid semantic version: $VERSION" >&2
  exit 2
fi
TAG="v${VERSION}"

PKG="github.com/bailicode/tbox/internal/cli"
GIT_COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo dev)"
BUILD_DATE="$(date -u +"%Y-%m-%dT%H:%M:%SZ")"
LDFLAGS="-s -w -X ${PKG}.Version=${VERSION} -X ${PKG}.Commit=${GIT_COMMIT} -X ${PKG}.BuildDate=${BUILD_DATE}"

DIST="$ROOT/dist"
BUILD_DIR="$DIST/build"
REL_DIR="$DIST/release"
BREW_DIR="$DIST/homebrew/Formula"
WINGET_DIR="$DIST/winget/bailicode.tbox"

rm -rf "$DIST"
mkdir -p "$BUILD_DIR" "$REL_DIR" "$BREW_DIR" "$WINGET_DIR"

TARGETS=(
  "darwin amd64"
  "darwin arm64"
  "linux amd64"
  "linux arm64"
  "windows amd64"
  "windows arm64"
)

for target in "${TARGETS[@]}"; do
  read -r goos goarch <<< "$target"
  ext=""
  archive_ext="tar.gz"
  if [ "$goos" = "windows" ]; then
    ext=".exe"
    archive_ext="zip"
  fi
  stage="$BUILD_DIR/${goos}-${goarch}"
  bin="tbox${ext}"
  archive="tbox-${goos}-${goarch}.${archive_ext}"
  mkdir -p "$stage"

  echo "[BUILD] ${goos}/${goarch} -> ${archive}"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -trimpath -ldflags "$LDFLAGS" -o "$stage/$bin" ./cmd/tbox

  if [ "$archive_ext" = "tar.gz" ]; then
    tar -czf "$REL_DIR/$archive" -C "$stage" "$bin"
  elif command -v zip >/dev/null 2>&1; then
    (cd "$stage" && zip -q -j "$ROOT/$REL_DIR/$archive" "$bin")
  elif command -v python3 >/dev/null 2>&1; then
    python3 - "$stage/$bin" "$REL_DIR/$archive" "$bin" <<'PY'
import sys, zipfile
src, dst, arcname = sys.argv[1:4]
with zipfile.ZipFile(dst, "w", zipfile.ZIP_DEFLATED) as z:
    z.write(src, arcname)
PY
  else
    echo "zip or python3 is required to create Windows archives" >&2
    exit 1
  fi
done

echo "[CHECKSUM] Generating ${REL_DIR}/checksums.txt"
(cd "$REL_DIR" && sha256sum tbox-*.tar.gz tbox-*.zip | sed 's/ \*/  /' > checksums.txt)

sha_of() {
  awk -v f="$1" '{ n = $2; sub(/^\*/, "", n); if (n == f) { print $1; exit } }' "$REL_DIR/checksums.txt"
}
sha_upper() {
  sha_of "$1" | tr '[:lower:]' '[:upper:]'
}

BASE_URL="https://github.com/bailicode/tbox/releases/download/${TAG}"

echo "[HOMEBREW] Generating ${BREW_DIR}/tbox.rb"
cat > "$BREW_DIR/tbox.rb" <<RUBY
class Tbox < Formula
  desc "Cross-platform zero-CGO daily and ops CLI toolkit"
  homepage "https://github.com/bailicode/tbox"
  license "MIT"

  on_macos do
    on_arm do
      url "${BASE_URL}/tbox-darwin-arm64.tar.gz"
      sha256 "$(sha_of tbox-darwin-arm64.tar.gz)"
    end
    on_intel do
      url "${BASE_URL}/tbox-darwin-amd64.tar.gz"
      sha256 "$(sha_of tbox-darwin-amd64.tar.gz)"
    end
  end

  on_linux do
    on_arm do
      url "${BASE_URL}/tbox-linux-arm64.tar.gz"
      sha256 "$(sha_of tbox-linux-arm64.tar.gz)"
    end
    on_intel do
      url "${BASE_URL}/tbox-linux-amd64.tar.gz"
      sha256 "$(sha_of tbox-linux-amd64.tar.gz)"
    end
  end

  def install
    bin.install "tbox"
  end

  test do
    assert_match "tbox #{version}", shell_output("#{bin}/tbox version")
  end
end
RUBY

echo "[WINGET] Generating manifests in ${WINGET_DIR}"
cat > "$WINGET_DIR/bailicode.tbox.yaml" <<YAML
PackageIdentifier: bailicode.tbox
PackageVersion: ${VERSION}
DefaultLocale: en-US
ManifestType: version
ManifestVersion: 1.6.0
YAML

cat > "$WINGET_DIR/bailicode.tbox.installer.yaml" <<YAML
PackageIdentifier: bailicode.tbox
PackageVersion: ${VERSION}
Installers:
- Architecture: x64
  InstallerType: zip
  InstallerUrl: ${BASE_URL}/tbox-windows-amd64.zip
  InstallerSha256: $(sha_upper tbox-windows-amd64.zip)
  NestedInstallerType: portable
  NestedInstallerFiles:
  - RelativeFilePath: tbox.exe
    PortableCommandAlias: tbox
- Architecture: arm64
  InstallerType: zip
  InstallerUrl: ${BASE_URL}/tbox-windows-arm64.zip
  InstallerSha256: $(sha_upper tbox-windows-arm64.zip)
  NestedInstallerType: portable
  NestedInstallerFiles:
  - RelativeFilePath: tbox.exe
    PortableCommandAlias: tbox
ManifestType: installer
ManifestVersion: 1.6.0
YAML

cat > "$WINGET_DIR/bailicode.tbox.locale.en-US.yaml" <<YAML
PackageIdentifier: bailicode.tbox
PackageVersion: ${VERSION}
PackageLocale: en-US
Publisher: bailicode
PackageName: Tbox
License: MIT
LicenseUrl: https://github.com/bailicode/tbox/blob/main/LICENSE
ShortDescription: Cross-platform zero-CGO daily and ops CLI toolkit
Description: Pure-Go command-line toolkit providing 16 commands for networking, system and process inspection, file and security utilities, and developer encoding and data conversion.
Homepage: https://github.com/bailicode/tbox
Tags:
- cli
- devops
- toolkit
- cross-platform
- go
ManifestType: defaultLocale
ManifestVersion: 1.6.0
YAML

echo "[OK] Release artifacts ready in ${REL_DIR}"
echo "     Homebrew formula: ${BREW_DIR}/tbox.rb"
echo "     winget manifests: ${WINGET_DIR}"
