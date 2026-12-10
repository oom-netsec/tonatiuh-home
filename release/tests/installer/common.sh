# shellcheck shell=bash
# Para las pruebas del instalador: un paquete de mentira, un sistema de mentira (TONATIUH_SISTEMA) y órdenes de mentira que
# anotan lo que se les pide en $LOG. Nada toca el equipo de verdad. Uso: source common.sh; luego preparar.
set -u
REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)
tmp=$(mktemp -d)
trap 'chmod -R u+w "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT
fallos=0
bien() { echo "  ✓ $1"; }
mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
fin() { echo; if [ "$fallos" -eq 0 ]; then echo "$1: todo verde"; else echo "$1: $fallos rojos"; fi; [ "$fallos" -eq 0 ]; }

# Las órdenes de verdad que el guion puede usar; nada más está en el PATH (así «no hay docker» es de verdad).
BASE=$tmp/base
mkdir -p "$BASE"
for o in sh bash sed awk grep tar gzip cat mkdir chmod mv rm rmdir head od tr sort mktemp dirname cut printf id date \
  readlink ls cp touch env find sleep kill wc setsid sha256sum diff seq stat comm tail du df; do
  ln -s "$(command -v "$o")" "$BASE/$o"
done

# preparar [distro]: paquete, sistema y órdenes de mentira nuevos. Deja PAQ, SIS, RAIZ, FALSOS y LOG.
preparar() {
  local d=${1:-debian-12}
  rm -rf "$tmp/caso"; mkdir -p "$tmp/caso"
  PAQ=$tmp/caso/paquete SIS=$tmp/caso/sistema FALSOS=$tmp/caso/falsos LOG=$tmp/caso/log ESTADO=$tmp/caso/estado
  RAIZ=$SIS/opt/tonatiuh
  mkdir -p "$PAQ/config" "$SIS/etc" "$SIS/proc/net" "$SIS/run/systemd/system" "$SIS/usr/local/bin" "$SIS/etc/systemd/system" "$FALSOS" "$ESTADO"
  : >"$LOG"
  cp "$REPO/release/tonatiuh" "$REPO/release/install.sh" "$REPO/release/compose/compose.yml" "$REPO/release/compose/compose.tftp.yml" "$PAQ/"
  cp "$REPO"/release/site/{core,collector,executor,discovery}.json "$PAQ/config/"
  printf 'version=0.1.0\ncommit=0\narquitecturas=amd64 arm64\n' >"$PAQ/version.txt"
  for a in amd64 arm64; do
    echo "imagen $a" | gzip >"$tmp/caso/imagenes-$a.tar.gz"
    for s in edge core collector executor go2rtc mosquitto discovery; do echo "tonatiuh-product/$s:0.1.0 0"; done >"$PAQ/imagenes-$a.txt"
  done
  tar -C "$tmp/caso" -cf "$PAQ/tonatiuh-imagenes-0.1.0.tar" imagenes-amd64.tar.gz imagenes-arm64.tar.gz
  echo x86_64 >"$ESTADO/arq"
  distro "$d"
  # lo que ya había en el equipo: desinstalar nunca lo toca
  echo "de otro" >"$SIS/usr/local/bin/otro"; echo "[Unit]" >"$SIS/etc/systemd/system/otro.service"
  echo "UTC" >"$SIS/etc/timezone"
  : >"$SIS/proc/net/tcp"; : >"$SIS/proc/net/tcp6"
  falsos
  export TONATIUH_SISTEMA=$SIS TONATIUH_RAIZ=$RAIZ TONATIUH_TTY=$tmp/caso/respuestas IP_LAN=192.0.2.10 RED_LAN=192.0.2.0/24
  : >"$TONATIUH_TTY"
  export PATH=$FALSOS:$BASE LOG ESTADO
  # these tests check the Spanish messages; language_test.sh checks English (the default) and the language choice
  export LANG=es_MX.UTF-8; unset LC_ALL LC_MESSAGES
}

