# shellcheck shell=bash
# For the installer tests: a fake package, a fake system (TONATIUH_SISTEMA) and fake commands that record what they are asked
# in $LOG. Nothing touches the real machine. Usage: source common.sh; then setup.
set -u
REPO=$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd)
tmp=$(mktemp -d)
trap 'chmod -R u+w "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT
failures=0
ok() { echo "  ✓ $1"; }
fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
finish() { echo; if [ "$failures" -eq 0 ]; then echo "$1: all green"; else echo "$1: $failures red"; fi; [ "$failures" -eq 0 ]; }

# The real commands the script may use; nothing else is in the PATH (so «there is no docker» is for real).
BASE=$tmp/base
mkdir -p "$BASE"
for o in sh bash sed awk grep tar gzip cat mkdir chmod mv rm rmdir head od tr sort mktemp tee dirname cut printf id date \
  readlink ls cp touch env find sleep kill wc setsid sha256sum diff seq stat comm tail du df ssh-keygen; do
  ln -s "$(command -v "$o")" "$BASE/$o"
done

# setup [distro]: a new package, system and fake commands. Leaves PKG, SYS, ROOT, FAKES and LOG.
setup() {
  local d=${1:-debian-12}
  rm -rf "$tmp/case"; mkdir -p "$tmp/case"
  PKG=$tmp/case/package SYS=$tmp/case/system FAKES=$tmp/case/fakes LOG=$tmp/case/log STATE=$tmp/case/state
  ROOT=$SYS/opt/tonatiuh
  mkdir -p "$PKG/config" "$SYS/etc" "$SYS/proc/net" "$SYS/run/systemd/system" "$SYS/usr/local/bin" "$SYS/etc/systemd/system" "$FAKES" "$STATE"
  : >"$LOG"
  cp "$REPO/release/tonatiuh" "$REPO/release/install.sh" "$REPO/release/compose/compose.yml" "$REPO/release/compose/compose.tftp.yml" "$PKG/"
  cp "$REPO"/release/site/{core,collector,executor,discovery}.json "$PKG/config/"
  printf 'version=0.1.0\ncommit=0\narchitectures=amd64 arm64\n' >"$PKG/version.txt"
  for a in amd64 arm64; do
    echo "image $a" | gzip >"$tmp/case/images-$a.tar.gz"
    for s in edge core collector executor go2rtc mosquitto discovery; do echo "tonatiuh-product/$s:0.1.0 0"; done >"$PKG/images-$a.txt"
  done
  tar -C "$tmp/case" -cf "$PKG/tonatiuh-images-0.1.0.tar" images-amd64.tar.gz images-arm64.tar.gz
  resum "$PKG"
  echo x86_64 >"$STATE/arch"
  distro "$d"
  # what was already on the machine: uninstalling never touches it
  echo "someone else's" >"$SYS/usr/local/bin/other"; echo "[Unit]" >"$SYS/etc/systemd/system/other.service"
  echo "UTC" >"$SYS/etc/timezone"
  : >"$SYS/proc/net/tcp"; : >"$SYS/proc/net/tcp6"
  make_fakes
  export TONATIUH_SISTEMA=$SYS TONATIUH_RAIZ=$ROOT TONATIUH_TTY=$tmp/case/answers IP_LAN=192.0.2.10 RED_LAN=192.0.2.0/24
  : >"$TONATIUH_TTY"
  export PATH=$FAKES:$BASE LOG STATE
  # these tests check the Spanish messages; language_test.sh checks English (the default) and the language choice
  export LANG=es_MX.UTF-8; unset LC_ALL LC_MESSAGES
}

# resum <package folder>: its SHA256SUMS, as build.sh writes it (after a test changes a copy of the package; audit 0.5 T4)
resum() { (cd "$1" && find . -type f ! -name SHA256SUMS ! -name SHA256SUMS.new -printf '%P\n' | sort | while IFS= read -r f; do sha256sum "$f"; done) >"$1/SHA256SUMS.new" && mv "$1/SHA256SUMS.new" "$1/SHA256SUMS"; }

# distro <name-version>: its /etc/os-release (made up, with the fields that matter)
distro() {
  local id=${1%-*} v=${1##*-} cod=
  case $1 in debian-12 | raspbian-12) cod=bookworm ;; debian-13 | raspbian-13) cod=trixie ;; ubuntu-24.04) cod=noble ;; ubuntu-26.04) cod=resolute ;; esac
  [ "$id" = "$1" ] && v=
  [ "$id" = raspbian ] && id=debian
  [ "$1" = arch ] && v=
  [ "$1" = opensuse-tumbleweed ] && { id=opensuse-tumbleweed; v=20261201; }
  printf 'ID=%s\nVERSION_ID="%s"\nVERSION_CODENAME=%s\n' "$id" "$v" "$cod" >"$SYS/etc/os-release"
  case $1 in raspbian-*) mkdir -p "$SYS/proc/device-tree"; printf 'Raspberry Pi 5 Model B Rev 1.0\0' >"$SYS/proc/device-tree/model"; echo aarch64 >"$STATE/arch" ;; esac
}

