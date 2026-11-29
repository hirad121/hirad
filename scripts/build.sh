#!/usr/bin/env bash
# Build hirad for one target with version info. One script for CI and releases, so
# what CI tests is built exactly like what we ship.
# Usage: bash scripts/build.sh <goos> <goarch> <version> <output-file>
set -euo pipefail

if [ "$#" -ne 4 ]; then
  echo "usage: bash scripts/build.sh <goos> <goarch> <version> <output-file>" >&2
  exit 2
fi
goos="$1" goarch="$2" version="$3" out="$4"

pkg="github.com/hirad121/hirad/internal/version"
commit="$(git rev-parse --short=12 HEAD)"
# Commit time, not build time: the same commit gives the same binary.
date="$(git show -s --format=%cI HEAD)"

CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -trimpath \
  -ldflags "-s -w -X ${pkg}.Version=${version} -X ${pkg}.Commit=${commit} -X ${pkg}.Date=${date}" \
  -o "$out" ./cmd/hirad
