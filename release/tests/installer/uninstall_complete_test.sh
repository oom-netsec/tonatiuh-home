#!/bin/bash
# Install and uninstall: without --borrar-datos only the data stays; with it, the system is left as it was. Nothing foreign is touched.
source "$(dirname "$0")/common.sh"
echo "complete uninstall"
for d in debian-13 alpine-3.23; do
  setup "$d"; with_docker; mkdir -p "$SYS/etc/avahi/services"
  [ "$d" = alpine-3.23 ] && rm -rf "$SYS/run/systemd"
  echo "foreign-image:1" >"$STATE/images"; before=$(snapshot)
  tonatiuh instalar --si --cortafuegos no >"$tmp/s" 2>&1 || { fail "$d: install failed"; cat "$tmp/s"; continue; }
  [ -f "$ROOT/install.json" ] && ok "$d: there is a manifest" || fail "$d: no manifest"
  grep -q '"type": "image", "value": "tonatiuh-product/core:0.1.0"' "$ROOT/install.json" && ok "$d: records the images" || fail "$d: images"
  [ -x "$SYS/usr/local/bin/tonatiuh" ] && [ -f "$SYS/etc/avahi/services/tonatiuh.service" ] && ok "$d: CLI and avahi" || fail "$d: CLI or avahi"
  echo "data" >"$ROOT/data/tonatiuh.db"
  echo '{"Gi0/1": "edited"}' >"$ROOT/secrets/executor/protected.json"; echo "u:h" >"$ROOT/agents/agents.passwd"
  tonatiuh desinstalar --si >"$tmp/s" 2>&1 || { fail "$d: uninstall failed"; cat "$tmp/s"; }
  [ -f "$ROOT/data/tonatiuh.db" ] && [ -d "$ROOT/secrets" ] && ok "$d: without --borrar-datos, the data stays" || fail "$d: deleted data"
  grep -q edited "$ROOT/secrets/executor/protected.json" 2>/dev/null && [ -s "$ROOT/agents/agents.passwd" ] &&
    ok "$d: nor the data files the installer recorded (protected.json, agents.passwd)" || fail "$d: deleted recorded data files"
  [ ! -e "$SYS/usr/local/bin/tonatiuh" ] && [ ! -e "$SYS/etc/avahi/services/tonatiuh.service" ] && [ ! -e "$ROOT/compose" ] && [ ! -e "$ROOT/config" ] &&
    ok "$d: the rest is gone" || fail "$d: CLI, avahi, compose or config left"
  ! grep -qE '"type": "(image|systemd|openrc)"' "$ROOT/install.json" && ! grep -qE "\"type\": \"file\", \"value\": \"($ROOT/(config|compose|tonatiuh)|$SYS/usr|$SYS/etc)" "$ROOT/install.json" &&
    grep -q "\"value\": \"$ROOT/data\"" "$ROOT/install.json" &&
    ok "$d: the manifest keeps only the data" || fail "$d: manifest: $(cat "$ROOT/install.json")"
  grep -qx 'foreign-image:1' "$STATE/images" && ! grep -q tonatiuh-producto "$STATE/images" && ok "$d: removes its images and leaves the foreign one" || fail "$d: images: $(cat "$STATE/images")"
  grep -q 'docker compose .* down' "$LOG" && ok "$d: takes down the containers with their project" || fail "$d: did not take down the containers"
  grep -q "^docker ps -aq --filter label=project=tonatiuh-product" "$LOG" && ok "$d: even if compose down fails, looks for its containers by label" || fail "$d: did not look for its containers by label"
  grep -q "^docker network ls -q --filter label=project=tonatiuh-product" "$LOG" && grep -q "^docker volume ls -q --filter label=project=tonatiuh-product" "$LOG" &&
    ok "$d: looks for and removes the networks and volumes with its label (Podman does not remove them with down)" || fail "$d: did not look for networks or volumes with its label"
  # install again over the data and then delete everything
  tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "$d: reinstall failed"
  echo nothing >"$TONATIUH_TTY"
  if tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1; then fail "$d: without typing «borrar datos» it should not delete"; fi
  [ -f "$ROOT/data/tonatiuh.db" ] && ok "$d: without the phrase, the data stays" || fail "$d: deleted without the phrase"
  echo "borrar datos" >"$TONATIUH_TTY"
  tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || fail "$d: uninstall --borrar-datos failed"
  [ "$(snapshot)" = "$before" ] && ok "$d: with --borrar-datos the system is left as it was" || fail "$d: differences: $(diff <(echo "$before") <(snapshot) | head -5)"
