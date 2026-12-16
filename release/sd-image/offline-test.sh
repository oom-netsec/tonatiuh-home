#!/bin/bash
# The cell pi-imagen-sin-red (design 0.5 §1): the built SD image boots with no way out to the internet at all and reaches «Ready».
# What it proves: Raspberry Pi OS's own system from the image (systemd, the first-run unit, the engine and the images already in it,
# install.sh, the services) comes up and finishes the first run with no network beyond the VM itself, and the note on the boot partition
# carries the one-time code; the home page and /api/v1/live answer.
# What it does NOT prove: the Pi's own boot chain (its firmware, its kernel, config.txt and cmdline.txt, the partition growing to the
# card). QEMU cannot boot those, so this boots the image's root file system directly with the pinned Debian arm64 cloud kernel and its
# initrd, and copies that kernel's modules into a throwaway copy of the image. Only the real-card cell on the test Pi covers that part.
# The image itself is never changed: everything happens on a copy, which is deleted.
# Two homes without internet: by default, a LAN with a router whose WAN is dead (QEMU's user network with its gateway, run inside an
# empty network namespace of its own, so nothing beyond the gateway answers); with --no-router, a LAN with no gateway at all (QEMU's
# restricted network: an address and no default route), where the installer falls back to the interface's address and the note says so.
# The no-router case still has DHCP (QEMU hands out an address, no gateway). A LAN with no DHCP at all leaves only a link-local address,
# where install.sh stops and says so: that branch is release/tests/installer/lan_ip_test.sh's, not a cell's (audit 0.5 S6).
# Usage: offline-test.sh <tonatiuh-<version>-raspberrypi-arm64.img.xz> [--no-router]   (with passwordless sudo: fuse2fs as root, as build.sh;
# no block device for either image's file systems, so a desktop that automounts never sees them: fs.sh, 0.5b ruling)
set -euo pipefail
export LC_ALL=C
xzimg=$(readlink -f "${1:?usage: offline-test.sh <image.img.xz>}"); [ -f "$xzimg" ] || { echo "no image: $1" >&2; exit 2; }
router=1; case ${2:-} in '') ;; --no-router) router= ;; *) echo "usage: offline-test.sh <image.img.xz> [--no-router]" >&2; exit 2 ;; esac
cell=pi-imagen-sin-red; [ -n "$router" ] || cell=pi-imagen-sin-red-sin-router
here=$(cd "$(dirname "$0")" && pwd); m=$here/../matrix; cache=$HOME/.cache/tonatiuh-producto
# shellcheck source=SCRIPTDIR/offline-checks.sh
. "$here/offline-checks.sh"
# shellcheck source=SCRIPTDIR/fs.sh
. "$here/fs.sh"
url=$(awk '$1 == "debian13-arm64" { print $2 }' "$m/cells.txt"); deb=$cache/vm/debian13-arm64.${url##*.}
"$m/fetch.sh" debian13-arm64 >&2
T=$(mktemp -d "$cache/tmp/pi-offline.XXXXXX")
ok() { echo "  ✓ $cell: $1"; }
fail() { echo "  ✗ $cell: $1 (diagnostics in $T, kept)"; keep=1; exit 1; }
keep=
clean_up() {
  set +e
  [ ! -f "$T/qemu.pid" ] || kill "$(cat "$T/qemu.pid")" 2>/dev/null
  [ -z "${holder:-}" ] || kill "$holder" 2>/dev/null
  for d in "$T/pi" "$T/deb"; do mountpoint -q "$d" && sudo umount -l "$d"; done
  if [ -z "$keep" ]; then rm -rf "$T"; else rm -f "$T"/*.img "$T"/*.raw "$T"/*.ext4; fi
}
trap clean_up EXIT

# the throwaway copy, and the Debian kernel with its modules
xz -dc "$xzimg" >"$T/pi.img"; truncate -s +2G "$T/pi.img"
qemu-img convert -O raw "$deb" "$T/deb.raw"
read -r d1 dz < <(part "$T/deb.raw" 1) || true; [ -n "${dz:-}" ] || fail "no partition 1 in the Debian image"
p_out "$T/deb.raw" "$d1" "$dz" "$T/deb1.ext4"; rm -f "$T/deb.raw"; fs_up "$T/deb1.ext4" "$T/deb" ro,norecovery
k=$(cd "$T/deb/boot" && ls vmlinuz-* | sort -V | tail -1); kv=${k#vmlinuz-}
# shellcheck disable=SC2024  # root reads them (Debian keeps them 0600); the copies are this user's
sudo cat "$T/deb/boot/$k" >"$T/vmlinuz"
# shellcheck disable=SC2024
sudo cat "$T/deb/boot/initrd.img-$kv" >"$T/initrd"
echo ', +' | sfdisk -q -N 2 "$T/pi.img" >/dev/null   # partition 2 to the end of the copy
read -r p1 _ < <(part "$T/pi.img" 1) || true; read -r p2 z2 < <(part "$T/pi.img" 2) || true
[ -n "${p1:-}" ] && [ -n "${z2:-}" ] || fail "no partitions 1 and 2 in the image"
# partition 2 as a file of its own (fs.sh), grown, written, and copied back into the copy before it boots
p_out "$T/pi.img" "$p2" "$z2" "$T/pi2.ext4"; e2fsck -fy "$T/pi2.ext4" >/dev/null || [ $? -le 1 ]; resize2fs "$T/pi2.ext4" >/dev/null
fs_up "$T/pi2.ext4" "$T/pi"
sudo cp -a "$T/deb/lib/modules/$kv" "$T/pi/lib/modules/"
# a way in for this test only: a one-time key for root and sshd on (as Raspberry Pi Imager's «enable SSH» does)
ssh-keygen -q -t ed25519 -N '' -f "$T/key"
sudo install -d -m 700 "$T/pi/root/.ssh"; sudo install -m 600 "$T/key.pub" "$T/pi/root/.ssh/authorized_keys"
sudo ln -sf /lib/systemd/system/ssh.service "$T/pi/etc/systemd/system/multi-user.target.wants/ssh.service"
# the Pi's clock 30 days behind, as an image built a month earlier and never online (audit 0.5 S7): the RTC below, and fake-hwclock
behind=$(date -u -d '30 days ago' '+%Y-%m-%d %H:%M:%S'); printf '%s\n' "$behind" | sudo tee "$T/pi/etc/fake-hwclock.data" >/dev/null
# and what systemd moves the clock up to at boot (the base's timesync clock file, clock-epoch if any) as old: else the base's date wins
for c in var/lib/systemd/timesync/clock usr/lib/clock-epoch; do [ ! -e "$T/pi/$c" ] || sudo touch -d "$behind UTC" "$T/pi/$c"; done
MTOOLS_SKIP_CHECK=1 mtype -i "$T/pi.img@@$((p1 * 512))" ::/tonatiuh-first-run.txt 2>/dev/null | grep -q 'One-time code' && fail "the image already carries a first-run note"
[ -x "$T/pi/usr/bin/docker" ] || fail "the image has no engine (/usr/bin/docker)"
fs_down "$T/pi" && fs_down "$T/deb" || fail "could not let go of the images' file systems"
p_in "$T/pi2.ext4" "$T/pi.img" "$p2"; rm -f "$T/pi2.ext4" "$T/deb1.ext4"
ok "a copy of the image with the Debian arm64 kernel $kv and its modules (test only), no way out"

# boot it. With a router: QEMU's gateway and DHCP, the VM inside an empty network namespace (rootless), so the gateway answers and
# nothing beyond it does. Without: restrict=on, an address and no gateway. Either way, only its forwarded ports reach it.
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
PSSH=$(free_port) PWEB=$(free_port); N=(); net=user,id=n0,restrict=on
if [ -n "$router" ]; then
  unshare -rn sleep infinity & holder=$!; sleep 1
  N=(nsenter -t "$holder" -U -n --preserve-credentials); "${N[@]}" ip link set lo up || fail "no network namespace of its own for the VM"
  net=user,id=n0
fi
"${N[@]}" qemu-system-aarch64 -machine virt -cpu max -m 3072 -smp 4 -display none -daemonize -pidfile "$T/qemu.pid" -serial "file:$T/console.log" \
  -rtc base="$(date -u -d '30 days ago' '+%Y-%m-%dT%H:%M:%S')" -kernel "$T/vmlinuz" -initrd "$T/initrd" -append "root=/dev/vda2 rootfstype=ext4 rootwait rw console=ttyAMA0" \
  -drive "file=$T/pi.img,if=virtio,format=raw" \
  -netdev "$net,hostfwd=tcp:127.0.0.1:$PSSH-:22,hostfwd=tcp:127.0.0.1:$PWEB-:443" -device virtio-net-pci,netdev=n0
# -F /dev/null: inside the namespace the system's ssh_config files belong to nobody, and ssh refuses them
S=("${N[@]}" ssh -q -F /dev/null -i "$T/key" -p "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10 -o BatchMode=yes root@127.0.0.1)
wait_for() { local until_s=$((SECONDS + $1)); shift; until "$@" >/dev/null 2>&1; do [ $SECONDS -lt $until_s ] || return 1; sleep 15; done; }
wait_for 2400 "${S[@]}" true || fail "the image did not boot to SSH (console.log)"
ok "booted: $("${S[@]}" 'cat /etc/os-release | sed -n "s/^PRETTY_NAME=//p"; uname -r' | tr '\n' ' ')"
"${S[@]}" 'curl -s --max-time 10 -o /dev/null https://deb.debian.org/ && echo REACHED' | grep -q REACHED && fail "the VM reached the internet"
ok "no way out: the internet does not answer"
floor=unknown; floor_old "$T/console.log"; case $? in 0) ;; 2) fail "could not read the dates systemd moved the Pi's clock up to at boot (console.log)" ;;
  *) fail "systemd moved the Pi's clock up to $(date -u -d "@$floor" '+%Y-%m-%d %H:%M UTC') at boot (its built-in epoch or a clock file), less than 25 days back: with this base the clock-behind check cannot mean anything" ;; esac
lag=unknown; clock_behind || fail "the Pi's clock is not behind, or could not be read ($lag s): the certificate check below would prove nothing"
ok "the Pi's clock $((lag / 86400)) days behind the host's (no time server)"
if [ -n "$router" ]; then   # the router is there and answers on the LAN: the default route goes through it, its MAC is known
  "${S[@]}" 'gw=$(ip -4 route show default | sed -n "s/^default via \([0-9.]*\).*/\1/p" | head -1); [ -n "$gw" ] &&
    { ping -c1 -W2 "$gw" >/dev/null 2>&1; ip neigh show "$gw" | grep -q lladdr; }' || fail "no router answering on the LAN (a default route through it)"
  ok "a router on the LAN (default route through it, it answers ARP), its WAN dead"
else
  "${S[@]}" '[ -z "$(ip -4 route show default)" ] && ip -4 -o addr show scope global | grep -q inet' || fail "the no-router case has a default route or no address"
  ok "an address and no router (no default route)"
fi
note() { "${S[@]}" 'cat /boot/firmware/tonatiuh-first-run.txt' 2>/dev/null; }
# the note read once, then searched (with pipefail, «note | grep -q» can fail on a match: ssh gets SIGPIPE when grep stops early)
ready() { local n; n=$(note) && grep -q 'One-time code / Código de un uso: *[A-Za-z0-9]\{8\}' <<<"$n"; }
# done, or the unit has failed five times (it retries every 30 s for ever: no point waiting the whole time)
done_or_failing() { local n; ready || { n=$(restarts) && [ "$n" -ge 5 ]; }; }
if ! wait_for 5400 done_or_failing || ! ready; then
  "${S[@]}" 'systemctl stop tonatiuh-first-run; echo "== network"; ip -4 addr; ip route; ip -6 route; systemctl is-active NetworkManager systemd-networkd
    nmcli -t -f DEVICE,TYPE,STATE,CONNECTION dev 2>/dev/null; journalctl -u NetworkManager --no-pager 2>/dev/null | tail -20
    journalctl -u tonatiuh-first-run --no-pager | tail -40; echo "== first-run.sh by hand"
    sh -x /usr/local/lib/tonatiuh/first-run.sh 2>&1 | tail -80; docker ps -a; docker image ls' >"$T/inside.log" 2>&1
  fail "no «Ready» note with a code after $(restarts) failed first runs: $(note | head -3 | tr '\n' ' ')"
fi
first_run_once || fail "the first run failed $(restarts || echo '(unknown: ssh failed)') times before it finished: offline it has to finish the first time"
ok "first run done offline: the note on the boot partition has the one-time code"
n=$(note); grep -q "The Pi's clock has not been set" <<<"$n" || fail "the note does not say the clock was never set"
"${S[@]}" 'cat /opt/tonatiuh/edge/pki/authorities/local/root.crt' >"$T/root.crt" 2>/dev/null && grep -q 'BEGIN CERTIFICATE' "$T/root.crt" || fail "could not read the edge's root certificate"
[ "$("${N[@]}" curl -s --max-time 20 --cacert "$T/root.crt" --resolve "tonatiuh.local:$PWEB:127.0.0.1" -o /dev/null -w '%{http_code}' "https://tonatiuh.local:$PWEB/")" = 200 ] ||
  fail "the edge's certificate does not check against its root with the host's time (its clock is behind)"
ok "the edge's certificate checks against its root with the host's time, no -k, though the Pi is behind; the note says how to set the clock"
if [ -z "$router" ]; then n=$(note); addr=$("${S[@]}" 'ip -4 -o addr show scope global | grep -v docker | sed -n "s|.* inet \([0-9.]*\)/.*|\1|p" | head -1')
  [ -n "$addr" ] && grep -q 'No router (default route)' <<<"$n" && grep -qF "https://$addr" <<<"$n" || fail "the note does not give the address ($addr) or say there is no router: $(tr '\n' ' ' <<<"$n")"
  ok "and, with no router, the note gives the Pi's address and says so"; fi
web() { "${N[@]}" curl -sk --max-time 20 --resolve "tonatiuh.local:$PWEB:127.0.0.1" "https://tonatiuh.local:$PWEB$1" "${@:2}"; }
[ "$(web / -o /dev/null -w '%{http_code}')" = 200 ] && web /api/v1/live -o /dev/null -f || fail "the home page or /api/v1/live do not answer"
downloaded_nothing || fail "the first run tried to download packages, or its journal could not be read ($(downloads || echo 'ssh failed') lines)"
ok "home page 200 and /api/v1/live 200; the first run downloaded nothing ($("${S[@]}" 'docker version --format "docker {{.Server.Version}}"'))"
echo "  ✓ $cell: green (the Pi's own boot chain is the real-card cell's)"
