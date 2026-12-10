#!/bin/bash
# Prueba del guardián con datos sintéticos. Los valores rojos se arman por partes al correr,
# para que este archivo no se delate cuando el guardián revisa el repo.
set -u
aqui=$(cd "$(dirname "$0")" && pwd)
g="$aqui/guardian.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
fallos=0

# rojo <caso> <texto esperado en la salida> <comando...>: debe salir distinto de 0 y decir el texto.
rojo() {
  local caso=$1 quiere=$2 sal rc
  shift 2
  sal=$("$@" 2>&1); rc=$?
  if [ "$rc" -ne 0 ] && grep -qF -- "$quiere" <<<"$sal"; then echo "  ✓ $caso"
  else echo "  ✗ $caso (rc=$rc, se esperaba «$quiere»)"; sed 's/^/      /' <<<"$sal"; fallos=$((fallos + 1)); fi
}
# verde <caso> <comando...>: debe salir 0 sin decir nada.
verde() {
  local caso=$1 sal rc
  shift
  sal=$("$@" 2>&1); rc=$?
  if [ "$rc" -eq 0 ] && [ -z "$sal" ]; then echo "  ✓ $caso"
  else echo "  ✗ $caso (rc=$rc)"; sed 's/^/      /' <<<"$sal"; fallos=$((fallos + 1)); fi
}
arbol() { mkdir -p "$tmp/$1"; echo "$tmp/$1"; }

png='iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAAAAAA6fptVAAAACklEQVR4nGNgAAAAAgABSK+kcQAAAABJRU5ErkJggg=='
png_exif='iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAAAAAA6fptVAAAADmVYSWZNTQAqAAAACAAAAAAAAADSU5MAAAAKSURBVHicY2AAAAACAAFIr6RxAAAAAElFTkSuQmCC'
termino="Casa""Inventada"   # el «dato de la casa» de la lista negra sintética
printf '%s\n' "# sintética" "$termino" >"$tmp/negra.txt"

echo "guardián: verde"
d=$(arbol verde)
mkdir -p "$d/marca"
printf 'servidor 192.0.2.5\noctal %s no es IP\nmac 00:00:5E:00:53:01\ncontenedor 172.31.250.10\ndemo 198.51.100.7 203.0.113.9\n' "010.8"".8.8" >"$d/ejemplo.txt"
base64 -d <<<"$png" >"$d/marca/logo.png"
verde "documentación, red de compose y logo permitido" "$g" --arbol "$d"
verde "con lista negra y nada de ella" "$g" --lista-negra "$tmp/negra.txt" --arbol "$d"

d=$(arbol prueba); mkdir -p "$d/backend/internal/modulos/red"; printf 'ip := "%s"\n' "10.0"".0.1" >"$d/backend/internal/modulos/red/red_test.go"
verde "IP privada genérica permitida solo en pruebas" "$g" --arbol "$d"
d=$(arbol prueba_otra); mkdir -p "$d/backend/internal/nuevo"; printf 'ip := "%s"\n' "10.0"".0.1" >"$d/backend/internal/nuevo/nuevo_test.go"
rojo "the same IP in a test the allowance does not name (audit 0.3)" "nuevo_test.go:1:ip-privada" "$g" --arbol "$d"

