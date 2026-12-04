#!/bin/bash
# Lo que CI exige al frontend. Sin frontend/ sale bien y lo dice.
set -euo pipefail
AQUI=$(dirname "$(readlink -f "$0")"); cd "$AQUI/../.."
[ -f frontend/package.json ] || { echo "frontend/ no existe todavía: nada que revisar"; exit 0; }
source release/entorno.sh; cd frontend
npm ci --no-fund
npm audit --omit=dev --audit-level=high
npm run lint --if-present
npm run check
npm test
npm run build
node "$AQUI/presupuesto.mjs" build 200
echo "frontend: todo OK"
