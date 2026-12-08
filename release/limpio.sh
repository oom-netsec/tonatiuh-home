#!/bin/bash
# En lo que se publica no va nada de la laptop que lo armó: ni su $HOME, ni su usuario, ni su nombre de equipo, ni rutas de
# construcción (la caché de tonatiuh-producto, los temporales de construir). Se busca en todas las vías: el contenido de cada
# archivo, los tar también en crudo (sus cabeceras traen uname y gname), los nombres de archivos y carpetas, el destino de cada
# enlace, y dentro de tar, gzip, xz, zstd, bzip2 y zip a cualquier profundidad (las imágenes van como tar → tar.gz → tar de capas).
# Falla cerrado: lo que no puede leer o abrir, y un comprimido que no conoce, es rojo.
# Uso: limpio.sh <carpeta o archivo>   Sale 0 si está limpio; si no, dice dónde (archivo!dentro!del!tar).
# Solo en las pruebas (con TONATIUH_PRUEBA=1): TONATIUH_PRIVADOS="<términos>" en lugar de los de esta laptop.
set -uo pipefail
export LC_ALL=C
objetivo=${1:?uso: limpio.sh <carpeta o archivo>}
tmp=$(mktemp -d); trap 'chmod -R u+rwX "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT
if [ "${TONATIUH_PRUEBA:-}" = 1 ] && [ -n "${TONATIUH_PRIVADOS:-}" ]; then printf '%s\n' $TONATIUH_PRIVADOS >"$tmp/terminos"
else
  { echo "$HOME"; id -un; h=$(hostname 2>/dev/null); case $h in '' | localhost*) ;; *) echo "$h"; echo "${h%%.*}" ;; esac; } | sort -u >"$tmp/terminos"
fi
printf '%s\n' ".cache/tonatiuh-producto" "/tmp/construir." >>"$tmp/terminos"
sucio=0
rojo() { echo "  ✗ $1"; sucio=1; }
trae() { grep -qiF -f "$tmp/terminos"; }   # lee la entrada estándar
# tipo <archivo>: por sus primeros bytes (no por la extensión)
tipo() {
  local m; m=$(od -An -tx1 -N6 "$1" 2>/dev/null | tr -d ' \n')
  case $m in
    1f8b*) echo gz ;; fd377a585a00) echo xz ;; 28b52ffd*) echo zst ;; 425a68*) echo bz2 ;; 504b0304* | 504b0506*) echo zip ;;
    377abcaf271c | 04224d18* | 5d00000* | 1f9d* | 1fa0* | 4c5a4950*) echo desconocido ;;   # 7z, lz4, lzma, compress, lzip
    *) [ "$(od -An -c -j257 -N5 "$1" 2>/dev/null | tr -d ' ')" = ustar ] && echo tar || echo otro ;;
  esac
}
# revisar <ruta> <nombre para el reporte> <profundidad>
revisar() {
  local f=$1 nombre=$2 n=$3 d t
  printf '%s\n' "${nombre##*!}" | trae && rojo "$nombre: el nombre trae algo de la laptop"
  if [ -L "$f" ]; then readlink "$f" | trae && rojo "$nombre: el destino del enlace trae algo de la laptop"; return; fi
  [ -f "$f" ] || return 0
  [ -r "$f" ] || { rojo "$nombre: no se puede leer"; return; }
  t=$(tipo "$f")
  case $t in
    gz | xz | zst | bz2 | zip | tar)
      [ "$n" -lt 12 ] || { rojo "$nombre: demasiado anidado para revisarlo"; return; }   # el paquete real llega a ~9 (cada descompresión cuenta)
      d=$(mktemp -d "$tmp/t.XXXXXX")
      case $t in
        gz) gzip -dc "$f" >"$d/x" ;; xz) xz -dc "$f" >"$d/x" ;; zst) zstd -qdc "$f" >"$d/x" ;; bz2) bzip2 -dc "$f" >"$d/x" ;;
        zip) unzip -qq "$f" -d "$d" ;; tar) trae <"$f" && rojo "$nombre: el tar trae algo de la laptop (contenido o cabeceras)"
          tar -xf "$f" -C "$d" --no-same-owner ;;
      esac 2>/dev/null || { rojo "$nombre: no se pudo abrir"; rm -rf "$d"; return; }
      chmod -R u+rwX "$d" 2>/dev/null   # lo de dentro se lee aunque venga sin permisos (modo 000)
      if [ -f "$d/x" ]; then revisar "$d/x" "$nombre!(${t})" $((n + 1))
      else while IFS= read -r -d '' x; do revisar "$x" "$nombre!${x#"$d"/}" $((n + 1)); done < <(find "$d" -mindepth 1 -print0); fi
      rm -rf "$d" ;;
    desconocido) rojo "$nombre: un comprimido que no sé abrir" ;;
    *) # con nombre de comprimido pero sin serlo: no se sabe qué es
      case $(printf '%s' "$f" | tr 'A-Z' 'a-z') in *.tar | *.tgz | *.gz | *.xz | *.zst | *.bz2 | *.zip) rojo "$nombre: no se pudo abrir (no es lo que dice su nombre)"; return ;; esac
      grep -qaiF -f "$tmp/terminos" "$f"; case $? in 0) rojo "$nombre: trae algo de la laptop o una ruta de construcción" ;; 1) ;; *) rojo "$nombre: no se pudo leer" ;; esac ;;
  esac
}
if [ -d "$objetivo" ]; then
  while IFS= read -r -d '' x; do revisar "$x" "${x#"$objetivo"/}" 0; done < <(find "$objetivo" -mindepth 1 -print0)
else revisar "$objetivo" "$(basename "$objetivo")" 0; fi
exit "$sucio"