echo "guardián: rojo en árbol"
d=$(arbol noprueba); printf 'ip := "%s"\n' "10.0"".0.1" >"$d/red.go"
rojo "la misma IP fuera de una prueba" "red.go:1:ip-privada" "$g" --arbol "$d"
d=$(arbol ip); printf 'uno\nservidor %s\n' "10"".1.2.3" >"$d/a.txt"
rojo "IP 10.x" "a.txt:2:ip-privada" "$g" --arbol "$d"
d=$(arbol cgnat); printf 'x %s\n' "100.64"".0.9" >"$d/a.txt"
rojo "IP CGNAT" "a.txt:1:ip-privada" "$g" --arbol "$d"
d=$(arbol mac); printf 'equipo %s\n' "02:00:00"":ab:cd:ef" >"$d/a.txt"
rojo "MAC no documental" "a.txt:1:mac" "$g" --arbol "$d"
d=$(arbol macpunto); printf 'equipo %s\n' "0200.00""ab.cdef" >"$d/a.txt"
rojo "MAC en formato Cisco" "a.txt:1:mac" "$g" --arbol "$d"
d=$(arbol exif); mkdir -p "$d/marca"; base64 -d <<<"$png_exif" >"$d/marca/logo.png"
rojo "PNG con EXIF" "marca/logo.png:0:exif" "$g" --arbol "$d"
d=$(arbol binario); base64 -d <<<"$png" >"$d/captura.png"
rojo "binario fuera de la lista" "captura.png:0:binario" "$g" --arbol "$d"
d=$(arbol b64); printf 'nota\nx=%s\n' "$(printf 'vive en %s, sala' "$termino" | base64 -w0)" >"$d/a.txt"
rojo "lista negra en base64" "a.txt:2:lista-negra-base64" "$g" --lista-negra "$tmp/negra.txt" --arbol "$d"
d=$(arbol mayus); printf 'hola %s\n' "${termino^^}" >"$d/a.txt"
rojo "lista negra sin importar mayúsculas" "a.txt:1:lista-negra" "$g" --lista-negra "$tmp/negra.txt" --arbol "$d"
d=$(arbol nombre); echo hola >"$d/fotos-${termino,,}.txt"
rojo "lista negra en el nombre del archivo" "fotos-${termino,,}.txt:0:lista-negra-nombre" "$g" --lista-negra "$tmp/negra.txt" --arbol "$d"
d=$(arbol secreto); printf 'aws_access_key_id = "%s"\n' "AKIA""Z7QWERTYUIOPLKJH" >"$d/config.ini"
rojo "gitleaks" "config.ini:1:gitleaks" "$g" --arbol "$d"
d=$(arbol ia); printf 'hecho con ayuda\n%s: alguien <x@y>\n' "Co-Authored""-By" >"$d/LEEME.md"
rojo "trailer en un archivo" "LEEME.md:2:ia" "$g" --arbol "$d"

echo "guardián: rango de commits"
r="$tmp/repo"
git init -q -b main "$r"
cm() { git -C "$r" -c user.name="$1" -c user.email="$2" commit -q --allow-empty -m "$3"; }
cm zylant zylant@casa-panel.local "Inicio"
base=$(git -C "$r" rev-parse HEAD)
cm zylant zylant@casa-panel.local "Algo limpio"
verde "commits limpios" bash -c "cd '$r' && '$g' --rango $base..HEAD"
cm zylant zylant@casa-panel.local "$(printf 'Cambio\n\n%s: Otro <o@ejemplo.invalid>' "Co-Authored""-By")"
rojo "trailer de coautoría" ":0:ia" bash -c "cd '$r' && '$g' --rango $base..HEAD"
git -C "$r" reset -q --hard HEAD~1
cm otra otra@ejemplo.invalid "Outside contribution"
verde "an outside contributor keeps their authorship" bash -c "cd '$r' && '$g' --lista-negra '$tmp/negra.txt' --rango $base..HEAD"
git -C "$r" reset -q --hard HEAD~1
# identities (audit 0.3.1, R2-R7): each rule says its name and never the private term
idr() { local caso=$1 regla=$2 lista=$3; shift 3; "$@"
  rojo "$caso" ":0:$regla" bash -c "cd '$r' && '$g' --lista-negra '$lista' --rango $base..HEAD"
  bash -c "cd '$r' && '$g' --lista-negra '$lista' --rango $base..HEAD" 2>&1 | grep -qiF "$(head -c 3 <<<"$termino")" && { echo "  ✗ $caso: the output shows the private term"; fallos=$((fallos + 1)); }
  git -C "$r" reset -q --hard HEAD~1; }
