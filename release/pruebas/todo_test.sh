#!/bin/bash
# The laptop CI requires the blacklist and hands it to the guardian (audit 0.3, G1).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); fallos=0
if s=$(env -u TONATIUH_LISTA_NEGRA -u TONATIUH_BLOCKLIST "$R/release/ci/todo.sh" 2>&1); then echo "  ✗ without the blacklist todo.sh should stop"; fallos=1
else grep -q 'for maintainers' <<<"$s" && grep -q 'CONTRIBUTING' <<<"$s" && echo "  ✓ without the blacklist todo.sh stops, says it is for maintainers and points contributors to CONTRIBUTING" || { echo "  ✗ stopped for something else: $s"; fallos=1; }; fi
"$R/release/ci/todo.sh" --lista | grep '^guardián' | grep -vq -- '--lista-negra "$TONATIUH_BLOCKLIST"' && { echo "  ✗ a guardian step without the blacklist"; fallos=1; } || echo "  ✓ every guardian step gets the blacklist"
# the hooks have to be on (core.hooksPath): without them a commit skips the guardian (audit 0.3)
t=$(mktemp -d); git clone -q --no-hardlinks "$R" "$t/r" 2>/dev/null; git -C "$t/r" checkout -q --detach "$(git -C "$R" rev-parse HEAD)" 2>/dev/null
cp "$R/release/ci/todo.sh" "$t/r/release/ci/todo.sh"; git -C "$t/r" config core.hooksPath ""; git -C "$t/r" update-index --assume-unchanged release/ci/todo.sh
if s=$(TONATIUH_LISTA_NEGRA=/dev/null "$t/r/release/ci/todo.sh" 2>&1); then echo "  ✗ without the hooks on todo.sh should stop"; fallos=1
else grep -q 'the hooks are off.*core.hooksPath' <<<"$s" && echo "  ✓ without the hooks on (core.hooksPath) todo.sh stops" || { echo "  ✗ stopped for something else: $(tail -1 <<<"$s")"; fallos=1; }; fi
rm -rf "$t"
grep -q 'config core.hooksPath .githooks' "$R/release/ensayar.sh" && echo "  ✓ ensayar.sh turns the hooks on in its clone" || { echo "  ✗ ensayar.sh does not turn the hooks on in its clone"; fallos=1; }
exit "$fallos"
