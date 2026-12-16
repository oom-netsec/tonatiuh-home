#!/bin/bash
# build.sh without root or qemu, with fake commands: what protects the machine. It only downloads the base image from downloads.raspberrypi.com,
# does not use a base image whose SHA-256 does not match the pinned one, makes no block device at all (0.5b ruling: fuse2fs and
# e2fsprogs on the image file), and cleans its folder on exit.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "build the SD image (without root)"
F=$tmp/fakes; L=$tmp/log; H=$tmp/home; mkdir -p "$F" "$H/.cache/tonatiuh-producto/vm" "$H/.cache/tonatiuh-producto/tmp"; : >"$L"
fake() { printf '#!/bin/bash\necho "%s $*" >>"%s"\n%s\n' "$1" "$L" "${2:-exit 0}" >"$F/$1"; chmod +x "$F/$1"; }
fake sudo 'exec "$@"'
for o in losetup mount e2fsck resize2fs chroot tee install ln mkdir chown dd sync; do fake "$o"; done   # fake dd: the real one would fill the disk
fake mountpoint 'exit 1'
# fuse2fs holds its lockfile until it has written everything back, a moment after the unmount (as the real one does)
fake fuse2fs 'for x; do case $x in *lockfile=*) l=${x#*lockfile=}; l=${l%%,*}; : >"$l";; esac; done'
fake umount '(sleep 1; rm -f "$1.lock") &'
fake tune2fs '[ "$1" = -l ] && printf "Block count: 1000\nBlock size: 4096\n"; exit 0'; fake resize2fs '[ "${1:-}" = -P ] && echo "Estimated minimum size of the filesystem: 500"; exit 0'
# the image file's table: partition 2 where Raspberry Pi OS has it (by the file argument: build.sh reads it as <file>2)
fake sfdisk 'case " $* " in *" -d "*) echo "${2}2 : start=     1064960, size= 5013504, type=83";; *" -N "*) read -r l; echo "sfdisk-input $l" >>"'"$L"'";; esac; exit 0'
fake curl 'o=; while [ $# -gt 0 ]; do [ "$1" = -o ] && o=$2; shift; done; [ -n "$o" ] && echo "other image" | xz >"$o"; exit 0'
# in-vm.sh boots the arm64 VM: faked, it says what it got
printf '#!/bin/bash\necho "in-vm $*" >>"%s"\n! ls "${1%%/*}"/*.lock >/dev/null 2>&1 || echo "in-vm while fuse2fs still held the image" >>"%s"\necho "something else"\necho "engine: docker.io 26.1.5+dfsg1-9"\necho "engine: iptables 1.8.11-2"\n' "$L" "$L" >"$F/in-vm"; chmod +x "$F/in-vm"
pkg=$tmp/tonatiuh-9.9.9.tar.gz; mkdir -p "$tmp/p/9.9.9"; echo version=9.9.9 >"$tmp/p/9.9.9/version.txt"; tar -C "$tmp/p" -czf "$pkg" 9.9.9
base=$H/.cache/tonatiuh-producto/vm/raspios-trixie-arm64.xz; echo "official image" | xz >"$base"
mkdir -p "$tmp/out"
run() { env HOME="$H" PATH="$F:$PATH" TONATIUH_TEST=1 TONATIUH_IMAGES="$tmp/pins" TONATIUH_OUTPUT="$tmp/out" TONATIUH_IN_VM="$F/in-vm" "$R/release/sd-image/build.sh" "$pkg" >"$tmp/s" 2>&1; }

