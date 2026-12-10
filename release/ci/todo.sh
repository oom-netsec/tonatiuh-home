#!/bin/bash
# La CI en la laptop (no hay CI de pago): sobre un clon limpio del commit actual, con su historial; se detiene en la primera falla
# y no instala nada global. Uso: todo.sh [--lista]
set -euo pipefail
PASOS='guardián|.|release/guardian/guardian.sh --lista-negra "$TONATIUH_BLOCKLIST" --rango HEAD
guardián|.|release/guardian/guardian.sh --lista-negra "$TONATIUH_BLOCKLIST" --arbol .
contrato|release/contrato|npm ci --no-fund
contrato|release/contrato|npm test
contrato|release/contrato|npm run generar
contrato|.|release/pruebas/contrato-rojo.sh
backend|.|release/ci/backend.sh
frontend|.|release/ci/frontend.sh
release|.|release/ci/release.sh
secretos|.|release/ci/secretos.sh'
case "${1:-}" in --lista) echo "$PASOS"; exit;; '') ;; *) sed -n '2,3p' "$0" >&2; exit 2;; esac
TONATIUH_BLOCKLIST=${TONATIUH_BLOCKLIST:-${TONATIUH_LISTA_NEGRA:-}}   # 0.4: TONATIUH_LISTA_NEGRA is an alias until 1.0
# the blocklist is required: without it the house's data would not be looked for (audit 0.3, G1)
[ -r "${TONATIUH_BLOCKLIST:-}" ] || { echo "todo.sh is for maintainers: it needs their private blacklist (TONATIUH_BLOCKLIST=<readable file>). Contributors: run release/ci/backend.sh, release/ci/frontend.sh, release/ci/release.sh and release/guardian/guardian.sh --arbol . (see CONTRIBUTING.md)" >&2; exit 1; }
export TONATIUH_BLOCKLIST
RAIZ=$(readlink -f "$(dirname "$(readlink -f "$0")")/../.."); cd "$RAIZ"
# the hooks have to be on: without core.hooksPath a commit, a merge or a push skips the guardian (audit 0.3)
[ "$(git config core.hooksPath)" = .githooks ] || { echo "todo.sh: the hooks are off; maintainers turn them on with: git config core.hooksPath .githooks" >&2; exit 1; }
# shellcheck source=../entorno.sh
source release/entorno.sh
[ -z "$(git status --porcelain)" ] || { echo "todo.sh: there are uncommitted changes; the CI runs on a commit" >&2; exit 1; }
T=$(mktemp -d "$TONATIUH_CACHE/tmp/todo.XXXXXX"); trap 'rm -rf "${T:?}"' EXIT
git clone -q --no-hardlinks "$RAIZ" "$T/repo"; git -C "$T/repo" checkout -q --detach "$(git rev-parse HEAD)"
echo "CI en la laptop: $(git rev-parse --short HEAD) · $(go env GOVERSION) · node $(node --version) · $(python3 --version)"
while IFS='|' read -r trabajo carpeta orden <&3; do
  t0=$SECONDS
  if (cd "$T/repo/$carpeta" && bash -eo pipefail -c "$orden") >"$T/salida" 2>&1 </dev/null; then echo "  ✓ $trabajo: $orden ($((SECONDS - t0)) s)"
  else echo "  ✗ $trabajo: $orden"; tail -40 "$T/salida"; exit 1; fi
done 3<<<"$PASOS"
[ -z "$(git -C "$T/repo" status --porcelain)" ] || { echo "  ✗ la CI cambió archivos del repo:"; git -C "$T/repo" status --short | head; exit 1; }
echo "CI en la laptop: todo OK ($SECONDS s)"
