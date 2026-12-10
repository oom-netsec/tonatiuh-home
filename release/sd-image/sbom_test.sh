#!/bin/bash
# The guardian over an SBOM: ONLY the fileNames of tzdata's zone catalog (usr/share/zoneinfo/, with right/ and posix/
# under it) are left out; everything else is checked with the blocklist. With a fake SBOM and a fake blocklist.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "SBOM for the guardian"
echo "Ciudad_Falsa" >"$tmp/blocklist"
check() { # $1: the SBOM as JSON; exits 0 if the guardian (with the blocklist) finds nothing in it once filtered
  rm -rf "$tmp/a"; mkdir -p "$tmp/a"; printf '%s' "$1" >"$tmp/x.spdx.json"
  python3 -I "$R/release/sd-image/sbom-for-guardian.py" "$tmp/x.spdx.json" >"$tmp/a/x.spdx.txt" || return 2
  ! "$R/release/guardian/guardian.sh" --lista-negra "$tmp/blocklist" --arbol "$tmp/a" 2>/dev/null | grep -q ':lista-negra'
}
zone='{"name":"tonatiuh-producto/nucleo","packages":[{"name":"tzdata","versionInfo":"2026a"}],"files":[{"fileName":"usr/share/zoneinfo/America/Ciudad_Falsa"},{"fileName":"usr/share/zoneinfo/right/America/Ciudad_Falsa"},{"fileName":"usr/share/zoneinfo/posix/America/Ciudad_Falsa"}]}'
check "$zone" && ok "the term in the zoneinfo catalog (and in right/ and posix/) passes" || fail "zoneinfo did not pass"
check '{"name":"Ciudad_Falsa","files":[]}' && fail "the term in name should fail" || ok "the term in name: red"
check '{"packages":[{"name":"x","versionInfo":"1-Ciudad_Falsa"}]}' && fail "the term in a version should fail" || ok "the term in a version: red"
check '{"files":[{"fileName":"etc/Ciudad_Falsa.conf"}]}' && fail "the term in another path should fail" || ok "the term in another path: red"
check '{"files":[{"fileName":"opt/usr/share/zoneinfo/Ciudad_Falsa"}]}' && fail "zoneinfo outside usr/share should fail" || ok "zoneinfo outside usr/share/: red"
check '{"files":[{"fileName":"usr/share/zoneinfo/x","comment":"Ciudad_Falsa"}]}' && fail "the term in another field of the same file should fail" || ok "the term in another field of the same file: red"
check '{"files":[{"comment":"usr/share/zoneinfo/Ciudad_Falsa"}]}' && fail "a zoneinfo path outside fileName should fail" || ok "the zoneinfo path in another field: red"
check '{"files":[{"fileName":"usr/share/zoneinfoX/Ciudad_Falsa"}]}' && fail "zoneinfo without the slash should fail" || ok "zoneinfoX (without the slash): red"
check '{"files":[{"fileName":"usr/share/zoneinfo/../Ciudad_Falsa"}]}' && fail "zoneinfo with .. should fail" || ok "zoneinfo/../: red"
check '{"files":[{"xfileName":"usr/share/zoneinfo/Ciudad_Falsa"}]}' && fail "a field that only ends in fileName should fail" || ok "an xfileName field: red"

echo; [ "$failures" = 0 ] && echo "SBOM: all green" || echo "SBOM: $failures failed"; exit "$failures"
