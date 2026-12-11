#!/bin/bash
# Nothing from the laptop that built it goes into what is published: not its $HOME, its user, its host name, nor build paths
# (the tonatiuh-producto cache, the build temporaries). It looks everywhere: the content of each file, tars also raw (their
# headers carry uname and gname), the names of files and folders, the target of each link, and inside tar, gzip, xz, zstd,
# bzip2, zip and cpio (newc, crc, odc; with what follows its trailer, as in an initramfs) at any depth (the images go as tar → tar.gz → tar of layers), with their metadata (gzip names and comments, zip
# comments), also in UTF-16 and in base64. Fails closed: what it cannot read or open, a compressed format or archive it does not
# know (7z, lz4, lzma, lzop, compress, lzip, binary cpio, ar, or a cpio without the cpio tool), and data after a tar's end, is red.
# shortcut: brotli has no magic number, so a brotli stream reads as opaque data; open it if one ever ships.
# Under sudo (check.sh's documented run) the laptop's user and home are those of who called sudo, not root's.
# Usage: clean.sh <folder or file>   Exits 0 if clean; otherwise says where (file!inside!the!tar).
# Only in the tests (with TONATIUH_TEST=1): TONATIUH_PRIVATE_TERMS="<terms>" instead of this laptop's, TONATIUH_CPIO=<the cpio tool>.
# (TONATIUH_PRUEBA and TONATIUH_PRIVADOS, the old names, still work.)
set -uo pipefail
export LC_ALL=C
target=${1:?usage: clean.sh <folder or file>}
# the same rule as build.sh: anything else (a path, a bare word) would exempt what it names
[ -z "${TONATIUH_REPO_URL:-}" ] || [[ $TONATIUH_REPO_URL =~ ^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~-]+)+/$ ]] ||
  { echo "TONATIUH_REPO_URL is not an https URL of a repository ending in «/»: nothing is checked" >&2; exit 2; }
tmp=$(mktemp -d); trap 'chmod -R u+rwX "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT
test_mode=${TONATIUH_TEST:-${TONATIUH_PRUEBA:-}}; private_terms=${TONATIUH_PRIVATE_TERMS:-${TONATIUH_PRIVADOS:-}}
cpio_bin=cpio; [ "$test_mode" != 1 ] || cpio_bin=${TONATIUH_CPIO:-cpio}
if [ "$test_mode" = 1 ] && [ -n "$private_terms" ]; then printf '%s\n' $private_terms >"$tmp/terms"
else
  user=$(id -un) home=$HOME
  if [ "$(id -u)" = 0 ] && [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != root ]; then
    user=$SUDO_USER home=$(getent passwd "$SUDO_USER" | cut -d: -f6)
    [ -n "$home" ] || { echo "cannot find the home of $SUDO_USER" >&2; exit 2; }
  fi
  { echo "$home"; echo "$user"; h=$(hostname 2>/dev/null); case $h in '' | localhost*) ;; *) echo "$h"; echo "${h%%.*}" ;; esac; } | sort -u >"$tmp/terms"
