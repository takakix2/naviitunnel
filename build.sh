#!/bin/sh
# Builds dist/: nlink for this computer, and the Linux and Mac programs that  nlink add  puts on machines.
set -eu
cd "$(dirname "$0")"
export CGO_ENABLED=0
go run ./release quic
for arch in amd64 arm64; do
  GOOS=linux GOARCH=$arch go build -trimpath -ldflags="-s -w" -modfile dist/go.mod -o "dist/nlink-linux-$arch" .
  GOOS=darwin GOARCH=$arch go build -trimpath -ldflags="-s -w" -modfile dist/go.mod -o "dist/nlink-mac-$arch" .
done
go build -trimpath -ldflags="-s -w" -modfile dist/go.mod -o "dist/nlink$(go env GOEXE)" .
ls -l dist
