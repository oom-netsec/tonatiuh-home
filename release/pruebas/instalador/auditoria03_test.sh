#!/bin/bash
# Audit 0.3, the installer's high findings:
#  I1. when the engine stays (it holds something foreign), uninstalling leaves its services running and enabled;
#  I2. what the installer did is recorded AFTER doing it, and never what was already there (a failed engine install, then the
#      user installs Docker by hand: uninstalling must not purge it nor delete its folders);
#  I3. derived distributions are recognised through ID_LIKE; with no known package manager and no engine it stops untouched;
#  I4. --raiz (and TONATIUH_RAIZ) must be absolute, plain, and not / nor a system folder.
source "$(dirname "$0")/comun.sh"
cd "$tmp" || exit 1  # a relative --raiz must never land in the repo
echo "audit 0.3: installer"
# I1 (systemctl that answers is-enabled for real: only what was enabled)
preparar debian-13; : >"$ESTADO/paquetes"; falso sleep "exit 0"
falso systemctl 'case "$1" in is-enabled) grep -qx "$3" "$ESTADO/habilitadas" 2>/dev/null; exit;; enable) echo "$3" >>"$ESTADO/habilitadas";; esac; exit 0'
falso apt-get 'case "$1" in install) p=${*: -1}; echo "$p" >>"$ESTADO/paquetes"; [ "$p" = docker.io ] && echo 27.3.1 >"$ESTADO/docker";; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "I1: install failed"
grep -q '"tipo": "systemd", "valor": "docker.service"' "$RAIZ/instalacion.json" || mal "I1: docker.service not recorded (test setup)"
falso docker 'case "$1 ${2:-}" in "version "*) cat "$ESTADO/docker";; "compose version") echo v2;; "ps -a"*) case "$*" in *label*) ;; *) echo ajeno1;; esac;; esac; exit 0'
: >"$LOG"; tonatiuh desinstalar --si >"$tmp/s" 2>&1
grep -q 'El motor se queda' "$tmp/s" && ! grep -q 'systemctl disable --now docker.service' "$LOG" && bien "I1: the engine stays, and so do its services" || mal "I1: $(grep systemctl "$LOG" | tr '\n' ' ')"
grep -q '"tipo": "systemd", "valor": "docker.service"' "$RAIZ/instalacion.json" && bien "I1: its service stays recorded with it" || mal "I1: docker.service dropped from the manifest"
# I2
preparar debian-13; : >"$ESTADO/paquetes"; falso sleep "exit 0"
falso apt-get 'case "$1" in install) echo "E: Failed to fetch http://espejo.invalid/x  500" >&2; exit 100;; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 && mal "I2: with the mirror down it should fail"
! grep -qE '"tipo": "(paquete|estado|grupo|politica)"' "$RAIZ/instalacion.json" 2>/dev/null && bien "I2: nothing about the engine is recorded before it is installed" || mal "I2: recorded ahead: $(grep -E 'paquete|estado|grupo' "$RAIZ/instalacion.json" | head -3)"
# the user installs Docker by hand, then runs the installer again
echo docker.io >>"$ESTADO/paquetes"; con_docker; mkdir -p "$SIS/var/lib/docker" "$SIS/etc/docker"; echo "docker:x:999:" >>"$SIS/etc/group"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || mal "I2: the second install failed"
: >"$LOG"; tonatiuh desinstalar --si >/dev/null 2>&1
! grep -q 'apt-get purge' "$LOG" && [ -d "$SIS/var/lib/docker" ] && [ -d "$SIS/etc/docker" ] && grep -q '^docker:' "$SIS/etc/group" &&
  bien "I2: the user's Docker, its folders and its group stay" || mal "I2: touched the user's Docker: $(grep apt-get "$LOG")"
# I3
preparar debian-13; printf 'ID=linuxmint\nID_LIKE="ubuntu debian"\nVERSION_ID="22"\n' >"$SIS/etc/os-release"
s=$(tonatiuh instalar --plan 2>&1); grep -q 'instalar el motor con apt' <<<"$s" && bien "I3: Linux Mint (ID_LIKE ubuntu debian) uses apt" || mal "I3: mint: $s"
preparar debian-13; printf 'ID=manjaro\nID_LIKE=arch\n' >"$SIS/etc/os-release"
s=$(tonatiuh instalar --plan 2>&1); grep -q 'con pacman' <<<"$s" && bien "I3: Manjaro (ID_LIKE arch) uses pacman" || mal "I3: manjaro: $s"
preparar debian-13; printf 'ID=rarisima\n' >"$SIS/etc/os-release"; antes=$(foto)
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 && mal "I3: an unknown distribution without an engine should stop"
grep -q 'gestor de paquetes' "$tmp/s" && [ "$(foto)" = "$antes" ] && [ -z "$(mutantes)" ] && bien "I3: unknown distribution without an engine: stops, nothing touched" || mal "I3: $(cat "$tmp/s")"
# I4
for mala in "relativa/tonatiuh" "$tmp/con espacio" "/" "/etc" "/usr" "$tmp/x;y"; do
  preparar debian-13; con_docker; antes=$(foto)
  if tonatiuh instalar --si --cortafuegos no --raiz "$mala" >"$tmp/s" 2>&1; then mal "I4: --raiz «$mala» was accepted"
  else grep -q -- '--raiz' "$tmp/s" && [ "$(foto)" = "$antes" ] && bien "I4: --raiz «$mala» refused, nothing touched" || mal "I4: «$mala»: $(cat "$tmp/s")"; fi
done
fin "audit 0.3: installer"
