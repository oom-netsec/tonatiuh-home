#!/bin/bash
# En lo que se publica no va nada de la laptop que lo armó: ni su $HOME, ni su usuario, ni su nombre de equipo, ni rutas de
# construcción (la caché de tonatiuh-producto, los temporales de construir). Busca en texto dentro de cada archivo y, en los .tar,
# .tar.gz y .tgz, dentro de lo que traen, a cualquier profundidad (las imágenes van como tar → tar.gz → tar de capas).
# Uso: limpio.sh <carpeta o archivo>   Sale 0 si está limpio; si no, dice dónde (archivo!dentro!del!tar).
# TONATIUH_PRIVADOS="<términos>" cambia lo de la laptop (solo en las pruebas).
set -uo pipefail
objetivo=${1:?uso: limpio.sh <carpeta o archivo>}
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
if [ -n "${TONATIUH_PRIVADOS:-}" ]; then printf '%s\n' $TONATIUH_PRIVADOS >"$tmp/terminos"
else
  { echo "$HOME"; id -un; h=$(hostname 2>/dev/null); case $h in '' | localhost*) ;; *) echo "$h"; echo "${h%%.*}" ;; esac; } | sort -u >"$tmp/terminos"
fi
printf '%s\n' ".cache/tonatiuh-producto" "/tmp/construir." >>"$tmp/terminos"
sucio=0
# revisar <ruta> <cómo se llama para el reporte> <profundidad>
revisar() {
  local f=$1 nombre=$2 n=$3 d
  case $f in
    *.tar | *.tar.gz | *.tgz)
      [ "$n" -lt 6 ] || { echo "  ✗ $nombre: demasiado anidado para revisarlo"; sucio=1; return; }
      d=$(mktemp -d "$tmp/t.XXXXXX")
      tar -xf "$f" -C "$d" 2>/dev/null || { echo "  ✗ $nombre: no se pudo abrir"; sucio=1; return; }
      while IFS= read -r -d '' x; do revisar "$x" "$nombre!${x#"$d"/}" $((n + 1)); done < <(find "$d" -type f -print0)
      rm -rf "$d" ;;
    *) if grep -qaF -f "$tmp/terminos" "$f"; then echo "  ✗ $nombre: trae algo de la laptop o una ruta de construcción"; sucio=1; fi ;;
  esac
}
if [ -d "$objetivo" ]; then
  while IFS= read -r -d '' x; do revisar "$x" "${x#"$objetivo"/}" 0; done < <(find "$objetivo" -type f -print0)
else revisar "$objetivo" "$(basename "$objetivo")" 0; fi
exit "$sucio"
