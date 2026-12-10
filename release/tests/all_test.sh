#!/bin/bash
# The laptop CI requires the blocklist and hands it to the guardian (audit 0.3, G1).
set -u
# the maintainer's own blocklist (all.sh exports it) would win over the test's: the test uses only its own
unset TONATIUH_BLOCKLIST TONATIUH_LISTA_NEGRA
R=$(cd "$(dirname "$0")/../.." && pwd); failures=0
if s=$(env -u TONATIUH_LISTA_NEGRA -u TONATIUH_BLOCKLIST "$R/release/ci/all.sh" 2>&1); then echo "  ✗ without the blocklist all.sh should stop"; failures=1
else grep -q 'for maintainers' <<<"$s" && grep -q 'CONTRIBUTING' <<<"$s" && echo "  ✓ without the blocklist all.sh stops, says it is for maintainers and points contributors to CONTRIBUTING" || { echo "  ✗ stopped for something else: $s"; failures=1; }; fi
"$R/release/ci/all.sh" --lista | grep '^guardian' | grep -vq -- '--blocklist "$TONATIUH_BLOCKLIST"' && { echo "  ✗ a guardian step without the blocklist"; failures=1; } || echo "  ✓ every guardian step gets the blocklist"
# the hooks have to be on (core.hooksPath): without them a commit skips the guardian (audit 0.3)
t=$(mktemp -d); git clone -q --no-hardlinks "$R" "$t/r" 2>/dev/null; git -C "$t/r" checkout -q --detach "$(git -C "$R" rev-parse HEAD)" 2>/dev/null
cp "$R/release/ci/all.sh" "$t/r/release/ci/all.sh"; git -C "$t/r" config core.hooksPath ""; git -C "$t/r" update-index --assume-unchanged release/ci/all.sh
if s=$(TONATIUH_LISTA_NEGRA=/dev/null "$t/r/release/ci/all.sh" 2>&1); then echo "  ✗ without the hooks on all.sh should stop"; failures=1
else grep -q 'the hooks are off.*core.hooksPath' <<<"$s" && echo "  ✓ without the hooks on (core.hooksPath) all.sh stops" || { echo "  ✗ stopped for something else: $(tail -1 <<<"$s")"; failures=1; }; fi
rm -rf "$t"
grep -q 'config core.hooksPath .githooks' "$R/release/rehearse.sh" && echo "  ✓ rehearse.sh turns the hooks on in its clone" || { echo "  ✗ rehearse.sh does not turn the hooks on in its clone"; failures=1; }
exit "$failures"