idv() { local caso=$1 lista=$2; shift 2; "$@"; verde "$caso" bash -c "cd '$r' && '$g' --lista-negra '$lista' --rango $base..HEAD"; git -C "$r" reset -q --hard HEAD~1; }
limpio=(env GIT_COMMITTER_NAME=otra GIT_COMMITTER_EMAIL=otra@ejemplo.invalid)
printf '%s\n' "Sol" >"$tmp/negra-corta.txt"
idr "a blacklisted author with a clean committer" identidad-lista-negra "$tmp/negra.txt" "${limpio[@]}" bash -c "$(declare -f cm); r='$r'; cm 'Ana $termino' ana@ejemplo.invalid Change"
idr "a committer email on the blacklist" identidad-lista-negra "$tmp/negra.txt" env GIT_COMMITTER_EMAIL="x@$termino.invalid" bash -c "$(declare -f cm); r='$r'; cm otra otra@ejemplo.invalid Change"
idr "the blacklist in an identity, in capitals" identidad-lista-negra "$tmp/negra.txt" cm "ANA ${termino^^}" ana@ejemplo.invalid "Change"
idv "a short term inside an unrelated name passes" "$tmp/negra-corta.txt" cm "Solange Martin" solange@ejemplo.invalid "Change"
idr "a short term as a whole word of a name" identidad-lista-negra "$tmp/negra-corta.txt" cm "Ana Sol" ana@ejemplo.invalid "Change"
idr "a short term as a field of an email" identidad-lista-negra "$tmp/negra-corta.txt" cm "Ana" ana.sol@ejemplo.invalid "Change"
idr "an assistant's vendor noreply address" identidad-ia "$tmp/negra.txt" cm otra "noreply@$(printf '%s' "anth""ropic").com" "Change"
idr "an assistant's name as the whole identity" identidad-ia "$tmp/negra.txt" cm "$(printf '%s' "Cl""aude")" otra@ejemplo.invalid "Change"
idr "an assistant bot on GitHub's noreply domain" identidad-ia "$tmp/negra.txt" cm "$(printf '%s' "Cop""ilot")" "$(printf '%s' "198982749+Cop""ilot@users.noreply.github.com")" "Change"
idv "a person whose name contains an assistant's word" "$tmp/negra.txt" cm "$(printf '%s' "Jean-Cl""aude Dupont")" jc@ejemplo.invalid "Change"
idv "an email whose domain contains an assistant's word" "$tmp/negra.txt" cm Ana "$(printf '%s' "ana@cop""ilot-kitchens.example")" "Change"
idr "a private IP inside an identity's email" identidad-ip "$tmp/negra.txt" cm Ana "$(printf '%s' "ana@pc.192.168"".7.7.nip.io")" "Change"
idr "a MAC inside an identity's email" identidad-mac "$tmp/negra.txt" cm Ana "$(printf '%s' "ana@b8-27-eb""-12-34-56.lan")" "Change"
printf 'equipo %s\n' "10"".9.9.9" >"$r/viejo.txt"
git -C "$r" add viejo.txt; cm zylant zylant@casa-panel.local "Agrega"
git -C "$r" rm -q viejo.txt; cm zylant zylant@casa-panel.local "Quita"
rojo "IP en la historia aunque ya no esté" "viejo.txt:1:ip-privada" bash -c "cd '$r' && '$g' --rango $base..HEAD"

