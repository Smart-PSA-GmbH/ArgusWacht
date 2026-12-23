#!/usr/bin/env bash
# Copyright (c) 2026 Smart PSA GmbH
# SPDX-License-Identifier: MIT

# Build a candidate without tagging, loading images or publishing.
set -euo pipefail
cd "$(dirname "$0")/../.."
version=$(<VERSION)
[[ "$version" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)-rc\.[1-9][0-9]*$ ]] || { echo "Invalid VERSION" >&2; exit 1; }
[[ $# -eq 0 || ( $# -eq 1 && "$1" == "--mobile" ) ]] || { echo "Usage: tools/release/build.sh [--mobile]" >&2; exit 1; }
rev=$(git rev-parse --verify HEAD)
clean() {
  [[ -z "$(git status --porcelain)" && "$(git rev-parse HEAD)" == "$rev" ]] || {
    echo 'Build from a clean, unchanged Git checkout.' >&2
    exit 1
  }
}
clean
out="${ARGUSWACHT_RELEASE_OUT:-bin/releases}"
mkdir -p "$out"
out=$(cd "$out" && pwd)
[[ ! -e "$out/$version" ]] || { echo "Output already exists: $out/$version" >&2; exit 1; }
stage=$(mktemp -d "$out/.staging-XXXXXXXX")
trap 'rm -rf "$stage"' EXIT

go mod verify
go vet ./...
go test -count=1 ./...
for arch in amd64 arm64; do
  docker buildx build --platform "linux/$arch" --provenance=false \
    --build-arg "REVISION=$rev" --tag "arguswacht:$version" \
    --output "type=docker,dest=$stage/$arch.tar" .
done
clean
go run ./tools/release -out "$stage/packages" -docker-amd64 "$stage/amd64.tar" -docker-arm64 "$stage/arm64.tar"
candidate="$stage/packages/$version"
verify() {
  if command -v sha256sum >/dev/null; then
    sha256sum -c SHA256SUMS
  else
    shasum -a 256 -c SHA256SUMS
  fi
}
(cd "$candidate" && verify)
if [[ "${1:-}" == "--mobile" ]]; then
  ARGUSWACHT_MOBILE_OUT="$stage/mobile" ./mobile/tool/build-candidate.sh all
  mv "$stage/mobile/$version" "$candidate/mobile"
  (cd "$candidate/mobile" && verify)
fi
clean
mv "$candidate" "$out/$version"
printf 'Local candidate %s at %s/%s\n' "$rev" "$out" "$version"
