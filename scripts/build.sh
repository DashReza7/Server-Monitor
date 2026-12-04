#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
(cd web && npm ci && npm run build)
export CGO_ENABLED=0
for target in linux/amd64 linux/arm64 windows/amd64; do
  export GOOS="${target%/*}" GOARCH="${target#*/}"
  suffix=""; [[ "$GOOS" != windows ]] || suffix=".exe"
  mkdir -p "bin/${GOOS}-${GOARCH}"
  go build -trimpath -ldflags '-s -w' -o "bin/${GOOS}-${GOARCH}/infmonitor${suffix}" ./cmd/server
  go build -trimpath -ldflags '-s -w' -o "bin/${GOOS}-${GOARCH}/infmonitor-agent${suffix}" ./cmd/agent
done
