#!/bin/bash
# Busca secretos en TODO el historial. Un falso positivo real lleva su huella (atada a su commit)
# en .gitleaksignore con su porqué, revisada en el PR.
set -euo pipefail
AQUI=$(dirname "$(readlink -f "$0")"); repo=$(readlink -f "${1:-$AQUI/../..}")
[ "$(git -C "$repo" rev-parse --is-shallow-repository)" = false ] || { echo "historial incompleto: no se puede afirmar que no hay secretos"; exit 1; }
"$("$AQUI/../herramientas/traer.sh" gitleaks)" git --redact --no-banner --exit-code 1 --gitleaks-ignore-path "$repo" "$repo"
