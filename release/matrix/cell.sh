#!/bin/bash
# One cell of the matrix: a disposable VM of that distro (QEMU, isolated network: no home LAN; internet only through proxy.py),
# with the simulated LAN inside (simulated-lan.sh). Smoke test: install, home page, claim with the code, «On your network» with the
# simulated devices, reboot and have everything come back, uninstall leaving nothing. Stops at the first failure and leaves the diagnostics.
# With FROM=<older package>: install that one with data and an agent v1, update to this one, and check both survived (from-03.sh).
# Usage: cell.sh <cell> <tonatiuh-<version>.tar.gz>     (the base image comes from fetch.sh)
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
name=${1:?usage: cell.sh <cell> <package.tar.gz>}; package=$(readlink -f "${2:?usage: cell.sh <cell> <package.tar.gz>}")
# the seal's own cells (audit 0.4, R9): «update:<cell>» updates from 0.3.1 and «update04:<cell>» from 0.4.0 (FROM, below), «camera:<cell>»
# proves video end to end
mode=; cell=$name; case $name in update:* | update04:* | getupdate04:* | getupdate02:* | camera:* | get:*) mode=${name%%:*} cell=${name#*:} ;; esac
# FROM=<older package> (the update cell of a plain cell only, design §A.4): that version is installed first, with data and an agent v1, and updated to this one
from=${FROM:-}
# the seal's update cells update from the pinned package only: FROM would skip the pin check (audit 0.5 T12)
case $mode in update | update04 | getupdate04 | getupdate02) [ -z "$from" ] || { echo "$mode cell: FROM is not taken here: its package is the pinned one (TONATIUH_FROM / TONATIUH_FROM_04 / TONATIUH_FROM_02, checked against from-0.3.1.sha256 / from-0.4.0.sha256 / from-0.2.0.sha256)" >&2; exit 2; } ;; esac
# verification 0.5b XT1: «getupdate02:<cell>» installs 0.2.0 (built from v0.2.0 at 2e97b0f, a fixture never published), goes through the
# pinned 0.3.1 and 0.4.0 as a user did, then updates through get.sh: all three packages checked against their pins before any VM
if [ "$mode" = getupdate02 ]; then
  from02=${TONATIUH_FROM_02:-$here/../output/publish-0.2.0/tonatiuh-0.2.0.tar.gz}
  [ -r "$from02" ] && [ "$(sha256sum "$from02" | cut -d' ' -f1)" = "$(cut -d' ' -f1 "$here/from-0.2.0.sha256")" ] ||
    { echo "$mode cell: $from02 is missing or does not match the pinned sum in from-0.2.0.sha256 (set TONATIUH_FROM_02)" >&2; exit 2; }
fi
if { [ "$mode" = update ] || [ "$mode" = getupdate02 ]; } && [ -z "$from" ]; then   # the sealed 0.3.1 package, kept by the maintainer outside the repo, checked against its pin
  from=${TONATIUH_FROM:-$here/../output/publicar-0.3.1/tonatiuh-0.3.1.tar.gz}
  [ -r "$from" ] && [ "$(sha256sum "$from" | cut -d' ' -f1)" = "$(cut -d' ' -f1 "$here/from-0.3.1.sha256")" ] ||
    { echo "update cell: $from is missing or does not match the pinned sum in from-0.3.1.sha256 (set TONATIUH_FROM)" >&2; exit 2; }
