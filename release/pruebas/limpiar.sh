#!/bin/bash
# limpiar.sh y entorno.sh con HOME de mentira: lo que debe irse se va, y nada más. Docker y podman son de mentira también.
# shellcheck disable=SC2015  # «prueba && prueba || mal»: mal termina todo
set -euo pipefail
L=$(readlink -f "$(dirname "$0")/../limpiar.sh"); E=$(dirname "$L")/entorno.sh; T=$(mktemp -d); trap 'chmod -R u+w "${T:?}"; rm -rf "${T:?}"' EXIT
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; cat "$T/s" 2>/dev/null || true; exit 1; }
mkdir "$T/bin"; for m in docker podman; do printf '#!/bin/sh\necho "%s $*" >>"%s/motores"\n' $m "$T" >"$T/bin/$m"; chmod +x "$T/bin/$m"; done; export PATH="$T/bin:$PATH"
corre() { env HOME="$H" "${@:2}" bash "$L" ${1:+"$1"} >"$T/s" 2>&1; }
huella() { (cd "$H" && find . -not -path './.cache/tonatiuh-producto/tmp*' -printf '%p %y %m\n' | sort | sha256sum); }
H="$T/casa con espacios y 'comillas'"; C="$H/.cache/tonatiuh-producto"; R="$H/tonatiuh-wt/rama uno"
mkdir -p "$C"/{go,mod/x,npm,tmp/viejo,tmp/nuevo,herramientas} "$R"/{release/salida,frontend/build,frontend/.svelte-kit,legado/app/dist,marca/dist,.git} "$H/tonatiuh/release" "$H/tonatiuh/frontend/build" "$H/ajeno/frontend/build" "$H/ajeno/release/salida/v" "$H/.cache/go-build" "$H/go/pkg/mod"
git init -q "$H/tonatiuh"; echo x >"$C/mod/x/solo-lectura"; chmod 555 "$C/mod/x"; head -c 3000000 /dev/zero >"$C/go/grande"; head -c 3000000 /dev/zero >"$H/.cache/go-build/ajena"
for i in 1 2 3 4; do mkdir "$R/release/salida/v$i"; touch -d "-2$i days" "$R/release/salida/v$i"; done; mkdir "$R/release/salida/v5-ensayo" "$R/release/salida/v6"; touch -d '-3 days' "$R/release/salida/v5-ensayo"
for i in instalada vuelta seis deotro; do mkdir "$R/release/salida/w$i"; printf 'commit=%s\n' "$(sha1sum <<<"$i" | cut -c1-40)" >"$R/release/salida/w$i/version.txt"; touch -d '-30 days' "$R/release/salida/w$i"; done   # viejas, pero son la vuelta atrás
mkdir -p "$H/.local/share/tonatiuh" "$R/release"; printf 'actual wotra-cosa %s\nanterior wvuelta 0000\n' "$(sha1sum <<<deotro | cut -c1-40)" >"$H/.local/share/tonatiuh/desplegada"; sha1sum <<<instalada | cut -c1-40 >"$R/release/instalada"; echo wseis >"$H/antes-de-6"
echo sello >"$R/release/salida/ensayado-abc"; touch -d '-40 days' "$R/release/salida/ensayado-abc"
touch -d '-9 days' "$R/frontend/build" "$R/legado/app/dist" "$R/marca/dist" "$H/ajeno/frontend/build" "$H/ajeno/release/salida/v" "$H/tonatiuh/frontend/build" "$C/tmp/viejo"
ln -s "$H/ajeno" "$H/tonatiuh-wt/enlace"; mkdir "$H/importante"; echo no >"$H/importante/f"; ln -s "$H/importante" "$C/tmp/enlace"; touch -h -d '-1 day' "$C/tmp/enlace"

