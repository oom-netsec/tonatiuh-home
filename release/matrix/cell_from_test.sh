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
# the base image is re-checked against its pin on every use (audit 0.4, R25), through fetch.sh, never just found on disk
grep -q '"$here/fetch.sh" "$cell"' "$here/cell.sh" && ! grep -q '\[ -f "$base" \] ||' "$here/cell.sh" && echo "  ✓ cell.sh re-checks the base image's pin (fetch.sh) before using it" || { echo "  ✗ cell.sh uses a cached image without re-checking its pin"; failures=1; }
# the seal's own cells (audit 0.4, R9): «update:<cell>» and «camera:<cell>» are rows of cells.txt, run by matrix.sh --full; the update
# cell takes the 0.3.1 package from TONATIUH_FROM, checked against its pinned sum before any VM
grep -qx 'update:debian13-amd64' "$here/cells.txt" && grep -qx 'update:fedora45-amd64' "$here/cells.txt" && grep -qx 'camera:debian13-amd64' "$here/cells.txt" && grep -qx 'camera:fedora45-amd64' "$here/cells.txt" &&
  echo "  ✓ cells.txt has the update and camera cells on debian13 and fedora45" || { echo "  ✗ cells.txt lacks the update/camera cells"; failures=1; }
printf 'not the package\n' >"$tmp/fake-0.3.1.tar.gz"
out=$(TONATIUH_FROM=$tmp/fake-0.3.1.tar.gz HOME=$tmp "$here/cell.sh" update:debian13-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'pinned sum' <<<"$out" && echo "  ✓ an update cell with a 0.3.1 package that does not match its pin stops before the VM" || { echo "  ✗ wrong 0.3.1 package: exit $e: $out"; failures=1; }
out=$(HOME=$tmp "$here/cell.sh" camera:nowhere-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'unknown cell: nowhere-amd64' <<<"$out" && echo "  ✓ a prefixed cell names its distro cell (camera:nowhere-amd64 → unknown cell nowhere-amd64)" || { echo "  ✗ prefixed unknown cell: $e: $out"; failures=1; }
grep -q 'source "$here/camera.sh"' "$here/cell.sh" && echo "  ✓ the camera cell runs camera.sh" || { echo "  ✗ cell.sh does not run camera.sh"; failures=1; }
exit "$failures"
