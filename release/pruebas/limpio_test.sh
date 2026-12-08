#!/bin/bash
# limpio.sh: en lo que se publica no puede ir nada de la laptop que lo armó (su $HOME, su usuario, su nombre de equipo) ni rutas de
# construcción, en ninguna vía: contenido, cabeceras del tar (uname/gname), nombres de archivos y carpetas, destinos de enlaces,
# archivos sin permiso, y dentro de tar, gzip, xz, zstd, bzip2 y zip a cualquier profundidad. Falla cerrado: lo que no puede leer o
# abrir es rojo. Con términos de mentira (TONATIUH_PRIVADOS, que solo vale con TONATIUH_PRUEBA=1).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'chmod -R u+rwX "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT; fallos=0
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "limpio"
export TONATIUH_PRUEBA=1 TONATIUH_PRIVADOS="/home/fulano fulano equipo-de-fulano"
limpio() { "$R/release/limpio.sh" "$1" >"$tmp/s" 2>&1; }
d=$tmp/d
caso() { chmod -R u+rwX "$tmp" 2>/dev/null; rm -rf "$d" "$tmp/w"; mkdir -p "$d" "$tmp/w"; echo "nada raro" >"$d/version.txt"; }
rojo() { if limpio "$d"; then mal "$1: debía salir rojo"; else bien "$1: rojo"; fi; }
verde() { if limpio "$d"; then bien "$1: pasa"; else mal "$1: no pasó: $(head -2 "$tmp/s")"; fi; }

caso; verde "algo limpio"
caso; echo '{"name":"/home/fulano/.cache/x/una.tar"}' >"$d/a.spdx.json"; rojo "\$HOME en un archivo"; grep -q 'a.spdx.json' "$tmp/s" && bien "y dice cuál" || mal "no dijo cuál"
caso; echo 'hecho por fulano' >"$d/x.txt"; rojo "el usuario"
caso; echo 'en equipo-de-fulano' >"$d/x.txt"; rojo "el nombre de equipo"
caso; echo 'capa de /var/x/.cache/tonatiuh-producto/tmp/construir.Ab12/y' >"$d/x.txt"; rojo "una ruta de construcción"
# el tar en crudo: el usuario en la cabecera (uname/gname), aunque los archivos de dentro estén limpios
caso; echo limpio >"$tmp/w/f"; tar -C "$tmp/w" --owner=fulano:1000 --group=fulano:1000 -cf "$d/p.tar" f; rojo "el usuario en la cabecera del tar"
caso; mkdir -p "$tmp/w/fulano"; echo limpio >"$tmp/w/fulano/f"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/p.tar" fulano; rojo "el usuario en el nombre de una carpeta del tar"
caso; echo limpio >"$tmp/w/de-fulano.txt"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/p.tar" de-fulano.txt; rojo "el usuario en el nombre de un archivo del tar"
caso; ln -s /home/fulano/x "$d/enlace"; rojo "\$HOME en el destino de un enlace"
caso; ln -s /home/fulano/x "$tmp/w/enlace"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/p.tar" enlace; rojo "\$HOME en el destino de un enlace dentro del tar"
caso; echo "/home/fulano" >"$tmp/w/f"; tar -C "$tmp/w" --owner=0 --group=0 --mode=000 -czf "$d/p.tar.gz" f; rojo "un archivo de modo 000 dentro del tar.gz"
caso; echo limpio >"$d/cerrado"; chmod 000 "$d/cerrado"; rojo "un archivo que no se puede leer"
# comprimidos: se abren, o rojo
caso; echo "/home/fulano" | gzip >"$d/suelto.gz"; rojo "un .gz suelto"
caso; echo "/home/fulano" >"$tmp/w/f"; tar -C "$tmp/w" --owner=0 --group=0 -cJf "$d/p.tar.xz" f; rojo "un .tar.xz"
caso; echo "/home/fulano" | zstd -q >"$d/x.zst"; rojo "un .zst"
caso; echo "/home/fulano" | bzip2 >"$d/x.bz2"; rojo "un .bz2"
caso; echo "/home/fulano" >"$tmp/w/f"; (cd "$tmp/w" && zip -q "$d/x.zip" f); rojo "un zip"
caso; echo "/home/fulano" >"$tmp/w/f"; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/P.TAR" f; rojo "un .TAR en mayúsculas"
caso; printf '7z\274\257\047\034\000\004algo' >"$d/x.7z"; rojo "un comprimido que no sabe abrir (7z)"
caso; echo "no es un gzip" >"$d/roto.tar.gz"; rojo "un tar.gz que no se puede abrir"; grep -q 'no se pudo abrir' "$tmp/s" && bien "y lo dice" || mal "no dijo «no se pudo abrir»"
caso; echo limpio >"$tmp/w/f"; tar -C "$tmp/w" --owner=0 --group=0 -czf "$d/p.tar.gz" f; echo limpio | xz >"$d/l.xz"; verde "comprimidos limpios"
# anidado: tar → tar.gz → tar con el archivo dentro; y demasiado anidado
caso; mkdir -p "$tmp/w/c"; echo "ruta /home/fulano/src" >"$tmp/w/c/f"; tar -C "$tmp/w/c" --owner=0 --group=0 -cf "$tmp/w/capa.tar" f
tar -C "$tmp/w" --owner=0 --group=0 -czf "$tmp/w/img.tar.gz" capa.tar; tar -C "$tmp/w" --owner=0 --group=0 -cf "$d/imagenes.tar" img.tar.gz
rojo "dentro de tar → tar.gz → tar"; grep -q 'imagenes.tar!img.tar.gz' "$tmp/s" && bien "y dice dónde" || mal "no dijo dónde: $(head -1 "$tmp/s")"
caso; echo limpio >"$tmp/w/f"; a=f; for i in $(seq 1 13); do tar -C "$tmp/w" --owner=0 --group=0 -cf "$tmp/w/n$i.tar" "$a"; a=n$i.tar; done; cp "$tmp/w/$a" "$d/"
rojo "demasiado anidado"; grep -q 'demasiado anidado' "$tmp/s" && bien "y lo dice" || mal "no dijo «demasiado anidado»"
# los términos reales: sin la marca de prueba, TONATIUH_PRIVADOS no vale y se busca el $HOME de verdad
caso; echo "$HOME/algo" >"$d/x.txt"
if env -u TONATIUH_PRUEBA "$R/release/limpio.sh" "$d" >"$tmp/s" 2>&1; then mal "sin la marca de prueba debía buscar el \$HOME real"; else bien "sin la marca de prueba, TONATIUH_PRIVADOS no vale: busca lo real"; fi
echo; [ "$fallos" = 0 ] && echo "limpio: todo verde" || echo "limpio: $fallos rojos"; exit "$fallos"
