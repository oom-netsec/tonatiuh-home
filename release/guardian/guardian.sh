#!/bin/bash
# Guardián: busca en un árbol o en un rango de commits lo que no debe salir de casa.
# Uso: guardian.sh [--lista-negra <archivo>] (--arbol <dir> | --rango <a>..<b>)
# Sale 0 si está limpio; si no, imprime archivo:línea:regla por hallazgo (línea 0 = el archivo o el commit entero).
set -uo pipefail
export LC_ALL=C
aqui=$(cd "$(dirname "$0")" && pwd)
# the allow list is the one of what is being checked, so a commit gets the same answer from pre-commit and pre-push whichever
# checkout runs them: the tree's in --arbol; in --rango, each commit's own list (what pre-commit saw) plus the list at the tip
# of the range (an allowance added later covers the history before it); outside this repo's layout, the guardian's own list
propio=release/guardian/allowlist.txt
viejo=release/guardian/permitidos.txt   # its name before 0.4: a tree or a commit from before still has its rules read
permitidos="$aqui/allowlist.txt"
# gitleaks: the version pinned in release/tools/fetch.sh (its cached copy first); any other version is a finding
gitleaks_version=$(sed -n 's/^ *gitleaks) *v=\([0-9.]*\);.*/\1/p' "$aqui/../tools/fetch.sh")
gitleaks_bin=${GITLEAKS:-$HOME/.cache/tonatiuh-producto/herramientas/gitleaks-$gitleaks_version}
[ -n "${GITLEAKS:-}" ] || [ -x "$gitleaks_bin" ] || gitleaks_bin=$(command -v gitleaks || echo "$gitleaks_bin")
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
# patron_re <pattern>: the pattern as a regex; «*» does not cross folders, «**» does
patron_re() { printf '%s' "$1" | sed -e 's/[.[\^$+?(){}|]/\\&/g' -e 's/\*\*/\x01/g' -e 's/\*/[^\/]*/g' -e 's/\x01/.*/g'; }
coincide() { # coincide <ruta> <tipo>: ¿la ruta cae en algún patrón de ese tipo?
  local p re
  while read -r p; do re=$(patron_re "$p"); [[ $1 =~ ^${re}$ ]] && return 0; done < <(permitido "$2")
  return 1
}

# Los términos de la lista negra (sin comentarios ni vacíos) y sus formas en base64.
if [ -n "$negra" ]; then
  # each term, also without accents (Pátzcuaro → Patzcuaro); case is folded by grep in a UTF-8 locale
  grep -v '^[[:space:]]*\(#\|$\)' "$negra" | sed 's/[[:space:]]*$//' | python3 -I -c '
