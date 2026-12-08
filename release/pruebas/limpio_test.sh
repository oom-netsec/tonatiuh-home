#!/bin/bash
# limpio.sh: en lo que se publica no puede ir nada de la laptop que lo armó (su $HOME, su usuario, su nombre de equipo) ni rutas de
# construcción (la caché, los temporales de construir), tampoco dentro de los tar y tar.gz, a cualquier profundidad. Con términos de
# mentira (TONATIUH_PRIVADOS), para no poner los de verdad en el repo.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; fallos=0
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "limpio"
export TONATIUH_PRIVADOS="/home/fulano fulano equipo-de-fulano"
limpio() { "$R/release/limpio.sh" "$1" >"$tmp/s" 2>&1; }
caso() { rm -rf "$tmp/d"; mkdir -p "$tmp/d"; echo "nada raro" >"$tmp/d/version.txt"; }
caso; limpio "$tmp/d" && bien "algo limpio pasa" || mal "algo limpio no pasó: $(cat "$tmp/s")"
caso; echo '{"name":"/home/fulano/.cache/x/una.tar"}' >"$tmp/d/a.spdx.json"
limpio "$tmp/d" && mal "con \$HOME en un archivo debía fallar" || { grep -q 'a.spdx.json' "$tmp/s" && bien "\$HOME en un archivo: falla y dice cuál" || mal "no dijo cuál: $(cat "$tmp/s")"; }
caso; echo 'hecho por fulano' >"$tmp/d/x.txt"; limpio "$tmp/d" && mal "con el usuario debía fallar" || bien "el usuario: falla"
caso; echo 'en equipo-de-fulano' >"$tmp/d/x.txt"; limpio "$tmp/d" && mal "con el nombre de equipo debía fallar" || bien "el nombre de equipo: falla"
caso; echo 'layer de /var/x/.cache/tonatiuh-producto/tmp/construir.Ab12/y' >"$tmp/d/x.txt"; limpio "$tmp/d" && mal "con una ruta de construcción debía fallar" || bien "una ruta de construcción: falla"
# dentro de un tar.gz que tiene un tar que tiene el archivo (como las imágenes del paquete)
caso; mkdir -p "$tmp/i/capa"; echo "ruta /home/fulano/src" >"$tmp/i/capa/f"; tar -C "$tmp/i/capa" -cf "$tmp/i/capa.tar" f
tar -C "$tmp/i" -czf "$tmp/i/img.tar.gz" capa.tar; tar -C "$tmp/i" -cf "$tmp/d/imagenes.tar" img.tar.gz
limpio "$tmp/d" && mal "dentro de tar → tar.gz → tar debía fallar" || { grep -q 'imagenes.tar' "$tmp/s" && bien "dentro de tar → tar.gz → tar: falla y dice dónde" || mal "no dijo dónde: $(cat "$tmp/s")"; }
caso; tar -C "$tmp/d" -czf "$tmp/p.tar.gz" version.txt; mkdir -p "$tmp/e"; cp "$tmp/p.tar.gz" "$tmp/e/"; limpio "$tmp/e" && bien "un tar.gz limpio pasa" || mal "tar.gz limpio no pasó: $(cat "$tmp/s")"
echo; [ "$fallos" = 0 ] && echo "limpio: todo verde" || echo "limpio: $fallos rojos"; exit "$fallos"
