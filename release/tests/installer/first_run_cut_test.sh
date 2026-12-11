#!/bin/bash
# The SD image's first run with the REAL installer: if the Pi loses power after Tonatiuh is already installed (the containers
# listen on 443) and before the unit is disabled, on coming back it must not loop on «443 busy»: it sees the installation is
# complete, skips it and only writes the note with the code and the fingerprint.
source "$(dirname "$0")/common.sh"
echo "first run after a cut at the end"
setup raspbian-13; with_docker
mkdir -p "$SYS/opt/tonatiuh-package" "$SYS/boot/firmware"; cp -r "$PKG" "$SYS/opt/tonatiuh-package/0.1.0"
fake ip 'case "$*" in *"route show default"*) echo "default via 192.0.2.1 dev eth0";; *"route get"*) echo "192.0.2.1 dev eth0 src 192.0.2.10 uid 0";; *) exit 1;; esac'
fake curl 'echo "{\"caFingerprint\":\"0123abcd\",\"pending\":true}"'; fake sleep 'exit 0'
first_run() { TONATIUH_SISTEMA="$SYS" sh "$REPO/release/sd-image/first-run.sh" >"$tmp/s" 2>&1; }
# the cut: the installer already finished (the containers listen on 443) and the core already left the code; the unit was not disabled
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "the first install failed"
printf '  0: 00000000:01BB 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' >>"$SYS/proc/net/tcp"
mkdir -p "$ROOT/data"; echo QWERTY23 >"$ROOT/data/first-run.txt"; : >"$LOG"
first_run && ok "on coming back, it finishes" || fail "did not finish: $(cat "$SYS/boot/firmware/tonatiuh-first-run.txt" 2>/dev/null | head -3)"
grep -q 'QWERTY23' "$SYS/boot/firmware/tonatiuh-first-run.txt" 2>/dev/null && ok "the note has the code" || fail "no code in the note"
grep -q '0123abcd' "$SYS/boot/firmware/tonatiuh-first-run.txt" 2>/dev/null && ok "and the certificate fingerprint (the API's caFingerprint)" || fail "no fingerprint in the note"
grep -q 'systemctl disable tonatiuh-first-run.service' "$LOG" && ok "and it is disabled" || fail "not disabled"
! grep -q 'ya está ocupado' "$tmp/s" "$SYS/boot/firmware/tonatiuh-first-run.txt" 2>/dev/null && ok "without trying to install again (443 busy)" || fail "tried to install again"
cat "$SYS/boot/firmware/tonatiuh-first-run.txt" 2>/dev/null | sed "s/^/      note: /"
finish "first run after a cut at the end"
