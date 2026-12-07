#!/bin/bash
# Genera internal/api/api.gen.go desde contrato/openapi.yaml.   Con --comprobar falla si lo guardado no está al día.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"; source ../release/entorno.sh
GENERADOR=github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.9.0
T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT
GOFLAGS="$GOFLAGS -mod=mod" go run "$GENERADOR" -config internal/api/generador.yaml -o "$T/api.gen.go" ../contrato/openapi.yaml
gofmt -w "$T/api.gen.go"
grep -E '^conector\.(campo|secreto)\.' ../contrato/textos/es.yaml >"$T/etiquetas.yaml" # las etiquetas en español de agregar aparato (0.2)
if [ "${1:-}" = --comprobar ]; then
  cmp -s "$T/api.gen.go" internal/api/api.gen.go || { echo "api.gen.go no está al día: corre backend/generar.sh" >&2; exit 1; }
  cmp -s ../contrato/plantillas.yaml internal/plantillas/plantillas.yaml || { echo "plantillas.yaml no está al día: corre backend/generar.sh" >&2; exit 1; }
  cmp -s ../contrato/conectores.yaml internal/conector/conectores.yaml || { echo "conectores.yaml no está al día: corre backend/generar.sh" >&2; exit 1; }
  cmp -s "$T/etiquetas.yaml" internal/conector/etiquetas.yaml || { echo "etiquetas.yaml no está al día: corre backend/generar.sh" >&2; exit 1; }
  echo "api.gen.go al día"
else
  cp "$T/api.gen.go" internal/api/api.gen.go
  cp ../contrato/plantillas.yaml internal/plantillas/plantillas.yaml
  cp ../contrato/conectores.yaml internal/conector/conectores.yaml
  cp "$T/etiquetas.yaml" internal/conector/etiquetas.yaml
fi
