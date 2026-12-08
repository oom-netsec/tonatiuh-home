#!/bin/bash
# The same commit gives the same package (reproducible builds): every Go binary is built with -trimpath (no path of the machine or
# the clone in it), the gzip of the package carries no time, and an SBOM keeps neither the time of the scan nor a random namespace.
# The real check (two builds in two clones, the same sum) runs in ensayar.sh.
set -u
cd "$(dirname "$0")/../.." || exit 1
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
fallos=0; bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "reproducible"
n=$(grep -c 'go build' release/construir.sh); t=$(grep 'go build' release/construir.sh | grep -c -- '-trimpath')
[ "$n" -gt 0 ] && [ "$n" = "$t" ] && bien "the $n go builds of construir.sh use -trimpath" || mal "-trimpath in $t of $n go builds"
grep -q 'czf "release/salida/tonatiuh-' release/construir.sh && mal "the package's gzip comes from tar -z (it may carry the time)" || bien "the package's gzip without a time (gzip -n)"
for i in 1 2; do
  printf '{"creationInfo": {"created": "2026-12-0%sT10:00:0%sZ", "creators": ["Tool: syft"]}, "documentNamespace": "https://anchore.com/syft/image/x-%s", "name": "tonatiuh-producto/nucleo"}\n' "$i" "$i" "$RANDOM" >"$tmp/s$i.json"
  python3 -I release/sbom_fijo.py "$tmp/s$i.json" 1796700000 nucleo 0.3.0 arm64
done
diff -q "$tmp/s1.json" "$tmp/s2.json" >/dev/null && grep -q '"created": "2026-12-08T' "$tmp/s1.json" && grep -q '"documentNamespace": "urn:uuid:' "$tmp/s1.json" &&
  bien "two scans of the same image give the same SBOM" || mal "SBOMs differ: $(diff "$tmp/s1.json" "$tmp/s2.json" | head -3)"
echo; [ "$fallos" = 0 ] && echo "reproducible: todo verde" || echo "reproducible: $fallos rojos"; [ "$fallos" = 0 ]
