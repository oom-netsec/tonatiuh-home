#!/bin/bash
# verde.sh: lo de Backend de punta a punta, sin red. Sale 0 solo si todo pasa.
#   contrato (reglas y generadores), lo mismo que la CI (release/ci/backend.sh, sin govulncheck, que necesita red) y el guardián del árbol.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
source ../release/entorno.sh
export GOPROXY="file://$GOMODCACHE/cache/download" GOSUMDB=off # sin red: los módulos salen de la caché del producto
paso() { printf '\n== %s\n' "$1"; }
paso "contrato"
(cd ../release/contrato && node --test 2>&1 | tail -n 9 && bash generar.sh)
paso "lo de la CI: gofmt, módulos, vet, test (-race; la integración sin caché), arm64 y lo generado al día"
TONATIUH_SIN_RED=1 ../release/ci/backend.sh
paso "guardián"
arbol=$(mktemp -d); trap 'rm -rf "${arbol:?}"' EXIT # lo que va al repo (sin lo ignorado, como node_modules)
(cd .. && git ls-files -co --exclude-standard -z | xargs -0 cp --parents -t "$arbol")
../release/guardian/guardian.sh ${TONATIUH_LISTA_NEGRA:+--lista-negra "$TONATIUH_LISTA_NEGRA"} --arbol "$arbol"
printf '\nverde\n'
