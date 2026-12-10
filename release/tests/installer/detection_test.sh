#!/bin/bash
# Detección por distro de la matriz (os-release inventados): motor, gestor y paquetes, arquitectura, Raspberry e init. Solo --plan.
source "$(dirname "$0")/common.sh"
echo "detección"
# distro | lo que el plan debe decir del motor
while IFS='|' read -r d quiere; do
  preparar "$d"
  # lo que el gestor dice que existe: en Debian 13 el CLI e iptables vienen aparte (y con --no-install-recommends no llegan solos)
  case $d in debian-13 | raspbian-13) printf '%s\n' docker.io docker-cli docker-compose iptables >"$ESTADO/disponibles" ;; ubuntu-*) printf '%s\n' docker.io docker-compose-v2 >"$ESTADO/disponibles" ;; esac
  [ "$d" = alpine-3.23 ] && rm -rf "$SIS/run/systemd"
  if s=$(tonatiuh instalar --plan 2>&1) && grep -qF -- "$quiere" <<<"$s"; then bien "$d: $quiere"
  else mal "$d: se esperaba «$quiere»"; sed 's/^/      /' <<<"$s"; fi
done <<'CASOS'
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
CASOS

preparar raspbian-12; s=$(tonatiuh instalar --plan 2>&1)
grep -q '(arm64, Raspberry Pi: si)' <<<"$s" && bien "Raspberry Pi y arm64" || mal "Raspberry: $(head -1 <<<"$s")"
grep -q 'init systemd' <<<"$s" && bien "systemd" || mal "init systemd"
preparar alpine-3.23; rm -rf "$SIS/run/systemd"; s=$(tonatiuh instalar --plan 2>&1)
grep -q 'init openrc' <<<"$s" && grep -q 'servicio de OpenRC' <<<"$s" && bien "Alpine: OpenRC" || mal "Alpine: $s"
grep -q '(amd64, Raspberry Pi: no)' <<<"$s" && bien "amd64 y no es una Pi" || mal "amd64"
preparar debian-13; con_docker 27.3.1; s=$(tonatiuh instalar --plan 2>&1)
grep -q 'motor: docker;' <<<"$s" && ! grep -q 'instalar el motor' <<<"$s" && bien "Docker 27 ya está: no se instala" || mal "con Docker 27: $s"
preparar debian-12; con_docker 20.10.24; s=$(tonatiuh instalar --plan 2>&1)
grep -q 'viejo: docker 20.10.24' <<<"$s" && grep -q 'repo oficial' <<<"$s" && bien "Docker 20.10 es viejo: ofrece el repo oficial" || mal "Docker viejo: $s"
preparar fedora-45; echo 5.4.0 >"$ESTADO/podman"; s=$(tonatiuh instalar --plan 2>&1)
grep -q 'motor: podman;' <<<"$s" && bien "Podman 5.4 en Fedora" || mal "Podman: $s"
preparar debian-13; echo riscv64 >"$ESTADO/arq"
if s=$(tonatiuh instalar --plan 2>&1); then mal "riscv64 debía dar error"; else grep -q 'solo amd64 y arm64' <<<"$s" && bien "otra arquitectura: no" || mal "riscv64: $s"; fi
# busybox (Alpine) no trae «sort -C»: la comparación de versiones no puede depender de él
preparar alpine-3.23; rm -rf "$SIS/run/systemd"; con_docker 29.10.1
falso sort 'case " $* " in *" -C "*) echo "sort: invalid option -- C" >&2; exit 1;; esac; exec /usr/bin/sort "$@"'
s=$(tonatiuh instalar --plan 2>&1); grep -q 'motor: docker;' <<<"$s" && bien "Docker 29 se reconoce sin sort -C" || mal "sin sort -C: $(grep motor: <<<"$s")"
preparar arch; falso pacman 'echo "$*" >>"$ESTADO/pacman"; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
[ "$(head -1 "$ESTADO/pacman" 2>/dev/null)" = "-Syu --noconfirm" ] && bien "Arch: pacman -Syu antes de instalar" || mal "Arch: $(head -2 "$ESTADO/pacman" | tr '\n' ' ')"
# sin la lista de paquetes (imagen recién creada) el plan avisa que el CLI e iptables entran si la distro los trae aparte
preparar debian-13; s=$(tonatiuh instalar --plan 2>&1)
grep -qF 'docker.io docker-compose (y docker-cli e iptables si la distro los trae aparte)' <<<"$s" && bien "sin lista de paquetes: lo avisa" || mal "sin lista: $(grep 'el motor' <<<"$s")"
# al instalar de verdad, primero apt-get update y luego se pregunta al gestor: docker-cli e iptables entran explícitos
preparar debian-13; : >"$ESTADO/paquetes"; falso sleep "exit 0"
falso apt-get 'case "$1" in update) printf "%s\n" docker.io docker-cli docker-compose iptables >"$ESTADO/disponibles";; install) echo "${*: -1}" >>"$ESTADO/paquetes";; esac; exit 0'
tonatiuh instalar --si --instalar-motor --cortafuegos no >/dev/null 2>&1
[ "$(grep '^apt-get install' "$LOG" | awk '{ printf "%s%s", s, $NF; s=" " }')" = "docker.io docker-cli docker-compose iptables" ] && bien "Debian 13: docker-cli e iptables explícitos" || mal "Debian 13 instaló: $(grep '^apt-get install' "$LOG" | awk '{ printf "%s%s", s, $NF; s=" " }')"
fin deteccion