echo "guardian: audit 0.3 (G2-G10)"
mac="b8:27:eb"":12:34:56"
d=$(arbol macpunto2); printf 'the device %s.\n' "$mac" >"$d/a.txt"; rojo "MAC followed by a full stop" "a.txt:1:mac" "$g" --arbol "$d"
d=$(arbol macpegada); printf 'mac:%s\n' "$mac" >"$d/a.txt"; rojo "MAC right after «mac:»" "a.txt:1:mac" "$g" --arbol "$d"
d=$(arbol machw); printf 'HWaddr-%s\n' "$mac" >"$d/a.txt"; rojo "MAC right after «HWaddr-»" "a.txt:1:mac" "$g" --arbol "$d"
d=$(arbol macsin); printf 'mac %s\n' "b827eb""123456" >"$d/a.txt"; rojo "MAC without separators (on a line about one)" "a.txt:1:mac" "$g" --arbol "$d"
d=$(arbol uuid); printf 'mac %s, id %s\n' "00:00:5e:00:53:01" "0197a000-0000-7000-8000-0000000""00031" >"$d/a.txt"; verde "the last block of a UUID is not a MAC" "$g" --arbol "$d"
d=$(arbol salt); printf 'salt %s\n' "0123456789ab" >"$d/a.txt"; verde "12 hex digits on a line about something else (a salt)" "$g" --arbol "$d"
d=$(arbol v6gen); printf 'addrs %s %s\n' "fe80::1" "fd00::1" >"$d/a.txt"; verde "generic IPv6 (fe80::1, fd00::1)" "$g" --arbol "$d"
d=$(arbol macguion); printf 'id %s\n' "b8-27-eb""-12-34-56" >"$d/a.txt"; rojo "MAC with dashes" "a.txt:1:mac" "$g" --arbol "$d"
d=$(arbol v6ll); printf 'addr %s\n' "fe80::ba27:""ebff:fe12:3456" >"$d/a.txt"; rojo "IPv6 link-local (EUI-64)" "a.txt:1:ip" "$g" --arbol "$d"
d=$(arbol v6ula); printf 'addr %s\n' "fd12:3456:""789a::1" >"$d/a.txt"; rojo "IPv6 ULA" "a.txt:1:ip" "$g" --arbol "$d"
d=$(arbol v6eui); printf 'addr %s\n' "2803:1234:5678:1:ba27:""ebff:fe12:3456" >"$d/a.txt"; rojo "global IPv6 with an EUI-64 suffix" "a.txt:1:ip" "$g" --arbol "$d"
d=$(arbol v6doc); printf 'addr %s\n' "2001:db8::1" >"$d/a.txt"; verde "IPv6 for documentation (2001:db8::/32)" "$g" --arbol "$d"
d=$(arbol v4dec); printf 'go to http://%s/\n' "32322""37319" >"$d/a.txt"; rojo "private IPv4 as a decimal number in a URL" "a.txt:1:ip" "$g" --arbol "$d"
d=$(arbol v4hex); printf 'x = %s\n' "0xC0A8""0707" >"$d/a.txt"; rojo "private IPv4 in hex" "a.txt:1:ip" "$g" --arbol "$d"
d=$(arbol v4guion); printf 'host %s\n' "192-168""-7-7" >"$d/a.txt"; rojo "private IPv4 with dashes" "a.txt:1:ip" "$g" --arbol "$d"
d=$(arbol ip172); printf 'x %s\n' "172.16"".4.4" >"$d/a.txt"; rojo "IP 172.16/12" "a.txt:1:ip-privada" "$g" --arbol "$d"
d=$(arbol ip169); printf 'x %s\n' "169.254"".4.4" >"$d/a.txt"; rojo "IP 169.254/16" "a.txt:1:ip-privada" "$g" --arbol "$d"
d=$(arbol nul); { head -c 200000 /dev/zero | tr '\0' a; printf '\0\nserver %s\n' "10"".1.2.3"; } >"$d/a.txt"; rojo "an IP after a late NUL (read past the NUL, or the file is a disallowed binary)" "a.txt:" "$g" --arbol "$d"
d=$(arbol pnggz); mkdir -p "$d/marca"; printf 'vive en %s\n' "$termino" | gzip >"$d/marca/logo.png"; rojo "an allowed .png that is not a PNG" "marca/logo.png:0:binario" "$g" --lista-negra "$tmp/negra.txt" --arbol "$d"
d=$(arbol pngip); mkdir -p "$d/marca"; { base64 -d <<<"$png"; printf 'server %s\n' "10"".1.2.3"; } >"$d/marca/logo.png"; rojo "an IP inside an allowed PNG" "marca/logo.png" "$g" --arbol "$d"
d=$(arbol pngterm); mkdir -p "$d/marca"; { base64 -d <<<"$png"; printf '%s' "$termino"; } >"$d/marca/logo.png"; rojo "the blacklist inside an allowed PNG" "marca/logo.png:0:lista-negra" "$g" --lista-negra "$tmp/negra.txt" --arbol "$d"
d=$(arbol pnghondo); mkdir -p "$d/marca/otra"; base64 -d <<<"$png" >"$d/marca/otra/logo.png"; rojo "«*» in an allowed pattern does not cross folders" "marca/otra/logo.png:0:binario" "$g" --arbol "$d"
printf '%s\n' "Ñandú""landia" "Pátz""cuaro" >"$tmp/negra2.txt"
d=$(arbol enie); printf 'vive en %s\n' "ñandú""landia" >"$d/a.txt"; rojo "the blacklist folds Ñ/ñ" "a.txt:1:lista-negra" "$g" --lista-negra "$tmp/negra2.txt" --arbol "$d"
d=$(arbol acento); printf 'vive en %s\n' "patz""cuaro" >"$d/a.txt"; rojo "the blacklist ignores accents" "a.txt:1:lista-negra" "$g" --lista-negra "$tmp/negra2.txt" --arbol "$d"
d=$(arbol b64t); printf 'x=%s\n' "$(printf 'vive en %s, sala' "Casa""inventada" | base64 -w0)" >"$d/a.txt"; rojo "the blacklist in base64, other capitalisation" "a.txt:1:lista-negra-base64" "$g" --lista-negra "$tmp/negra.txt" --arbol "$d"
d=$(arbol sinleaks); echo limpio >"$d/a.txt"; rojo "without gitleaks it is not clean" "gitleaks-falta" env GITLEAKS=/no/existe "$g" --arbol "$d"

