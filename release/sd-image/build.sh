#!/bin/bash
# Builds the SD image for Raspberry Pi: tonatiuh-<version>-raspberrypi-arm64.img.xz (and its .sha256) in release/output/, from
# the official Raspberry Pi OS Lite Trixie arm64 image (its SHA-256 pinned in release/matrix/images.sha256) and the version's normal
# package. It adds the package in /opt/tonatiuh-package and the first-run unit, enabled with a link; then (design 0.5 §1) the engine,
# from the Raspberry Pi OS repos, and the package's images loaded in it, natively in an arm64 VM of the matrix (in-vm.sh and
# engine-in-image.sh: a chroot there, never on this laptop, and no qemu-user). So the first run needs no internet. Fills with zeros,
# shrinks and compresses. Nothing from the home goes in.
# Usage: build.sh <tonatiuh-<version>.tar.gz>   (with passwordless sudo: loop and mount). The base image is downloaded, if missing,
# only from downloads.raspberrypi.com, to ~/.cache/tonatiuh-producto/vm.
# Safety: the only device touched is THIS image's loop (checked first); it is always unmounted and released (trap).
# Only in tests (with TONATIUH_TEST=1, or the old TONATIUH_PRUEBA=1): TONATIUH_IMAGES (or TONATIUH_IMAGENES) and TONATIUH_OUTPUT (or TONATIUH_SALIDA)
# change the pinned sums and where the image ends up.
set -euo pipefail
export LC_ALL=C   # the output of resize2fs, dumpe2fs and sfdisk is parsed: in another language it would not be understood
testing=; [ "${TONATIUH_TEST:-${TONATIUH_PRUEBA:-}}" != 1 ] || testing=1
here=$(cd "$(dirname "$0")" && pwd); root=$(cd "$here/../.." && pwd)
package=$(readlink -f "${1:?usage: build.sh <tonatiuh-<version>.tar.gz>}")
v=$(tar -xzOf "$package" --wildcards '*/version.txt' | sed -n 's/^version=//p'); [ -n "$v" ] || { echo "the package does not state its version" >&2; exit 1; }
cache=$HOME/.cache/tonatiuh-producto; base=$cache/vm/raspios-trixie-arm64.xz
pins=$root/release/matrix/images.sha256; [ -z "$testing" ] || pins=${TONATIUH_IMAGES:-${TONATIUH_IMAGENES:-$pins}}
read -r sum _ url < <(grep ' raspios-trixie-arm64 ' "$pins")
case $url in https://downloads.raspberrypi.com/*) ;; *) echo "the base image is only downloaded from downloads.raspberrypi.com: $url" >&2; exit 1 ;; esac

if [ ! -f "$base" ] || [ "$(sha256sum "$base" | cut -d' ' -f1)" != "$sum" ]; then
  curl -fSL --retry 3 --proto '=https' --proto-redir '=https' --max-time 3600 -o "$base.parte" "$url"   # a redirect does not leave https either
  [ "$(sha256sum "$base.parte" | cut -d' ' -f1)" = "$sum" ] || { rm -f "$base.parte"; echo "the base image does not match its pinned SHA-256" >&2; exit 1; }
  mv "$base.parte" "$base"
fi

T=$(mktemp -d "$cache/tmp/imagen-sd.XXXXXX"); img=$T/imagen.img; M=$T/raiz; mkdir -p "$M"; loop=
is_ours() { # the loop is /dev/loopN and its file is this image
  [[ ${1:-} =~ ^/dev/loop[0-9]+$ ]] && [ "$(sudo losetup -nO BACK-FILE "$1" 2>/dev/null | sed 's/ (deleted)$//')" = "$(readlink -f "$img")" ]
}
clean_up() { # in reverse order of mounting; never leaves mounts or its own loop, and never releases someone else's
  set +e
  for m in "$M/boot/firmware" "$M"; do mountpoint -q "$m" && sudo umount -l "$m"; done
  is_ours "$loop" && sudo losetup -d "$loop" 2>/dev/null
  rm -rf "$T"
}
trap clean_up EXIT
xz -dc "$base" >"$img"
truncate -s +6G "$img"   # room for the package, the engine and its images (shrunk again below); on first boot, Raspberry Pi OS grows the partition to the card
attach() { # saved as soon as it exists (a Ctrl-C no longer leaves it hanging); the trap only releases it if it is ours
  loop=$(sudo losetup -fP --show "$img")
  is_ours "$loop" || { echo "loop $loop is not the image's: nothing is touched" >&2; exit 1; }
}
attach
sudo parted -s "$loop" resizepart 2 100%
fsck() { sudo e2fsck -fy "${loop}p2" >/dev/null || [ $? -le 1 ]; }   # 1 = it fixed something: that is fine
fsck; sudo resize2fs "${loop}p2" >/dev/null
sudo mount "${loop}p2" "$M"; sudo mount "${loop}p1" "$M/boot/firmware"

