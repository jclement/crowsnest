#!/bin/sh
# Called by mise, GoReleaser and the image builder before compiling the server.
set -eu
dir=cmd/crowsnest/bundle
mkdir -p "$dir"
for os in darwin linux windows; do
  for arch in amd64 arm64; do
    file="$dir/crowlink-$os-$arch"
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -ldflags="-s -w" -o "$file" ./cmd/crowlink
    gzip -nf "$file"
  done
done
if [ "${1:-}" != "--linux-host" ]; then
  dir=cmd/crowsnest/guestbundle
  mkdir -p "$dir"
  CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -tags guest -trimpath -ldflags="-s -w" -o "$dir/guest" ./cmd/crowsnest
  gzip -nf "$dir/guest"
fi