# 1. the base image only from downloads.raspberrypi.com
echo "$(sha256sum "$base" | cut -d' ' -f1) raspios-trixie-arm64 https://mirror.invalid/raspios.img.xz" >"$tmp/pins"
run && fail "with another URL it should not go on" || { grep -q 'only downloaded from downloads.raspberrypi.com' "$tmp/s" && ok "only downloads from downloads.raspberrypi.com" || fail "other URL: $(tail -1 "$tmp/s")"; }
# 2. a base that does not match its pinned sum: downloaded again and, if that does not match either, not used
echo "0000000000000000000000000000000000000000000000000000000000000000 raspios-trixie-arm64 https://downloads.raspberrypi.com/x.img.xz" >"$tmp/pins"
: >"$L"; run && fail "with the wrong sum it should not go on" || { grep -q 'does not match its pinned SHA-256' "$tmp/s" && ! grep -qE '^(fuse2fs|sfdisk|e2fsck)' "$L" && ok "does not use a base that does not match its sum (nor touches an image)" || fail "sum: $(tail -1 "$tmp/s")"; }
# 3. 0.5b ruling: no block device for the image's file systems, ever (a desktop that automounts, udiskie, would mount it): no losetup,
#    and no mount of anything, in build.sh, check.sh or offline-test.sh; fuse2fs and e2fsprogs on the file instead (fs.sh)
bad=; for f in build.sh check.sh offline-test.sh fs.sh; do   # in the code, comments left out
  sed 's/^[[:space:]]*#.*//; s/[[:space:]]#.*//' "$R/release/sd-image/$f" | grep -qE '(^|[;&|(]|sudo)[[:space:]]*(losetup|kpartx|mount)([[:space:]]|$)' && bad="$bad $f"; done
[ -z "$bad" ] && ok "build.sh, check.sh and offline-test.sh never call losetup, kpartx or mount" || fail "a block device or a mount in:$bad"
# 4. no chroot or qemu on the laptop (the engine goes in through the arm64 VM, in-vm.sh), and it copies the package and the enabled unit
echo "$(sha256sum "$base" | cut -d' ' -f1) raspios-trixie-arm64 https://downloads.raspberrypi.com/x.img.xz" >"$tmp/pins"
fake tar 'case "$*" in *-xzOf*) exec /usr/bin/tar "$@";; esac; exit 0'
: >"$L"; run || fail "build failed: $(tail -2 "$tmp/s")"
[ "$(cat "$tmp/out/tonatiuh-9.9.9-raspberrypi-arm64.engine.txt" 2>/dev/null)" = "$(printf 'docker.io 26.1.5+dfsg1-9\niptables 1.8.11-2')" ] &&
  ok "the engine's package versions kept next to the image (audit 0.5 S17)" || fail "no engine versions next to the image: $(ls "$tmp/out")"
! grep -qE '^(losetup|mount) ' "$L" && grep -q '^fuse2fs .*/imagen-sd\.[^/]*/p2\.ext4 ' "$L" &&
  ok "and, run, it attaches nothing: fuse2fs on partition 2 copied out to a file in its work folder" || fail "a loop or a mount: $(grep -E '^(losetup|mount|fuse2fs) ' "$L" | head -2)"
awk '/^resize2fs .*\/p2\.ext4 [0-9]+$/ { r = 1 } /^tune2fs -M \/ .*\/p2\.ext4$/ && r { t = 1 } /^fuse2fs / && t { bad = 1 } END { exit !(t && !bad) }' "$L" &&
  ok "after its last write, the last-mounted field is set to / (audit 0.5 S1: not the build's mount point under the builder's home)" || fail "tune2fs -M / is not after the last resize: $(grep -E '^(resize2fs|tune2fs|fuse2fs)' "$L" | tr '\n' ';')"
