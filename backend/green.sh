#!/bin/bash
# green.sh: Backend end to end, offline. Exits 0 only if everything passes:
#   the contract (rules and generators), the same as CI (release/ci/backend.sh, without govulncheck, which needs the network) and the
#   guardian over the tree.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
if [ -f ../release/env.sh ]; then source ../release/env.sh; else source ../release/entorno.sh; fi # release-0.4 renamed it
export GOPROXY="file://$GOMODCACHE/cache/download" GOSUMDB=off # offline: modules come from the product's cache
step() { printf '\n== %s\n' "$1"; }
step "contract"
c=../release/contract; g=generate.sh; [ -d "$c" ] || { c=../release/contrato; g=generar.sh; }
(cd "$c" && node --test 2>&1 | tail -n 9 && bash "$g")
step "what CI runs: gofmt, modules, vet, tests (-race; integration without cache), arm64 and generated code up to date"
TONATIUH_SIN_RED=1 TONATIUH_OFFLINE=1 ../release/ci/backend.sh
step "guardian"
tree=$(mktemp -d); trap 'rm -rf "${tree:?}"' EXIT # what goes into the repo (without what is ignored, like node_modules)
(cd .. && git ls-files -co --exclude-standard -z | xargs -0 cp --parents -t "$tree")
../release/guardian/guardian.sh ${TONATIUH_LISTA_NEGRA:+--lista-negra "$TONATIUH_LISTA_NEGRA"} --arbol "$tree"
printf '\ngreen\n'