import sys, unicodedata
for t in sys.stdin.read().splitlines():
    for v in {t, "".join(c for c in unicodedata.normalize("NFD", t) if unicodedata.category(c) != "Mn")}:
        print(v)' | sort -u >"$tmp/terminos"
  # Un término dentro de base64 cambia según dónde cae: se buscan las 3 alineaciones, solo la parte que no depende de lo de alrededor.
  while IFS= read -r t; do
    for v in "$t" "${t,,}" "${t^^}" "$(tr '[:upper:]' '[:lower:]' <<<"$t" | sed 's/^./\U&/')"; do   # as is, lower, UPPER and Capitalised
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
    # node_modules is skipped only in a working tree (installed, not versioned); in the history everything is checked
    nm=(-not -path '*/node_modules/*'); excl=(--exclude-dir=.git --exclude-dir=node_modules)
    [ -n "$arbol" ] || { nm=(); excl=(--exclude-dir=.git); }
    find . -type f -not -path './.git/*' "${nm[@]}" -printf '%P\n' | sort >"$tmp/todos"
    # text: everything that is not binary at the start; content after a late NUL is still read (-a), not skipped
    grep -rIl "${excl[@]}" '' . | sed 's|^\./||' | sort >"$tmp/texto"

    # Links: never out of the tree (absolute or climbing up), and their target through the blacklist (grep -r does not follow them)
    find . -type l -not -path './.git/*' "${nm[@]}" -printf '%P\t%l\n' | while IFS=$'\t' read -r f l; do
      case $l in /*) echo "$f:0:enlace" ;; *) case $(realpath -m --relative-base=. "$(dirname "$f")/$l") in /*) echo "$f:0:enlace" ;; esac ;; esac
      [ -s "$tmp/terminos" ] && printf '%s\n' "$l" | LC_ALL=C.UTF-8 grep -qiF -f "$tmp/terminos" && echo "$f:0:lista-negra"
    done

    # IPs privadas (RFC1918, CGNAT, link-local) fuera de las redes permitidas.
    tr '\n' '\0' <"$tmp/texto" | xargs -0 -r grep -HnoaP '(?<![0-9.])(?:[0-9]{1,3}\.){3}[0-9]{1,3}(?!\.?[0-9])' |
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
            re=$(patron_re "$pat")
            [[ $f =~ ^${re}$ ]] && awk -v ip="$ip" -v c="$cidr" '
              function num(x,  o) { split(x, o, "."); return ((o[1] * 256 + o[2]) * 256 + o[3]) * 256 + o[4] }
              BEGIN { split(c, p, "/"); m = 2 ^ (32 - p[2]); exit !(int(num(ip) / m) == int(num(p[1]) / m)) }' && exit 0
          done
          exit 1
        } || echo "$f:$l:$r"
      done

    # MACs fuera de 00:00:5E:00:53 (con dos puntos, guiones o a la Cisco).
    # also right after a word and a separator (mac:…, HWaddr-…), with punctuation after, and 12 hex digits without separators
    # (12 hex digits without separators count only on a line that talks about a MAC, and not as part of a UUID: salts and hashes look the same)
    { tr '\n' '\0' <"$tmp/texto" | xargs -0 -r grep -HnoaiP '(?:^|[^0-9a-f:.-]|[g-z][0-9a-z]*[:-])\K(?:[0-9a-f]{2}([:-])(?:[0-9a-f]{2}\1){4}[0-9a-f]{2}|[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4})(?![0-9a-f]|[:.-][0-9a-f])'
      tr '\n' '\0' <"$tmp/texto" | xargs -0 -r grep -HnaiP '\b(mac|hwaddr|bssid|ether|lladdr|chaddr)\b' | grep -oaiP '^[^:]+:[0-9]+:|(?<![0-9a-z-])[0-9a-f]{12}(?![0-9a-z-])' |
        awk '/:$/ { p = $0; next } { print p $0 }'; } |
      while IFS=: read -r f l m; do
        f=${f#./}; m=${m,,}; m=${m//[:.-]/}
        [[ $m == 00005e0053* ]] && continue
        coincide "$f" mac-archivo && continue
        permitido mac | tr -d ':.-' | tr 'A-F' 'a-f' | grep -qx "$m" && continue
        echo "$f:$l:mac"
      done

    # IPv6 of the home and other IPv4 forms (python: ips.py)
    mapfile -t redes < <(permitido red)
    sed 's|^|./|' "$tmp/texto" | python3 -I "$aqui/ips.py" "${redes[@]}" | while IFS=: read -r f l r _; do
      f=${f#./}; coincide "$f" ip-archivo || echo "$f:$l:$r"; done

    # Menciones de asistentes de IA.
    grep -rnoIiE "${excl[@]}" "$ia_re" . | while IFS=: read -r f l _; do
      f=${f#./}; coincide "$f" ia-archivo || echo "$f:$l:ia"; done

    # Binarios: solo los permitidos, y ninguno con EXIF o XMP.
    comm -23 "$tmp/todos" "$tmp/texto" | while IFS= read -r f; do
      [ -s "$f" ] || continue
      if ! coincide "$f" binario; then echo "$f:0:binario"
      else # an allowed binary has to be what its name says, and plain text inside it is checked too
        m=$(od -An -tx1 -N8 "$f" | tr -d ' \n')
        case $f in *.png) [ "$m" = 89504e470d0a1a0a ] ;; *.ico) [ "${m:0:8}" = 00000100 ] ;; *.woff2) [ "${m:0:8}" = 774f4632 ] ;; *) false ;; esac || echo "$f:0:binario"
        grep -aoP '(?<![0-9.])(?:[0-9]{1,3}\.){3}[0-9]{1,3}(?![0-9.])' "$f" | awk -F. '($1 == 10 || ($1 == 172 && $2 >= 16 && $2 <= 31) || ($1 == 192 && $2 == 168) || ($1 == 169 && $2 == 254)) && $1 <= 255 && $2 <= 255 && $3 <= 255 && $4 <= 255 { print; exit }' |
          grep -q . && echo "$f:0:ip-privada-en-binario"
      fi
      grep -qaP 'Exif\x00\x00|eXIf|x:xmpmeta' "$f" && echo "$f:0:exif"
    done

    # Lista negra: en el texto sin importar mayúsculas, en base64, en binarios y en los nombres de archivo.
    if [ -s "$tmp/terminos" ]; then
      tr '\n' '\0' <"$tmp/texto" | LC_ALL=C.UTF-8 xargs -0 -r grep -HnaiF -f "$tmp/terminos" | awk -F: '{ sub(/^\.\//, "", $1); print $1 ":" $2 ":lista-negra" }'
      [ -s "$tmp/base64" ] && grep -rnIF "${excl[@]}" -f "$tmp/base64" . | awk -F: '{ sub(/^\.\//, "", $1); print $1 ":" $2 ":lista-negra-base64" }'
      comm -23 "$tmp/todos" "$tmp/texto" | while IFS= read -r f; do LC_ALL=C.UTF-8 grep -qaiF -f "$tmp/terminos" "$f" && echo "$f:0:lista-negra"; done
      LC_ALL=C.UTF-8 grep -iF -f "$tmp/terminos" "$tmp/todos" | sed 's/$/:0:lista-negra-nombre/'
    fi
  ) | sed "s|^|$pre|" >>"$hallazgos"
}

# gitleaks <args...>: secretos con las reglas de siempre más el .gitleaks.toml del repo, si hay.
gitleaks() {
  local raiz=$1; shift
  local falta="guardian: it needs gitleaks $gitleaks_version: on Linux x86-64, release/tools/fetch.sh gitleaks; elsewhere, install that exact version on your PATH"
  if ! [ -x "$gitleaks_bin" ]; then echo "gitleaks:0:gitleaks-falta" >>"$hallazgos"; echo "$falta" >&2; return; fi
  "$gitleaks_bin" version 2>/dev/null | grep -qx "v\?$gitleaks_version" || { echo "gitleaks:0:gitleaks-version" >>"$hallazgos"; echo "$falta (found another version at $gitleaks_bin)" >&2; return; }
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
  if [ -f "$arbol/$propio" ]; then permitidos="$arbol/$propio"; elif [ -f "$arbol/$viejo" ]; then permitidos="$arbol/$viejo"; fi
  revisar "$arbol" ""
  gitleaks "$arbol" dir "$arbol"
else
  raiz=$(git rev-parse --show-toplevel) || exit 2
  commits=$(git rev-list "$rango") || exit 2
  mkdir -p "$tmp/p"
  # identities and tags: the list at the tip of the range
  { git show "${rango##*..}:$propio" || git show "${rango##*..}:$viejo"; } >"$tmp/p/punta" 2>/dev/null && permitidos="$tmp/p/punta"
  punta=$permitidos
  for c in $commits; do
    corto=${c:0:7}
    { git show "$c:$propio" 2>/dev/null || git show "$c:$viejo" 2>/dev/null; cat "$punta"; } >"$tmp/p/$corto"; permitidos="$tmp/p/$corto"
    IFS=$'\t' read -r an ae cn ce < <(git log -1 --format=$'%an\t%ae\t%cn\t%ce' "$c")
    # outside contributors keep their own identity; identity.py checks it (blacklist, assistant signatures, IPs, MACs).
    # Requiring the maintainer's identity is the job of the local hooks, for commits made on that machine.
    for id in "$an <$ae>" "$cn <$ce>"; do
      [ "$id" = "$autor_nombre <$autor_correo>" ] || printf '%s\t%s\n' "$corto" "$id" >>"$tmp/identidades"
    done
    git log -1 --format=%B "$c" | grep -qiE "$ia_re" && echo "$corto:0:ia" >>"$hallazgos"
    # the message itself goes through every content rule
    dm="$tmp/m/$corto"; mkdir -p "$dm"; git log -1 --format=%B "$c" >"$dm/mensaje"; revisar "$dm" "$corto:"
    # Lo que el commit agrega o cambia, tal como quedó en ese commit.
    d="$tmp/c/$corto"; mkdir -p "$d"
    # a merge is compared with its first parent: what it brings in is what it adds (without -m, diff-tree lists nothing)
    if [ "$(git rev-list --parents -n1 "$c" | wc -w)" -gt 2 ]; then contra=("$c^1" "$c"); else contra=(--root "$c"); fi
    git diff-tree --no-commit-id -r -z --name-only --diff-filter=ACMR "${contra[@]}" |
      while IFS= read -r -d '' f; do mkdir -p "$d/$(dirname "$f")"; git show "$c:$f" >"$d/$f"; done
    revisar "$d" "$corto:"
  done
  permitidos=$punta
  [ -s "$tmp/identidades" ] && python3 -I "$aqui/identity.py" "$( [ -s "$tmp/terminos" ] && echo "$tmp/terminos" || echo -)" \
    "$(permitido red | paste -sd,)" "$(permitido mac | paste -sd,)" <"$tmp/identidades" >>"$hallazgos"
  # tags on these commits: author rule for annotated ones, and their name and message through every content rule
  git for-each-ref refs/tags --format='%(refname:short)%09%(objecttype)%09%(*objectname)%(objectname)' |
    while IFS=$'\t' read -r et tipo obj; do
      [ "$tipo" = tag ] && obj=${obj:0:40}
      grep -qx "${obj:0:40}" <<<"$commits" || continue
      de="$tmp/e/$et"; mkdir -p "$de"
      if [ "$tipo" = tag ]; then
        IFS=$'\t' read -r tn te < <(git for-each-ref "refs/tags/$et" --format=$'%(taggername)\t%(taggeremail:trim)')
        { [ "$tn" = "$autor_nombre" ] && [ "$te" = "$autor_correo" ]; } || echo "etiqueta:$et:0:autor" >>"$hallazgos"
        git for-each-ref "refs/tags/$et" --format='%(contents)' >"$de/$et"
      else : >"$de/$et"; fi
      revisar "$de" "etiqueta:"
    done
  gitleaks "$raiz" git --log-opts="$rango" "$raiz"
fi

sort -u "$hallazgos" | grep -v '^$'
! [ -s "$hallazgos" ]
