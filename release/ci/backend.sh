#!/bin/bash
# What CI requires of the backend. Without backend/ it passes and says so.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/../.."
[ -f backend/go.mod ] || { echo "backend/ does not exist yet: nothing to check"; exit 0; }
source release/env.sh; cd backend
malos=$(gofmt -l .); [ -z "$malos" ] || { echo "not gofmt'ed: $malos"; exit 1; }
go mod verify
go mod tidy -diff
go vet ./...
# -race needs cgo (gcc). The integration tests build ./cmd/... with go build while they run: go test's cache does not see those
# changes and would repeat an old «ok», so they always run with -count=1.
mapfile -t paquetes < <(go list ./... | grep -v '/internal/integration$')
[ "${#paquetes[@]}" -gt 0 ] || { echo "go list gave no packages"; exit 1; }
CGO_ENABLED=1 go test -race -timeout 25m "${paquetes[@]}"
CGO_ENABLED=1 go test -race -count=1 -timeout 25m ./internal/integration
# TONATIUH_OFFLINE (TONATIUH_SIN_RED until 1.0): no network, so no govulncheck; the full CI runs it
if [ "${TONATIUH_OFFLINE:-${TONATIUH_SIN_RED:-}}" = 1 ]; then
  echo "govulncheck: skipped without network (TONATIUH_OFFLINE=1); the full CI runs it"
else
  go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
fi
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...   # only builds; the images are made by release/build.sh
[ -x generate.sh ] || { echo "generate.sh is missing: there is no way to know whether the generated code matches the contract"; exit 1; }
./generate.sh --check
echo "backend: all OK"
