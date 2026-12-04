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

d=$(arbol prueba); printf 'ip := "%s"\n' "10.0"".0.1" >"$d/red_test.go"
verde "IP privada genérica permitida solo en pruebas" "$g" --arbol "$d"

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
cm otra otra@ejemplo.invalid "Cambio ajeno"
rojo "autor distinto de zylant" ":0:autor" bash -c "cd '$r' && '$g' --rango $base..HEAD"
git -C "$r" reset -q --hard HEAD~1
printf 'equipo %s\n' "10"".9.9.9" >"$r/viejo.txt"
git -C "$r" add viejo.txt; cm zylant zylant@casa-panel.local "Agrega"
git -C "$r" rm -q viejo.txt; cm zylant zylant@casa-panel.local "Quita"
rojo "IP en la historia aunque ya no esté" "viejo.txt:1:ip-privada" bash -c "cd '$r' && '$g' --rango $base..HEAD"

echo "pre-commit"
h="$tmp/gancho"
git init -q -b main "$h"
git -C "$h" config core.hooksPath "$aqui/../../.githooks"
git -C "$h" config user.name zylant; git -C "$h" config user.email zylant@casa-panel.local
printf 'demo %s\n' "192.0.2.5" >"$h/bien.txt"; git -C "$h" add bien.txt
verde "deja pasar lo limpio" bash -c "git -C '$h' commit -q -m Limpio 2>&1"
printf 'equipo %s\n' "192.168"".7.7" >"$h/mal.txt"; git -C "$h" add mal.txt
rojo "detiene una IP privada preparada" "mal.txt:1:ip-privada" git -C "$h" commit -q -m Sucio
git -C "$h" rm -q --cached mal.txt
rojo "detiene otro autor" "el autor debe ser" git -C "$h" -c user.name=otra commit -q --allow-empty -m Ajeno

echo
[ "$fallos" -eq 0 ] && echo "guardián: todo verde" || echo "guardián: $fallos rojos"
[ "$fallos" -eq 0 ]
