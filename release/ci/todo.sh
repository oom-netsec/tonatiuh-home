#!/bin/bash
# La CI en la laptop: los mismos trabajos, en el mismo orden y con las mismas órdenes que .github/workflows/ci.yml (lo vigila pruebas/todo_test.py).
# Corre sobre un clon limpio del commit actual, con su historial; se detiene en la primera falla; no instala nada global.
# Uso: todo.sh [--lista]
set -euo pipefail
PASOS='contrato|release/contrato|npm ci --no-fund
contrato|release/contrato|npm test
contrato|release/contrato|npm run generar
contrato|.|release/pruebas/contrato-rojo.sh
legado|.|pip install --no-cache-dir --require-hashes -r release/ci/requisitos-legado.txt
legado|.|legado/casa-panel/verificar.sh
legado|.|legado/app/verificar.sh
legado|.|bash release/verificar-repo.sh --solo-repo
backend|.|release/ci/backend.sh
frontend|.|release/ci/frontend.sh
release|.|release/ci/release.sh
secretos|.|release/ci/secretos.sh'
case "${1:-}" in --lista) echo "$PASOS"; exit;; '') ;; *) sed -n '2,4p' "$0" >&2; exit 2;; esac
RAIZ=$(readlink -f "$(dirname "$(readlink -f "$0")")/../.."); cd "$RAIZ"
# shellcheck source=../entorno.sh
source release/entorno.sh
[ -z "$(git status --porcelain)" ] || { echo "hay cambios sin commit: la CI corre sobre un commit" >&2; exit 1; }
quiere() { sed -n "s/^  $1: \"\(.*\)\"/\1/p" .github/workflows/ci.yml; }
[ "go$(quiere GO_VERSION)" = "$(go env GOVERSION)" ] && [ "v$(quiere NODE_VERSION)" = "$(node --version)" ] || { echo "Go o Node no son los del workflow ($(quiere GO_VERSION), $(quiere NODE_VERSION))" >&2; exit 1; }
T=$(mktemp -d "$TONATIUH_CACHE/tmp/todo.XXXXXX"); trap 'rm -rf "${T:?}"' EXIT
git clone -q --no-hardlinks "$RAIZ" "$T/repo"; git -C "$T/repo" checkout -q --detach "$(git rev-parse HEAD)"
# el Python del workflow: si uv está, en la caché de Tonatiuh; si no, se usa el de aquí y se DICE
PYTHON=3.13; py=$(command -v "python$PYTHON" || true); distinto=
if [ -z "$py" ] && command -v uv >/dev/null; then
  export UV_PYTHON_INSTALL_DIR="$TONATIUH_CACHE/python" UV_CACHE_DIR="$TONATIUH_CACHE/uv"
  py=$(uv python install -q --no-bin "$PYTHON" && uv python find --managed-python "$PYTHON") || py=
fi
[ -n "$py" ] || { py=python3; distinto=" · OJO: $(python3 --version) aquí, $PYTHON en el workflow"; }
"$py" -m venv "$T/venv"; export PATH="$T/venv/bin:$PATH" PIP_DISABLE_PIP_VERSION_CHECK=1   # pip instala ahí, y ahí muere
echo "CI en la laptop: $(git rev-parse --short HEAD) · $(go env GOVERSION) · node $(node --version) · $(python3 --version)"
while IFS='|' read -r trabajo carpeta orden <&3; do
  t0=$SECONDS
  if (cd "$T/repo/$carpeta" && bash -eo pipefail -c "$orden") >"$T/salida" 2>&1 </dev/null; then echo "  ✓ $trabajo: $orden ($((SECONDS - t0)) s)"
  else echo "  ✗ $trabajo: $orden"; tail -40 "$T/salida"; exit 1; fi
done 3<<<"$PASOS"
[ -z "$(git -C "$T/repo" status --porcelain)" ] || { echo "  ✗ la CI cambió archivos del repo:"; git -C "$T/repo" status --short | head; exit 1; }
echo "CI en la laptop: todo OK ($SECONDS s)$distinto"