done
# the engine that was installed, with its dependencies, goes on uninstall; what was already there does not
setup debian-13; echo "preexisting" >"$STATE/packages"
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; [ -s "$STATE/packages" ] && grep -qx docker.io "$STATE/packages" || exit 127\ncase "$1 ${2:-}" in "version "*) echo 27.0.0;; esac; exit 0\n' >"$FAKES/docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 || { fail "install with engine failed"; tail -3 "$tmp/s"; }
grep -n '^apt-get' "$LOG" | head -1 | grep -q 'apt-get update' && ok "apt-get update before installing (cloud images ship an empty list)" || fail "no apt-get update first: $(grep '^apt-get' "$LOG" | head -2)"
grep -q '"type": "dependency", "value": "apt:dep-of-docker.io"' "$ROOT/install.json" && ok "records the dependencies the engine brought separately" || fail "dependencies not recorded: $(grep package "$ROOT/install.json")"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || fail "uninstall with engine failed"
[ "$(cat "$STATE/packages")" = preexisting ] && ok "uninstalling removes the engine and its dependencies, and leaves what was already there" || fail "packages: $(tr '\n' ' ' <"$STATE/packages")"
grep -q '^apt-get autoremove' "$LOG" && fail "used autoremove (it takes foreign orphans along)" || ok "no global autoremove"
# what was dragged along is removed only if nothing installed depends on it; a foreign orphan is not touched
setup debian-13; printf 'preexisting\nforeign-orphan\n' >"$STATE/packages"; echo foreign-orphan >"$STATE/auto"
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker.io "$STATE/packages" 2>/dev/null || exit 127\ncase "$1 ${2:-}" in "version "*) echo 27.0.0;; esac; exit 0\n' >"$FAKES/docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "install with engine failed"
echo "users-own" >>"$STATE/packages"; echo dep-of-docker-compose >"$STATE/needed"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || fail "uninstall failed"
grep -qx foreign-orphan "$STATE/packages" && ok "a foreign orphan survives" || fail "took a foreign orphan along"
grep -qx dep-of-docker-compose "$STATE/packages" && ok "a dependency another package needs stays" || fail "removed a dependency another one needs"
! grep -qx dep-of-docker.io "$STATE/packages" && ! grep -qx docker.io "$STATE/packages" && ok "the rest of Tonatiuh's goes" || fail "left: $(tr '\n' ' ' <"$STATE/packages")"
# two dragged-along packages that only recommend each other (docker-cli and docker-buildx): recommendations hold nothing back
setup debian-13; : >"$STATE/packages"
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker.io "$STATE/packages" 2>/dev/null || exit 127\ncase "$1 ${2:-}" in "version "*) echo 27.0.0;; esac; exit 0\n' >"$FAKES/docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "install failed"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
! grep -q '^dep-of' "$STATE/packages" && ok "a cycle of recommendations holds nothing back" || fail "left: $(tr '\n' ' ' <"$STATE/packages")"
# a cycle of HARD dependencies between two dragged-along packages (criu and libcompel1): with nobody outside needing them, both go
setup debian-13; : >"$STATE/packages"
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker.io "$STATE/packages" 2>/dev/null || exit 127\ncase "$1 ${2:-}" in "version "*) echo 27.0.0;; esac; exit 0\n' >"$FAKES/docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "install failed"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
! grep -q '^dep-of' "$STATE/packages" && ok "a hard cycle among ours holds nothing back" || fail "left: $(tr '\n' ' ' <"$STATE/packages")"
# apt: the engine without recommends (so git, perl and dnsmasq-base do not come in), and never a real autoremove
setup debian-13; : >"$STATE/packages"
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker.io "$STATE/packages" 2>/dev/null || exit 127\ncase "$1 ${2:-}" in "version "*) echo 27.0.0;; esac; exit 0\n' >"$FAKES/docker"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "install failed"
! grep '^apt-get install' "$LOG" | grep -qv -- '--no-install-recommends' && grep -q '^apt-get install' "$LOG" && ok "apt installs the engine with --no-install-recommends" || fail "apt: $(grep '^apt-get install' "$LOG" | head -2 | tr '\n' ' ')"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
[ ! -f "$STATE/forbidden" ] && ok "an apt simulation decides, without a real autoremove" || fail "ran a real autoremove"

