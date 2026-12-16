#!/bin/bash
# Builds the SD image for Raspberry Pi: tonatiuh-<version>-raspberrypi-arm64.img.xz (and its .sha256) in release/output/, from
# the official Raspberry Pi OS Lite Trixie arm64 image (its SHA-256 pinned in release/matrix/images.sha256) and the version's normal
# package. It adds the package in /opt/tonatiuh-package and the first-run unit, enabled with a link; then (design 0.5 §1) the engine,
# from the Raspberry Pi OS repos, and the package's images loaded in it, natively in an arm64 VM of the matrix (in-vm.sh and
# engine-in-image.sh: a chroot there, never on this laptop, and no qemu-user). So the first run needs no internet. Fills with zeros,
# shrinks and compresses. Nothing from the home goes in.
# Usage: build.sh <tonatiuh-<version>.tar.gz>   (with passwordless sudo: fuse2fs as root). The base image is downloaded, if missing,
# only from downloads.raspberrypi.com, to ~/.cache/tonatiuh-producto/vm.
# Safety: no device at all (0.5b ruling, fs.sh): the image is a file in a work folder of its own, deleted on exit; its root file system
# is copied out to a file there (never reused) for e2fsprogs and fuse2fs, so a desktop that automounts (udiskie) never sees it.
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

T=$(mktemp -d "$cache/tmp/imagen-sd.XXXXXX"); img=$T/imagen.img; M=$T/raiz; p2f=$T/p2.ext4
# shellcheck source=SCRIPTDIR/fs.sh
. "$here/fs.sh"
clean_up() { set +e; mountpoint -q "$M" && sudo umount -l "$M"; rm -rf "$T"; }   # the work folder, and anything in it, goes on exit
trap clean_up EXIT
xz -dc "$base" >"$img"
truncate -s +6G "$img"   # room for the package, the engine and its images (shrunk again below); on first boot, Raspberry Pi OS grows the partition to the card
echo ', +' | sfdisk -q -N 2 "$img" >/dev/null   # partition 2 to the end of the file
read -r start size < <(part "$img" 2) || true; [ -n "${size:-}" ] || { echo "sfdisk did not say where partition 2 is" >&2; exit 1; }
# partition 2 as a file of its own, in the work folder: copied back into the image before anything that needs the whole image
p_out "$img" "$start" "$size" "$p2f"
fsck() { e2fsck -fy "$p2f" >/dev/null || [ $? -le 1 ]; }   # 1 = it fixed something: that is fine
fsck; resize2fs "$p2f" >/dev/null
fs_up "$p2f" "$M"

# the package and the first run
sudo mkdir -p "$M/opt/tonatiuh-package" "$M/usr/local/lib/tonatiuh"
sudo tar -xzf "$package" -C "$M/opt/tonatiuh-package" --no-same-owner
sudo install -m 755 "$here/first-run.sh" "$M/usr/local/lib/tonatiuh/first-run.sh"
sudo install -m 644 "$here/tonatiuh-first-run.service" "$M/etc/systemd/system/tonatiuh-first-run.service"
sudo install -m 644 "$here/tonatiuh-notice.service" "$here/tonatiuh-notice.timer" "$M/etc/systemd/system/"   # the first run turns it on
sudo ln -sf /etc/systemd/system/tonatiuh-first-run.service "$M/etc/systemd/system/multi-user.target.wants/tonatiuh-first-run.service"
sudo chown -R root:root "$M/opt/tonatiuh-package"

