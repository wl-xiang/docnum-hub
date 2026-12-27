#!/usr/bin/env sh
set -eu

ROOT="$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)"
cd "$ROOT"

GOOS_NATIVE="$(go env GOOS)"
GOARCH_NATIVE="$(go env GOARCH)"
echo "Native target: ${GOOS_NATIVE}/${GOARCH_NATIVE} (CGO_ENABLED=0)"

echo "==> Frontend build (tsc + vite + Chrome 82 gate)"
(cd web && npm run build)

echo "==> Backend tests"
go vet ./cmd/... ./internal/...
go test ./... -count=1

mkdir -p bin
EXT=""
if [ "$GOOS_NATIVE" = "windows" ]; then EXT=".exe"; fi
COMMIT="$(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
BUILDTIME="$(date -Iseconds 2>/dev/null || date)"

unset GOOS GOARCH || true
CGO_ENABLED=0 go build -trimpath \
  -ldflags "-s -w -X main.version=0.1.0 -X main.gitCommit=${COMMIT} -X main.buildTime=${BUILDTIME}" \
  -o "bin/docnumhub${EXT}" ./cmd/docnumhub

./bin/docnumhub${EXT} version
