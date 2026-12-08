#!/bin/bash
# El guardián sobre una SBOM: se excluyen SOLO los fileName del catálogo de zonas de tzdata (usr/share/zoneinfo/, con right/ y posix/
# debajo); todo lo demás se revisa con la lista negra. Con una SBOM y una lista negra de mentira.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; fallos=0
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "SBOM para el guardián"
echo "Ciudad_Falsa" >"$tmp/negra"
revisa() { # $1: la SBOM en JSON; sale 0 si el guardián (con la lista negra) no encuentra nada en ella ya filtrada
  rm -rf "$tmp/a"; mkdir -p "$tmp/a"; printf '%s' "$1" >"$tmp/x.spdx.json"
  python3 -I "$R/release/imagen-sd/sbom-para-guardian.py" "$tmp/x.spdx.json" >"$tmp/a/x.spdx.txt" || return 2
  ! "$R/release/guardian/guardian.sh" --lista-negra "$tmp/negra" --arbol "$tmp/a" 2>/dev/null | grep -q ':lista-negra'
}
zona='{"name":"tonatiuh-producto/nucleo","packages":[{"name":"tzdata","versionInfo":"2026a"}],"files":[{"fileName":"usr/share/zoneinfo/America/Ciudad_Falsa"},{"fileName":"usr/share/zoneinfo/right/America/Ciudad_Falsa"},{"fileName":"usr/share/zoneinfo/posix/America/Ciudad_Falsa"}]}'
revisa "$zona" && bien "el término en el catálogo de zoneinfo (y en right/ y posix/) pasa" || mal "zoneinfo no pasó"
revisa '{"name":"Ciudad_Falsa","files":[]}' && mal "el término en name debía salir rojo" || bien "el término en name: rojo"
revisa '{"packages":[{"name":"x","versionInfo":"1-Ciudad_Falsa"}]}' && mal "el término en una versión debía salir rojo" || bien "el término en una versión: rojo"
revisa '{"files":[{"fileName":"etc/Ciudad_Falsa.conf"}]}' && mal "el término en otra ruta debía salir rojo" || bien "el término en otra ruta: rojo"
revisa '{"files":[{"fileName":"opt/usr/share/zoneinfo/Ciudad_Falsa"}]}' && mal "zoneinfo fuera de usr/share debía salir rojo" || bien "zoneinfo fuera de usr/share/: rojo"
revisa '{"files":[{"fileName":"usr/share/zoneinfo/x","comment":"Ciudad_Falsa"}]}' && mal "el término en otro campo del mismo archivo debía salir rojo" || bien "el término en otro campo del mismo archivo: rojo"
revisa '{"files":[{"comment":"usr/share/zoneinfo/Ciudad_Falsa"}]}' && mal "una ruta de zoneinfo fuera de fileName debía salir rojo" || bien "la ruta de zoneinfo en otro campo: rojo"
revisa '{"files":[{"fileName":"usr/share/zoneinfoX/Ciudad_Falsa"}]}' && mal "zoneinfo sin la diagonal debía salir rojo" || bien "zoneinfoX (sin la diagonal): rojo"
revisa '{"files":[{"fileName":"usr/share/zoneinfo/../Ciudad_Falsa"}]}' && mal "zoneinfo con .. debía salir rojo" || bien "zoneinfo/../: rojo"
revisa '{"files":[{"xfileName":"usr/share/zoneinfo/Ciudad_Falsa"}]}' && mal "un campo que solo termina en fileName debía salir rojo" || bien "un campo xfileName: rojo"

echo; [ "$fallos" = 0 ] && echo "SBOM: todo verde" || echo "SBOM: $fallos rojos"; exit "$fallos"
