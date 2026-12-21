#!/usr/bin/env bash
# Build the Windows installer (packaging/windows, #1361) on Linux or macOS.
# Usage: VERSION=1.18.0 ./scripts/build/windows-installer.sh
# It needs NSIS's makensis: apt-get install nsis, or brew install makensis.
# The installer is not code-signed.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

VERSION="${VERSION:-0.1.0-dev}"
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
pkg=github.com/yeixio/toskar-core/internal/version
LDFLAGS="-X ${pkg}.Version=${VERSION} -X ${pkg}.Commit=${COMMIT} -X ${pkg}.BuildDate=${DATE}"
# Windows wants four numbers: 1.18.0-beta.1 is 1.18.0.0.
FILEVERSION="$(printf '%s' "$VERSION" | sed -E 's/^([0-9]+\.[0-9]+\.[0-9]+).*/\1.0/')"

if ! command -v makensis >/dev/null 2>&1; then
  echo "makensis is required: apt-get install nsis, or brew install makensis" >&2
  exit 1
fi
if [[ ! -f web/dist/index.html ]]; then
  (cd web && pnpm install --frozen-lockfile && pnpm build)
fi

stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT
mkdir -p "$stage/web" dist
for bin in toskar:./cmd/daemon toskarctl:./cmd/devctl; do
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" \
    -o "$stage/${bin%%:*}.exe" "${bin#*:}"
done
cp -R web/dist/. "$stage/web/"
cp web/public/favicon.ico "$stage/toskar.ico"
out="$ROOT/dist/toskar-${VERSION}-windows-amd64-setup.exe"
makensis -V2 -DVERSION="$VERSION" -DFILEVERSION="$FILEVERSION" -DSTAGE="$stage" \
  -DICON="$ROOT/web/public/favicon.ico" -DOUT="$out" packaging/windows/toskar.nsi
ls -lh "$out"