# verification 0.5 VS1: the journal keeps copies of the superblock (every mount point so far): dropped after the VM and before the last
# write (no fuse2fs after the VM comes first), its blocks then zeroed by the fill, the file system let go and shrunk, and only then a
# new journal and the field set to /; nothing writes it again
awk '/^in-vm / { v = 1 } /^fuse2fs / && v && !j { bad = 1 } /^tune2fs -O \^has_journal .*\/p2\.ext4$/ && v { j = 1 } /^fuse2fs / && j { m = 1 }
  /^dd if=\/dev\/zero / && m { z = 1 } /^umount / && z { u = 1 } /^resize2fs .*\/p2\.ext4 [0-9]+$/ && u { r = 1 } /^tune2fs -O has_journal .*\/p2\.ext4$/ && r { n = 1 }
  /^fuse2fs / && n { bad = 1 } /^tune2fs -M \/ .*\/p2\.ext4$/ && n { t = 1 } END { exit !(t && !bad) }' "$L" &&
  ok "the journal dropped before the last write and made anew after the shrink, then the field set to / (verification 0.5 VS1)" ||
  fail "the journal is not dropped before the last write and made anew after the shrink: $(grep -E '^(in-vm|fuse2fs|umount|dd|resize2fs|tune2fs)' "$L" | tr '\n' ';')"
! grep -qE '^(chroot|qemu)' "$L" && ok "no chroot or qemu on this laptop" || fail "used chroot: $(grep -E '^chroot' "$L" | head -1)"
grep -q '^in-vm .*/imagen-sd\.[^/]*/imagen\.img$' "$L" && ok "the engine and the images go in through the arm64 VM (in-vm.sh), with the image file" || fail "in-vm.sh not called with the image: $(grep in-vm "$L")"
awk '/^fuse2fs / { up = 1 } /^umount / { up = 0; d = 1 } /^in-vm / { exit !(d && !up) }' "$L" && ! grep -q 'while fuse2fs still held' "$L" && ok "with the image let go first (fuse2fs unmounted, and done writing: its lockfile gone)" || fail "in-vm.sh ran with the image in use: $(grep -E '^(fuse2fs|umount|in-vm)' "$L" | tr '\n' ';')"
grep -q '^tar -xzf .*opt/tonatiuh-package' "$L" && ok "copies the package into /opt/tonatiuh-package" || fail "no package: $(grep '^tar' "$L")"
grep -q '^ln -sf /etc/systemd/system/tonatiuh-first-run.service .*multi-user.target.wants/' "$L" && ok "and enables the unit with a link (no systemctl)" || fail "no link for the unit"
[ "$(grep -c '^fuse2fs ' "$L")" = "$(grep -c '^umount ' "$L")" ] && ok "lets go of the file system each time it used it" || fail "fuse2fs left mounted: $(grep -E '^(fuse2fs|umount)' "$L" | tr '\n' ';')"
[ -z "$(ls "$H/.cache/tonatiuh-producto/tmp")" ] && ok "and deletes its work folder" || fail "left: $(ls "$H/.cache/tonatiuh-producto/tmp")"
# 0.5b ruling: partition 2 goes out to a file in the work folder only (fs.sh's p_out, never a cached one), and back into the image
# (p_in) before the VM; out anew after it (the VM wrote the image); back before the table is shrunk. build.sh's own dd: the zero fill
grep -E '(^|[^a-z])dd ' "$R/release/sd-image/build.sh" | grep -qv 'of="$M/cero"' && fail "build.sh copies something with dd of its own" ||
  { grep -q '; p2f=$T/p2.ext4$' "$R/release/sd-image/build.sh" && ok "build.sh's partition file is in its own work folder, deleted on exit" || fail "build.sh's partition file is not in its work folder"; }
awk '/^dd if=.*\/imagen\.img of=.*\/p2\.ext4 / { o++ } /^dd if=.*\/p2\.ext4 of=.*\/imagen\.img .*conv=notrunc/ { i++ }
  /^in-vm / { v = (o == 1 && i == 1) } /^e2fsck / && v && o == 1 { bad = 1 } /^sfdisk-input [0-9]+,/ { f = (o == 2 && i == 2) } END { exit !(v && f && !bad) }' "$L" &&
  ok "partition 2 out to its file, back into the image before the VM, out anew after it, back before the table is shrunk" ||
  fail "partition 2's round trip around the VM: $(grep -E '^(dd if|in-vm|sfdisk-input)' "$L" | tr '\n' ';')"