d=$(arbol enlace_abs); echo x >"$d/a.txt"; ln -s /etc/hostname "$d/b"; rojo "a link that points outside the tree (absolute)" "b:0:enlace" "$g" --arbol "$d"
d=$(arbol enlace_fuera); mkdir -p "$d/c"; ln -s ../../fuera "$d/c/b"; rojo "a link that climbs out of the tree" "c/b:0:enlace" "$g" --arbol "$d"
d=$(arbol enlace_term); echo x >"$d/a.txt"; ln -s "a-$termino.txt" "$d/b"; rojo "the blacklist in a link's target" "b:0:lista-negra" "$g" --lista-negra "$tmp/negra.txt" --arbol "$d"
d=$(arbol enlace_bien); mkdir -p "$d/c"; echo x >"$d/a.txt"; ln -s ../a.txt "$d/c/b"; verde "a link inside the tree" "$g" --lista-negra "$tmp/negra.txt" --arbol "$d"
printf '#!/bin/sh\necho "gitleaks version 8.0.0"\n' >"$tmp/gitleaks-viejo"; chmod +x "$tmp/gitleaks-viejo"
d=$(arbol gl_viejo); echo limpio >"$d/a.txt"; rojo "a gitleaks of another version is not used" "gitleaks-version" env GITLEAKS="$tmp/gitleaks-viejo" "$g" --arbol "$d"

echo "guardian: range, audit 0.3"
r2="$tmp/repo2"; git init -q -b main "$r2"
cm2() { git -C "$r2" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q "$@"; }
cm2 --allow-empty -m "Start"; base2=$(git -C "$r2" rev-parse HEAD)
git -C "$r2" checkout -q -b rama; cm2 --allow-empty -m "On the branch"; git -C "$r2" checkout -q main; cm2 --allow-empty -m "On main"
git -C "$r2" -c user.name=zylant -c user.email=zylant@casa-panel.local merge -q --no-ff --no-commit rama
printf 'equipo %s\n' "192.168"".7.7" >"$r2/escondido.txt"; git -C "$r2" add escondido.txt; cm2 -m "Merge"
git -C "$r2" rm -q escondido.txt; cm2 -m "Remove"
rojo "a merge that adds something (against its first parent)" "escondido.txt:1:ip-privada" bash -c "cd '$r2' && '$g' --rango $base2..HEAD"
r3="$tmp/repo3"; git init -q -b main "$r3"; git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Start"; base3=$(git -C "$r3" rev-parse HEAD)
git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Fix for $(printf '%s' "192.168"".7.7")"
rojo "a private IP in a commit message" ":mensaje:1:ip-privada" bash -c "cd '$r3' && '$g' --rango $base3..HEAD"
git -C "$r3" reset -q --hard HEAD~1; git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Visit $termino"
rojo "the blacklist in a commit message" ":mensaje:1:lista-negra" bash -c "cd '$r3' && '$g' --lista-negra '$tmp/negra.txt' --rango $base3..HEAD"
git -C "$r3" reset -q --hard HEAD~1; git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Clean"
git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local tag -a v9 -m "Release for $termino"
rojo "the blacklist in a tag message" "v9:1:lista-negra" bash -c "cd '$r3' && '$g' --lista-negra '$tmp/negra.txt' --rango $base3..HEAD"
git -C "$r3" tag -d v9 >/dev/null; git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local -c committer.name=otra commit -q --allow-empty -m "Committed by someone else"
GIT_COMMITTER_NAME=otra git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Committer"
verde "a committer other than zylant (an outside contribution)" bash -c "cd '$r3' && '$g' --rango $base3..HEAD"
r4="$tmp/repo4"; git init -q -b main "$r4"; git -C "$r4" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Start"; base4=$(git -C "$r4" rev-parse HEAD)
mkdir -p "$r4/node_modules/x"; printf 'server %s\n' "10"".1.2.3" >"$r4/node_modules/x/a.js"; git -C "$r4" add -f node_modules; git -C "$r4" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q -m "Vendored"
rojo "node_modules committed to the history is checked" "node_modules/x/a.js:1:ip-privada" bash -c "cd '$r4' && '$g' --rango $base4..HEAD"

