#!/bin/bash
# cell.sh FROM=<older package> (the 0.3 → 0.4 update cell): an unreadable FROM stops it before any VM, and the update steps parse.
set -u
here=$(cd "$(dirname "$0")" && pwd); failures=0
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/0.4.0"; printf 'version=0.4.0\n' >"$tmp/0.4.0/version.txt"; tar -C "$tmp" -czf "$tmp/p.tar.gz" 0.4.0
out=$(FROM=$tmp/missing.tar.gz HOME=$tmp "$here/cell.sh" debian13-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'FROM' <<<"$out" && echo "  ✓ an unreadable FROM stops the cell before the VM" || { echo "  ✗ FROM unreadable: exit $e: $out"; failures=1; }
[ -f "$here/from-03.sh" ] && bash -n "$here/from-03.sh" && echo "  ✓ from-03.sh parses" || { echo "  ✗ from-03.sh missing or does not parse"; failures=1; }
grep -q 'source "$here/from-03.sh"' "$here/cell.sh" && echo "  ✓ cell.sh runs the update steps when FROM is set" || { echo "  ✗ cell.sh does not source from-03.sh"; failures=1; }
exit "$failures"