# verification 0.5b, the real build: e2fsprogs on <image>?offset= corrupted a real file system it grew; no ?offset anywhere
bad=; for f in build.sh check.sh offline-test.sh fs.sh; do sed 's/^[[:space:]]*#.*//; s/[[:space:]]#.*//' "$R/release/sd-image/$f" | grep -qF '?offset' && bad="$bad $f"; done
[ -z "$bad" ] && ok "no e2fsprogs call on <image>?offset= (a partition file of its own instead)" || fail "?offset in:$bad"

(cd "$tmp/out" && sha256sum -c tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256 >/dev/null 2>&1) && ok "leaves the .img.xz image with its .sha256" || fail "no image or no .sha256"

# audit 0.5 S17: the VM reports no engine versions: no image
printf '#!/bin/bash\necho "in-vm $*" >>"%s"\necho "something else"\n' "$L" >"$F/in-vm"; rm -f "$tmp/out"/*; : >"$L"
run && fail "with no engine versions reported it should not go on" ||
  { grep -q "engine's package versions were not reported" "$tmp/s" && [ ! -e "$tmp/out/tonatiuh-9.9.9-raspberrypi-arm64.img.xz" ] && ok "no engine versions from the VM: stops, no image" || fail "no versions: $(tail -1 "$tmp/s")"; }
printf '#!/bin/bash\necho "in-vm $*" >>"%s"\necho "something else"\necho "engine: docker.io 26.1.5+dfsg1-9"\necho "engine: iptables 1.8.11-2"\n' "$L" >"$F/in-vm"
# 5. the URL filter is the exact host, and curl only over https (also when following a redirect)
echo "0000000000000000000000000000000000000000000000000000000000000000 raspios-trixie-arm64 https://downloads.raspberrypi.com.other.invalid/x.img.xz" >"$tmp/pins"
: >"$L"; run && fail "with a look-alike host it should not go on" || { ! grep -q '^curl' "$L" && ok "a look-alike host (downloads.raspberrypi.com.other): no download" || fail "downloaded from a look-alike host"; }
echo "0000000000000000000000000000000000000000000000000000000000000000 raspios-trixie-arm64 https://downloads.raspberrypi.com/x.img.xz" >"$tmp/pins"
: >"$L"; run; grep -q '^curl .*--proto =https .*--proto-redir =https' "$L" && ok "curl only over https, also on redirects" || fail "curl: $(grep '^curl' "$L")"
# 6. without the test flag, TONATIUH_IMAGES does not count: the real pinned sums are used
: >"$L"; env HOME="$H" PATH="$F:$PATH" TONATIUH_IMAGES="$tmp/pins" TONATIUH_OUTPUT="$tmp/out" TONATIUH_IN_VM="$F/in-vm" "$R/release/sd-image/build.sh" "$pkg" >"$tmp/s" 2>&1
url=$(awk '$2 == "raspios-trixie-arm64" { print $3 }' "$R/release/matrix/images.sha256")
grep -qF "$url" "$L" && ok "without TONATIUH_TEST=1, the test variables do not count" || fail "used TONATIUH_IMAGES without the flag: $(grep '^curl' "$L")"
# the old names (TONATIUH_PRUEBA, TONATIUH_IMAGENES) still work
echo "$(sha256sum "$base" | cut -d' ' -f1) raspios-trixie-arm64 https://mirror.invalid/raspios.img.xz" >"$tmp/pins"
env HOME="$H" PATH="$F:$PATH" TONATIUH_PRUEBA=1 TONATIUH_IMAGENES="$tmp/pins" TONATIUH_OUTPUT="$tmp/out" TONATIUH_IN_VM="$F/in-vm" "$R/release/sd-image/build.sh" "$pkg" >"$tmp/s" 2>&1
grep -q 'mirror.invalid' "$tmp/s" && ok "TONATIUH_PRUEBA and TONATIUH_IMAGENES still work" || fail "old names: $(tail -1 "$tmp/s")"
# 8. the shrink: fsck first, never below the minimum plus 2 GiB free, partition ≥ file system, image ≥ partition
echo "$(sha256sum "$base" | cut -d' ' -f1) raspios-trixie-arm64 https://downloads.raspberrypi.com/x.img.xz" >"$tmp/pins"
fake tune2fs '[ "$1" = -l ] && printf "Block count: 2000000\nBlock size: 4096\n"; exit 0'
rm -f "$tmp/out"/*; : >"$L"; run || fail "build failed: $(tail -2 "$tmp/s")"
fsck=$(grep -n '^e2fsck' "$L" | tail -1 | cut -d: -f1); shrink=$(grep -nE '^resize2fs .*/p2\.ext4 [0-9]+$' "$L" | tail -1 | cut -d: -f1)
[ -n "$fsck" ] && [ -n "$shrink" ] && [ "$fsck" -lt "$shrink" ] && ok "fsck before shrinking" || fail "shrinks without fsck first"
bl=$(grep -E '^resize2fs .*/p2\.ext4 [0-9]+$' "$L" | tail -1 | awk '{ print $3 }')
[ -n "$bl" ] && [ "$bl" -ge $((500 + 2 * 1024 * 1024 * 1024 / 4096)) ] && ok "does not shrink below the minimum plus 2 GiB ($bl blocks)" || fail "shrinks to $bl blocks"
sec=$(sed -n 's/^sfdisk-input [0-9]*,\([0-9]*\)$/\1/p' "$L")
[ -n "$sec" ] && [ $((sec * 512)) -ge $((bl * 4096)) ] && ok "the partition is not smaller than the file system" || fail "partition of $sec sectors for $bl blocks"
size=$(xz --robot -l "$tmp/out/tonatiuh-9.9.9-raspberrypi-arm64.img.xz" 2>/dev/null | awk '$1 == "totals" { print $5 }')
[ -n "$size" ] && [ -n "$sec" ] && [ "$size" -ge $(( (1064960 + sec) * 512 )) ] && ok "the image reaches the end of the partition" || fail "the image ($size bytes) does not reach the end of the partition"
# 0.5b, the real image: a base with an orphan file (it needs the journal). Dropped with the journal by tune2fs (which clears its inode
# in the superblock), never left for e2fsck (it turns the feature off and keeps the inode, so the kernel refuses whatever file later
# gets it: SSH never came up), and back with the new journal after the shrink
fake tune2fs '[ "$1" = -l ] && printf "Filesystem features:      has_journal ext_attr orphan_file metadata_csum\nBlock count: 2000000\nBlock size: 4096\n"; exit 0'
rm -f "$tmp/out"/*; : >"$L"; run || fail "build failed: $(tail -2 "$tmp/s")"
awk '/^in-vm / { v = 1 } /^tune2fs -O \^has_journal / { bad = 1 } /^tune2fs -O \^orphan_file,\^has_journal .*\/p2\.ext4$/ && v { j = 1 }
  /^resize2fs .*\/p2\.ext4 [0-9]+$/ && j { r = 1 } /^tune2fs -O has_journal,orphan_file .*\/p2\.ext4$/ && r { n = 1 } END { exit !(n && !bad) }' "$L" &&
  ok "a base with an orphan file: dropped with the journal by tune2fs, and back with the new journal after the shrink" ||
  fail "the orphan file is not dropped and restored with the journal: $(grep -E '^(in-vm|resize2fs|tune2fs -O)' "$L" | tr '\n' ';')"
# 9. if sfdisk does not say where the partition starts, it stops: no image trimmed to 1 MiB
fake sfdisk 'exit 0'; rm -f "$tmp/out"/*; : >"$L"
run && fail "without the partition's start it should not go on" || { [ ! -e "$tmp/out/tonatiuh-9.9.9-raspberrypi-arm64.img.xz" ] && ! grep -q '^fuse2fs' "$L" && ok "without the partition's start: stops, nothing touched, no image" || fail "left an image"; }

# the VM side (design 0.5 §1), proven for real by the build and by pi-imagen-sin-red; here: they parse, and the offline cell says what
# it does not prove (the Pi's own boot chain: the real-card cell's)
shellcheck -S warning "$R/release/sd-image/in-vm.sh" "$R/release/sd-image/offline-test.sh" && shellcheck -S warning -s sh "$R/release/sd-image/engine-in-image.sh" &&
  ok "in-vm.sh, engine-in-image.sh and offline-test.sh pass shellcheck" || fail "shellcheck on the VM side"
grep -q "What it does NOT prove: the Pi's own boot chain" "$R/release/sd-image/offline-test.sh" && ok "pi-imagen-sin-red states what it does not prove" || fail "offline-test.sh does not state its limit"
grep -q 'the first run failed' "$R/release/sd-image/offline-test.sh" && ok "the offline cell needs the first run to finish the first time (audit 0.5 S6)" || fail "offline-test.sh accepts failed first runs"
grep -q -- '-rtc base=' "$R/release/sd-image/offline-test.sh" && grep -q 'fake-hwclock.data' "$R/release/sd-image/offline-test.sh" && grep -q -- '--cacert' "$R/release/sd-image/offline-test.sh" &&
  ok "the offline cell runs the Pi 30 days behind and checks the edge's certificate against its root with the host's time (audit 0.5 S7)" || fail "offline-test.sh does not check the certificate with a clock behind"
# 0.5b, the real image: systemd moves the clock up to the base's timesync clock file (and clock-epoch) at boot; both as old as the rest
grep -q 'for c in var/lib/systemd/timesync/clock usr/lib/clock-epoch; do' "$R/release/sd-image/offline-test.sh" && grep -q 'sudo touch -d "$behind UTC" "$T/pi/$c"' "$R/release/sd-image/offline-test.sh" &&
  ok "and the files systemd moves the clock up to at boot as old as that" || fail "offline-test.sh leaves the timesync clock file newer than the clock behind"
grep -q 'restrict=on' "$R/release/sd-image/offline-test.sh" && grep -q 'unshare -rn' "$R/release/sd-image/offline-test.sh" && ! grep -q 'guestfwd' "$R/release/sd-image/offline-test.sh" &&
  ok "and boots with no way out: with a router, in an empty network namespace; without, restrict=on; never a proxy" || fail "offline-test.sh gives the VM a way out"
# 0.5b ruling: the engine's packages install with docs and man pages excluded (only copyright files), and the exclusion is gone after
awk '/path-exclude=\/usr\/share\/doc\/\*.*path-include=\/usr\/share\/doc\/\*\/copyright.*path-exclude=\/usr\/share\/man\/\*/ && /"\$nd"$/ && !x { x = NR }
  /apt-get install/ && !i { i = NR } /^rm -f "\$nd"$/ && !r { r = NR } END { exit !(x && i > x && r > i) }' "$R/release/sd-image/engine-in-image.sh" &&
  ok "engine-in-image.sh excludes docs and man pages (copyright kept) before the engine's install, and removes the exclusion after" ||
  fail "engine-in-image.sh: no doc exclusion before the install, or it stays"
