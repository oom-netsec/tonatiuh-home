#!/bin/bash
# Lo que CI exige al backend. Sin backend/ sale bien y lo dice.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/../.."
[ -f backend/go.mod ] || { echo "backend/ no existe todavía: nada que revisar"; exit 0; }
source release/entorno.sh; cd backend
malos=$(gofmt -l .); [ -z "$malos" ] || { echo "sin gofmt: $malos"; exit 1; }
go mod verify
go mod tidy -diff
go vet ./...
CGO_ENABLED=1 go test -race -timeout 10m ./...   # -race necesita cgo (gcc)
go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...   # solo compila; las imágenes las arma release/construir.sh
[ -x generar.sh ] || { echo "falta generar.sh: no se puede saber si lo generado corresponde al contrato"; exit 1; }
./generar.sh --comprobar
echo "backend: todo OK"
