#!/usr/bin/env bash
# Builds the server and the agent for the release platforms, and the test binaries for the lab.
set -euo pipefail
cd "$(dirname "$0")"
go=${GO:-go}
version=${VERSION:-dev}
export CGO_ENABLED=0 GOOS=linux
# Set GOCACHE to keep the build cache on another disk.
mkdir -p bin
for arch in ${ARCHS:-amd64 arm64}; do
  for cmd in myvm agent; do
    GOARCH=$arch "$go" build -trimpath -ldflags "-s -w -X myvm/internal/buildinfo.Version=$version" -o "bin/$cmd-$arch" "./cmd/$cmd"
  done
done
export GOARCH=$("$go" env GOHOSTARCH)
"$go" test -c -tags lab -o bin/lab.test ./lab
for cmd in receiver load; do
  "$go" build -trimpath -ldflags "-s -w" -o "bin/$cmd.new" "./lab/$cmd"
  mv -f "bin/$cmd.new" "bin/$cmd"
done
for pkg in store auth alert hub; do
  "$go" test -c -tags db -o "bin/$pkg.test" "./internal/$pkg"
done
# A new file, not an overwritten one: a lab container may still be running the old program.
for cmd in myvm agent; do
  cp "bin/$cmd-$GOARCH" "bin/$cmd.new"
  mv -f "bin/$cmd.new" "bin/$cmd"
done