# dnf: the Docker repository key the install imported is recorded by its id and goes; the distribution's stays
setup fedora-45; echo 5.4.0 >"$STATE/podman"; printf 'podman\ngpg-pubkey-fed00001-1|Fedora Project\n' >"$STATE/rpm"
fake dnf 'echo "dnf $*" >>"$LOG"; case "$1" in install) p=${*: -1}; printf "%s\ndep-of-%s\ngpg-pubkey-d0c0e7a1-5|Docker Release (CE rpm)\ngpg-pubkey-f00d0002-1|Fedora Project\n" "$p" "$p" >>"$STATE/rpm";; remove) shift 2; for p in "$@"; do grep -v "^$p\(|\|$\)" "$STATE/rpm" >"$STATE/r2"; mv "$STATE/r2" "$STATE/rpm"; done;; esac; exit 0'
echo dep-of-nothing >"$STATE/needed-rpm"
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "fedora: install failed"
grep -q '"value": "dnf:gpg-pubkey-d0c0e7a1-5"' "$ROOT/install.json" && ! grep -q 'gpg-pubkey-f00d0002' "$ROOT/install.json" &&
  ok "records the Docker repository key by its id; not the distribution's" || fail "keys: $(grep -o 'gpg-pubkey[^"]*' "$ROOT/install.json" | tr '\n' ' ')"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
! grep -q '^gpg-pubkey-d0c0e7a1' "$STATE/rpm" && grep -q '^gpg-pubkey-fed00001' "$STATE/rpm" && grep -q '^gpg-pubkey-f00d0002' "$STATE/rpm" &&
  ok "removes Docker's key (rpm -e gpg-pubkey-<id>) and leaves the distribution's" || fail "rpm: $(tr '\n' ' ' <"$STATE/rpm")"
# rpm: what was dragged along goes except what something foreign needs (rpm -e --test decides)
setup fedora-45; echo 5.4.0 >"$STATE/podman"; echo podman >"$STATE/rpm"
fake dnf 'echo "dnf $*" >>"$LOG"; case "$1" in install) p=${*: -1}; printf "%s\ndep-of-%s\nother-of-%s\n" "$p" "$p" "$p" >>"$STATE/rpm";; remove) shift 2; for p in "$@"; do grep -v "^$p\(|\|$\)" "$STATE/rpm" >"$STATE/r2"; mv "$STATE/r2" "$STATE/rpm"; done;; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1 || fail "fedora: install failed"
echo dep-of-docker-compose >"$STATE/needed-rpm"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
grep -qx dep-of-docker-compose "$STATE/rpm" && ! grep -qx other-of-docker-compose "$STATE/rpm" && grep -qx podman "$STATE/rpm" &&
  ok "rpm: only what something foreign needs stays; the rest dragged along goes; podman, already there, stays" || fail "rpm: $(tr '\n' ' ' <"$STATE/rpm")"