# the engine and the images, in an arm64 VM (the image file is its second disk: nothing here holds it meanwhile)
fs_down "$M"; p_in "$p2f" "$img" "$start"
in_vm=$here/in-vm.sh; [ -z "$testing" ] || in_vm=${TONATIUH_IN_VM:-$in_vm}
"$in_vm" "$img" >"$T/in-vm.log" 2>&1 || { cat "$T/in-vm.log"; echo "putting the engine and the images in the image failed" >&2; exit 1; }
cat "$T/in-vm.log"
sed -n 's/^engine: //p' "$T/in-vm.log" >"$T/engine.txt"; [ -s "$T/engine.txt" ] || { echo "the engine's package versions were not reported" >&2; exit 1; }
p_out "$img" "$start" "$size" "$p2f"   # anew: the VM wrote the image
fsck
# ext4 writes the last-mounted field through its journal, so the journal keeps copies of the superblock with every mount point so
# far (the VM's). Dropped now, its blocks are free and the zeros below overwrite them; the last write (fuse2fs, which writes no
# journal) runs with none, and a new one (tune2fs zeroes its blocks: measured with e2fsprogs 1.47.4) comes after the shrink
# (verification 0.5 VS1)
# The orphan file (Raspberry Pi OS has one) needs the journal: tune2fs drops it with it, clearing its inode in the superblock; left to
# e2fsck, the feature goes and the inode stays, and the kernel refuses whatever file later gets it (0.5b, the real image)
orphan=; tune2fs -l "$p2f" 2>/dev/null | grep -qE '^Filesystem features:.* orphan_file( |$)' && orphan=orphan_file
tune2fs -O "${orphan:+^$orphan,}^has_journal" "$p2f" >/dev/null
fs_up "$p2f" "$M"

# zeros in the free space (compresses better), unmount, shrink the file system and the partition, trim the image
sudo dd if=/dev/zero of="$M/cero" bs=4M status=none 2>/dev/null || true; sudo rm -f "$M/cero"
fs_down "$M"
fsck
# not to the minimum: the first run loads the images again and starts the services; although Raspberry Pi OS grows the partition,
# 2 GiB free in case it does not do it first (as zeros, they weigh almost nothing compressed)
bsize=$(tune2fs -l "$p2f" 2>/dev/null | sed -n 's/^Block size: *//p')
minimum=$(resize2fs -P "$p2f" 2>/dev/null | awk -F': *' '/minimum size/ { print $2 }')
[ -n "$bsize" ] && [ -n "$minimum" ] || { echo "could not read the file system's size" >&2; exit 1; }
blocks=$(( minimum + 2 * 1024 * 1024 * 1024 / bsize ))
current=$(tune2fs -l "$p2f" 2>/dev/null | sed -n 's/^Block count: *//p'); [ -n "$current" ] || { echo "could not read the file system's size" >&2; exit 1; }
[ "$blocks" -lt "$current" ] || blocks=$current
resize2fs "$p2f" "$blocks" >/dev/null
tune2fs -O "has_journal${orphan:+,$orphan}" "$p2f" >/dev/null
# ext4 keeps where it was last mounted (audit 0.5 S1). / is what a running Pi records anyway
tune2fs -M / "$p2f" >/dev/null
# the partition is adjusted in the image file: the file system back in it, and the slack after it zeros (no old bytes there)
sectors=$(( (blocks * bsize + 16 * 1024 * 1024) / 512 ))   # the file system plus 16 MiB of slack
[ "$sectors" -lt "$size" ] || sectors=$size   # with nothing to shrink, it stays as it is
truncate -s $((blocks * bsize)) "$p2f"; truncate -s $((sectors * 512)) "$p2f"; p_in "$p2f" "$img" "$start"
echo "$start,$sectors" | sfdisk -q -N 2 "$img" >/dev/null
truncate -s $(( (start + sectors + 2048) * 512 )) "$img"

out=$root/release/output; [ -z "$testing" ] || out=${TONATIUH_OUTPUT:-${TONATIUH_SALIDA:-$out}}; mkdir -p "$out"; s=$out/tonatiuh-$v-raspberrypi-arm64.img.xz
cp "$T/engine.txt" "$out/tonatiuh-$v-raspberrypi-arm64.engine.txt"   # the engine's package versions, kept next to the image (audit 0.5 S17)
xz -T0 -6 -c "$img" >"$s.parte"; mv "$s.parte" "$s"
(cd "$out" && sha256sum "${s##*/}" >"${s##*/}.sha256")
echo "$s ($(du -h "$s" | cut -f1)) and its .sha256"
