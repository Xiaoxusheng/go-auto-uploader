#!/bin/bash
set -e

APP_NAME="uploader"
CLI_NAME="ucli"

echo "Building binaries..."

CGO_ENABLED=0 go build -trimpath -o "$APP_NAME" -ldflags "-w -s" ./cmd/uploader
CGO_ENABLED=0 go build -trimpath -o "$CLI_NAME" -ldflags "-w -s" ./cmd/ucli

echo "Build success!"
echo "Binaries: ./$APP_NAME ./$CLI_NAME"
ls -lh "./$APP_NAME" "./$CLI_NAME"