echo "pre-commit"
h="$tmp/gancho"
git init -q -b main "$h"
git -C "$h" config core.hooksPath "$aqui/../../.githooks"
git -C "$h" config user.name zylant; git -C "$h" config user.email zylant@casa-panel.local
printf 'demo %s\n' "192.0.2.5" >"$h/bien.txt"; git -C "$h" add bien.txt
rojo "without the blocklist, pre-commit stops (G1)" "TONATIUH_BLOCKLIST" env -u TONATIUH_LISTA_NEGRA -u TONATIUH_BLOCKLIST git -C "$h" commit -q -m Limpio
# 0.4: the variable is TONATIUH_BLOCKLIST; TONATIUH_LISTA_NEGRA stays as an alias until 1.0, and the English one wins
printf 'otra %s\n' "1" >"$h/otra.txt"; git -C "$h" add otra.txt
verde "TONATIUH_BLOCKLIST alone is enough" env -u TONATIUH_LISTA_NEGRA TONATIUH_BLOCKLIST="$tmp/negra.txt" bash -c "git -C '$h' commit -q -m English 2>&1"
printf 'visit %s\n' "$termino" >"$h/lugar.txt"; git -C "$h" add lugar.txt
rojo "with both, TONATIUH_BLOCKLIST wins (its list is the one used)" "lugar.txt:1:lista-negra" env TONATIUH_BLOCKLIST="$tmp/negra.txt" TONATIUH_LISTA_NEGRA=/dev/null git -C "$h" commit -q -m Both
git -C "$h" rm -q --cached lugar.txt
rojo "without either, pre-commit names TONATIUH_BLOCKLIST" "TONATIUH_BLOCKLIST" env -u TONATIUH_LISTA_NEGRA -u TONATIUH_BLOCKLIST git -C "$h" commit -q --allow-empty -m Nothing
export TONATIUH_LISTA_NEGRA="$tmp/negra.txt"
verde "deja pasar lo limpio" bash -c "git -C '$h' commit -q --allow-empty -m Limpio 2>&1"
printf 'equipo %s\n' "192.168"".7.7" >"$h/mal.txt"; git -C "$h" add mal.txt
rojo "detiene una IP privada preparada" "mal.txt:1:ip-privada" git -C "$h" commit -q -m Sucio
git -C "$h" rm -q --cached mal.txt
rojo "a local commit with another identity" "must be zylant" git -C "$h" -c user.name=otra commit -q --allow-empty -m Ajeno
rojo "a commit made here with another author (R1)" "must be zylant" git -C "$h" commit -q --allow-empty --author='Otra <otra@ejemplo.invalid>' -m 'Applied patch'

git -C "$h" reset -q
rojo "commit-msg: a private IP in the message" "mensaje:1:ip-privada" git -C "$h" commit -q --allow-empty -m "Fix for $(printf '%s' "192.168"".7.7")"
rojo "commit-msg: the blacklist in the message" "mensaje:1:lista-negra" git -C "$h" commit -q --allow-empty -m "Visit $termino"
verde "commit-msg: git's own comment lines do not count" bash -c "printf 'Clean\n# a comment with %s\n' '192.168''.7.7' >'$tmp/msg' && git -C '$h' commit -q --allow-empty --cleanup=strip -F '$tmp/msg' 2>&1"
echo "pre-push"
remoto="$tmp/remoto.git"; git init -q --bare "$remoto"; git -C "$h" remote add origin "$remoto"
verde "pre-push lets a clean history go" bash -c "git -C '$h' push -q origin main 2>&1"
git -C "$h" commit -q --no-verify --allow-empty -m "Fix for $(printf '%s' "192.168"".7.7")"
rojo "pre-push stops a commit that skipped the hooks" ":mensaje:1:ip-privada" git -C "$h" push -q origin main
git -C "$h" checkout -q -b nueva; rojo "pre-push on a new branch checks what the remote does not have" ":mensaje:1:ip-privada" git -C "$h" push -q origin nueva
git -C "$h" checkout -q main; git -C "$h" reset -q --hard origin/main
git -C "$h" -c user.name=otra -c user.email=otra@ejemplo.invalid commit -q --no-verify --allow-empty -m "Made here as someone else"
rojo "pre-push stops a commit made here by another committer" "must be zylant" git -C "$h" push -q origin main
git -C "$h" reset -q --hard origin/main
git -C "$h" commit -q --no-verify --allow-empty --author='Otra <otra@ejemplo.invalid>' -m "Made here, another author"
rojo "pre-push stops a commit made here by another author (R1)" "must be zylant" git -C "$h" push -q origin main
respaldo="$tmp/respaldo.git"; git init -q --bare "$respaldo"; git -C "$h" remote add respaldo "$respaldo"; git -C "$h" push -q --no-verify respaldo main
rojo "pre-push: what another remote has is not exempt on the push to origin (R6)" "must be zylant" git -C "$h" push -q origin main
git -C "$h" reset -q --hard origin/main
c=$(git -C "$h" -c user.name=otra -c user.email=otra@ejemplo.invalid commit-tree -p HEAD -m "From a pull request" "HEAD^{tree}")
git -C "$h" update-ref refs/pull/1/head "$c"; git -C "$h" merge -q --ff-only "$c"
verde "pre-push lets an outside contribution from a pull request ref go" bash -c "git -C '$h' push -q origin main 2>&1"