# distro <nombre-versión>: su /etc/os-release (inventado, con los campos que importan)
distro() {
  local id=${1%-*} v=${1##*-} cod=
  case $1 in debian-12 | raspbian-12) cod=bookworm ;; debian-13 | raspbian-13) cod=trixie ;; ubuntu-24.04) cod=noble ;; ubuntu-26.04) cod=resolute ;; esac
  [ "$id" = "$1" ] && v=
  [ "$id" = raspbian ] && id=debian
  [ "$1" = arch ] && v=
  [ "$1" = opensuse-tumbleweed ] && { id=opensuse-tumbleweed; v=20261201; }
  printf 'ID=%s\nVERSION_ID="%s"\nVERSION_CODENAME=%s\n' "$id" "$v" "$cod" >"$SIS/etc/os-release"
  case $1 in raspbian-*) mkdir -p "$SIS/proc/device-tree"; printf 'Raspberry Pi 5 Model B Rev 1.0\0' >"$SIS/proc/device-tree/model"; echo aarch64 >"$ESTADO/arq" ;; esac
}

# Una orden de mentira: anota «nombre args» en $LOG y responde según $ESTADO.
falso() { # nombre cuerpo
  printf '#!/bin/bash\necho "%s $*" >>"$LOG"\n%s\n' "$1" "$2" >"$FALSOS/$1"; chmod +x "$FALSOS/$1"
}
falsos() {
  falso uname 'cat "$ESTADO/arq"'
  falso ip 'exit 1'
  # docker: existe si $ESTADO/docker tiene la versión; muere (corte) en la llamada número $ESTADO/corte
  falso docker '
[ -f "$ESTADO/corte" ] && { n=$(( $(cat "$ESTADO/cuenta" 2>/dev/null || echo 0) + 1 )); echo $n >"$ESTADO/cuenta"; [ "$n" -ge "$(cat "$ESTADO/corte")" ] && { kill -9 -- "-$(cut -d" " -f5 /proc/$$/stat)"; exit 1; }; }
[ -s "$ESTADO/docker" ] || exit 127
# 0.4 update: «run … core -upgrade /host» runs $ESTADO/upgrade.sh with the mounted root (missing: it does nothing and says 0);
# a compose «up» fails once if $ESTADO/up-fails exists (an unhealthy start)
case " $* " in *" -upgrade /host "*) r=$(printf "%s\n" "$@" | sed -n "s|^\(.*\):/host:z$|\1|p"); [ ! -x "$ESTADO/upgrade.sh" ] || exec "$ESTADO/upgrade.sh" "$r"; exit 0;; esac
case " $* " in *" up "*) [ ! -f "$ESTADO/up-fails" ] || { rm -f "$ESTADO/up-fails"; exit 1; };; esac
case "$1 ${2:-}" in
  "version "*) cat "$ESTADO/docker";;
  "compose version") echo "Docker Compose version v2.30.0";;
  "image inspect") grep -qx "$3" "$ESTADO/imagenes" 2>/dev/null;;
  "load "*) cut -d" " -f1 "$TONATIUH_SISTEMA/../paquete/imagenes-amd64.txt" >>"$ESTADO/imagenes";;
  "rmi "*) grep -vx "$2" "$ESTADO/imagenes" >"$ESTADO/i2"; mv "$ESTADO/i2" "$ESTADO/imagenes";;
  *) ;;