# A fake command: records «name args» in $LOG and answers according to $STATE.
fake() { # name body
  printf '#!/bin/bash\necho "%s $*" >>"$LOG"\n%s\n' "$1" "$2" >"$FAKES/$1"; chmod +x "$FAKES/$1"
}
make_fakes() {
  fake uname 'cat "$STATE/arch"'
  fake ip 'exit 1'
  # docker: exists if $STATE/docker holds the version; dies (a cut) on call number $STATE/cut
  fake docker '
[ -f "$STATE/cut" ] && { n=$(( $(cat "$STATE/count" 2>/dev/null || echo 0) + 1 )); echo $n >"$STATE/count"; [ "$n" -ge "$(cat "$STATE/cut")" ] && { kill -9 -- "-$(cut -d" " -f5 /proc/$$/stat)"; exit 1; }; }
[ -s "$STATE/docker" ] || exit 127
# 0.4 update: «run … core -upgrade /host» runs $STATE/upgrade.sh with the mounted root (missing: it does nothing and says 0);
# a compose «up» fails once if $STATE/up-fails exists (an unhealthy start)
case " $* " in *" -upgrade /host "*) r=$(printf "%s\n" "$@" | sed -n "s|^\(.*\):/host:z$|\1|p"); [ ! -x "$STATE/upgrade.sh" ] || exec "$STATE/upgrade.sh" "$r"; exit 0;; esac
case " $* " in *" down "*) [ ! -f "$STATE/down-term" ] || { rm -f "$STATE/down-term"; kill -TERM "$PPID"; };; esac   # the update killed as it stops the old version
case " $* " in *" up "*) [ ! -f "$STATE/up-term" ] || { rm -f "$STATE/up-term"; kill -TERM "$PPID"; };; esac   # or as it starts the new one
case " $* " in *" up "*) echo "TONATIUH_RESTART=${TONATIUH_RESTART:-}" >"$STATE/compose-env";; esac   # what the compose restart policy gets
case " $* " in *" up "*) [ ! -f "$STATE/up-fails" ] || [ ! -f "$STATE/up-touches" ] || echo migrated >"$(cat "$STATE/up-touches")";; esac   # a newer core migrated a database, then was unhealthy
case " $* " in *" up "*) [ ! -f "$STATE/up-fails" ] || { rm -f "$STATE/up-fails"; exit 1; };; esac
case "$1 ${2:-}" in
  "version "*) cat "$STATE/docker";;
  "ps "*) [ ! -f "$STATE/running" ] || echo 0123abcd;;   # the containers of an install that was cut after starting them
  "compose version") echo "Docker Compose version v2.30.0";;
  "image inspect") grep -qx "$3" "$STATE/images" 2>/dev/null;;
  "load "*) [ ! -f "$STATE/load-term" ] || { rm -f "$STATE/load-term"; kill -TERM "$PPID"; }   # the update killed while the images load
    cut -d" " -f1 "$TONATIUH_SISTEMA/../package/images-amd64.txt" >>"$STATE/images";;
  "rmi "*) grep -vx "$2" "$STATE/images" >"$STATE/i2"; mv "$STATE/i2" "$STATE/images";;
  *) ;;