# the package and the first run
sudo mkdir -p "$M/opt/tonatiuh-package" "$M/usr/local/lib/tonatiuh"
sudo tar -xzf "$package" -C "$M/opt/tonatiuh-package" --no-same-owner
sudo install -m 755 "$here/first-run.sh" "$M/usr/local/lib/tonatiuh/first-run.sh"
sudo install -m 644 "$here/tonatiuh-first-run.service" "$M/etc/systemd/system/tonatiuh-first-run.service"
sudo install -m 644 "$here/tonatiuh-notice.service" "$here/tonatiuh-notice.timer" "$M/etc/systemd/system/"   # the first run turns it on
sudo ln -sf /etc/systemd/system/tonatiuh-first-run.service "$M/etc/systemd/system/multi-user.target.wants/tonatiuh-first-run.service"
sudo chown -R root:root "$M/opt/tonatiuh-package"

# the engine and the images, in an arm64 VM (the image file is its second disk: unmounted and with no loop here meanwhile)
for m in "$M/boot/firmware" "$M"; do sudo umount "$m"; done
sudo losetup -d "$loop"; loop=
in_vm=$here/in-vm.sh; [ -z "$testing" ] || in_vm=${TONATIUH_IN_VM:-$in_vm}
"$in_vm" "$img" >"$T/in-vm.log" 2>&1 || { cat "$T/in-vm.log"; echo "putting the engine and the images in the image failed" >&2; exit 1; }
cat "$T/in-vm.log"
sed -n 's/^engine: //p' "$T/in-vm.log" >"$T/engine.txt"; [ -s "$T/engine.txt" ] || { echo "the engine's package versions were not reported" >&2; exit 1; }
attach; fsck
# ext4 writes the last-mounted field through its journal, so the journal keeps copies of the superblock with every mount point so
# far (this laptop's, under its home; the VM's). Dropped now, its blocks are free and the zeros below overwrite them; the last mount
# runs with no journal, and a new one (tune2fs zeroes its blocks: measured with e2fsprogs 1.47.4) comes after the shrink (verification 0.5 VS1)
sudo tune2fs -O ^has_journal "${loop}p2" >/dev/null
sudo mount "${loop}p2" "$M"; sudo mount "${loop}p1" "$M/boot/firmware"

# zeros in the free space (compresses better), unmount, shrink the file system and the partition, trim the image
sudo dd if=/dev/zero of="$M/cero" bs=4M status=none 2>/dev/null || true; sudo rm -f "$M/cero"; sync
for m in "$M/boot/firmware" "$M"; do sudo umount "$m"; done
fsck
# not to the minimum: the first run loads the images again and starts the services; although Raspberry Pi OS grows the partition,
# 2 GiB free in case it does not do it first (as zeros, they weigh almost nothing compressed)
bsize=$(sudo dumpe2fs -h "${loop}p2" 2>/dev/null | sed -n 's/^Block size: *//p')
minimum=$(sudo resize2fs -P "${loop}p2" 2>/dev/null | awk -F': *' '/minimum size/ { print $2 }')
[ -n "$bsize" ] && [ -n "$minimum" ] || { echo "could not read the file system's size" >&2; exit 1; }
blocks=$(( minimum + 2 * 1024 * 1024 * 1024 / bsize ))
current=$(sudo dumpe2fs -h "${loop}p2" 2>/dev/null | sed -n 's/^Block count: *//p'); [ -n "$current" ] || { echo "could not read the file system's size" >&2; exit 1; }
[ "$blocks" -lt "$current" ] || blocks=$current
sudo resize2fs "${loop}p2" "$blocks" >/dev/null
sudo tune2fs -O has_journal "${loop}p2" >/dev/null
# ext4 keeps where it was last mounted: here, under this laptop's home (audit 0.5 S1). / is what a running Pi records anyway
sudo tune2fs -M / "${loop}p2" >/dev/null
sudo losetup -d "$loop"; loop=
# the partition is adjusted in the image file, with no loop any more (so the kernel need not be told)
start=$(sfdisk -d "$img" | sed -n 's|^.*2 : start= *\([0-9]*\).*|\1|p')
sectors=$(( (blocks * bsize + 16 * 1024 * 1024) / 512 ))   # the file system plus 16 MiB of slack
now=$(sfdisk -d "$img" | sed -n 's|^.*2 : start= *[0-9]*, size= *\([0-9]*\).*|\1|p')
[ -n "$start" ] && [ -n "$now" ] && [ -n "$sectors" ] || { echo "sfdisk did not say where partition 2 is: not trimming" >&2; exit 1; }
[ "$sectors" -lt "$now" ] || sectors=$now   # with nothing to shrink, it stays as it is
echo "$start,$sectors" | sfdisk -q -N 2 "$img" >/dev/null
truncate -s $(( (start + sectors + 2048) * 512 )) "$img"

out=$root/release/output; [ -z "$testing" ] || out=${TONATIUH_OUTPUT:-${TONATIUH_SALIDA:-$out}}; mkdir -p "$out"; s=$out/tonatiuh-$v-raspberrypi-arm64.img.xz
cp "$T/engine.txt" "$out/tonatiuh-$v-raspberrypi-arm64.engine.txt"   # the engine's package versions, kept next to the image (audit 0.5 S17)
xz -T0 -6 -c "$img" >"$s.parte"; mv "$s.parte" "$s"
(cd "$out" && sha256sum "${s##*/}" >"${s##*/}.sha256")
echo "$s ($(du -h "$s" | cut -f1)) and its .sha256"