# the state the engine leaves while running goes with it; but if the engine holds something foreign, the engine stays
engine() {
  setup debian-13; echo "preexisting" >"$STATE/packages"
  printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker.io "$STATE/packages" 2>/dev/null || exit 127\nmkdir -p "$TONATIUH_SISTEMA/var/lib/docker/overlay2" "$TONATIUH_SISTEMA/opt/containerd/bin"\ncase "$1 ${2:-}" in "version "*) [ ! -f "$STATE/fail-version" ] || exit 1; echo 27.0.0;;
  "ps "*|"images "*|"volume ls") [ ! -f "$STATE/fail-$1" ] || exit 1
  case "$*" in *label=*) ;; "ps -a"*) cat "$STATE/foreign-ps-a" 2>/dev/null;; "ps "*) ;; *) cat "$STATE/foreign-$1" 2>/dev/null;; esac;; esac; exit 0\n' >"$FAKES/docker"
  tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1 || { fail "install with engine failed"; tail -3 "$tmp/s"; }
}
engine
grep -q "\"type\": \"state\", \"value\": \"$SYS/var/lib/docker\"" "$ROOT/install.json" && ok "records the engine's state that did not exist" || fail "engine state not recorded"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || fail "uninstall failed"
[ ! -e "$SYS/var/lib/docker" ] && [ ! -e "$SYS/opt/containerd" ] && ok "the engine's state goes with it" || fail "the engine's state was left"
# containerd takes a while to die and, while alive, recreates its state: it is stopped and disabled (with its socket), the
# uninstall waits for it to stop, and the package is removed BEFORE the state is deleted
engine; mkdir -p "$SYS/var/lib/containerd"; : >"$LOG"
echo containerd >>"$STATE/packages"; sed -i '$d' "$ROOT/install.json"; printf '  {"type": "dependency", "value": "apt:containerd"},\n]}\n' >>"$ROOT/install.json"
fake systemctl 'case "$1" in
  stop) for u in "$@"; do case $u in containerd*) echo 3 >"$STATE/alive-containerd";; esac; done;;
  is-active) case "$*" in *containerd*) n=$(cat "$STATE/alive-containerd" 2>/dev/null || echo 0); [ "$n" -gt 0 ] && { echo $((n - 1)) >"$STATE/alive-containerd"; echo active; exit 0; }; exit 3;; esac; exit 3;;
  is-enabled) grep -qx "$3" "$STATE/enabled" 2>/dev/null;; enable) echo "$3" >>"$STATE/enabled";;
