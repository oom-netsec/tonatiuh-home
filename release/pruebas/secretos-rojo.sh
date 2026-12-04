#!/bin/bash
# Demuestra que el escaneo se pone rojo: un secreto que ya se borró pero sigue en el historial, y un historial recortado.
set -euo pipefail
S=$(readlink -f "$(dirname "$0")/../ci/secretos.sh"); T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT
g() { git -C "$T/r" -c user.name=x -c user.email=x@example.invalid "$@"; }
git init -q "$T/r"; echo hola >"$T/r/a"; g add a; g commit -qm uno
"$S" "$T/r" >/dev/null 2>&1 || { echo "  ✗ un repo limpio debía pasar"; exit 1; }
# se arma aquí, al azar, para que este archivo no traiga ninguno
printf 'github_token = "gh%s_%s"\n' p "$(head -c 400 /dev/urandom | tr -dc 'A-Za-z0-9' | head -c 36)" >"$T/r/b"; g add b; g commit -qm dos; g rm -q b; g commit -qm tres
if "$S" "$T/r" >"$T/salida" 2>&1; then echo "  ✗ no vio el secreto en el historial"; exit 1; fi
grep -q 'leaks found: 1' "$T/salida" || { echo "  ✗ falló por otra causa"; cat "$T/salida"; exit 1; }
echo "  ✓ rojo: secreto borrado que sigue en el historial"
git clone -q --depth 1 "file://$T/r" "$T/corto"
if "$S" "$T/corto" >/dev/null 2>&1; then echo "  ✗ aceptó un historial recortado"; exit 1; fi
echo "  ✓ rojo: historial recortado"
