#!/bin/bash
# What CI requires of the frontend. Without frontend/ it passes and says so.
set -euo pipefail
HERE=$(dirname "$(readlink -f "$0")"); cd "$HERE/../.."
[ -f frontend/package.json ] || { echo "frontend/ does not exist yet: nothing to check"; exit 0; }
source release/env.sh; cd frontend
npm ci --no-fund
npm audit --omit=dev --audit-level=high
npm run lint --if-present
npm run check
npm test
npm run build
node "$HERE/budget.mjs" build 200
echo "frontend: all OK"
