#!/bin/bash
# Does the contract generate code that compiles? Everything goes to a temporary folder: each session generates its own.
# CONTRACT_ROOT: another checkout's root whose contract/ is checked; by default, this repository's.
set -euo pipefail
cd "$(dirname "$0")"; T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT
API=$(readlink -f "${CONTRACT_ROOT:-../..}/contract/openapi.yaml")
npx openapi-typescript "$API" -o "$T/api.ts" >/dev/null && npx tsc --noEmit --strict --target es2022 "$T/api.ts" && echo "  ✓ TypeScript"
mkdir -p "$T/go/api" && cd "$T/go" && go mod init x >/dev/null 2>&1
go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0 -generate types,std-http,strict-server,spec -package api -o api/api.gen.go "$API"
go mod tidy >/dev/null 2>&1 && go vet ./... && echo "  ✓ Go"
