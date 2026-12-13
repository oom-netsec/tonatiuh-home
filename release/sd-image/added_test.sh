#!/bin/bash
# added.py (audit 0.5 S2): what the build added to the image or changed in it, anywhere, against the pinned base image, copied out for
# the guardian; what the base shipped untouched stays out (its own zone catalog, say). New or changed symlinks are listed with their target,
# and new folders and special files by name.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "what the build added"
b=$tmp/base i=$tmp/image d=$tmp/out; mkdir -p "$b/usr/share/zoneinfo/America" "$b/etc" "$b/usr/bin" "$d"
echo TZif2 >"$b/usr/share/zoneinfo/America/Ciudad_Falsa"; echo base >"$b/etc/hostname"; echo tool >"$b/usr/bin/tool"; ln -s tool "$b/usr/bin/same-link"
ln -s tool "$b/usr/bin/moved-link"
cp -a "$b" "$i"
mkdir -p "$i/var/log/apt" "$i/usr/lib/new"; echo "Commandline: apt-get install docker.io" >"$i/var/log/apt/history.log"; echo lib >"$i/usr/lib/new/x.so"
echo changed >"$i/etc/hostname"                                # same name, other bytes
printf 'tool' >"$i/usr/bin/tool2"; touch -r "$b/usr/bin/tool" "$i/usr/bin/tool2"
echo TOOL >"$i/usr/bin/tool"; touch -r "$b/usr/bin/tool" "$i/usr/bin/tool"   # same size and time, other bytes: still changed
ln -sfn /home/someone/build "$i/usr/bin/moved-link"; ln -s /home/someone/x "$i/usr/bin/new-link"
# verification 0.5 VS3: the root's own run/ and dev/ (mount points, but files left there are on the card), a new empty folder, a FIFO,
# and a base file that became a folder
mkdir -p "$b/run" "$b/dev" "$i/run/x" "$i/dev" "$i/var/lib/empty-new"; echo y >"$i/run/x/y"; echo n >"$i/dev/note"; mkfifo "$i/var/lib/pipe"
echo f >"$b/etc/became"; mkdir "$i/etc/became"; echo z >"$i/etc/became/z"
python3 -I "$R/release/sd-image/added.py" "$b" "$i" "$d" >"$tmp/s" 2>&1 || fail "added.py failed: $(tail -2 "$tmp/s")"
for f in run/x/y dev/note etc/became/z; do [ -f "$d/$f" ] && ok "added under the root's own folders too: $f, copied (verification 0.5 VS3)" || fail "$f not copied"; done
grep -qx 'var/lib/empty-new/' "$d/.added-names.txt" && grep -q '^var/lib/pipe ' "$d/.added-names.txt" && grep -qx 'run/x/' "$d/.added-names.txt" &&
  ok "a new folder (empty or not) and a FIFO: their names are listed" || fail "a new folder or a FIFO left out: $(cat "$d/.added-names.txt" 2>&1)"
for f in var/log/apt/history.log usr/lib/new/x.so etc/hostname usr/bin/tool2 usr/bin/tool; do [ -f "$d/$f" ] && ok "added or changed: $f, copied" || fail "$f not copied"; done
[ ! -e "$d/usr/share/zoneinfo/America/Ciudad_Falsa" ] && ok "the base's own file, untouched (its zone catalog): left out" || fail "an untouched base file was copied"
grep -qx 'usr/bin/moved-link -> /home/someone/build' "$d/.added-names.txt" && grep -qx 'usr/bin/new-link -> /home/someone/x' "$d/.added-names.txt" &&
  ! grep -q same-link "$d/.added-names.txt" && ok "new or changed symlinks listed with their target; the base's own left out" || fail "symlinks: $(cat "$d/.added-names.txt" 2>&1)"
echo; [ "$failures" = 0 ] && echo "added: all green" || echo "added: $failures failed"; exit "$failures"