fi
# the cache folder and build.sh's temporary folder (their names on disk)
printf '%s\n' ".cache/tonatiuh-producto" "/tmp/construir." >>"$tmp/terms"
# each term in base64, as the guardian does: all 3 alignments, only the part that does not depend on its surroundings
while IFS= read -r t; do
  for v in "$t" "${t,,}"; do
    for k in 0 1 2; do
      b=$(printf '%s%s' "$(head -c "$k" /dev/zero | tr '\0' x)" "$v" | base64 -w0)
      len=$(( (k + ${#v}) / 3 * 4 )) skip=$(( k == 0 ? 0 : k + 1 ))
      [ $((len - skip)) -ge 8 ] && echo "${b:skip:len-skip}"
    done
  done
done <"$tmp/terms" | sort -u >"$tmp/base64"
dirty=0
red() { echo "  ✗ $1"; dirty=1; }
carries() { grep -qiF -f "$tmp/terms"; }   # reads standard input
# TONATIUH_REPO_URL: the public repository's URL, which build.sh links into the binaries (its owner's handle may be one of the
# terms). That exact string, case and all, in a binary (it has a NUL byte), is the one thing allowed to carry a term: it is cut out
# before looking; in text it is never allowed (CONTRIBUTING.md)
unrepo() { if [ -n "${TONATIUH_REPO_URL:-}" ] && grep -qaP '\x00' "$1"; then python3 -I -c 'import os, sys; sys.stdout.buffer.write(open(sys.argv[1], "rb").read().replace(os.environb[b"TONATIUH_REPO_URL"], b""))' "$1"; else cat "$1"; fi; }
# file_carries <file>: 0 carries a term (as is, in UTF-16 or in base64), 1 does not, 2 could not be read
file_carries() {
  local c e; c=$(mktemp "$tmp/c.XXXXXX"); unrepo "$1" >"$c" || { rm -f "$c"; return 2; }
  grep -qaiF -f "$tmp/terms" "$c" || tr -d '\0' <"$c" | grep -qaiF -f "$tmp/terms" || grep -qaF -f "$tmp/base64" "$c"; e=$?; rm -f "$c"; return $e
}
# meta <file> <gz|zip|tar>: for gz and zip, prints what they carry outside their members (every gzip member's extra field, name
# and comment; the zip's comments and extra fields); for tar, fails if there is data after its end (tar -x never looks there)
meta() {
  python3 -I -c '
import sys, tarfile, zipfile, zlib
f, k = sys.argv[1], sys.argv[2]; o = sys.stdout.buffer
if k == "tar":
    with tarfile.open(f, "r:") as t:
        for _ in t: pass
        end = t.offset
    with open(f, "rb") as h:
        h.seek(end)
        while b := h.read(1 << 20):
            if b.strip(b"\0"): sys.exit(3)
elif k == "zip":
    z = zipfile.ZipFile(f); o.write(z.comment + b"\n")
    for i in z.infolist(): o.write(i.comment + b"\n" + i.extra + b"\n")
else:
    with open(f, "rb") as h:
        d = h.read(1 << 20)
        while d[:2] == b"\x1f\x8b":
            fl, p = d[3], 10
            if fl & 4: n = int.from_bytes(d[p:p + 2], "little"); o.write(d[p + 2:p + 2 + n] + b"\n"); p += 2 + n
            for b in (8, 16):
                if fl & b: e = d.index(b"\0", p); o.write(d[p:e] + b"\n"); p = e + 1
            if fl & 2: p += 2
            z, d = zlib.decompressobj(-15), d[p:]
            while not z.eof:
                d = d or h.read(1 << 20)
                if not d: break
                z.decompress(d, 1 << 20); d = z.unconsumed_tail
            d = (z.unused_data + h.read(1 << 20))[8:]
' "$1" "$2" 2>/dev/null
}
# cpio_end <file>: the byte after the first cpio archive (newc, crc or odc) and the zeros that pad it, where an initramfs puts the
# next one; fails on a broken header or a member that climbs out («..»); cpio itself refuses a member under a symlink member
cpio_end() {
  python3 -I -c '
import sys
f = open(sys.argv[1], "rb"); o = 0
def up(x, a): return (x + a - 1) // a * a
while True:
    f.seek(o); m = f.read(6)
    if m in (b"070701", b"070702"):
        h = f.read(104); ns, fs, hl, a = int(h[88:96], 16), int(h[48:56], 16), 110, 4
    elif m == b"070707":
        h = f.read(70); ns, fs, hl, a = int(h[53:59], 8), int(h[59:70], 8), 76, 1
    else: sys.exit(1)
    name = f.read(ns).rstrip(b"\0")
    if name == b"TRAILER!!!": o = up(up(o + hl + ns, a) + fs, a); break
    if b".." in name.split(b"/"): sys.exit(1)
    o = up(up(o + hl + ns, a) + fs, a)
if o > f.seek(0, 2): sys.exit(1)
f.seek(o)
while c := f.read(65536):
    t = c.lstrip(b"\0"); o += len(c) - len(t)
    if t: break
print(o)
' "$1" 2>/dev/null
}
# walk <folder> <prefix for the report> <depth>: everything in it; a folder that cannot be read is red (find fails)
walk() {
  local l x; l=$(mktemp "$tmp/l.XXXXXX")
  find "$1" -mindepth 1 -print0 >"$l" 2>/dev/null || red "${2:-$1}: a folder in it cannot be read"
  while IFS= read -r -d '' x; do check "$x" "$2${x#"$1"/}" "$3"; done <"$l"; rm -f "$l"
}
# kind <file>: by its first bytes (not by the extension)
kind() {
  local m; m=$(od -An -tx1 -N6 "$1" 2>/dev/null | tr -d ' \n')
  case $m in
    1f8b*) echo gz ;; fd377a585a00) echo xz ;; 28b52ffd*) echo zst ;; 425a68*) echo bz2 ;; 504b0304* | 504b0506*) echo zip ;;
    30373037303[127]) echo cpio ;;   # cpio in ASCII: newc, crc, odc
    # 7z, lz4, lzma, compress, lzip, lzop, ar, binary cpio
    377abcaf271c | 04224d18* | 5d00000* | 1f9d* | 1fa0* | 4c5a4950* | 894c5a4f000d | 213c61726368 | c771* | 71c7*) echo unknown ;;
    *) [ "$(od -An -c -j257 -N5 "$1" 2>/dev/null | tr -d ' ')" = ustar ] && echo tar || echo other ;;
  esac
}
# check <path> <name for the report> <depth>
check() {
  local f=$1 name=$2 n=$3 d t
  printf '%s\n' "${name##*!}" | carries && red "$name: the name carries something from the laptop"
  if [ -L "$f" ]; then readlink "$f" | carries && red "$name: the link target carries something from the laptop"; return; fi
  [ -f "$f" ] || return 0
  [ -r "$f" ] || { red "$name: cannot be read"; return; }
  t=$(kind "$f")
  [ "$t" != cpio ] || command -v "$cpio_bin" >/dev/null || t=unknown
  case $t in
    gz | xz | zst | bz2 | zip | tar | cpio)
      [ "$n" -lt 12 ] || { red "$name: nested too deep to check"; return; }   # the real package reaches ~9 (each decompression counts)
      case $t in gz | zip) meta "$f" "$t" | carries && red "$name: its metadata (names, comments) carries something from the laptop" ;; esac
      d=$(mktemp -d "$tmp/t.XXXXXX"); mkdir "$d/a"   # a stream goes to $d/x, an archive's members under $d/a: a member named x hides nothing
      case $t in
        gz) gzip -dc "$f" >"$d/x" ;; xz) xz -dc "$f" >"$d/x" ;; zst) zstd -qdc "$f" >"$d/x" ;; bz2) bzip2 -dc "$f" >"$d/x" ;;
        zip) unzip -qq "$f" -d "$d/a" ;; tar) file_carries "$f" && red "$name: the tar carries something from the laptop (content or headers)"
          meta "$f" tar || red "$name: there is data after the tar's end"
          tar -xf "$f" -C "$d/a" --no-same-owner ;;
        cpio) e=$(cpio_end "$f") && (cd "$d/a" && "$cpio_bin" -id --no-absolute-filenames --no-preserve-owner --quiet) <"$f" && tail -c +$((e + 1)) "$f" >"$d/x" ;;
      esac 2>/dev/null || { red "$name: could not be opened"; rm -rf "$d"; return; }
      chmod -R u+rwX "$d" 2>/dev/null   # what is inside gets read even if it comes without permissions (mode 000)
      case $t in
        zip | tar) walk "$d/a" "$name!" $((n + 1)) ;;
        cpio) walk "$d/a" "$name!" $((n + 1)); [ ! -s "$d/x" ] || check "$d/x" "$name" $((n + 1)) ;;   # what follows the trailer
        *) check "$d/x" "$name!(${t})" $((n + 1)) ;;
      esac
      rm -rf "$d" ;;
    unknown) red "$name: a compressed format it cannot open" ;;
    *) # named like a compressed file but it is not one: there is no telling what it is
      case $(printf '%s' "$f" | tr 'A-Z' 'a-z') in *.tar | *.tgz | *.gz | *.xz | *.zst | *.bz2 | *.zip) red "$name: could not be opened (it is not what its name says)"; return ;; esac
      file_carries "$f"; case $? in 0) red "$name: carries something from the laptop or a build path" ;; 1) ;; *) red "$name: could not be read" ;; esac ;;
  esac
}
if [ -d "$target" ]; then walk "$target" "" 0
else check "$target" "$(basename "$target")" 0; fi
exit "$dirty"
