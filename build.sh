#!/bin/bash
set -eu
docker run --rm -v "$PWD:/src" -w /src -u "$(id -u):$(id -g)" -e HOME=/tmp -e CGO_ENABLED=0 golang:1.25-alpine sh -ec 'gofmt -w src/*.go; go test ./...; go build -trimpath -ldflags="-s -w" -o ./dist/tailsync ./src'