# verification 0.5b S6: the cell's assertions (offline-checks.sh) driven with a fake ssh: the clock behind, a first run that finished the
# first time, nothing downloaded; a failed ssh or an answer that is not a number is a failure, never 0
d30=$(date -d '30 days ago' +%s); d10=$(date -d '10 days ago' +%s)
( . "$R/release/sd-image/offline-checks.sh"
  vm() { [ -z "${VM_FAILS:-}" ] || return 255; printf '%s\n' "$VM_SAYS"; }; S=(vm)
  t() { if VM_SAYS=$2 VM_FAILS=$3 "$1"; then echo "$1 «$2»${3:+ (ssh fails)}: true"; else echo "$1 «$2»${3:+ (ssh fails)}: false"; fi; }
  t clock_behind "$d30" ''; t clock_behind "$d10" ''; t clock_behind '' 1; t clock_behind x ''
  t first_run_once 0 ''; t first_run_once 2 ''; t first_run_once '' 1; t first_run_once '' ''
  t downloaded_nothing 0 ''; t downloaded_nothing 3 ''; t downloaded_nothing '' 1; t downloaded_nothing '' '' ) >"$tmp/o6" 2>&1
[ "$(grep ': true$' "$tmp/o6" | tr '\n' '|')" = "clock_behind «$d30»: true|first_run_once «0»: true|downloaded_nothing «0»: true|" ] &&
  ok "the offline cell's checks: 30 days behind, no restarts and no downloads are true; 10 days, restarts, downloads, a failed ssh or no number are false (S6)" ||
  fail "the offline cell's checks: $(grep -v ': false$' "$tmp/o6" | tr '\n' ' ')"