esac'
  # podman: existe si $ESTADO/podman tiene versión; su compose, si hay lista de rpm, solo con docker-compose instalado
  falso podman '[ -s "$ESTADO/podman" ] || exit 127; case "$1 ${2:-}" in "version "*) cat "$ESTADO/podman";; "compose version") [ ! -f "$ESTADO/rpm" ] || grep -q "^docker-compose" "$ESTADO/rpm" || exit 1; echo v2;; esac'
  # is-enabled answers for real: only what was enabled (so the «systemd» entries of the manifest are exercised)
  falso systemctl 'case "$1" in is-enabled) grep -qx "$3" "$ESTADO/habilitadas" 2>/dev/null; exit;; enable) echo "$3" >>"$ESTADO/habilitadas";; is-active) exit 3;; esac; exit 0'
  for o in dnf zypper pacman apk rc-update rc-service curl; do falso "$o" 'exit 0'; done
  # apt: instalar un paquete trae una dependencia; los instalados viven en $ESTADO/paquetes
  falso apt-get 'case "$1" in install) p=${*: -1}; printf "%s\ndep-de-%s\n" "$p" "$p" >>"$ESTADO/paquetes";; purge|remove) shift 2; for p in "$@"; do grep -vx "$p" "$ESTADO/paquetes" >"$ESTADO/p2"; mv "$ESTADO/p2" "$ESTADO/paquetes"; done;;
    -s) # simulación de autoremove: se iría todo lo automático que sigue instalado, salvo lo que algo necesita ($ESTADO/necesarios)
      for p in $(cat "$ESTADO/auto" 2>/dev/null); do grep -qx "$p" "$ESTADO/paquetes" && ! grep -qx "$p" "$ESTADO/necesarios" 2>/dev/null && echo "Remv $p [1.0]"; done;;
    autoremove) echo "autoremove de verdad: prohibido" >>"$ESTADO/prohibido";; esac; exit 0'
  # apt-cache show: conoce los paquetes de $ESTADO/disponibles (sin la lista, como una imagen cloud recién creada: ninguno)
  falso apt-cache '[ "$1" = show ] && grep -qx "$2" "$ESTADO/disponibles" 2>/dev/null'
  falso apt-mark '[ "$1" = auto ] && { shift; printf "%s\n" "$@" >>"$ESTADO/auto"; }; exit 0'
  falso dpkg-query 'cat "$ESTADO/paquetes" 2>/dev/null; exit 0'
  # cortafuegos: ninguno activo, salvo el que diga $ESTADO/cortafuegos
  falso firewall-cmd 'case "$*" in --state) grep -qx firewalld "$ESTADO/cortafuegos" 2>/dev/null;; *--query-port=*) exit 1;; esac'
  falso ufw '[ "$1" != status ] || { grep -qx ufw "$ESTADO/cortafuegos" 2>/dev/null && echo "Status: active"; }; exit 0'
  falso nft '[ "$1 ${2:-}" != "list ruleset" ] || { grep -qx nftables "$ESTADO/cortafuegos" 2>/dev/null && printf "table inet filter {\n\tchain input {\n\t\ttype filter hook input priority filter; policy drop;\n\t}\n}\n"; }
[ "$1 ${2:-}" != "-a list" ] || cat "$ESTADO/nft" 2>/dev/null; exit 0'
  falso iptables '[ "$1" != -C ] || exit 1; [ "$1" != -S ] || { grep -qx iptables "$ESTADO/cortafuegos" 2>/dev/null && echo "-P INPUT DROP"; }; exit 0'
  falso dpkg 'case "$1" in -s) exit 1;; --print-architecture) echo amd64;; esac'
  # rpm: lo instalado en $ESTADO/rpm («nombre» o «gpg-pubkey-id-fecha|Packager»); lo que algo ajeno necesita, en $ESTADO/necesarios-rpm
  falso rpm 'case "$1" in
    -qa) awk -F"|" "{ if (\$1 ~ /^gpg-pubkey-/) print \$1 \"|gpg-pubkey\"; else print \$1 \"-1-1|\" \$1 }" "$ESTADO/rpm" 2>/dev/null;;
    -q) [ "$2" = --whatprovides ] && { echo "${3#cap-}"; exit 0; }; grep -qx "$2" <(cut -d"|" -f1 "$ESTADO/rpm" 2>/dev/null);;
    -qi) grep "^$2|" "$ESTADO/rpm" | cut -d"|" -f2 | sed "s/^/Packager    : /";;
    -e) if [ "$2" = --test ]; then shift 2; m=0; for p in "$@"; do grep -qx "$p" "$ESTADO/necesarios-rpm" 2>/dev/null && { [ $m = 1 ] || echo "error: Failed dependencies:"; echo "	cap-$p >= 1 is needed by (installed) ajeno-1.0.x86_64"; m=1; }; done; exit $m; fi
        shift; for p in "$@"; do grep -v "^$p\(|\|$\)" "$ESTADO/rpm" >"$ESTADO/r2"; mv "$ESTADO/r2" "$ESTADO/rpm"; done;;
  esac; exit 0'
  falso chown 'exit 0'; falso chgrp 'exit 0'; falso chcon 'exit 0'
}
con_docker() { echo "${1:-27.3.1}" >"$ESTADO/docker"; }

# foto: lista de todo el sistema de mentira con su contenido, para comparar antes y después
foto() { (cd "$SIS" && find . -printf '%p %y\n' | sort && find . -type f -exec sha256sum {} + | sort); }
# lo que cambió el sistema según el LOG: las órdenes que no son solo de consulta
mutantes() { grep -vE '^(uname|ip|dpkg -s|dpkg --print|rpm -q|docker (version|compose version|image inspect)|podman (version|compose version)|systemctl is-enabled|firewall-cmd --state|ufw status|nft list|iptables -S)( |$)' "$LOG" || true; }
tonatiuh() { "${SH:-sh}" "$PAQ/tonatiuh" "$@"; }
