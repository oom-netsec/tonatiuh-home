#!/bin/bash
# Ensaya el commit actual y, solo si todo sale verde, deja el sello release/salida/ensayado-<commit>.
# Corre desde un clon limpio de ESE commit: la CI en la laptop, el paquete de las dos arquitecturas y la matriz de VMs.
# Uso: ensayar.sh
set -euo pipefail
# entorno limpio: ninguna variable de quien llama recorta o cambia el ensayo
# (the blacklist goes through: the CI requires it, audit 0.3 G1)
if [ "${ENSAYO_LIMPIO:-}" != "$$" ]; then exec env -i ENSAYO_LIMPIO="$$" HOME="${HOME:-}" PATH="$PATH" USER="${USER:-}" LOGNAME="${LOGNAME:-}" LANG="${LANG:-C.UTF-8}" TERM="${TERM:-dumb}" XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-}" TONATIUH_BLOCKLIST="${TONATIUH_BLOCKLIST:-${TONATIUH_LISTA_NEGRA:-}}" bash "$(readlink -f "$0")" "$@"; fi
[ -r "${TONATIUH_BLOCKLIST:-}" ] || { echo "missing blocklist: TONATIUH_BLOCKLIST=<readable file> (TONATIUH_LISTA_NEGRA also works until 1.0)" >&2; exit 1; }
export TONATIUH_BLOCKLIST
unset ENSAYO_LIMPIO
RAIZ=$(readlink -f "$(dirname "$(readlink -f "$0")")/.."); cd "$RAIZ"
# shellcheck source=entorno.sh
source release/entorno.sh
[ -z "$(git status --porcelain)" ] || { echo "hay cambios sin commit: se ensaya un commit" >&2; exit 1; }
for x in podman docker node go python3 jq; do command -v "$x" >/dev/null || { echo "falta $x: sin eso no hay sello" >&2; exit 1; }; done
commit=$(git rev-parse HEAD); T=$(mktemp -d "$TONATIUH_CACHE/tmp/ensayo.XXXXXX"); trap 'chmod -R u+w "${T:?}" 2>/dev/null; rm -rf "${T:?}"' EXIT
git clone -q --no-hardlinks "$RAIZ" "$T/repo"; git -C "$T/repo" checkout -q --detach "$commit"; git -C "$T/repo" config core.hooksPath .githooks; cd "$T/repo"
release/ci/todo.sh
release/construir.sh
# reproducible: the same commit built again in another clone (another path) gives the same package, byte for byte
git clone -q --no-hardlinks "$RAIZ" "$T/otro"; git -C "$T/otro" checkout -q --detach "$commit"
(cd "$T/otro" && release/construir.sh >/dev/null)
v=$(cat release/version); a=$(sha256sum <"release/salida/tonatiuh-$v.tar.gz"); b=$(sha256sum <"$T/otro/release/salida/tonatiuh-$v.tar.gz")
[ "$a" = "$b" ] || { echo "el paquete no es reproducible: dos construcciones del mismo commit dan ${a%% *} y ${b%% *}" >&2; exit 1; }
echo "  ✓ reproducible: two builds in two clones, the same package (${a%% *})"
rm -rf "${T:?}/otro"
# el paquete que se publica trae su suma al lado, y la suma coincide (lo que hará quien lo baje)
(cd release/salida && sha256sum -c "tonatiuh-$(cat ../version).tar.gz.sha256")
# la matriz de distros (Task 7): sin ella no hay sello
[ -x release/matriz/matriz.sh ] || { echo "falta release/matriz/matriz.sh: sin la matriz completa no hay sello" >&2; exit 1; }
release/matriz/matriz.sh --completa "release/salida/tonatiuh-$(cat release/version).tar.gz"
# el paquete que se probó y su suma, junto al sello: el clon se borra al salir, y lo que se publica es esto, no uno rehecho
v=$(cat release/version); mkdir -p "$RAIZ/release/salida"
cp "release/salida/tonatiuh-$v.tar.gz" "release/salida/tonatiuh-$v.tar.gz.sha256" "$RAIZ/release/salida/"
(cd "$RAIZ/release/salida" && sha256sum -c "tonatiuh-$v.tar.gz.sha256")
printf 'CI, paquete y matriz %s\npaquete %s %s\n' "$(date -u +%Y-%m-%dT%H:%MZ)" "$(cut -d' ' -f1 "$RAIZ/release/salida/tonatiuh-$v.tar.gz.sha256")" "tonatiuh-$v.tar.gz" >"$RAIZ/release/salida/ensayado-$commit"   # qué paquete se selló
echo "ensayado $commit en $((SECONDS / 60)) min"
