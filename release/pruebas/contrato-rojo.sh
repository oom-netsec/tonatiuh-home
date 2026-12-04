#!/bin/bash
# Demuestra que el trabajo «contrato» se pone rojo: rompe una copia del contrato de tres formas y exige que npm test falle cada vez.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/../.."
T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT
git ls-files -z contrato docs release/contrato legado | xargs -0 cp --parents -t "$T"
ln -s "$PWD/release/contrato/node_modules" "$T/release/contrato/node_modules"
probar() { (cd "$T/release/contrato" && npm test >"$T/salida" 2>&1); }
probar || { echo "la copia sin cambios debía pasar"; tail -30 "$T/salida"; exit 1; }
romper() { # nombre, archivo, programa de python que recibe el texto en s
  cp "$T/$2" "$T/bueno"
  python3 -I -c "import sys;p=sys.argv[1];s=open(p).read();o=s;$3;assert s!=o,'no cambió nada';open(p,'w').write(s)" "$T/$2"
  if probar; then echo "  ✗ $1: pasó y no debía"; exit 1; fi
  grep -q '^✖\|not ok\|AssertionError' "$T/salida" || { echo "  ✗ $1: falló por otra causa"; tail -20 "$T/salida"; exit 1; }
  cp "$T/bueno" "$T/$2"; echo "  ✓ rojo: $1"
}
romper "operación sin x-roles" contrato/openapi.yaml "s=s.replace('      x-roles:\n      - admin\n','',1)"
romper "acción sin PIN" contrato/openapi.yaml "s=s.replace('x-pin: true','x-pin: false',1)"
romper "ejemplo que no cumple su esquema" contrato/ejemplos/viva.json "s='{\"ok\": \"quizá\"}'"
