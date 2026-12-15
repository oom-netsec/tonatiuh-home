#!/bin/bash
# The image's file systems without any block device (0.5b ruling): a desktop that automounts whatever udisks does not flag to ignore
# (udiskie) never sees them, so nothing mounts them behind our back or writes its own mount point into them. An ext4 partition is copied
# out to a file of its own (in the caller's temporary folder, never reused) for e2fsprogs and fuse2fs, and copied back when it was
# changed: e2fsprogs on <image>?offset= corrupts a real file system it grows (verification 0.5b, the real build). vfat through mtools.
# Sourced by build.sh, check.sh and offline-test.sh.
# part <image file> <n>: the start and the size, in 512-byte sectors, of its partition n, from its table
part() { sfdisk -d "$1" | awk -v d="$1$2" '$1 == d { gsub(/,/, ""); print $4, $6 }'; }
# p_out <image> <start> <size> <file>: the partition at <start>, <size> sectors, copied out to <file> (made anew; zeros as holes)
p_out() { dd if="$1" of="$4" bs=4M iflag=skip_bytes,count_bytes skip=$(($2 * 512)) count=$(($3 * 512)) conv=sparse status=none; }
# p_in <file> <image> <start>: <file> copied back over the partition at <start>, the rest of the image as it was
p_in() { dd if="$1" of="$2" bs=4M oflag=seek_bytes seek=$(($3 * 512)) conv=notrunc status=none; }
# fs_up <ext4 file> <dir> [options]: that file system on <dir>, served by root (owners, modes and attributes as they are)
fs_up() { mkdir -p "$2"; sudo fuse2fs "$1" "$2" -o "allow_other,default_permissions,nosuid,nodev,lockfile=$2.lock${3:+,$3}"; }
# fs_down <dir>: unmounted, and back only once fuse2fs has written everything and let go of the file (its lockfile gone)
fs_down() { local i=0; sudo umount "$1" || return; while [ -e "$1.lock" ]; do [ $i -lt 600 ] || return 1; sleep 0.1; i=$((i + 1)); done; }
# boot_out <image file> <offset> <dir>: a copy of the vfat at that offset (Raspberry Pi OS's boot partition) in <dir>
boot_out() { mkdir -p "$3" && MTOOLS_SKIP_CHECK=1 mcopy -s -p -n -i "$1@@$2" ::/ "$3/"; }
