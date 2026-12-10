#!/bin/bash
# Audit 0.3, the installer's low findings that are fixed in 0.3 (the rest are in docs/estado/release.md with their reason).
source "$(dirname "$0")/common.sh"
cd "$tmp" || exit 1
echo "audit 0.3: installer (low)"
# uninstalling after a cut is what the installer recommends, also for an installation with --raiz
setup debian-13; with_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "install failed"
TONATIUH_RAIZ=/opt/not-this-one tonatiuh desinstalar --si --raiz "$ROOT" >"$tmp/s" 2>&1
grep -q "^Desinstalado" "$tmp/s" && [ ! -e "$SYS/usr/local/bin/tonatiuh" ] && [ ! -e "$ROOT/tonatiuh.env" ] && ok "uninstall --raiz" || fail "uninstall --raiz: $(tail -2 "$tmp/s")"
# a suggested port is always a valid one
setup debian-13; with_docker
echo "   0: 00000000:EA60 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0000000000000000 100 0 0 10 0" >"$SYS/proc/net/tcp"
tonatiuh instalar --si --cortafuegos no --puerto-https 60000 >"$tmp/s" 2>&1
n=$(sed -n 's/.*--https-port \([0-9]*\).*/\1/p' "$tmp/s" | head -1)
[ -n "$n" ] && [ "$n" -ge 1 ] && [ "$n" -le 65535 ] && [ "$n" != 60000 ] && ok "port 60000 taken: suggests $n" || fail "suggests «$n»: $(grep https-port "$tmp/s")"
# a link planted next to a file the installer writes is never followed
setup debian-13; with_docker; mkdir -p "$ROOT"; /usr/bin/ln -s "$tmp/victim" "$ROOT/tonatiuh.env.new"
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "install with a planted link failed"
[ ! -e "$tmp/victim" ] && grep -q '^TONATIUH_VERSION=' "$ROOT/tonatiuh.env" && ok "a planted link is not followed" || fail "followed the planted link"
# a cut download of Docker's key is fetched again
setup debian-12; : >"$STATE/packages"
fake curl 'o=; while [ $# -gt 0 ]; do [ "$1" = -o ] && o=$2; shift; done; echo "half" >"$o"; exit 18'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 && fail "a cut download should fail"
[ ! -e "$SYS/etc/apt/keyrings/docker.asc" ] && ok "a cut download of docker.asc leaves no key behind" || fail "left a half key: $(cat "$SYS/etc/apt/keyrings/docker.asc")"
# an empty manifest: nothing to undo, and it says so
setup debian-13; mkdir -p "$ROOT"; printf '{"version": "0.1.0", "items": [\n]}\n' >"$ROOT/install.json"
tonatiuh desinstalar --si >"$tmp/s" 2>&1
grep -q 'nada que deshacer' "$tmp/s" && ! grep -q 'Desinstalado' "$tmp/s" && ok "empty manifest: nothing to undo" || fail "empty manifest: $(cat "$tmp/s")"
# systemd waits for the executor's 130 s grace when stopping
setup debian-13; with_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "install failed"
grep -q '^TimeoutStopSec=150$' "$SYS/etc/systemd/system/tonatiuh.service" && ok "TimeoutStopSec=150 (executor: 130 s)" || fail "no TimeoutStopSec"
# a dependency the user marked as manual is theirs: never marked auto nor removed
setup debian-13; : >"$STATE/packages"; fake sleep 'exit 0'
fake apt-get 'case "$1" in install) p=${*: -1}; printf "%s\ndep-of-%s\n" "$p" "$p" >>"$STATE/packages"; [ "$p" = docker.io ] && echo 27.3.1 >"$STATE/docker";; purge) shift 2; for p in "$@"; do grep -vx "$p" "$STATE/packages" >"$STATE/p2"; mv "$STATE/p2" "$STATE/packages"; done;;
  -s) for p in $(cat "$STATE/auto" 2>/dev/null); do grep -qx "$p" "$STATE/packages" && echo "Remv $p [1.0]"; done;; esac; exit 0'
fake apt-mark 'case "$1" in auto) shift; printf "%s\n" "$@" >>"$STATE/auto";; showmanual) echo dep-of-docker.io;; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "install failed"
: >"$LOG"; tonatiuh desinstalar --si >/dev/null 2>&1
grep -qx dep-of-docker.io "$STATE/packages" && ! grep -qx dep-of-docker.io "$STATE/auto" 2>/dev/null && ok "a dependency marked manual stays" || fail "touched a manual package: $(cat "$STATE/auto" 2>/dev/null)"
# the collector's MQTT password never goes on a command line (ps shows it to everyone)
setup debian-13; with_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "install failed"
c=$(sed -n 's/^MQTT_PASSWORD=//p' "$ROOT/secrets/collector/collector.env")
[ -n "$c" ] && ! grep -qF "$c" "$LOG" && grep -q 'mosquitto_passwd' "$LOG" && ok "the MQTT password is not on any command line" || fail "the MQTT password is on a command line"
# update: run by the new version's CLI; the unit is written again, and the configuration too unless the user edited it
cp -r "$PKG" "$tmp/new"; sed -i 's/^version=.*/version=0.2.0/' "$tmp/new/version.txt"; cp "$PKG/tonatiuh-imagenes-0.1.0.tar" "$tmp/new/tonatiuh-imagenes-0.2.0.tar"
sed -i 's/^  "timezone"/  "newKey": 1,\n  "timezone"/' "$tmp/new/config/core.json"; echo '# 0.2.0' >>"$tmp/new/tonatiuh"
echo ' ' >>"$ROOT/config/executor.json"   # the user edited this one
sed -i '/^TimeoutStopSec=/d' "$SYS/etc/systemd/system/tonatiuh.service"   # an older unit
: >"$LOG"; sh "$ROOT/tonatiuh" actualizar "$tmp/new" --si >"$tmp/s" 2>&1 </dev/null || fail "update failed: $(tail -2 "$tmp/s")"
grep -q '"newKey": 1' "$ROOT/config/core.json" && grep -q '"192.0.2.10"' "$ROOT/config/core.json" && ok "an unedited configuration takes the new template" || fail "core.json: $(head -3 "$ROOT/config/core.json")"
[ -f "$ROOT/config/executor.json.new" ] && tail -1 "$ROOT/config/executor.json" | grep -qx ' ' && grep -q 'executor.json' "$tmp/s" && ok "an edited one stays, with the new one next to it and a word about it" || fail "executor.json: $(ls "$ROOT/config")"
grep -q '^TimeoutStopSec=150$' "$SYS/etc/systemd/system/tonatiuh.service" && ok "the unit is written again" || fail "the unit was not written again"
# on a system without apt (Fedora, Arch, Alpine…) uninstalling never trips over apt's tools (found by the 0.3 rehearsal)
setup fedora-45; : >"$STATE/packages"
fake dnf 'case "$1" in install) echo 5.4.0 >"$STATE/podman";; esac; exit 0'
rm -f "$FAKES/apt-get" "$FAKES/apt-mark" "$FAKES/apt-cache" "$FAKES/dpkg-query" "$FAKES/dpkg"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "fedora without apt: install failed"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/s" 2>&1 && grep -q 'Desinstalado' "$tmp/s" && ok "without apt's tools, uninstall finishes" || fail "without apt: $(tail -2 "$tmp/s")"
finish "audit 0.3: installer (low)"
