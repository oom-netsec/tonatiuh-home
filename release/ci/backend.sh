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
# -race necesita cgo (gcc). La integración compila ./cmd/... con go build al correr: la caché de go test no ve esos cambios y
# repetiría un «ok» viejo, así que va siempre con -count=1.
mapfile -t paquetes < <(go list ./... | grep -v '/internal/integracion$')
[ "${#paquetes[@]}" -gt 0 ] || { echo "go list no dio paquetes"; exit 1; }
CGO_ENABLED=1 go test -race -timeout 10m "${paquetes[@]}"
CGO_ENABLED=1 go test -race -count=1 -timeout 10m ./internal/integracion
if [ "${TONATIUH_SIN_RED:-}" = 1 ]; then
  echo "govulncheck: se salta sin red (TONATIUH_SIN_RED=1); la CI lo corre"
else
  go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 ./...
fi
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build ./...   # solo compila; las imágenes las arma release/construir.sh
[ -x generar.sh ] || { echo "falta generar.sh: no se puede saber si lo generado corresponde al contrato"; exit 1; }
./generar.sh --comprobar
echo "backend: todo OK"
