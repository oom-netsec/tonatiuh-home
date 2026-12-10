#!/bin/bash
# Detection for each distribution of the matrix (made-up os-release files): engine, package manager and packages, architecture,
# Raspberry Pi and init. Only --plan.
source "$(dirname "$0")/common.sh"
echo "detection"
# distribution | what the plan must say about the engine
while IFS='|' read -r d want; do
  setup "$d"
  # what the package manager says exists: on Debian 13 the CLI and iptables come separately (and with --no-install-recommends they do not come along)
  case $d in debian-13 | raspbian-13) printf '%s\n' docker.io docker-cli docker-compose iptables >"$STATE/available" ;; ubuntu-*) printf '%s\n' docker.io docker-compose-v2 >"$STATE/available" ;; esac
  [ "$d" = alpine-3.23 ] && rm -rf "$SYS/run/systemd"
  if s=$(tonatiuh instalar --plan 2>&1) && grep -qF -- "$want" <<<"$s"; then ok "$d: $want"
  else fail "$d: expected «$want»"; sed 's/^/      /' <<<"$s"; fi
done <<'CASES'
debian-12|agregar el repo oficial de Docker (download.docker.com/linux/debian) e instalar docker-ce docker-ce-cli containerd.io docker-compose-plugin
debian-13|instalar el motor con apt: docker.io docker-cli docker-compose iptables
ubuntu-24.04|instalar el motor con apt: docker.io docker-compose-v2
ubuntu-26.04|instalar el motor con apt: docker.io docker-compose-v2
fedora-44|instalar el motor con dnf: podman docker-compose
fedora-45|instalar el motor con dnf: podman docker-compose
almalinux-9|agregar el repo oficial de Docker (download.docker.com/linux/centos) e instalar podman docker-compose-plugin
almalinux-10|agregar el repo oficial de Docker (download.docker.com/linux/centos) e instalar podman docker-compose-plugin
rocky-10|agregar el repo oficial de Docker (download.docker.com/linux/centos) e instalar podman docker-compose-plugin
arch|actualizar Arch entero (pacman -Syu: Arch no admite instalar sin actualizar; eso no se deshace) e instalar el motor con pacman: docker docker-compose
opensuse-tumbleweed|instalar el motor con zypper: podman docker-compose
alpine-3.23|instalar el motor con apk: docker docker-cli-compose
raspbian-12|agregar el repo oficial de Docker (download.docker.com/linux/debian)
raspbian-13|instalar el motor con apt: docker.io docker-cli docker-compose iptables
CASES

setup raspbian-12; s=$(tonatiuh instalar --plan 2>&1)
grep -q '(arm64, Raspberry Pi: si)' <<<"$s" && ok "Raspberry Pi and arm64" || fail "Raspberry: $(head -1 <<<"$s")"
grep -q 'init systemd' <<<"$s" && ok "systemd" || fail "init systemd"
setup alpine-3.23; rm -rf "$SYS/run/systemd"; s=$(tonatiuh instalar --plan 2>&1)
grep -q 'init openrc' <<<"$s" && grep -q 'servicio de OpenRC' <<<"$s" && ok "Alpine: OpenRC" || fail "Alpine: $s"
grep -q '(amd64, Raspberry Pi: no)' <<<"$s" && ok "amd64 and not a Pi" || fail "amd64"
setup debian-13; with_docker 27.3.1; s=$(tonatiuh instalar --plan 2>&1)
grep -q 'motor: docker;' <<<"$s" && ! grep -q 'instalar el motor' <<<"$s" && ok "Docker 27 is already there: not installed" || fail "with Docker 27: $s"
setup debian-12; with_docker 20.10.24; s=$(tonatiuh instalar --plan 2>&1)
grep -q 'viejo: docker 20.10.24' <<<"$s" && grep -q 'repo oficial' <<<"$s" && ok "Docker 20.10 is too old: offers the official repository" || fail "old Docker: $s"
setup fedora-45; echo 5.4.0 >"$STATE/podman"; s=$(tonatiuh instalar --plan 2>&1)
grep -q 'motor: podman;' <<<"$s" && ok "Podman 5.4 on Fedora" || fail "Podman: $s"
setup debian-13; echo riscv64 >"$STATE/arch"
if s=$(tonatiuh instalar --plan 2>&1); then fail "riscv64 should have failed"; else grep -q 'solo amd64 y arm64' <<<"$s" && ok "another architecture: no" || fail "riscv64: $s"; fi
# busybox (Alpine) has no «sort -C»: the version comparison cannot depend on it
setup alpine-3.23; rm -rf "$SYS/run/systemd"; with_docker 29.10.1
fake sort 'case " $* " in *" -C "*) echo "sort: invalid option -- C" >&2; exit 1;; esac; exec /usr/bin/sort "$@"'
s=$(tonatiuh instalar --plan 2>&1); grep -q 'motor: docker;' <<<"$s" && ok "Docker 29 is recognised without sort -C" || fail "without sort -C: $(grep motor: <<<"$s")"
setup arch; fake pacman 'echo "$*" >>"$STATE/pacman"; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
[ "$(head -1 "$STATE/pacman" 2>/dev/null)" = "-Syu --noconfirm" ] && ok "Arch: pacman -Syu before installing" || fail "Arch: $(head -2 "$STATE/pacman" | tr '\n' ' ')"
# without the package list (a freshly created image) the plan warns that the CLI and iptables come in if the distribution ships them separately
setup debian-13; s=$(tonatiuh instalar --plan 2>&1)
grep -qF 'docker.io docker-compose (y docker-cli e iptables si la distro los trae aparte)' <<<"$s" && ok "without a package list: it warns" || fail "without a list: $(grep 'el motor' <<<"$s")"
# when really installing, first apt-get update and then the package manager is asked: docker-cli and iptables are named explicitly
setup debian-13; : >"$STATE/packages"; fake sleep "exit 0"
fake apt-get 'case "$1" in update) printf "%s\n" docker.io docker-cli docker-compose iptables >"$STATE/available";; install) echo "${*: -1}" >>"$STATE/packages";; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
[ "$(grep '^apt-get install' "$LOG" | awk '{ printf "%s%s", s, $NF; s=" " }')" = "docker.io docker-cli docker-compose iptables" ] && ok "Debian 13: docker-cli and iptables named explicitly" || fail "Debian 13 installed: $(grep '^apt-get install' "$LOG" | awk '{ printf "%s%s", s, $NF; s=" " }')"
finish detection