esac'
  # podman: exists if $STATE/podman holds a version; its compose, if there is an rpm list, only with docker-compose installed
  fake podman '[ -s "$STATE/podman" ] || exit 127; case "$1 ${2:-}" in "version "*) cat "$STATE/podman";; "compose version") [ ! -f "$STATE/rpm" ] || grep -q "^docker-compose" "$STATE/rpm" || exit 1; echo v2;; esac'
  # is-enabled answers for real: only what was enabled (so the «systemd» entries of the manifest are exercised)
  fake systemctl 'case "$1" in is-enabled) grep -qx "$3" "$STATE/enabled" 2>/dev/null; exit;; enable) echo "$3" >>"$STATE/enabled";; is-active) exit 3;; esac; exit 0'
  for o in dnf zypper pacman apk rc-update rc-service curl; do fake "$o" 'exit 0'; done
  # apt: installing a package brings one dependency; the installed ones live in $STATE/packages
  fake apt-get 'case "$1" in install) p=${*: -1}; printf "%s\ndep-of-%s\n" "$p" "$p" >>"$STATE/packages";; purge|remove) shift 2; for p in "$@"; do grep -vx "$p" "$STATE/packages" >"$STATE/p2"; mv "$STATE/p2" "$STATE/packages"; done;;
    -s) # autoremove simulation: everything automatic that is still installed would go, except what something needs ($STATE/needed)
      for p in $(cat "$STATE/auto" 2>/dev/null); do grep -qx "$p" "$STATE/packages" && ! grep -qx "$p" "$STATE/needed" 2>/dev/null && echo "Remv $p [1.0]"; done;;
    autoremove) echo "real autoremove: forbidden" >>"$STATE/forbidden";; esac; exit 0'
  # apt-cache show: knows the packages in $STATE/available (without the list, like a freshly created cloud image: none)
  fake apt-cache '[ "$1" = show ] && grep -qx "$2" "$STATE/available" 2>/dev/null'
  fake apt-mark '[ "$1" = auto ] && { shift; printf "%s\n" "$@" >>"$STATE/auto"; }; exit 0'
  fake dpkg-query 'cat "$STATE/packages" 2>/dev/null; exit 0'
  # firewall: none active, except the one $STATE/firewall names
  fake firewall-cmd 'case "$*" in --state) grep -qx firewalld "$STATE/firewall" 2>/dev/null;; *--query-port=*) exit 1;; esac'
  fake ufw '[ "$1" != status ] || { grep -qx ufw "$STATE/firewall" 2>/dev/null && echo "Status: active"; }; exit 0'
  fake nft '[ "$1 ${2:-}" != "list ruleset" ] || { grep -qx nftables "$STATE/firewall" 2>/dev/null && printf "table inet filter {\n\tchain input {\n\t\ttype filter hook input priority filter; policy drop;\n\t}\n}\n"; }
[ "$1 ${2:-}" != "-a list" ] || cat "$STATE/nft" 2>/dev/null; exit 0'
  fake iptables '[ "$1" != -C ] || exit 1; [ "$1" != -S ] || { grep -qx iptables "$STATE/firewall" 2>/dev/null && echo "-P INPUT DROP"; }; exit 0'
  fake dpkg 'case "$1" in -s) exit 1;; --print-architecture) echo amd64;; esac'
  # rpm: what is installed is in $STATE/rpm («name» or «gpg-pubkey-id-date|Packager»); what something foreign needs, in $STATE/needed-rpm
  fake rpm 'case "$1" in
    -qa) awk -F"|" "{ if (\$1 ~ /^gpg-pubkey-/) print \$1 \"|gpg-pubkey\"; else print \$1 \"-1-1|\" \$1 }" "$STATE/rpm" 2>/dev/null;;
    -q) [ "$2" = --whatprovides ] && { echo "${3#cap-}"; exit 0; }; grep -qx "$2" <(cut -d"|" -f1 "$STATE/rpm" 2>/dev/null);;
    -qi) grep "^$2|" "$STATE/rpm" | cut -d"|" -f2 | sed "s/^/Packager    : /";;
    -e) if [ "$2" = --test ]; then shift 2; m=0; for p in "$@"; do grep -qx "$p" "$STATE/needed-rpm" 2>/dev/null && { [ $m = 1 ] || echo "error: Failed dependencies:"; echo "	cap-$p >= 1 is needed by (installed) foreign-1.0.x86_64"; m=1; }; done; exit $m; fi
        shift; for p in "$@"; do grep -v "^$p\(|\|$\)" "$STATE/rpm" >"$STATE/r2"; mv "$STATE/r2" "$STATE/rpm"; done;;
  esac; exit 0'
  fake chown 'exit 0'; fake chgrp 'exit 0'; fake chcon 'exit 0'
}
with_docker() { echo "${1:-27.3.1}" >"$STATE/docker"; }

# snapshot: a list of the whole fake system with its contents, to compare before and after
snapshot() { (cd "$SYS" && find . -printf '%p %y\n' | sort && find . -type f -exec sha256sum {} + | sort); }
# what changed the system according to the LOG: the commands that are not just queries
mutations() { grep -vE '^(uname|ip|dpkg -s|dpkg --print|rpm -q|docker (version|compose version|image inspect)|podman (version|compose version)|systemctl is-enabled|firewall-cmd --state|ufw status|nft list|iptables -S)( |$)' "$LOG" || true; }
tonatiuh() { "${SH:-sh}" "$PKG/tonatiuh" "$@"; }
