#!/bin/sh
# Inside an arm64 VM of the matrix, as root (sd-image/in-vm.sh runs it over SSH): puts the container engine and the package's images
# into the Raspberry Pi OS image attached to the VM as a second disk (design 0.5 §1). Natively: an arm64 chroot, no qemu-user.
#  1. the engine from the Raspberry Pi OS repos, the same packages the installer would pick there (docker.io, and docker-cli,
#     docker-compose and iptables when the distribution ships them apart), with no service started in the chroot;
#  2. the images of /opt/tonatiuh-package (already in the image) loaded by that engine's own dockerd, run once in the chroot on a
#     private socket, with no network of its own;
#  3. nothing of the VM left: the apt lists and cache, resolv.conf put back, the temporary files gone; every mount undone.
# The engine's packages bring no docs or man pages, only their copyright files (0.5b ruling: vendor docs carry example addresses and
# names a blocklist can hit); the exclusion is the build's only, taken out after the install so the Pi's own apt keeps Raspberry Pi
# OS's defaults (check.sh: what the build added under usr/share/doc and usr/share/man is only copyright files, and no exclusion left).
# The disk is found by its partition labels (bootfs and rootfs on one disk), never by its position.
# Usage: engine-in-image.sh   (http_proxy/https_proxy in the environment: the VM's only way out)
set -eu
boot=$(readlink -f /dev/disk/by-label/bootfs 2>/dev/null || true); rootp=$(readlink -f /dev/disk/by-label/rootfs 2>/dev/null || true)
case $boot:$rootp in /dev/vd?1:/dev/vd?2) [ "${boot%1}" = "${rootp%2}" ] || { echo "bootfs and rootfs are on different disks" >&2; exit 1; } ;;
  *) echo "no Raspberry Pi OS disk (labels bootfs and rootfs on /dev/vdX1 and /dev/vdX2): $boot $rootp" >&2; exit 1 ;; esac
M=/mnt/raspios; mkdir -p "$M"
undo() {
  set +e
  [ ! -f "$M/run/tonatiuh-build.pid" ] || { kill "$(cat "$M/run/tonatiuh-build.pid")"; sleep 5; }
  umount -R -l "$M" 2>/dev/null
}
trap undo EXIT
mount "$rootp" "$M"; mount "$boot" "$M/boot/firmware"
[ -f "$M/etc/rpi-issue" ] || { echo "$rootp is not Raspberry Pi OS (no /etc/rpi-issue)" >&2; exit 1; }
mount -t proc proc "$M/proc"; mount --rbind /sys "$M/sys"; mount --make-rslave "$M/sys"; mount --rbind /dev "$M/dev"; mount --make-rslave "$M/dev"
mount -t tmpfs tmpfs "$M/run"; mount -t tmpfs tmpfs "$M/tmp"
# resolv.conf: the VM's, only while this runs; the image's own (a file or a link) is put back
r=$M/etc/resolv.conf; saved=$M/etc/.resolv.conf.tonatiuh
[ ! -e "$r" ] && [ ! -L "$r" ] || mv "$r" "$saved"
cp /etc/resolv.conf "$r"
printf '#!/bin/sh\nexit 101\n' >"$M/usr/sbin/policy-rc.d"; chmod 755 "$M/usr/sbin/policy-rc.d"   # no service starts inside the chroot
nd=$M/etc/dpkg/dpkg.cfg.d/tonatiuh-no-docs
printf 'path-exclude=/usr/share/doc/*\npath-include=/usr/share/doc/*/copyright\npath-exclude=/usr/share/man/*\n' >"$nd"
c() { chroot "$M" env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin DEBIAN_FRONTEND=noninteractive LC_ALL=C \
  http_proxy="${http_proxy:-}" https_proxy="${https_proxy:-}" "$@"; }

# 1. the engine
c apt-get update -q
l=docker.io; for p in docker-cli docker-compose iptables; do c apt-cache show "$p" >/dev/null 2>&1 && l="$l $p"; done
# shellcheck disable=SC2086  # a list of package names
c apt-get install -y -q --no-install-recommends $l
# shellcheck disable=SC2016,SC2086  # dpkg's format, and a list of package names
c dpkg-query -W -f 'engine: ${Package} ${Version}\n' $l   # build.sh keeps these lines next to the image

# 2. the images, with that engine
v=$(ls "$M/opt/tonatiuh-package"); [ "$(printf '%s\n' "$v" | wc -l)" = 1 ] || { echo "not one package in /opt/tonatiuh-package: $v" >&2; exit 1; }
tar -xf "$M/opt/tonatiuh-package/$v/tonatiuh-images-$v.tar" -C "$M/tmp" images-arm64.tar.gz
c dockerd --data-root /var/lib/docker --exec-root /run/tonatiuh-build --pidfile /run/tonatiuh-build.pid -H unix:///run/tonatiuh-build.sock \
  --bridge=none --iptables=false --ip6tables=false >"$M/tmp/dockerd.log" 2>&1 &
i=0; until c docker -H unix:///run/tonatiuh-build.sock version >/dev/null 2>&1; do
  i=$((i + 1)); [ $i -lt 120 ] || { tail -20 "$M/tmp/dockerd.log" >&2; echo "dockerd did not start in the chroot" >&2; exit 1; }; sleep 5
done
c docker -H unix:///run/tonatiuh-build.sock load -q -i /tmp/images-arm64.tar.gz
c docker -H unix:///run/tonatiuh-build.sock image ls --format '{{.Repository}}:{{.Tag}}' >"$M/tmp/loaded"
awk '{ print $1 }' "$M/opt/tonatiuh-package/$v/images-arm64.txt" | while read -r i; do
  grep -qxF "$i" "$M/tmp/loaded" || { echo "image $i did not load" >&2; exit 1; }
done
echo "loaded: $(tr '\n' ' ' <"$M/tmp/loaded")"
kill "$(cat "$M/run/tonatiuh-build.pid")"; i=0; while [ -e "$M/run/tonatiuh-build.pid" ] && [ $i -lt 60 ]; do sleep 1; i=$((i + 1)); done

# 3. nothing of the VM
c apt-get clean; rm -rf "$M/var/lib/apt/lists/"*; rm -f "$M/usr/sbin/policy-rc.d" "$r"
rm -f "$nd"
[ ! -e "$saved" ] && [ ! -L "$saved" ] || mv "$saved" "$r"
# the build's dockerd's own state, not the Pi's (check.sh's engine_check.py: only the images, nothing of an engine that ran)
for x in network runtimes buildkit volumes tmp containerd engine-id swarm trust plugins; do rm -rf "${M:?}/var/lib/docker/$x"; done
find "$M/var/lib/docker/containers" -mindepth 1 -delete 2>/dev/null || true
echo "engine and images in $rootp"
