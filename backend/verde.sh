#!/bin/bash
# verde.sh: lo de Backend de punta a punta, sin red. Sale 0 solo si todo pasa.
#   contrato (reglas y generadores), api.gen.go y copias al día, go vet, go test y el guardián del árbol.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
source ../release/entorno.sh
export GOPROXY="file://$GOMODCACHE/cache/download" GOSUMDB=off # sin red: los módulos salen de la caché del producto
paso() { printf '\n== %s\n' "$1"; }
paso "contrato"
(cd ../release/contrato && node --test 2>&1 | tail -n 9 && bash generar.sh)
paso "api.gen.go y copias del contrato al día"
./generar.sh --comprobar
paso "go vet"
go vet ./...
paso "go test"
go test ./...
paso "guardián"
arbol=$(mktemp -d); trap 'rm -rf "${arbol:?}"' EXIT # lo que va al repo (sin lo ignorado, como node_modules)
(cd .. && git ls-files -co --exclude-standard -z | xargs -0 cp --parents -t "$arbol")
../release/guardian/guardian.sh ${TONATIUH_LISTA_NEGRA:+--lista-negra "$TONATIUH_LISTA_NEGRA"} --arbol "$arbol"
printf '\nverde\n'
