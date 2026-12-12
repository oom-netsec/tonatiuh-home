#!/bin/bash
# Runs engine-in-image.sh on a Raspberry Pi OS image file, inside an arm64 VM of the matrix (the pinned debian13-arm64 cloud image,
# checked by fetch.sh): the image is the VM's second disk, the VM's only way out is the matrix's proxy (public addresses only), and the
# VM is thrown away afterwards. sd-image/build.sh calls it with the image not mounted nor attached to any loop.
# Usage: in-vm.sh <raw image file>
set -euo pipefail
img=$(readlink -f "${1:?usage: in-vm.sh <raw image file>}"); [ -f "$img" ] || { echo "no image file: $1" >&2; exit 2; }
here=$(cd "$(dirname "$0")" && pwd); m=$here/../matrix
cell=debian13-arm64; vm=$HOME/.cache/tonatiuh-producto/vm
url=$(awk -v c="$cell" '$1 == c { print $2 }' "$m/cells.txt"); base=$vm/$cell.${url##*.}
"$m/fetch.sh" "$cell" >&2
T=$(mktemp -d "$HOME/.cache/tonatiuh-producto/tmp/sd-vm.XXXXXX")
free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
PSSH=$(free_port) PPROXY=$(free_port)
python3 -I "$m/proxy.py" "$PPROXY" </dev/null >/dev/null 2>"$T/proxy.log" & proxy=$!
finish() { [ ! -f "$T/qemu.pid" ] || kill "$(cat "$T/qemu.pid")" 2>/dev/null; kill "$proxy" 2>/dev/null; rm -rf "$T"; }
trap finish EXIT
ssh-keygen -q -t ed25519 -N '' -f "$T/key"
cat >"$T/user-data" <<EOF
#cloud-config
disable_root: false
ssh_pwauth: false
users:
  - name: root
    ssh_authorized_keys: ["$(cat "$T/key.pub")"]
chpasswd: {expire: false, users: [{name: root, password: "$(head -c 24 /dev/urandom | base64 | tr -d '/+=')", type: text}]}
bootcmd:
  - [sh, -c, "[ -e /etc/resolv.conf ] || echo 'nameserver 10.0.2.3' >/etc/resolv.conf"]
EOF
printf 'instance-id: sd-%s\nlocal-hostname: tonatiuh-build\n' "$$" >"$T/meta-data"
genisoimage -quiet -output "$T/seed.iso" -volid cidata -joliet -rock "$T/user-data" "$T/meta-data"
qemu-img create -q -f qcow2 -F "$(qemu-img info --output=json "$base" | jq -r .format)" -b "$base" "$T/disk.qcow2" 20G
qemu-system-aarch64 -machine virt -cpu max -bios "${AAVMF:-/usr/share/edk2/aarch64/QEMU_EFI.fd}" -m 4096 -smp 4 -display none \
  -daemonize -pidfile "$T/qemu.pid" -serial "file:$T/console.log" \
  -drive "file=$T/disk.qcow2,if=virtio" -drive "file=$img,if=virtio,format=raw" -drive "file=$T/seed.iso,if=virtio,format=raw,readonly=on" \
  -netdev "user,id=n0,restrict=on,hostfwd=tcp:127.0.0.1:$PSSH-:22,guestfwd=tcp:10.0.2.100:3128-cmd:nc 127.0.0.1 $PPROXY" -device virtio-net-pci,netdev=n0
S=(ssh -q -i "$T/key" -p "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null -o ConnectTimeout=10 -o BatchMode=yes root@127.0.0.1)
until_s=$((SECONDS + 1800)); until "${S[@]}" true 2>/dev/null; do
  [ $SECONDS -lt $until_s ] || { tail -20 "$T/console.log" >&2; echo "the build VM did not answer over SSH" >&2; exit 1; }; sleep 10
done
"${S[@]}" 'cloud-init status --wait' >/dev/null 2>&1 || true
"${S[@]}" 'cat >/root/engine-in-image.sh' <"$here/engine-in-image.sh"
"${S[@]}" 'env http_proxy=http://10.0.2.100:3128 https_proxy=http://10.0.2.100:3128 sh /root/engine-in-image.sh'
"${S[@]}" 'sync; systemctl poweroff' >/dev/null 2>&1 || true
i=0; while kill -0 "$(cat "$T/qemu.pid")" 2>/dev/null && [ $i -lt 120 ]; do sleep 2; i=$((i + 1)); done   # the image file is closed cleanly
