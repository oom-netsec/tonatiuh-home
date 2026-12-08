#!/bin/bash
# The laptop CI requires the blacklist and hands it to the guardian (audit 0.3, G1).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); fallos=0
if s=$(env -u TONATIUH_LISTA_NEGRA "$R/release/ci/todo.sh" 2>&1); then echo "  ✗ without the blacklist todo.sh should stop"; fallos=1
else grep -q 'lista negra' <<<"$s" && echo "  ✓ without the blacklist todo.sh stops" || { echo "  ✗ stopped for something else: $s"; fallos=1; }; fi
"$R/release/ci/todo.sh" --lista | grep '^guardián' | grep -vq -- '--lista-negra "$TONATIUH_LISTA_NEGRA"' && { echo "  ✗ a guardian step without the blacklist"; fallos=1; } || echo "  ✓ every guardian step gets the blacklist"
exit "$fallos"
