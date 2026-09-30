#!/usr/bin/env bash
set -euo pipefail

export CGO_ENABLED=0
build_version=${VERSION:-dev}
mkdir -p dist
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64; do
  target_os=${target%/*}
  target_arch=${target#*/}
  binary_name="faqieh-${target_os}-${target_arch}"
  if [[ "$target_os" == windows ]]; then binary_name+=".exe"; fi
  printf 'Building %s (%s)\n' "$target" "$build_version"
  GOOS="$target_os" GOARCH="$target_arch" go build -trimpath \
    -ldflags="-s -w -X main.version=$build_version" -o "dist/$binary_name" .
done
cd dist
if command -v sha256sum >/dev/null; then
  sha256sum faqieh-* > SHA256SUMS
else
  shasum -a 256 faqieh-* > SHA256SUMS
fi