fi
[ "$mode" != getupdate02 ] || { from03=$(readlink -f "$from") from02=$(readlink -f "$from02") from=; }
if { [ "$mode" = update04 ] || [ "$mode" = getupdate04 ] || [ "$mode" = getupdate02 ]; } && [ -z "$from" ]; then   # the published 0.4.0 package (design 0.5 §4), the same way
  tv=$(tar -xzOf "$package" --wildcards '*/version.txt' 2>/dev/null | sed -n 's/^version=//p')   # audit 0.5 G3: an update to itself proves nothing
  [[ $tv =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || [ -z "$tv" ] ||   # verification 0.5 VG4: only x.y.z is rehearsed (release.sh, assemble.sh)
    { echo "$mode cell: the package under test ($package) is $tv: pre-releases are not sealed, only x.y.z versions" >&2; exit 2; }
  [[ $tv =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] && [ "$(printf '0.4.999999\n%s\n' "$tv" | sort -V | tail -1)" = "$tv" ] ||
    { echo "$mode cell: the package under test ($package, version ${tv:-unknown}) is not newer than 0.4" >&2; exit 2; }
  from=${TONATIUH_FROM_04:-$here/../output/publish-0.4.0/tonatiuh-0.4.0.tar.gz}
  [ -r "$from" ] && [ "$(sha256sum "$from" | cut -d' ' -f1)" = "$(cut -d' ' -f1 "$here/from-0.4.0.sha256")" ] ||
    { echo "$mode cell: $from is missing or does not match the pinned sum in from-0.4.0.sha256 (set TONATIUH_FROM_04)" >&2; exit 2; }
fi
[ -z "$from" ] || [ -r "$from" ] || { echo "FROM: cannot read $from" >&2; exit 2; }; [ -z "$from" ] || from=$(readlink -f "$from")
vm=$HOME/.cache/tonatiuh-producto/vm
url=$(awk -v c="$cell" '$1 == c { print $2 }' "$here/cells.txt")
[ -n "$url" ] || { echo "unknown cell: $cell" >&2; exit 2; }
base=$vm/$cell.${url##*.}
"$here/fetch.sh" "$cell" >&2 || exit 2   # the cached image, checked again against its pin (fetched if missing)
arch=${cell##*-}
T=$vm/corrida/$name; rm -rf "$T"; mkdir -p "$T"
v=$(tar -xzOf "$package" --wildcards '*/version.txt' | sed -n 's/^version=//p')
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
PSSH=$(free_port) PWEB=$(free_port) PPROXY=$(free_port)
step=0
# ok <step> <evidence>: the step goes into pasos.tsv with its evidence; without evidence it is not green (matrix.sh checks it)
ok() { step=$((step + 1)); printf '%s\t%s\t%s\n' "$step" "$1" "${2:-}" >>"$T/pasos.tsv"; echo "  ✓ $cell $step. $1: ${2:-}"; }
fail() { echo "  ✗ $cell: $1 (diagnostics in $T)"; diagnose; exit 1; }

KEEP=${KEEP:-${MANTENER:-}}   # MANTENER: the old name, still accepted
python3 -I "$here/proxy.py" "$PPROXY" </dev/null >/dev/null 2>"$T/proxy.log" & proxy=$!   # output not inherited: with KEEP=1 the caller's pipe would never close
# KEEP=1: if the cell fails, the VM and its proxy stay up to look inside (it says how to get in)
finish() {
  if [ "$KEEP" = 1 ] && [ "${passed:-}" != 1 ]; then echo "  VM still running: ssh -i $T/llave -p $PSSH root@127.0.0.1 (shut down: kill $(cat "$T/qemu.pid") $proxy)"; return; fi
  [ -f "$T/qemu.pid" ] && kill "$(cat "$T/qemu.pid")" 2>/dev/null; kill "$proxy" 2>/dev/null; rm -f "$T/disco.qcow2"
}
trap finish EXIT

# the VM: an overlay disk on the base image, a one-time key and cloud-init on an ISO
ssh-keygen -q -t ed25519 -N '' -f "$T/llave"
b64() { base64 -w0 "$1"; }
cat >"$T/user-data" <<EOF
#cloud-config
disable_root: false
ssh_pwauth: false
users:
  - name: root
    ssh_authorized_keys: ["$(cat "$T/llave.pub")"]
# root with a random password nobody uses (ssh_pwauth: false): without PAM (Alpine), OpenSSH does not let a locked account in, even with a key
chpasswd: {expire: false, users: [{name: root, password: "$(head -c 24 /dev/urandom | base64 | tr -d '/+=')", type: text}]}
write_files:
  - {path: /opt/simulados/modem.py, encoding: b64, content: $(b64 "$here/../tests/modem.py")}
  - {path: /opt/simulados/tplink.py, encoding: b64, content: $(b64 "$here/../tests/tplink.py")}
  - {path: /opt/simulados/release-server.py, encoding: b64, content: $(b64 "$here/release-server.py")}
  - {path: /usr/local/sbin/simulated-lan.sh, permissions: '0755', encoding: b64, content: $(b64 "$here/simulated-lan.sh")}
bootcmd:
  - [sh, -c, "[ -x /usr/local/sbin/simulated-lan.sh ] && /usr/local/sbin/simulated-lan.sh || true"]
  - [sh, -c, "{ echo '== cell boot'; ip -4 addr; } >/dev/ttyS0 2>&1 || true"]
  # without NTP on the isolated network, systemd-time-wait-sync (Arch) never finishes and holds back multi-user.target and sshd
  # no «mask»: it reloads systemd in the middle of boot and freezes Debian and Ubuntu; bootcmd runs on every boot, also after a reboot
  - [sh, -c, "command -v systemctl >/dev/null && systemctl --no-block stop systemd-time-wait-sync.service || true"]
  # without DNS on the isolated network some images do not create resolv.conf, and without it Podman's DNS (aardvark-dns) does not start
  - [sh, -c, "[ -e /etc/resolv.conf ] || echo 'nameserver 10.0.2.3' >/etc/resolv.conf"]
  # openSUSE aarch64: the CDN (cdn.opensuse.org) gave 500 on the oss metadata in several runs in a row; the harness (not the product)
  # fetches it straight from openSUSE's official server, without the CDN
  - [sh, -c, "[ \"\$(uname -m)\" = aarch64 ] && [ -d /etc/zypp/repos.d ] && sed -i 's|//download.opensuse.org/|//downloadcontent.opensuse.org/|' /etc/zypp/repos.d/*.repo || true"]
runcmd:
  - [sh, /usr/local/sbin/simulated-lan.sh]
  - [sh, -c, "{ echo '== cell diagnostics'; ip -4 addr; ss -ltn; ls -la /root/.ssh; } >/dev/ttyS0 2>&1 || true"]
EOF
printf 'instance-id: %s\nlocal-hostname: tonatiuh-prueba\n' "$cell-$$" >"$T/meta-data"
genisoimage -quiet -output "$T/semilla.iso" -volid cidata -joliet -rock "$T/user-data" "$T/meta-data"
format=$(qemu-img info --output=json "$base" | jq -r .format)
qemu-img create -q -f qcow2 -F "$format" -b "$base" "$T/disco.qcow2" 20G
netdev="user,id=n0,restrict=on,hostfwd=tcp:127.0.0.1:$PSSH-:22,hostfwd=tcp:127.0.0.1:$PWEB-:443,guestfwd=tcp:10.0.2.100:3128-cmd:nc 127.0.0.1 $PPROXY"
case $arch in
  amd64) qemu=(qemu-system-x86_64 -enable-kvm -cpu host) ;;
  arm64) qemu=(qemu-system-aarch64 -machine virt -cpu max -bios "${AAVMF:-/usr/share/edk2/aarch64/QEMU_EFI.fd}") ;;
esac
"${qemu[@]}" -m 2048 -smp 2 -display none -daemonize -pidfile "$T/qemu.pid" -serial "file:$T/consola.log" \
  -drive "file=$T/disco.qcow2,if=virtio" -drive "file=$T/semilla.iso,if=virtio,format=raw,readonly=on" \
  -netdev "$netdev" -device virtio-net-pci,netdev=n0 || fail "QEMU did not start"

S=(ssh -q -i "$T/llave" -p "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10 -o BatchMode=yes root@127.0.0.1)
wait_for() { # seconds command…: until the command succeeds
  local until_s=$((SECONDS + $1)); shift
  until "$@" >/dev/null 2>&1; do [ $SECONDS -lt $until_s ] || return 1; sleep 5; done
}
proxy_env="http_proxy=http://10.0.2.100:3128 https_proxy=http://10.0.2.100:3128 HTTP_PROXY=http://10.0.2.100:3128 HTTPS_PROXY=http://10.0.2.100:3128"
web() { curl -sk --max-time 20 --resolve "tonatiuh.local:$PWEB:127.0.0.1" -H "Host: tonatiuh.local" -b "$T/galleta" -c "$T/galleta" "$@"; }
api() { web -H 'Content-Type: application/json' "https://tonatiuh.local:$PWEB/api/v1$1" "${@:2}"; }
healthy() { [ "$(web -o /dev/null -w '%{http_code}' "https://tonatiuh.local:$PWEB/")" = 200 ] && api /live -o /dev/null -f; }
diagnose() {
  "${S[@]}" 'tonatiuh status; tonatiuh logs 2>&1 | tail -150; ip -4 route; cat /var/log/simulado-*.log
    ls -laZ /opt/tonatiuh /opt/tonatiuh/data; getenforce; grep denied /var/log/audit/audit.log 2>/dev/null | tail -20
    ip neigh; cat /proc/net/arp
    systemctl status sshd ssh 2>/dev/null | head -20; journalctl -u tonatiuh.service --no-pager 2>/dev/null | tail -60' >"$T/dentro.log" 2>&1 || true
}

wait_for 900 "${S[@]}" true || fail "the VM did not answer over SSH"
"${S[@]}" 'cloud-init status --wait' >/dev/null 2>&1
wait_for 120 "${S[@]}" 'ip -4 route show default | grep -q simlan' || fail "no simulated LAN"
ok "VM up, isolated, with the simulated LAN" "kernel $("${S[@]}" 'uname -r'); default route through simlan"

scp -q -i "$T/llave" -P "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$package" root@127.0.0.1:/root/ || fail "the package was not copied"
"${S[@]}" "cd /root && tar xzf ${package##*/}" || fail "the package was not unpacked"
pol0=$("${S[@]}" '{ command -v iptables >/dev/null && iptables -S FORWARD 2>/dev/null | sed -n "s/^-P FORWARD //p"; } || { nft list chain ip filter FORWARD 2>/dev/null | grep -q "policy drop" && echo DROP || echo ACCEPT; }')   # the FORWARD policy before the engine
[ -n "$pol0" ] || fail "could not read the FORWARD policy before installing (SSH failed)"
# a fake Release of this package on the simulated LAN, signed with a one-time key, and /root/get.sh made for it (design 0.5 §2)
fake_release() {
  ssh-keygen -q -t ed25519 -N '' -C cell -f "$T/release-key"
  rd=$T/release/download/v$v; mkdir -p "$rd" "$T/release/latest"; ln -s "../download/v$v" "$T/release/latest/download"
  cp "$package" "$rd/"; (cd "$rd" && sha256sum "${package##*/}" >SHA256SUMS)
  for f in "$rd/${package##*/}" "$rd/SHA256SUMS"; do ssh-keygen -q -Y sign -f "$T/release-key" -n tonatiuh-release "$f"; done
  "$here/../tools/get-for.sh" "$here/../get.sh" "$T/release-key.pub" http://10.66.0.30 >"$T/get.sh" || fail "could not make get.sh for the fake Release"
  tar -C "$T" -cf - release get.sh | "${S[@]}" 'tar -C /opt/simulados -xf - && mv /opt/simulados/get.sh /root/get.sh && sh /usr/local/sbin/simulated-lan.sh' ||
    fail "could not put the fake Release on the simulated LAN"
}
if [ "$mode" = getupdate02 ]; then
# shellcheck source=from-02.sh
source "$here/from-02.sh"
elif [ "$mode" = update04 ] || [ "$mode" = getupdate04 ]; then
# shellcheck source=from-04.sh
source "$here/from-04.sh"
elif [ -n "$from" ]; then
# shellcheck source=from-03.sh
source "$here/from-03.sh"
else
install() { "${S[@]}" "cd /root && env $proxy_env sh $v/install.sh --yes --install-engine --firewall yes" >>"$T/instalar.log" 2>&1; }
if [ "$mode" = get ]; then   # design 0.5 §2: with get.sh, from a fake Release on the simulated LAN signed with a one-time key
  fake_release
  # Alpine: curl first, as a user must on a real (https) Release, where get.sh refuses BusyBox's wget; that wget would also ignore
  # no_proxy and ask the laptop's proxy for the fake Release (verification 0.5c)
  "${S[@]}" "command -v curl >/dev/null || ! command -v apk >/dev/null || env $proxy_env apk add -q curl" >>"$T/instalar.log" 2>&1 ||
    fail "could not install curl before get.sh"
  install() { "${S[@]}" "cd /root && env $proxy_env no_proxy=10.66.0.30 NO_PROXY=10.66.0.30 sh get.sh --yes --install-engine --firewall yes" >>"$T/instalar.log" 2>&1; }
fi
install; e=$? kernel=
# Arch: if its -Syu brought a new kernel, the installer stops with 3 and asks to reboot and repeat the same command; that is what a user does
if [ $e = 3 ] && grep -qE 'Arch actualizó el kernel|Arch updated the kernel' "$T/instalar.log"; then
  b1=$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id'); "${S[@]}" 'reboot' >/dev/null 2>&1; sleep 20
  wait_for 900 "${S[@]}" true || fail "did not come back from the reboot the new kernel asked for"
  [ "$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id')" != "$b1" ] || fail "did not reboot for the new kernel (same boot_id)"
  install; e=$? kernel="; new kernel: rebooted halfway and repeated the command ($("${S[@]}" 'uname -r'))"
fi
[ $e = 0 ] || fail "install failed: $(tail -3 "$T/instalar.log" | tr '\n' ' ')"
grep -qE '^(Listo|Ready): https://' "$T/instalar.log" || fail "install did not say «Listo» or «Ready»"
# the get: cell's Release is signed with its one-time key: install.sh has to say that is not the release key (design 0.5 §2)
[ "$mode" != get ] || grep -q 'is not the release key' "$T/instalar.log" || fail "install.sh checked with get.sh's key without warning it is not the release key"
engine=$("${S[@]}" '. /opt/tonatiuh/tonatiuh.env; [ "${TONATIUH_ENGINE:-$TONATIUH_MOTOR}" = docker ] && docker version --format "docker {{.Server.Version}}" || podman version --format "podman {{.Client.Version}}"' 2>/dev/null)
[ -n "$engine" ] || fail "cannot tell which engine it ended up with"
ok "installed" "$engine; install said «Ready»$kernel"

wait_for 300 healthy || fail "the home page or /live do not answer"
ok "home page and API" "home page 200 and /api/v1/live 200"

code=$("${S[@]}" 'tonatiuh status' | sed -n 's/.*\(primer arranque\|first start\): \([A-Za-z0-9]\{8\}\).*/\2/p')
[ -n "$code" ] || fail "tonatiuh status gave no one-time code"
token=$(api /first-run/claim -d "{\"code\":\"$code\"}" | jq -r .token)
[ -n "$token" ] && [ "$token" != null ] || fail "claiming with the code gave no token"
password=$(head -c 18 /dev/urandom | base64 | tr -d '/+=') pin=$(shuf -i 100000-999999 -n 1)
r=$(api /first-run/finish -o /dev/null -w '%{http_code}' -d "{\"token\":\"$token\",\"language\":\"es\",\"admin\":{\"user\":\"jefe\",\"password\":\"$password\"},\"pin\":\"$pin\",\"speed\":false}")
[ "$r" = 204 ] || fail "finishing the first run gave $r"
[ "$(api /session -o /dev/null -w '%{http_code}' -d "{\"user\":\"jefe\",\"password\":\"$password\"}")" = 200 ] || fail "could not log in with the new account"
ok "first run" "code claimed, finish 204, session 200"
fi

if [ "$mode" = camera ]; then
# shellcheck source=camera.sh
source "$here/camera.sh"   # video end to end, in place of «On your network» (the plain cell proves that one)
else
seen() { api /network/observed | jq -r '.. | .ip? // empty' 2>/dev/null | grep -c '^10\.66\.0\.\(10\|11\|254\)$'; }
until_s=$((SECONDS + 300))
until [ "$(seen)" -ge 2 ]; do
  [ $SECONDS -lt $until_s ] || { api /network/observed >"$T/observados.json"; fail "«On your network» does not show the simulated devices"; }
  sleep 10
done
ok "«On your network»" "$(seen) of 3 simulated devices"
fi

boot1=$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id')
"${S[@]}" 'reboot' >/dev/null 2>&1; sleep 20
wait_for 900 "${S[@]}" true || fail "did not come back from the reboot"
boot2=$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id')
[ -n "$boot2" ] && [ "$boot1" != "$boot2" ] || fail "the VM did not really reboot (same boot_id)"
wait_for 600 healthy || fail "after the reboot, the home page or /live do not answer"
"${S[@]}" 'tonatiuh status' >"$T/estado-reinicio.txt" 2>&1 || fail "after the reboot tonatiuh status failed: $(tail -2 "$T/estado-reinicio.txt" | tr '\n' ' ')"
grep -q . "$T/estado-reinicio.txt" || fail "after the reboot tonatiuh status said nothing"
grep -Eq 'unhealthy|Exited|Restarting' "$T/estado-reinicio.txt" && fail "after the reboot some services are unwell: $(grep -E 'unhealthy|Exited|Restarting' "$T/estado-reinicio.txt" | head -3)"
# the data survives: the same account logs in and the first-run wizard no longer exists
[ "$(api /session -o /dev/null -w '%{http_code}' -d "{\"user\":\"jefe\",\"password\":\"$password\"}")" = 200 ] || fail "after the reboot the account created does not log in"
api /first-run -w '\n%{http_code}\n' >"$T/primer-tras-reinicio.txt"
[ "$(head -1 "$T/primer-tras-reinicio.txt" | jq -r .pending 2>/dev/null)" = false ] ||
  fail "after the reboot /first-run says: $(tr '\n' ' ' <"$T/primer-tras-reinicio.txt")"
ok "reboot" "boot_id ${boot1:0:8} → ${boot2:0:8}; the account logs in; wizard closed"

# what Tonatiuh recorded it touched (files, folders, engine state and packages asked for): that, and only that, has to go
"${S[@]}" 'sed -n "s/^  {\"type\": \"\([a-z]*\)\", \"value\": \"\([^\"]*\)\"},$/\1 \2/p" /opt/tonatiuh/install.json' >"$T/manifiesto.txt"
[ -s "$T/manifiesto.txt" ] || fail "could not read the manifest before uninstalling"
"${S[@]}" "echo 'borrar datos' >/root/respuesta && TONATIUH_TTY=/root/respuesta tonatiuh uninstall --yes --delete-data" >"$T/desinstalar.log" 2>&1 ||
  fail "uninstall failed: $(tail -3 "$T/desinstalar.log" | tr '\n' ' ')"
# manifest types: the English ones (0.4) and the Spanish ones of older installers
leftover=$("${S[@]}" 'while read -r kind value; do
    case $kind in
      file | archivo | dir | state | estado) [ ! -e "$value" ] || echo "$value" ;;
      group | grupo) ! grep -q "^$value:" /etc/group || echo "group $value" ;;
      package | paquete | dependency | arrastre) g=${value%%:*} p=${value#*:}   # on a fresh VM, nothing else needs the dependencies
        case $g in
          apt) dpkg-query -W -f "\${Status}" "$p" 2>/dev/null | grep -q "ok installed" && echo "package $p" ;;
          dnf | zypper) rpm -q "$p" >/dev/null 2>&1 && echo "package $p" ;;
          pacman) pacman -Q "$p" >/dev/null 2>&1 && echo "package $p" ;;
          apk) apk info -e "$p" >/dev/null 2>&1 && echo "package $p" ;;
        esac ;;
    esac
  done; true' <"$T/manifiesto.txt") || fail "could not check what was left: SSH failed"
[ -z "$leftover" ] || fail "uninstall left: $(head -5 <<<"$leftover" | tr '\n' ' ')"
# if a Docker that Tonatiuh put there is gone, then without a reboot neither docker0 nor anything of dockerd is left (on a new VM,
# DOCKER-USER is not the user's either) and the FORWARD policy is back to what it was before installing
docker_net=0
if grep -qE '^(package|paquete) [a-z]*:(docker\.io|docker-ce|docker|moby-engine)$' "$T/manifiesto.txt"; then
  docker_net=$("${S[@]}" '{ ip link show docker0 2>/dev/null | head -1
    for i in iptables ip6tables; do command -v $i >/dev/null || continue; for t in filter nat raw mangle; do $i -t $t -S 2>/dev/null | grep -iE "docker"; done; done
    command -v nft >/dev/null && nft list ruleset 2>/dev/null | grep -iE "docker"; } | wc -l') || fail "could not check what was left: SSH failed"
  [ "$docker_net" = 0 ] || fail "uninstall left $docker_net lines of Docker's network (docker0 or rules) without a reboot"
  pol1=$("${S[@]}" '{ command -v iptables >/dev/null && iptables -S FORWARD 2>/dev/null | sed -n "s/^-P FORWARD //p"; } || { nft list chain ip filter FORWARD 2>/dev/null | grep -q "policy drop" && echo DROP || echo ACCEPT; }')
  [ -n "$pol1" ] && [ "$pol1" = "$pol0" ] || fail "the FORWARD policy was left at ${pol1:-(unreadable)} (before installing: $pol0)"
  docker_net="; docker0 and Docker rules: none; FORWARD at $pol1, as before"
fi
remaining=$("${S[@]}" 'for m in docker podman; do command -v $m >/dev/null || continue; for o in "ps -a" images "volume ls" "network ls"; do $m $o -q --filter label=project=tonatiuh-product 2>/dev/null; $m $o -q --filter label=proyecto=tonatiuh-producto 2>/dev/null; done; done; true') || fail "could not check what was left: SSH failed"
[ -z "$remaining" ] || fail "containers, images, volumes or networks were left: $remaining"
ok "uninstalled" "$(wc -l <"$T/manifiesto.txt") manifest items, none left; nothing with the label in the engine${docker_net#0}"
passed=1; echo "  ✓ $cell: green"
