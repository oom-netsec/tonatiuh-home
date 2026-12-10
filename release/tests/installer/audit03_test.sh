#!/bin/bash
# Audit 0.3, the installer's high findings:
#  I1. when the engine stays (it holds something foreign), uninstalling leaves its services running and enabled;
#  I2. what the installer did is recorded AFTER doing it, and never what was already there (a failed engine install, then the
#      user installs Docker by hand: uninstalling must not purge it nor delete its folders);
#  I3. derived distributions are recognised through ID_LIKE; with no known package manager and no engine it stops untouched;
#  I4. --raiz (and TONATIUH_RAIZ) must be absolute, plain, and not / nor a system folder.
source "$(dirname "$0")/common.sh"
cd "$tmp" || exit 1  # a relative --raiz must never land in the repo
echo "audit 0.3: installer"
# I1
setup debian-13; : >"$STATE/packages"; fake sleep "exit 0"
fake apt-get 'case "$1" in install) p=${*: -1}; echo "$p" >>"$STATE/packages"; [ "$p" = docker.io ] && echo 27.3.1 >"$STATE/docker";; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "I1: install failed"
grep -q '"type": "systemd", "value": "docker.service"' "$ROOT/install.json" || fail "I1: docker.service not recorded (test setup)"
fake docker 'case "$1 ${2:-}" in "version "*) cat "$STATE/docker";; "compose version") echo v2;; "ps -a"*) case "$*" in *label*) ;; *) echo foreign1;; esac;; esac; exit 0'
: >"$LOG"; tonatiuh desinstalar --si >"$tmp/s" 2>&1
grep -q 'El motor se queda' "$tmp/s" && ! grep -q 'systemctl disable --now docker.service' "$LOG" && ok "I1: the engine stays, and so do its services" || fail "I1: $(grep systemctl "$LOG" | tr '\n' ' ')"
grep -q '"type": "systemd", "value": "docker.service"' "$ROOT/install.json" && ok "I1: its service stays recorded with it" || fail "I1: docker.service dropped from the manifest"
# I2
setup debian-13; : >"$STATE/packages"; fake sleep "exit 0"
fake apt-get 'case "$1" in install) echo "E: Failed to fetch http://mirror.invalid/x  500" >&2; exit 100;; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 && fail "I2: with the mirror down it should fail"
! grep -qE '"type": "(package|state|group|policy)"' "$ROOT/install.json" 2>/dev/null && ok "I2: nothing about the engine is recorded before it is installed" || fail "I2: recorded ahead: $(grep -E 'package|state|group' "$ROOT/install.json" | head -3)"
# the user installs Docker by hand, then runs the installer again
echo docker.io >>"$STATE/packages"; with_docker; mkdir -p "$SYS/var/lib/docker" "$SYS/etc/docker"; echo "docker:x:999:" >>"$SYS/etc/group"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "I2: the second install failed"
: >"$LOG"; tonatiuh desinstalar --si >/dev/null 2>&1
! grep -q 'apt-get purge' "$LOG" && [ -d "$SYS/var/lib/docker" ] && [ -d "$SYS/etc/docker" ] && grep -q '^docker:' "$SYS/etc/group" &&
  ok "I2: the user's Docker, its folders and its group stay" || fail "I2: touched the user's Docker: $(grep apt-get "$LOG")"
# I3
setup debian-13; printf 'ID=linuxmint\nID_LIKE="ubuntu debian"\nVERSION_ID="22"\n' >"$SYS/etc/os-release"
s=$(tonatiuh instalar --plan 2>&1); grep -q 'instalar el motor con apt' <<<"$s" && ok "I3: Linux Mint (ID_LIKE ubuntu debian) uses apt" || fail "I3: mint: $s"
setup debian-13; printf 'ID=manjaro\nID_LIKE=arch\n' >"$SYS/etc/os-release"
s=$(tonatiuh instalar --plan 2>&1); grep -q 'con pacman' <<<"$s" && ok "I3: Manjaro (ID_LIKE arch) uses pacman" || fail "I3: manjaro: $s"
setup debian-13; printf 'ID=rarisima\n' >"$SYS/etc/os-release"; before=$(snapshot)
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 && fail "I3: an unknown distribution without an engine should stop"
grep -q 'gestor de paquetes' "$tmp/s" && [ "$(snapshot)" = "$before" ] && [ -z "$(mutations)" ] && ok "I3: unknown distribution without an engine: stops, nothing touched" || fail "I3: $(cat "$tmp/s")"
# I4
for bad in "relative/tonatiuh" "$tmp/with space" "/" "/etc" "/usr" "$tmp/x;y"; do
  setup debian-13; with_docker; before=$(snapshot)
  if tonatiuh instalar --si --cortafuegos no --raiz "$bad" >"$tmp/s" 2>&1; then fail "I4: --raiz «$bad» was accepted"
  else grep -q -- '--root' "$tmp/s" && [ "$(snapshot)" = "$before" ] && ok "I4: --raiz «$bad» refused, nothing touched" || fail "I4: «$bad»: $(cat "$tmp/s")"; fi
done
finish "audit 0.3: installer"
