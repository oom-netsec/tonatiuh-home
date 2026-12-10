#!/bin/bash
# check.sh without root: a fake mount copies a tree built here. Green with everything in order; red if the guardian does not get to run
# (unreadable blocklist: exits 2), if the package is not one sealed by a rehearsal, or if the image's copy does not equal the sealed one.
set -u
# the maintainer's own blocklist (all.sh exports it) would win over the test's: the test uses only its own
unset TONATIUH_BLOCKLIST TONATIUH_LISTA_NEGRA
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'chmod -R u+rwX "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "check the SD image (without root)"
F=$tmp/fakes; mkdir -p "$F" "$tmp/home/.cache/tonatiuh-producto/tmp"
fake() { printf '#!/bin/bash\n%s\n' "${2:-exit 0}" >"$F/$1"; chmod +x "$F/$1"; }
fake sudo 'exec "$@"'; fake umount; fake mountpoint 'exit 1'
fake losetup 'case "$*" in *--show*) echo /dev/loop7;; esac; exit 0'
fake mount 'for x; do t=$x; done; case "$*" in *p2*) cp -a "$TREE/root/." "$t";; *p1*) cp -a "$TREE/boot/." "$t";; esac'
tree() { # $1: if «other», the image's package is not the sealed one
  rm -rf "$tmp/tree" "$tmp/p"; local r=$tmp/tree/root; mkdir -p "$r/opt/tonatiuh-paquete/9.9.9" "$r/etc/systemd/system/multi-user.target.wants" "$r/usr/local/lib/tonatiuh" "$r/boot/firmware" "$r/etc/ssh" "$tmp/tree/boot"
  echo version=9.9.9 >"$r/opt/tonatiuh-paquete/9.9.9/version.txt"; echo layer >"$tmp/layer"; tar -C "$tmp" --owner=0 --group=0 -cf "$r/opt/tonatiuh-paquete/9.9.9/tonatiuh-imagenes-9.9.9.tar" layer
  mkdir -p "$tmp/p"; cp -a "$r/opt/tonatiuh-paquete/9.9.9" "$tmp/p/"; tar -C "$tmp/p" --owner=0 --group=0 -czf "$tmp/tonatiuh-9.9.9.tar.gz" 9.9.9
  [ "${1:-}" = other ] && echo changed >"$r/opt/tonatiuh-paquete/9.9.9/version.txt.extra"
  cp "$R/release/sd-image/tonatiuh-first-run.service" "$r/etc/systemd/system/"; ln -s /etc/systemd/system/tonatiuh-first-run.service "$r/etc/systemd/system/multi-user.target.wants/"
  cp "$R/release/sd-image/first-run.sh" "$r/usr/local/lib/tonatiuh/"; cp "$R/release/sd-image/tonatiuh-notice.service" "$R/release/sd-image/tonatiuh-notice.timer" "$r/etc/systemd/system/"
  echo "image" | xz >"$tmp/s/tonatiuh-9.9.9-raspberrypi-arm64.img.xz"; (cd "$tmp/s" && sha256sum tonatiuh-9.9.9-raspberrypi-arm64.img.xz >tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256)
}
mkdir -p "$tmp/s" "$tmp/seals"; echo "Ciudad_Falsa" >"$tmp/blocklist"
# the seal, in the format release/rehearse.sh writes
seal() { printf 'CI, paquete y matriz 2026-01-01T00:00Z\npaquete %s tonatiuh-9.9.9.tar.gz\n' "$(sha256sum "$tmp/tonatiuh-9.9.9.tar.gz" | cut -d' ' -f1)" >"$tmp/seals/rehearsed-abc"; }
gl=${GITLEAKS:-$HOME/.cache/tonatiuh-producto/herramientas/gitleaks-8.30.1}
run() { env HOME="$tmp/home" GITLEAKS="$gl" PATH="$F:$PATH" TREE="$tmp/tree" TONATIUH_TEST=1 TONATIUH_SEALS="$tmp/seals" TONATIUH_BLOCKLIST="$1" \
  "$R/release/sd-image/check.sh" "$tmp/s/tonatiuh-9.9.9-raspberrypi-arm64.img.xz" "$tmp/tonatiuh-9.9.9.tar.gz" >"$tmp/out" 2>&1; }
tree; seal
run "$tmp/blocklist" && ok "everything in order: green" || fail "should be green: $(grep ✗ "$tmp/out")"
run "$tmp/does-not-exist" && fail "with an unreadable blocklist it should fail" || { grep -q 'guardian did not run' "$tmp/out" && ok "the guardian did not run (exits 2): red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
rm "$tmp/seals/rehearsed-abc"; run "$tmp/blocklist" && fail "with an unsealed package it should fail" || { grep -q 'not one sealed' "$tmp/out" && ok "an unsealed package: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree other; seal; run "$tmp/blocklist" && fail "with another package in the image it should fail" || { grep -q 'does not equal the sealed one' "$tmp/out" && ok "the image's package differs from the sealed one: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree; seal; run "$tmp/blocklist"; ! grep -q 'carries something from the laptop' "$tmp/out" && ok "the checked tree does not carry the mount's path (with the \$HOME)" || fail "copied with the mount's path: $(grep laptop "$tmp/out" | head -1)"
# something from the blocklist in the image (0.4: the guardian's rule is «blocklist»; 0.3 called it «lista-negra»)
tree; echo "Ciudad_Falsa" >"$tmp/tree/root/etc/hostname"; seal
run "$tmp/blocklist" && fail "with the blocklist in the image it should fail" || { grep -q 'the guardian found: .*etc/hostname:1:blocklist' "$tmp/out" && ok "the blocklist in the image: red, and it says where" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree; seal
# the old names (TONATIUH_PRUEBA, TONATIUH_SELLOS, TONATIUH_LISTA_NEGRA) still work
env HOME="$tmp/home" GITLEAKS="$gl" PATH="$F:$PATH" TREE="$tmp/tree" TONATIUH_PRUEBA=1 TONATIUH_SELLOS="$tmp/seals" TONATIUH_LISTA_NEGRA="$tmp/blocklist" \
  "$R/release/sd-image/check.sh" "$tmp/s/tonatiuh-9.9.9-raspberrypi-arm64.img.xz" "$tmp/tonatiuh-9.9.9.tar.gz" >"$tmp/out" 2>&1 &&
  ok "TONATIUH_PRUEBA, TONATIUH_SELLOS and TONATIUH_LISTA_NEGRA still work" || fail "old names: $(grep ✗ "$tmp/out")"
echo; [ "$failures" = 0 ] && echo "check: all green" || echo "check: $failures failed"; exit "$failures"
