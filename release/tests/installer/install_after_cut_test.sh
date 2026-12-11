#!/bin/bash
# Audit 0.4, R7: an install cut by a power failure after «compose up» started the containers (the SD image's first boot) runs again:
# the ports its own containers hold are not «in use» by someone else.
source "$(dirname "$0")/common.sh"
echo "install after a cut"
setup debian-13; with_docker
tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || { fail "install failed"; cat "$tmp/s"; }
grep -v '"type": "done"' "$ROOT/install.json" >"$tmp/m" && cp "$tmp/m" "$ROOT/install.json"   # the cut: no «done» record
printf '  0: 00000000:01BB 00000000:0000 0A\n' >>"$SYS/proc/net/tcp"; touch "$STATE/running"   # Tonatiuh's own edge listens on 443
s=$(tonatiuh install --yes --firewall no 2>&1); rc=$?
[ "$rc" = 0 ] && ! grep -qE "already in use|ya está ocupado" <<<"$s" && ok "its own containers' ports do not stop the rerun" || fail "rerun ($rc): $(tail -3 <<<"$s")"
rm -f "$STATE/running"; setup debian-13; with_docker
printf '  0: 00000000:01BB 00000000:0000 0A\n' >>"$SYS/proc/net/tcp"
s=$(tonatiuh install --yes --firewall no 2>&1); rc=$?
[ "$rc" != 0 ] && grep -qE "443/tcp (is already in use|ya está ocupado)" <<<"$s" && ok "someone else on 443 still stops a fresh install" || fail "fresh install with 443 busy ($rc): $s"
finish "install after a cut"