# verification 0.5c: systemd moves the clock up at boot (its built-in epoch, a clock file); the console says to what. Floor older than 25
# days: true; newer: false (1), the clock-behind check would mean nothing; the latest line wins; no console or a date it cannot read: false (2)
( . "$R/release/sd-image/offline-checks.sh"; c=$tmp/console
  g() { date -u -d "$1" '+%a %Y-%m-%d %H:%M:%S GMT'; }
  t2() { printf '%s\n' "$2" >"$c"; floor_old "${3:-$c}"; echo "$1: $?"; }
  t2 none '[    1.302752] rtc-pl031 9010000.pl031: setting system clock to 2026-11-16T02:09:40 UTC (1794794980)'
  t2 old "[    6.048363] systemd[1]: System time advanced to built-in epoch: $(g '40 days ago')"
  t2 recent "[    6.048363] systemd[1]: System time advanced to timestamp on /var/lib/systemd/timesync/clock: $(g '10 days ago')"
  t2 latest "$(printf '[ 6.0] systemd[1]: System time advanced to built-in epoch: %s\n[ 6.1] systemd[1]: System time advanced to timestamp on /usr/lib/clock-epoch: %s' "$(g '10 days ago')" "$(g '40 days ago')")"
  t2 bad '[ 6.0] systemd[1]: System time advanced to built-in epoch: not a date'
  t2 missing x "$tmp/no-console" ) >"$tmp/o7" 2>&1
[ "$(tr '\n' '|' <"$tmp/o7")" = "none: 0|old: 0|recent: 1|latest: 1|bad: 2|missing: 2|" ] &&
  ok "the clock's floor at boot: older than 25 days passes; newer, the latest of several, an unreadable date or no console fail (0.5c)" ||
  fail "the clock's floor at boot: $(tr '\n' ' ' <"$tmp/o7")"
grep -q '^floor=unknown; floor_old "$T/console.log"' "$R/release/sd-image/offline-test.sh" && ok "offline-test.sh checks the floor before the clock" || fail "offline-test.sh does not check the clock's floor"
grep -q '^\. "$here/offline-checks.sh"$' "$R/release/sd-image/offline-test.sh" && grep -q '^lag=unknown; clock_behind || fail' "$R/release/sd-image/offline-test.sh" &&
  grep -q '^first_run_once || fail' "$R/release/sd-image/offline-test.sh" && grep -q '^downloaded_nothing || fail' "$R/release/sd-image/offline-test.sh" &&
  ok "offline-test.sh uses those checks" || fail "offline-test.sh does not use offline-checks.sh's checks"

echo; [ "$failures" = 0 ] && echo "build: all green" || echo "build: $failures failed"; exit "$failures"
