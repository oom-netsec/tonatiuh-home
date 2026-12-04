#!/bin/bash
# La suite real de Frontend (frontend/pruebas/real/, `npm run real`) en el ensayo: la interfaz contra el núcleo, el recolector y el ejecutor de
# este commit, con aparatos de mentira, en un espacio de red propio y sin salida (frontend/ensayo/real.sh). No usa ninguna Pi, ni la de ensayo
# ni la de la casa, ni toca aparatos reales. Chromium del sistema. Uso: front_real.sh
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/../../frontend"
# shellcheck source=../entorno.sh
source ../release/entorno.sh
[ -x node_modules/.bin/playwright ] || npm ci --no-fund --silent
npm run real