esac; exit 0'
fake rm 'for x in "$@"; do case $x in */var/lib/containerd) [ "$(cat "$STATE/alive-containerd" 2>/dev/null || echo 0)" -gt 0 ] && { /usr/bin/rm "$@"; mkdir -p "$x"; exit 0; };; esac; done; exec /usr/bin/rm "$@"'
fake sleep 'exit 0'
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/dd" 2>&1 || fail "uninstall failed: $(cat "$tmp/dd")"
[ ! -e "$SYS/var/lib/containerd" ] && ok "containerd slow to die: waits for it to stop and its state goes" || fail "/var/lib/containerd was left"
l=$(grep -nE '^systemctl (disable --now|stop) .*containerd' "$LOG" | head -1 | cut -d: -f1); m=$(grep -n '^apt-get purge' "$LOG" | head -1 | cut -d: -f1)
[ -n "$l" ] && [ -n "$m" ] && [ "$l" -lt "$m" ] && grep -q 'containerd.socket' "$LOG" && ok "stops and disables containerd and its socket before removing the packages" || fail "order: $(grep -E '^(systemctl|apt-get)' "$LOG" | tr '\n' ' ')"
# the engine's daemon recreates its state while its package is still installed (containerd on Ubuntu): the state is deleted AFTER the packages
engine
fake apt-get 'case "$1" in install) p=${*: -1}; printf "%s\ndep-of-%s\n" "$p" "$p" >>"$STATE/packages";; purge|remove) shift 2; for p in "$@"; do grep -vx "$p" "$STATE/packages" >"$STATE/p2"; mv "$STATE/p2" "$STATE/packages"; done;; esac; exit 0'
fake rm 'for x in "$@"; do case $x in */var/lib/containerd) grep -qx docker.io "$STATE/packages" && { /usr/bin/rm "$@"; mkdir -p "$x"; exit 0; };; esac; done; exec /usr/bin/rm "$@"'
mkdir -p "$SYS/var/lib/containerd"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1 || fail "uninstall failed"
[ ! -e "$SYS/var/lib/containerd" ] && ok "the engine's state is deleted after removing its packages (the daemon no longer recreates it)" || fail "/var/lib/containerd was left"
engine; echo "foreign123" >"$STATE/foreign-ps-a"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/s" 2>&1 || fail "uninstall with something foreign failed: $(tail -3 "$tmp/s")"
grep -qx docker.io "$STATE/packages" && [ -d "$SYS/var/lib/docker" ] && grep -q 'El motor se queda' "$tmp/s" &&
  ok "with a foreign container, the engine and its state stay, and it says so" || fail "with something foreign: $(tr '\n' ' ' <"$STATE/packages") $(tail -2 "$tmp/s")"
# a STOPPED foreign container counts too (it shows up only with ps -a)
engine; echo "stopped123" >"$STATE/foreign-ps-a"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/s" 2>&1
grep -qx docker.io "$STATE/packages" && [ -d "$SYS/var/lib/docker" ] && ok "a stopped foreign container: the engine stays" || fail "with a stopped foreign container it deleted the engine"
# if the engine does not answer, there is no knowing what it holds: fail closed, the engine and its state stay
engine; touch "$STATE/fail-ps"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/s" 2>&1
grep -qx docker.io "$STATE/packages" && [ -d "$SYS/var/lib/docker" ] && grep -q 'no contestó' "$tmp/s" &&
  ok "if the engine does not answer, the engine and its state stay, and it says why" || fail "with the engine not answering: $(tr '\n' ' ' <"$STATE/packages") $(grep motor "$tmp/s")"
engine; touch "$STATE/fail-version"
echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >"$tmp/s" 2>&1
grep -qx docker.io "$STATE/packages" && [ -d "$SYS/var/lib/docker" ] && grep -q 'El motor se queda' "$tmp/s" &&
  ok "with the daemon down, the engine and its state stay" || fail "with the daemon down: $(tr '\n' ' ' <"$STATE/packages")"
# Fedora: installs with Podman and a Docker shows up too; uninstalling uses the engine it was installed with
setup fedora-45; echo 5.4.0 >"$STATE/podman"
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "fedora: install failed"
grep -qx 'TONATIUH_ENGINE=podman' "$ROOT/tonatiuh.env" && ok "records the engine it installed with" || fail "no TONATIUH_ENGINE"
with_docker 27.3.1; : >"$LOG"; echo "borrar datos" >"$TONATIUH_TTY"; tonatiuh desinstalar --si --borrar-datos >/dev/null 2>&1
grep -q '^podman compose .*down' "$LOG" && ! grep -q '^docker compose .*down' "$LOG" && ok "with another engine at hand, it uninstalls with its own" || fail "down with: $(grep 'compose .*down' "$LOG")"
# dnf without weak dependencies: docker-compose recommends a whole Docker
setup fedora-45; : >"$STATE/packages"
fake dnf 'echo "$*" >>"$STATE/dnf"; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
grep -q 'install_weak_deps=False' "$STATE/dnf" && ok "dnf without weak dependencies (it brings no second engine)" || fail "dnf: $(head -2 "$STATE/dnf")"
finish "complete uninstall"