a=$(huella); corre --ver || mal "--ver"; [ "$a" = "$(huella)" ] && [ -d "$C/tmp/viejo" ] || mal "--ver borró algo"; grep -q 'quita .*rama uno/frontend/build' "$T/s" || mal "--ver no dijo qué"; bien "--ver no borra nada"
if grep -E 'prune|rmi?( |$)' "$T/motores"; then mal "--ver tocó imágenes"; fi; bien "--ver no toca imágenes"
: >"$T/motores"; cp "$(command -v sleep)" "$T/bin/compile"; env GOCACHE="$C/go" TONATIUH_CACHE="$C" "$T/bin/compile" 60 & P=$!; sleep 0.2
corre '' TOPE_GO_MB=1 TOPE_MOD_MB=0 || mal "limpiar compilando"; kill $P; wait $P 2>/dev/null || true
[ -e "$C/go/grande" ] && [ -e "$C/mod/x" ] && grep -q 'compilación en curso' "$T/s" || mal "vació la caché a media compilación"; bien "con una compilación en curso no toca las cachés"
: >"$T/motores"; mkdir -p "$C/tmp/viejo"; touch -d '-9 days' "$C/tmp/viejo"
corre '' TOPE_GO_MB=1 TOPE_MOD_MB=0 || mal "limpiar"
for f in "$C/go/grande" "$C/mod/x" "$C/tmp/viejo" "$R/frontend/build" "$H/tonatiuh/frontend/build" "$R/release/salida/v3" "$R/release/salida/v4" "$R/release/salida/v5-ensayo"; do [ ! -e "$f" ] || mal "debía irse: $f"; done; bien "se va lo que pasa de su tope o de su edad"
for f in "$C/tmp/nuevo" "$C/herramientas" "$R/frontend/.svelte-kit" "$R/release/salida/v1" "$R/release/salida/v2" "$R/release/salida/v6" "$R/release/salida/winstalada" "$R/release/salida/wvuelta" "$R/release/salida/wseis" "$R/release/salida/wdeotro" "$R/release/salida/ensayado-abc" "$R/legado/app/dist" "$R/marca/dist" "$H/ajeno/frontend/build" "$H/ajeno/release/salida/v" "$H/.cache/go-build/ajena" "$H/go/pkg/mod" "$H/importante/f" "$C/go"; do [ -e "$f" ] || mal "no debía irse: $f"; done; bien "lo ajeno, lo nuevo y lo enlazado se quedan"
if grep -E 'prune' "$T/motores" | grep -v 'image prune -af --filter label=proyecto=tonatiuh-producto --filter until=168h'; then mal "prune sin nuestra etiqueta"; fi
if grep -E 'system|volume|builder|network|container|rmi?( |$)' "$T/motores"; then mal "toca más que imágenes"; fi; [ "$(grep -c prune "$T/motores")" = 2 ] || mal "no limpió las imágenes"; bien "solo imágenes con proyecto=tonatiuh-producto"
corre '' || mal "segunda vez"; bien "correrlo dos veces no falla"
rechaza() { if "${@:2}" >"$T/s" 2>&1; then mal "$1: debía negarse"; fi; bien "$1"; }
rechaza "HOME vacío" env HOME= bash "$L"; rechaza "sin HOME" env -u HOME bash "$L"; rechaza "HOME=/" env HOME=/ bash "$L" --ver; rechaza "HOME relativo" env HOME=casa bash "$L"
rechaza "tope vacío que no es número" env HOME="$H" TOPE_GO_MB=x bash "$L"; rechaza "opción desconocida" env HOME="$H" bash "$L" --todo
rechaza "entorno.sh con HOME vacío" env HOME= bash -c "set -e; source '$E'"; rechaza "entorno.sh sin HOME" env -u HOME bash -c "set -e; source '$E'"
H2="$T/casa2"; mkdir -p "$H2/.cache" "$H2/fuera/tmp/x"; ln -s "$H2/fuera" "$H2/.cache/tonatiuh-producto"; touch -d '-9 days' "$H2/fuera/tmp/x"
rechaza "caché que es un enlace a otro lado" env HOME="$H2" bash "$L"; [ -d "$H2/fuera/tmp/x" ] || mal "borró a través del enlace"; bien "no borra a través de enlaces"
H=$T/casa3; mkdir "$H"; corre '' || mal "casa nueva"; bien "en una casa nueva no falla"
