#!/bin/bash
# The SD image's first-run unit, against a fake system (TONATIUH_SYSROOT): installs from the local package without
# internet, leaves the code and the fingerprint on the boot partition, resumes if cut and disables itself when done.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "the image's first run"
prepare() { # $1: how many times install fails before it succeeds
  rm -rf "$tmp/c"; S=$tmp/c/sys F=$tmp/c/fakes E=$tmp/c/state; mkdir -p "$S/boot/firmware" "$S/opt/tonatiuh-package/9.9.9" "$S/etc/systemd/system" "$F" "$E"
  echo "${1:-0}" >"$E/failures"; : >"$E/log"
  printf 'version=9.9.9\n' >"$S/opt/tonatiuh-package/9.9.9/version.txt"
  # fake install.sh: fails the first times (a cut); then writes what the installer leaves and the core's code
  cat >"$S/opt/tonatiuh-package/9.9.9/install.sh" <<'I'
echo "install $*" >>"$E/log"
n=$(cat "$E/failures"); if [ "$n" -gt 0 ]; then echo $((n - 1)) >"$E/failures"; echo "tonatiuh: el motor no contesta" >&2; exit 1; fi
mkdir -p "$TONATIUH_SYSROOT/opt/tonatiuh/data"; echo QWERTY23 >"$TONATIUH_SYSROOT/opt/tonatiuh/data/first-run.txt"
echo "Listo: https://192.0.2.10 (o https://tonatiuh.local)"
I
  printf '#!/bin/sh\necho "systemctl $*" >>"$E/log"\n' >"$F/systemctl"
  # the clock: synced unless $E/nosync exists (timedatectl's NTPSynchronized)
  printf '#!/bin/sh\n[ -e "$E/nosync" ] && echo no || echo yes\n' >"$F/timedatectl"
  printf '#!/bin/sh\necho "curl $*" >>"$E/log"\necho %s\n' "'{\"caFingerprint\":\"0123abcd\",\"pending\":true}'" >"$F/curl"
  printf '#!/bin/sh\necho "sleep $*" >>"$E/log"\nexit 0\n' >"$F/sleep"
  printf '#!/bin/sh\necho "mv $*" >>"$E/log"\nexec /usr/bin/mv "$@"\n' >"$F/mv"
  # fake ip: with a network, a default route (unless $E/offline exists)
  printf '#!/bin/sh\n[ -e "$E/offline" ] && exit 0\ncase "$*" in *"route get"*) echo "192.0.2.1 dev eth0 src 192.0.2.10 uid 0";; *) echo "default via 192.0.2.1 dev eth0";; esac\n' >"$F/ip"
  chmod +x "$F"/*
}
run() { env PATH="$F:$PATH" E="$E" TONATIUH_SYSROOT="$S" sh "$R/release/sd-image/first-run.sh" >"$tmp/s" 2>&1; }
a() { cat "$S/boot/firmware/tonatiuh-first-run.txt" 2>/dev/null; }

prepare 0
run && ok "succeeds" || fail "failed: $(tail -2 "$tmp/s")"
grep -q '^Listo: https://' "$tmp/s" && ok "the installer's output reaches the first run's own output (the journal; audit 0.5 S6)" || fail "the installer's output is not in the journal: $(cat "$tmp/s")"
grep -q '^install --yes --install-engine --firewall no$' "$E/log" && ok "installs from the local package, with the engine, without asking" || fail "install: $(grep install "$E/log")"
a | grep -q 'QWERTY23' && a | grep -q '0123abcd' && a | grep -q 'https://tonatiuh.local' && ok "code, fingerprint and address in /boot/firmware" || fail "file: $(a)"
a | grep -q '192.0.2.10' && ok "and the IP, in case tonatiuh.local does not resolve" || fail "no IP: $(a)"
grep -q 'systemctl disable tonatiuh-first-run.service' "$E/log" && ok "disables itself when done" || fail "not disabled"
[ ! -e "$S/opt/tonatiuh-package" ] && ok "deletes the package copy (its images are already in the engine)" || fail "left the package"

# a cut: the first time it fails, writes down why and does not disable itself; the next time it resumes and finishes
prepare 1
run && fail "with install failing it should fail" || ok "if install fails, it fails (the unit retries)"
a | grep -q 'el motor no contesta' && ok "and writes the error to /boot/firmware" || fail "no error: $(a)"
! grep -q 'systemctl disable' "$E/log" && [ -d "$S/opt/tonatiuh-package" ] && ok "without disabling itself or deleting the package" || fail "disabled or deleted after failing"
run && a | grep -q 'QWERTY23' && grep -q 'systemctl disable' "$E/log" && ok "the next time it resumes and finishes" || fail "did not resume: $(a)"

# no network (neither cable nor Wi-Fi): the note says so, no install is tried and the unit retries; with a network, it goes on
prepare 0; touch "$E/offline"
run && fail "without a network it should fail" || ok "without a network it fails (the unit retries)"
a | grep -q 'conecta la Pi a internet' && a | grep -qi 'connect the Pi to the internet' && ok "and the note asks to connect it to the internet (es and en)" || fail "no-network note: $(a)"
! grep -q '^install' "$E/log" && ok "without trying to install" || fail "tried to install without a network"
rm "$E/offline"; run && a | grep -q 'QWERTY23' && ok "with a network, the next time it finishes" || fail "with a network it did not finish: $(a)"
# 0.5 (design §1): the image comes with the engine and the images in it; without any network at all the first run still finishes
prepare 0; touch "$E/offline"; mkdir -p "$S/usr/bin"; printf '#!/bin/sh\n' >"$S/usr/bin/docker"; chmod +x "$S/usr/bin/docker"
run && a | grep -q 'QWERTY23' && grep -q '^install --yes --firewall no$' "$E/log" && ok "the engine in the image and no network: installs offline (no --install-engine) and leaves the code" ||
  fail "engine in the image, offline: $(tail -2 "$tmp/s"); $(grep install "$E/log"); $(a)"
# audit 0.5 S15: the engine in the image but not answering: the note says so (not «connect to the internet»), nothing is installed
prepare 0; touch "$E/offline"; mkdir -p "$S/usr/bin"; printf '#!/bin/sh\n[ "$1" = version ] && exit 1; exit 0\n' >"$S/usr/bin/docker"; chmod +x "$S/usr/bin/docker"
run && fail "with the engine not answering it should fail (the unit retries)" || ok "the engine in the image not answering: it fails (the unit retries)"
a | grep -q 'engine in the image does not answer' && a | grep -q 'motor de contenedores de la imagen no contesta' && ! a | grep -qi 'internet' &&
  ok "the note says the image's engine does not answer (en and es), not «connect to the internet»" || fail "engine not answering note: $(a)"
! grep -q '^install' "$E/log" && ok "and installs nothing (no engine download)" || fail "it ran: $(grep install "$E/log")"
grep -qx 'After=.*docker\.service.*' "$R/release/sd-image/tonatiuh-first-run.service" &&
  ok "the unit starts after the image's engine (not a «does not answer» from an engine still starting, and a restart)" || fail "the first-run unit is not ordered after docker.service"
# no default route: the note has the address the installer chose (tonatiuh.env) and says there was no router
prepare 0; touch "$E/offline"; mkdir -p "$S/usr/bin"; printf '#!/bin/sh\n' >"$S/usr/bin/docker"; chmod +x "$S/usr/bin/docker"
sed -i 's|^echo "Listo|mkdir -p "$TONATIUH_SYSROOT/opt/tonatiuh"; echo IP_LAN=192.0.2.20 >"$TONATIUH_SYSROOT/opt/tonatiuh/tonatiuh.env"\necho "Listo|' "$S/opt/tonatiuh-package/9.9.9/install.sh"
run; a | grep -q 'https://192.0.2.20' && a | grep -q 'No router (default route)' && a | grep -q 'Sin router (ruta por defecto)' &&
  ok "no default route: the note has the installer's address and says there is no router (en and es)" || fail "offline note: $(a)"
# the engine could not be downloaded (a mirror down or no way out to the internet): the note also asks for internet
prepare 0
printf '#!/bin/sh\necho "install $*" >>"$E/log"\necho "tonatiuh: el espejo de tu distro falló (apt-get, 3 intentos); vuelve a intentar en unos minutos." >&2; exit 1\n' >"$S/opt/tonatiuh-package/9.9.9/install.sh"
run; a | grep -q 'conecta la Pi a internet' && ok "if it could not download the engine, it also asks for internet" || fail "no internet for the engine: $(a)"

# audit 0.5 S19: with a default route, no «No router» line (it is only for a LAN without one)
prepare 0; run; ! a | grep -q 'No router' && ok "with a default route: no «No router» line" || fail "the no-router line with a route: $(a)"
# audit 0.5 S7: offline the Pi's clock was never set: the note says so, and that being online once sets it; with the clock synced, nothing
prepare 0; touch "$E/nosync"; run; a | grep -q "The Pi's clock has not been set" && a | grep -q 'El reloj de la Pi no se ha puesto' &&
  ! a | grep -q 'no time server\|sin servidor de hora' && a | grep -q 'when this note was written' && a | grep -q 'al escribir esta nota' && [ "$(a | grep -c '132 days\|132 días')" = 2 ] &&
  ok "the clock not synced yet: the note says so, as of when it was written (not «no time server»: verification 0.5 VS7), and how to fix it (en and es)" || fail "no-sync note: $(a)"
prepare 0; run; ! a | grep -q "clock has not been set" && ok "the clock synced: no such line" || fail "the clock line with the clock synced: $(a)"
# the note is replaced whole at once (a new file and mv), and not rewritten if unchanged: spares the boot FAT
prepare 0; run
grep -q "^mv $S/boot/firmware/tonatiuh-first-run.txt.new $S/boot/firmware/tonatiuh-first-run.txt$" "$E/log" && ok "the note is written aside and replaced at once (mv)" || fail "the note is not replaced at once"
prepare 0; touch "$E/offline"; run; run; n=$(grep -c "^mv .*tonatiuh-first-run.txt.new" "$E/log")
[ "$n" = 1 ] && ok "no network twice: the note is written only once (unchanged)" || fail "the note was rewritten $n times"
# bounded waits: if the core never gives the code or the edge the fingerprint, it finishes anyway (60 × 5 s and 24 × 5 s at most)
prepare 0; sed -i '/first-run.txt/d' "$S/opt/tonatiuh-package/9.9.9/install.sh"; printf '#!/bin/sh\nexit 0\n' >"$F/curl"
if timeout 20 env PATH="$F:$PATH" E="$E" TONATIUH_SYSROOT="$S" sh "$R/release/sd-image/first-run.sh" >"$tmp/s" 2>&1; then
  n=$(grep -c '^sleep' "$E/log"); [ "$n" -le 84 ] && ok "no code or fingerprint: finishes after bounded waits ($n)" || fail "waited $n times"
else fail "no code or fingerprint and it did not finish (unbounded wait?)"; fi
# without the package: it does not go on
prepare 0; rm -rf "$S/opt/tonatiuh-package/9.9.9"
run && fail "without the package it should fail" || { ! grep -q '^install' "$E/log" && a | grep -q 'no se encontró el paquete' && ok "without the package: does not go on and says so" || fail "went on without the package: $(a)"; }
# IPv6: an IPv6 default route also counts as a network
prepare 0; printf '#!/bin/sh\ncase "$*" in *"-6 route show default"*) echo "default via 2001:db8::1 dev eth0";; *) ;; esac\n' >"$F/ip"; chmod +x "$F/ip"
run && a | grep -q 'QWERTY23' && ok "with only an IPv6 route: installs" || fail "IPv6 only: $(a)"
# the note with the code: when the wizard is finished (the core deletes its code), it says «ya se usó», without the code, and turns the timer off
prepare 0; run; rm "$S/opt/tonatiuh/data/first-run.txt"; : >"$E/log"
env PATH="$F:$PATH" E="$E" TONATIUH_SYSROOT="$S" sh "$R/release/sd-image/first-run.sh" --notice >"$tmp/s" 2>&1
! a | grep -q 'QWERTY23' && a | grep -q 'ya se usó' && a | grep -q 'already used' && ok "wizard finished: the note says «already used / ya se usó», without the code" || fail "note: $(a)"
grep -q 'systemctl disable --now tonatiuh-notice.timer' "$E/log" && ok "and turns its timer off" || fail "did not turn the timer off"
prepare 0; run; grep -q 'systemctl enable --now tonatiuh-notice.timer' "$E/log" && ok "when the first run is done, it turns the note's timer on" || fail "did not turn the timer on"
prepare 0; run; : >"$E/log"; env PATH="$F:$PATH" E="$E" TONATIUH_SYSROOT="$S" sh "$R/release/sd-image/first-run.sh" --notice >/dev/null 2>&1
a | grep -q 'QWERTY23' && ! grep -q 'disable --now tonatiuh-notice.timer' "$E/log" && ok "with the wizard pending, the note does not change" || fail "changed the note too early"
# the old names (TONATIUH_SISTEMA, --nota) still work: an image already written runs its own copy, but the units may call --nota
prepare 0; env PATH="$F:$PATH" E="$E" TONATIUH_SISTEMA="$S" sh "$R/release/sd-image/first-run.sh" >/dev/null 2>&1; rm "$S/opt/tonatiuh/data/first-run.txt"
env PATH="$F:$PATH" E="$E" TONATIUH_SISTEMA="$S" sh "$R/release/sd-image/first-run.sh" --nota >/dev/null 2>&1
a | grep -q 'ya se usó' && ok "TONATIUH_SISTEMA and --nota still work" || fail "old names: $(a)"

# the unit: once only, after the network, retries if it fails and never without the package
u=$R/release/sd-image/tonatiuh-first-run.service
grep -q '^After=.*network-online.target' "$u" && grep -q '^Wants=network-online.target' "$u" && ok "unit: after the network" || fail "unit without network-online"
grep -q '^ConditionPathExists=/opt/tonatiuh-package' "$u" && ok "unit: only if the package is there" || fail "unit without ConditionPathExists"
grep -q '^Restart=on-failure' "$u" && grep -q '^StartLimitIntervalSec=0' "$u" && ok "unit: retries if it fails" || fail "unit without retries"
grep -q '^WantedBy=multi-user.target' "$u" && ok "unit: starts with the system" || fail "unit without WantedBy"
grep -q '^RestartSec=30s' "$u" && grep -q '^TimeoutStartSec=' "$u" && ok "unit: retries every 30 s and with a time limit" || fail "unit without RestartSec or TimeoutStartSec"
grep -q '^ExecStart=.*first-run.sh --notice' "$R/release/sd-image/tonatiuh-notice.service" 2>/dev/null && grep -q '^OnUnitActiveSec=' "$R/release/sd-image/tonatiuh-notice.timer" 2>/dev/null &&
  ok "the note's timer: checks every little while" || fail "no tonatiuh-notice.service and .timer"
echo; [ "$failures" = 0 ] && echo "first run: all green" || echo "first run: $failures failed"; exit "$failures"
