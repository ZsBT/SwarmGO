#!/bin/sh
# Compiler entrypoint for the swarmgo builder image.
# Expects the Go module at /src and writes the binary to /dist/swarmgo.
# Usage: build.sh [all|build|test|vet]   (default: all)

set -eu

cd /src

cmd="${1:-all}"
case "$cmd" in
  all|build|test|vet) ;;
  *)
    echo "usage: build.sh [all|build|test|vet]" >&2
    exit 2
    ;;
esac

unformatted="$(gofmt -l .)"
if [ -n "$unformatted" ]; then
  echo "gofmt: these files need formatting:" >&2
  echo "$unformatted" >&2
  exit 1
fi

case "$cmd" in
  all|vet) go vet ./... ;;
esac

case "$cmd" in
  all|test) go test ./... ;;
esac

case "$cmd" in
  all|build)
    mkdir -p /dist
    out=/dist/swarmgo
    if [ "${GOOS:-$(go env GOOS)}" = "windows" ]; then
      out=/dist/swarmgo.exe
    fi
    CGO_ENABLED=0 go build -trimpath -o "$out" .
    ;;
esac