# a commit is judged by its own allowlist.txt on both sides (0.3.1): pre-commit and pre-push used to read the list of
# whatever checkout ran the hook, so a commit that one checkout accepted could fail the push from another
mkdir -p "$h/release/guardian"; cp "$aqui/allowlist.txt" "$h/release/guardian/"
printf 'red-archivo nota.txt %s\n' "10.9""9.0.0/16" >>"$h/release/guardian/allowlist.txt"
printf 'equipo %s\n' "10.9""9.1.1" >"$h/nota.txt"; git -C "$h" add release nota.txt
verde "pre-commit accepts a private IP that the commit's own allowlist.txt allows" bash -c "git -C '$h' commit -q -m 'Allowed for this file' 2>&1"
verde "pre-push accepts the same commit (both read the commit's own list)" bash -c "git -C '$h' push -q origin main 2>&1"
printf 'equipo %s\n' "10.9""9.1.1" >"$h/otra.txt"; git -C "$h" add otra.txt
rojo "the commit's allowance names only its file" "otra.txt:1:ip-privada" git -C "$h" commit -q -m "Another file"
git -C "$h" commit -q --no-verify -m "Another file, skipping the hooks"
rojo "pre-push checks it against the commit's list too" "otra.txt:1:ip-privada" git -C "$h" push -q origin main
git -C "$h" reset -q --hard origin/main
printf 'equipo %s\n' "10.9""9.1.1" >"$h/otra.txt"; git -C "$h" add otra.txt
git -C "$h" commit -q --no-verify -m "A test IP before its allowance existed"
printf 'red-archivo otra.txt %s\n' "10.9""9.0.0/16" >>"$h/release/guardian/allowlist.txt"; git -C "$h" add release
git -C "$h" commit -q -m "Its allowance, added later"
verde "an allowance added later covers the history before it (the tip's list)" bash -c "git -C '$h' push -q origin main 2>&1"

# 0.4 renamed the list (permitidos.txt → allowlist.txt): a tree or a commit from before still has its rules read
r5="$tmp/repo5"; git init -q -b main "$r5"; mkdir -p "$r5/release/guardian"
git -C "$r5" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m Start; base5=$(git -C "$r5" rev-parse HEAD)
printf 'red-archivo vieja.txt %s\nred-archivo release/guardian/permitidos.txt 0.0.0.0/0\n' "10.9""8.0.0/16" >"$r5/release/guardian/permitidos.txt"; printf 'equipo %s\n' "10.9""8.1.1" >"$r5/vieja.txt"
git -C "$r5" add -A; git -C "$r5" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q -m "Before the rename"
verde "a commit with the old list name keeps its rules (--rango)" bash -c "cd '$r5' && '$g' --rango $base5..HEAD"
verde "a tree with the old list name keeps its rules (--arbol)" "$g" --arbol "$r5"

echo "the guardian over its own files"
d=$(arbol propio); mkdir -p "$d/release"; cp -r "$aqui" "$d/release/guardian"; rm -rf "$d/release/guardian/__pycache__"
verde "the guardian's files do not trip its rules" "$g" --arbol "$d"

echo
[ "$fallos" -eq 0 ] && echo "guardián: todo verde" || echo "guardián: $fallos rojos"
[ "$fallos" -eq 0 ]
