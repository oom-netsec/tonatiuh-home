#!/bin/bash
# The image's file systems without any block device (0.5b ruling): a desktop that automounts whatever udisks does not flag to ignore
# (udiskie) never sees them, so nothing mounts them behind our back or writes its own mount point into them. ext4 through fuse2fs and
# e2fsprogs on <file>?offset=<bytes>, vfat through mtools. Sourced by build.sh, check.sh and offline-test.sh.
# part <image file> <n>: the start and the size, in 512-byte sectors, of its partition n, from its table
part() { sfdisk -d "$1" | awk -v d="$1$2" '$1 == d { gsub(/,/, ""); print $4, $6 }'; }
# fs_up <image file> <offset> <dir> [options]: its ext4 at that offset on <dir>, served by root (owners, modes and attributes as they are)
fs_up() { mkdir -p "$3"; sudo fuse2fs "$1" "$3" -o "offset=$2,allow_other,default_permissions,nosuid,nodev,lockfile=$3.lock${4:+,$4}"; }
# fs_down <dir>: unmounted, and back only once fuse2fs has written everything and let go of the file (its lockfile gone)
fs_down() { local i=0; sudo umount "$1" || return; while [ -e "$1.lock" ]; do [ $i -lt 600 ] || return 1; sleep 0.1; i=$((i + 1)); done; }
# boot_out <image file> <offset> <dir>: a copy of the vfat at that offset (Raspberry Pi OS's boot partition) in <dir>
boot_out() { mkdir -p "$3" && MTOOLS_SKIP_CHECK=1 mcopy -s -p -n -i "$1@@$2" ::/ "$3/"; }
