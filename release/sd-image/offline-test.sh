#!/bin/bash
# The cell pi-imagen-sin-red (design 0.5 §1): the built SD image boots with no way out to the internet at all and reaches «Ready».
# What it proves: Raspberry Pi OS's own system from the image (systemd, the first-run unit, the engine and the images already in it,
# install.sh, the services) comes up and finishes the first run with no network beyond the VM itself, and the note on the boot partition
# carries the one-time code; the home page and /api/v1/live answer.
# What it does NOT prove: the Pi's own boot chain (its firmware, its kernel, config.txt and cmdline.txt, the partition growing to the
# card). QEMU cannot boot those, so this boots the image's root file system directly with the pinned Debian arm64 cloud kernel and its
# initrd, and copies that kernel's modules into a throwaway copy of the image. Only the real-card cell on the test Pi covers that part.
# The image itself is never changed: everything happens on a copy, which is deleted.
# Usage: offline-test.sh <tonatiuh-<version>-raspberrypi-arm64.img.xz>   (with passwordless sudo: loop and mount, as build.sh)
set -euo pipefail
export LC_ALL=C
xzimg=$(readlink -f "${1:?usage: offline-test.sh <image.img.xz>}"); [ -f "$xzimg" ] || { echo "no image: $1" >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd); m=$here/../matrix; cache=$HOME/.cache/tonatiuh-producto
cell=debian13-arm64; url=$(awk -v c="$cell" '$1 == c { print $2 }' "$m/cells.txt"); deb=$cache/vm/$cell.${url##*.}
"$m/fetch.sh" "$cell" >&2
T=$(mktemp -d "$cache/tmp/pi-offline.XXXXXX"); loops=(); mnts=()
ok() { echo "  ✓ pi-imagen-sin-red: $1"; }
fail() { echo "  ✗ pi-imagen-sin-red: $1 (diagnostics in $T, kept)"; keep=1; exit 1; }
keep=
clean_up() {
  set +e
  [ ! -f "$T/qemu.pid" ] || kill "$(cat "$T/qemu.pid")" 2>/dev/null
  for ((i = ${#mnts[@]} - 1; i >= 0; i--)); do mountpoint -q "${mnts[$i]}" && sudo umount -l "${mnts[$i]}"; done
  for l in "${loops[@]}"; do [[ $l =~ ^/dev/loop[0-9]+$ ]] && sudo losetup -d "$l" 2>/dev/null; done
  if [ -z "$keep" ]; then rm -rf "$T"; else rm -f "$T"/*.img "$T"/*.raw; fi
}
trap clean_up EXIT
attach() { # <file>: a loop for it, checked to be its own
  local l; l=$(sudo losetup -fP --show "$1"); loops+=("$l")
  [ "$(sudo losetup -nO BACK-FILE "$l" | sed 's/ (deleted)$//')" = "$(readlink -f "$1")" ] || { echo "loop $l is not $1's" >&2; exit 1; }
  echo "$l"
}
mnt() { mkdir -p "$2"; sudo mount "${@:3}" "$1" "$2"; mnts+=("$2"); }

# the throwaway copy, and the Debian kernel with its modules
xz -dc "$xzimg" >"$T/pi.img"; truncate -s +2G "$T/pi.img"
qemu-img convert -O raw "$deb" "$T/deb.raw"
d=$(attach "$T/deb.raw"); mnt "${d}p1" "$T/deb" -o ro
k=$(cd "$T/deb/boot" && ls vmlinuz-* | sort -V | tail -1); kv=${k#vmlinuz-}
# shellcheck disable=SC2024  # root reads them (Debian keeps them 0600); the copies are this user's
sudo cat "$T/deb/boot/$k" >"$T/vmlinuz"
# shellcheck disable=SC2024
sudo cat "$T/deb/boot/initrd.img-$kv" >"$T/initrd"
p=$(attach "$T/pi.img"); sudo parted -s "$p" resizepart 2 100%; sudo e2fsck -fy "${p}p2" >/dev/null || [ $? -le 1 ]; sudo resize2fs "${p}p2" >/dev/null
mnt "${p}p2" "$T/pi"; mnt "${p}p1" "$T/pi/boot/firmware"
sudo cp -a "$T/deb/lib/modules/$kv" "$T/pi/lib/modules/"
# a way in for this test only: a one-time key for root and sshd on (as Raspberry Pi Imager's «enable SSH» does)
ssh-keygen -q -t ed25519 -N '' -f "$T/key"
sudo install -d -m 700 "$T/pi/root/.ssh"; sudo install -m 600 "$T/key.pub" "$T/pi/root/.ssh/authorized_keys"
sudo ln -sf /lib/systemd/system/ssh.service "$T/pi/etc/systemd/system/multi-user.target.wants/ssh.service"
grep -q 'One-time code' "$T/pi/boot/firmware/tonatiuh-first-run.txt" 2>/dev/null && fail "the image already carries a first-run note"
[ -x "$T/pi/usr/bin/docker" ] || fail "the image has no engine (/usr/bin/docker)"
for ((i = ${#mnts[@]} - 1; i >= 0; i--)); do sudo umount "${mnts[$i]}"; done; mnts=()
for l in "${loops[@]}"; do sudo losetup -d "$l"; done; loops=(); rm -f "$T/deb.raw"
ok "a copy of the image with the Debian arm64 kernel $kv and its modules (test only), no way out"

# boot it: restrict=on, so the VM reaches nothing but its own forwarded ports
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
PSSH=$(free_port) PWEB=$(free_port)
qemu-system-aarch64 -machine virt -cpu max -m 3072 -smp 4 -display none -daemonize -pidfile "$T/qemu.pid" -serial "file:$T/console.log" \
  -kernel "$T/vmlinuz" -initrd "$T/initrd" -append "root=/dev/vda2 rootfstype=ext4 rootwait rw console=ttyAMA0" \
  -drive "file=$T/pi.img,if=virtio,format=raw" \
  -netdev "user,id=n0,restrict=on,hostfwd=tcp:127.0.0.1:$PSSH-:22,hostfwd=tcp:127.0.0.1:$PWEB-:443" -device virtio-net-pci,netdev=n0
S=(ssh -q -i "$T/key" -p "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10 -o BatchMode=yes root@127.0.0.1)
wait_for() { local until_s=$((SECONDS + $1)); shift; until "$@" >/dev/null 2>&1; do [ $SECONDS -lt $until_s ] || return 1; sleep 15; done; }
wait_for 2400 "${S[@]}" true || fail "the image did not boot to SSH (console.log)"
ok "booted: $("${S[@]}" 'cat /etc/os-release | sed -n "s/^PRETTY_NAME=//p"; uname -r' | tr '\n' ' ')"
"${S[@]}" 'curl -s --max-time 10 -o /dev/null https://deb.debian.org/ && echo REACHED' | grep -q REACHED && fail "the VM reached the internet"
ok "no way out: the internet does not answer"
note() { "${S[@]}" 'cat /boot/firmware/tonatiuh-first-run.txt' 2>/dev/null; }
ready() { note | grep -q 'One-time code / Código de un uso: *[A-Za-z0-9]\{8\}'; }
wait_for 5400 ready || { "${S[@]}" 'journalctl -u tonatiuh-first-run --no-pager | tail -80; docker ps -a' >"$T/inside.log" 2>&1; fail "no «Ready» note with a code: $(note | head -3 | tr '\n' ' ')"; }
ok "first run done offline: the note on the boot partition has the one-time code"
web() { curl -sk --max-time 20 --resolve "tonatiuh.local:$PWEB:127.0.0.1" "https://tonatiuh.local:$PWEB$1" "${@:2}"; }
[ "$(web / -o /dev/null -w '%{http_code}')" = 200 ] && web /api/v1/live -o /dev/null -f || fail "the home page or /api/v1/live do not answer"
apt=$("${S[@]}" 'journalctl -u tonatiuh-first-run --no-pager | grep -c "apt-get\|Get:[0-9]"' || true)
[ "${apt:-0}" = 0 ] || fail "the first run tried to download packages ($apt lines)"
ok "home page 200 and /api/v1/live 200; the first run downloaded nothing ($("${S[@]}" 'docker version --format "docker {{.Server.Version}}"'))"
echo "  ✓ pi-imagen-sin-red: green (the Pi's own boot chain is the real-card cell's)"
