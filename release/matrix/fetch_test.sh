#!/bin/bash
# fetch.sh with a fake curl: a pinned SHA-256 (images.sha256, versioned) wins over what the server says; a cached image is
# checked against it every time; the pinned entry is never overwritten by a different sum (audit 0.3, G11).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "fetch"
m=$tmp/m; mkdir -p "$m" "$tmp/bin" "$tmp/home"; cp "$R/release/matrix/fetch.sh" "$m/"
echo "cell1 https://images.invalid/d/one.qcow2" >"$m/cells.txt"
echo "good image" >"$tmp/good"; good=$(sha256sum "$tmp/good" | cut -d' ' -f1)
echo "other image" >"$tmp/other"
# fake curl: the server serves $tmp/served and publishes its sum (whatever it is: a compromised server lies)
cat >"$tmp/bin/curl" <<C
#!/bin/bash
o=; u=; while [ \$# -gt 0 ]; do case \$1 in -o) o=\$2; shift;; http*) u=\$1;; esac; shift; done
case \$u in *.sha256) sha256sum "$tmp/served" | cut -d' ' -f1;; *SUMS|*CHECKSUM|*/) exit 22;; *) cp "$tmp/served" "\$o";; esac
C
chmod +x "$tmp/bin/curl"
fetch() { env HOME="$tmp/home" PATH="$tmp/bin:$PATH" "$m/fetch.sh" >"$tmp/s" 2>&1; }
# pinned to the good one; the server serves another (and its sum): it is not accepted and the pin is not rewritten
echo "$good cell1 https://images.invalid/d/one.qcow2" >"$m/images.sha256"; cp "$tmp/other" "$tmp/served"
fetch && fail "a different image than the pinned one was accepted" || ok "a download that does not match the pinned sum is refused"
grep -q "^$good cell1 " "$m/images.sha256" && ok "the pinned sum is not overwritten" || fail "the pinned sum changed: $(cat "$m/images.sha256")"
# the good one, downloaded and pinned; then someone changes the cached one: it is checked again
cp "$tmp/good" "$tmp/served"; fetch && ok "the pinned image is accepted" || fail "the pinned image was refused: $(tail -1 "$tmp/s")"
echo "changed" >"$tmp/home/.cache/tonatiuh-producto/vm/cell1.qcow2"; cp "$tmp/other" "$tmp/served"
fetch && fail "a changed cached image was accepted" || ok "a cached image is checked against the pinned sum every time"
# the seal's own cells (update:…, camera:…) have no image of their own (audit 0.4, R9): they are skipped, and a cell name matches exactly
printf 'cell1 https://images.invalid/d/one.qcow2\nupdate:cell1\ncamera:cell1\n' >"$m/cells.txt"
cp "$tmp/good" "$tmp/served"; fetch cell1 && ok "a distro cell is fetched while its update: and camera: rows are skipped" || fail "with update:/camera: rows: $(tail -2 "$tmp/s")"
exit "$failures"
