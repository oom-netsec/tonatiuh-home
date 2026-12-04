#!/bin/bash
# El flujo de CI es YAML válido y cumple lo nuestro: acciones por SHA, solo lectura, tiempo máximo por trabajo, sin credenciales guardadas.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/../.."
go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12 -shellcheck= .github/workflows/*.yml
for f in .github/workflows/*.yml; do
  if grep -E '^\s*(- )?uses:' "$f" | grep -vE '@[0-9a-f]{40} # v[0-9]'; then echo "  ✗ $f: acción sin SHA y versión"; exit 1; fi
  grep -Pzq '\npermissions:\n  contents: read\n' "$f" || { echo "  ✗ $f: permisos"; exit 1; }
  [ "$(grep -cE '^\s+permissions:|write-all|pull_request_target|\$\{\{ *secrets\.' "$f")" = 0 ] || { echo "  ✗ $f: permisos o secretos de más"; exit 1; }
  [ "$(grep -c 'runs-on:' "$f")" = "$(grep -c 'timeout-minutes:' "$f")" ] || { echo "  ✗ $f: trabajo sin tiempo máximo"; exit 1; }
  [ "$(grep -c 'actions/checkout@' "$f")" = "$(grep -c 'persist-credentials: false' "$f")" ] || { echo "  ✗ $f: checkout deja credenciales"; exit 1; }
  grep -q '^concurrency:' "$f" || { echo "  ✗ $f: sin concurrency"; exit 1; }
done
echo "  ✓ CI: acciones por SHA, solo lectura, tiempos y concurrencia"
