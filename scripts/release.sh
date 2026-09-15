#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
: "${VERSION:?请设置 VERSION，例如 v1.0.0}"
[[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo '仅支持 v主版本.次版本.修订号'; exit 1; }
release_commit=$(git rev-parse HEAD)
release_time=$(date -u +%Y-%m-%dT%H:%M:%SZ)
mkdir -p build/release
rm -f build/release/nginx_web_ui-* build/release/SHA256SUMS
for release_arch in amd64 arm64; do
  CGO_ENABLED=0 GOOS=linux GOARCH="$release_arch" go build -trimpath \
    -ldflags="-s -w -X nginx_web_ui/internal/version.Version=$VERSION -X nginx_web_ui/internal/version.Commit=$release_commit -X nginx_web_ui/internal/version.BuildTime=$release_time" \
    -o "build/release/nginx_web_ui-linux-$release_arch" .
done
cd build/release
if command -v sha256sum >/dev/null; then
  sha256sum nginx_web_ui-* > SHA256SUMS
else
  shasum -a 256 nginx_web_ui-* > SHA256SUMS
fi
