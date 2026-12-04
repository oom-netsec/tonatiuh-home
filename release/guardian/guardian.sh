#!/bin/bash
# Guardián: busca en un árbol o en un rango de commits lo que no debe salir de casa.
# Uso: guardian.sh [--lista-negra <archivo>] (--arbol <dir> | --rango <a>..<b>)
# Sale 0 si está limpio; si no, imprime archivo:línea:regla por hallazgo (línea 0 = el archivo o el commit entero).
set -uo pipefail
export LC_ALL=C
aqui=$(cd "$(dirname "$0")" && pwd)
permitidos="$aqui/permitidos.txt"
gitleaks_bin=${GITLEAKS:-$(command -v gitleaks || echo "$HOME/.cache/tonatiuh-producto/herramientas/gitleaks-8.30.1")}
autor_nombre=zylant
autor_correo=zylant@casa-panel.local
# Menciones de asistentes de IA; los corchetes evitan que este archivo se delate a sí mismo.
ia_re='co-author[e]d-by|gener[a]ted with|\bcl[a]ude\b|anthr[o]pic|\bch[a]tgpt\b|\bop[e]nai\b|\bc[o]pilot\b'

uso() { echo "uso: $0 [--lista-negra <archivo>] (--arbol <dir> | --rango <a>..<b>)" >&2; exit 2; }
negra='' arbol='' rango=''
while [ $# -gt 0 ]; do
  case $1 in
    --lista-negra) negra=${2:-}; shift 2 || uso ;;
    --arbol) arbol=${2:-}; shift 2 || uso ;;
    --rango) rango=${2:-}; shift 2 || uso ;;
    *) uso ;;
  esac
done
{ [ -n "$arbol" ] && [ -z "$rango" ]; } || { [ -z "$arbol" ] && [ -n "$rango" ]; } || uso
[ -z "$negra" ] || [ -r "$negra" ] || { echo "no puedo leer la lista negra: $negra" >&2; exit 2; }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
hallazgos="$tmp/hallazgos"
: >"$hallazgos"

permitido() { awk -v t="$1" '$1 == t { print $2 }' "$permitidos"; }
coincide() { # coincide <ruta> <tipo>: ¿la ruta cae en algún patrón de ese tipo?
  local p
  # shellcheck disable=SC2053  # el patrón es a propósito
  while read -r p; do [[ $1 == $p ]] && return 0; done < <(permitido "$2")
  return 1
}

# Los términos de la lista negra (sin comentarios ni vacíos) y sus formas en base64.
if [ -n "$negra" ]; then
  grep -v '^[[:space:]]*\(#\|$\)' "$negra" | sed 's/[[:space:]]*$//' >"$tmp/terminos"
  # Un término dentro de base64 cambia según dónde cae: se buscan las 3 alineaciones, solo la parte que no depende de lo de alrededor.
  while IFS= read -r t; do
    for v in "$t" "${t,,}" "${t^^}"; do
      for k in 0 1 2; do
        pre=$(head -c "$k" /dev/zero | tr '\0' x)
        b=$(printf '%s%s' "$pre" "$v" | base64 -w0)
        largo=$(( (k + ${#v}) / 3 * 4 )); salto=$(( k == 0 ? 0 : k + 1 ))
        nucleo=${b:salto:largo-salto}
        [ "${#nucleo}" -ge 8 ] && echo "$nucleo"
      done
    done
  done <"$tmp/terminos" | sort -u >"$tmp/base64"
fi

# revisar <dir> <prefijo>: todas las reglas de contenido sobre un directorio.
revisar() {
  local dir=$1 pre=$2 f
  (
    cd "$dir" || exit 1
    find . -type f -not -path './.git/*' -not -path '*/node_modules/*' -printf '%P\n' | sort >"$tmp/todos"
    grep -rIl --exclude-dir=.git --exclude-dir=node_modules '' . | sed 's|^\./||' | sort >"$tmp/texto"
    excl=(--exclude-dir=.git --exclude-dir=node_modules)

    # IPs privadas (RFC1918, CGNAT, link-local) fuera de las redes permitidas.
    grep -rnoIP "${excl[@]}" '(?<![0-9.])(?:[0-9]{1,3}\.){3}[0-9]{1,3}(?!\.?[0-9])' . |
      awk -F: -v redes="$(permitido red | tr '\n' ' ')" '
        function num(ip,  o) { split(ip, o, "."); return ((o[1] * 256 + o[2]) * 256 + o[3]) * 256 + o[4] }
        function en(ip, cidr,  c, m) { split(cidr, c, "/"); m = 2 ^ (32 - c[2]); return int(num(ip) / m) == int(num(c[1]) / m) }
        BEGIN { n = split(redes, permit, " ") }
        { ip = $NF; if (ip ~ /(^|\.)0[0-9]/) next  # con ceros a la izquierda no es una IP normal
          split(ip, o, "."); if (o[1] > 255 || o[2] > 255 || o[3] > 255 || o[4] > 255) next
          a = o[1] + 0; b = o[2] + 0  # RFC1918, CGNAT y link-local
          if (!(a == 10 || (a == 172 && b >= 16 && b <= 31) || (a == 192 && b == 168) || (a == 100 && b >= 64 && b <= 127) || (a == 169 && b == 254))) next
          for (i = 1; i <= n; i++) if (en(ip, permit[i])) next
          sub(/^\.\//, "", $1); print $1 ":" $2 ":ip-privada:" ip }' |
      while IFS=: read -r f l r ip; do # las permitidas solo en ciertos archivos (pruebas que necesitan una IP privada)
        awk -v f="$f" '$1 == "red-archivo" { print $2, $3 }' "$permitidos" | {
          while read -r pat cidr; do
            # shellcheck disable=SC2053
            [[ $f == $pat ]] && awk -v ip="$ip" -v c="$cidr" '
              function num(x,  o) { split(x, o, "."); return ((o[1] * 256 + o[2]) * 256 + o[3]) * 256 + o[4] }
              BEGIN { split(c, p, "/"); m = 2 ^ (32 - p[2]); exit !(int(num(ip) / m) == int(num(p[1]) / m)) }' && exit 0
          done
          exit 1
        } || echo "$f:$l:$r"
      done

    # MACs fuera de 00:00:5E:00:53 (con dos puntos, guiones o a la Cisco).
    grep -rnoIiP "${excl[@]}" '(?<![0-9a-f:.-])(?:[0-9a-f]{2}([:-])(?:[0-9a-f]{2}\1){4}[0-9a-f]{2}|[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4})(?![0-9a-f:.-])' . |
      while IFS=: read -r f l m; do
        f=${f#./}; m=${m,,}; m=${m//[:.-]/}
        [[ $m == 00005e0053* ]] && continue
        coincide "$f" mac-archivo && continue
        permitido mac | tr -d ':.-' | tr 'A-F' 'a-f' | grep -qx "$m" && continue
        echo "$f:$l:mac"
      done

    # Menciones de asistentes de IA.
    grep -rnoIiE "${excl[@]}" "$ia_re" . | while IFS=: read -r f l _; do
      f=${f#./}; coincide "$f" ia-archivo || echo "$f:$l:ia"; done

    # Binarios: solo los permitidos, y ninguno con EXIF o XMP.
    comm -23 "$tmp/todos" "$tmp/texto" | while IFS= read -r f; do
      [ -s "$f" ] || continue
      coincide "$f" binario || echo "$f:0:binario"
      grep -qaP 'Exif\x00\x00|eXIf|x:xmpmeta' "$f" && echo "$f:0:exif"
    done

    # Lista negra: en el texto sin importar mayúsculas, en base64, en binarios y en los nombres de archivo.
    if [ -s "$tmp/terminos" ]; then
      grep -rnIiF "${excl[@]}" -f "$tmp/terminos" . | awk -F: '{ sub(/^\.\//, "", $1); print $1 ":" $2 ":lista-negra" }'
      [ -s "$tmp/base64" ] && grep -rnIF "${excl[@]}" -f "$tmp/base64" . | awk -F: '{ sub(/^\.\//, "", $1); print $1 ":" $2 ":lista-negra-base64" }'
      comm -23 "$tmp/todos" "$tmp/texto" | while IFS= read -r f; do grep -qaiF -f "$tmp/terminos" "$f" && echo "$f:0:lista-negra"; done
      grep -iF -f "$tmp/terminos" "$tmp/todos" | sed 's/$/:0:lista-negra-nombre/'
    fi
  ) | sed "s|^|$pre|" >>"$hallazgos"
}

# gitleaks <args...>: secretos con las reglas de siempre más el .gitleaks.toml del repo, si hay.
gitleaks() {
  local raiz=$1; shift
  if ! [ -x "$gitleaks_bin" ]; then echo "gitleaks:0:gitleaks-falta" >>"$hallazgos"; return; fi
  local conf=()
  [ -f "$raiz/.gitleaks.toml" ] && conf=(-c "$raiz/.gitleaks.toml")
  printf '%s' '{{range .}}{{if .Commit}}{{printf "%.7s" .Commit}}:{{end}}{{.File}}:{{.StartLine}}:gitleaks-{{.RuleID}}
{{end}}' >"$tmp/plantilla"
  "$gitleaks_bin" "$@" "${conf[@]}" --no-banner --log-level error --redact --exit-code 0 --report-format template \
    --report-template "$tmp/plantilla" --report-path "$tmp/gitleaks" >/dev/null 2>"$tmp/gitleaks.err" ||
    { echo "gitleaks:0:gitleaks-error" >>"$hallazgos"; cat "$tmp/gitleaks.err" >&2; }
  [ -f "$tmp/gitleaks" ] && sed "s|^$raiz/||; s|^\(.......\):$raiz/|\1:|" "$tmp/gitleaks" | grep -v '^$' >>"$hallazgos"
}

if [ -n "$arbol" ]; then
  [ -d "$arbol" ] || { echo "no existe el árbol: $arbol" >&2; exit 2; }
  arbol=$(cd "$arbol" && pwd)
  revisar "$arbol" ""
  gitleaks "$arbol" dir "$arbol"
else
  raiz=$(git rev-parse --show-toplevel) || exit 2
  commits=$(git rev-list "$rango") || exit 2
  for c in $commits; do
    corto=${c:0:7}
    IFS=$'\t' read -r an ae cn ce < <(git log -1 --format=$'%an\t%ae\t%cn\t%ce' "$c")
    { [ "$an" = "$autor_nombre" ] && [ "$ae" = "$autor_correo" ] && [ "$cn" = "$autor_nombre" ] && [ "$ce" = "$autor_correo" ]; } ||
      echo "$corto:0:autor" >>"$hallazgos"
    git log -1 --format=%B "$c" | grep -qiE "$ia_re" && echo "$corto:0:ia" >>"$hallazgos"
    # Lo que el commit agrega o cambia, tal como quedó en ese commit.
    d="$tmp/c/$corto"; mkdir -p "$d"
    git diff-tree --no-commit-id -r -z --name-only --diff-filter=ACMR --root "$c" |
      while IFS= read -r -d '' f; do mkdir -p "$d/$(dirname "$f")"; git show "$c:$f" >"$d/$f"; done
    revisar "$d" "$corto:"
  done
  gitleaks "$raiz" git --log-opts="$rango" "$raiz"
fi

sort -u "$hallazgos" | grep -v '^$'
! [ -s "$hallazgos" ]
