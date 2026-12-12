#!/bin/bash
# world.py: only the world's data leaves the SD check's copy, only where it was decided (inside a layer, <name>.tar.d), and every
# unpacked archive is read through what it holds and its headers. With a tree built here.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "world.py"
t=$tmp/t; L=$t/x.d/abc.tar.d; mkdir -p "$L/usr/share/zoneinfo/America" "$L/usr/share/doc/tzdata" "$L/usr/share/doc/otro" "$L/var/lib/dpkg/status.d" \
  "$L/usr/share/ieee-data" "$t/usr/share/zoneinfo" "$L/etc"
echo "TZif2 Ciudad_Falsa" >"$L/usr/share/zoneinfo/America/Ciudad_Falsa"; echo "TZif2 Ciudad_Falsa" >"$t/usr/share/zoneinfo/Ciudad_Falsa"
echo "Ciudad_Falsa" | gzip >"$L/usr/share/doc/tzdata/changelog.gz"; mkdir "$L/usr/share/doc/tzdata/changelog.gz.d"
echo "Ciudad_Falsa" | gzip >"$L/usr/share/doc/otro/changelog.gz"
echo "0 usr/share/zoneinfo/America/Ciudad_Falsa" >"$L/var/lib/dpkg/status.d/tzdata.md5sums"; echo "Ciudad_Falsa" >"$L/var/lib/dpkg/status.d/otro.md5sums"
echo "Ciudad_Falsa" >"$L/etc/hostname"
oui=$("$R/release/tools/fetch.sh" oui 2>/dev/null) && cp "$oui" "$L/usr/share/ieee-data/oui.txt"
mkdir -p "$t/y.d/def.tar.d/usr/share/ieee-data"; echo "Ciudad_Falsa" >"$t/y.d/def.tar.d/usr/share/ieee-data/oui.txt"
# an ELF with Go's zone catalog (a stored zip of TZif entries), one with a zip that is not it, one with too few entries
python3 -I - "$t" <<'PY'
import io, sys, zipfile
def z(n, bad=False):
    b = io.BytesIO()
    with zipfile.ZipFile(b, "w", zipfile.ZIP_STORED) as f:
        for i in range(n):
            f.writestr("America/Ciudad_Falsa" if i == 7 else f"Area/City_{i}", b"NOTZ" if bad and i == 3 else b"TZif2 data")
    return b.getvalue()
for name, data in (("go", z(150)), ("notz", z(150, True)), ("few", z(20))):
    open(f"{sys.argv[1]}/{name}.bin", "wb").write(b"\x7fELF head " + data + b" tail")
PY
# archives check.sh unpacked (with <file>.d): a tar with an owner's name in its header, a gzip with a name in its header
mkdir -p "$tmp/w"; echo hi >"$tmp/w/f"; tar -C "$tmp/w" --owner=Ciudad_Falsa:1000 --group=0 -cf "$t/p.tar" f; mkdir "$t/p.tar.d"
cp "$tmp/w/f" "$tmp/w/Ciudad_Falsa.txt"; gzip -c "$tmp/w/Ciudad_Falsa.txt" >"$t/q.gz"; mkdir "$t/q.gz.d"
mkdir -p "$tmp/w/usr/share/zoneinfo/America" "$tmp/w/etc"; echo TZif2 >"$tmp/w/usr/share/zoneinfo/America/Ciudad_Falsa"
ln -s ../usr/share/zoneinfo/America/Ciudad_Falsa "$tmp/w/etc/localtime"; ln -s America/Ciudad_Falsa "$tmp/w/usr/share/zoneinfo/Otra"
tar -C "$tmp/w" -cf "$t/x.d/lay.tar" usr etc; mkdir -p "$t/x.d/lay.tar.d"
tar -C "$tmp/w" -cf "$t/r.tar" f   # no r.tar.d: it was not unpacked, it stays as it is
# 0.5: the engine in the image keeps each layer unpacked, var/lib/docker/overlay2/<id>/diff: a layer too
# only the image root's var/lib/docker: decoys elsewhere (srv/xvar/…, or a var/lib/docker nested deeper) keep their zoneinfo
for o in var/lib/docker srv/xvar/lib/docker raiz/var/lib/docker; do
  mkdir -p "$t/$o/overlay2/0123abcd/diff/usr/share/zoneinfo/America" "$t/$o/overlay2/0123abcd/work/usr/share/zoneinfo"
  echo "TZif2 Ciudad_Falsa" >"$t/$o/overlay2/0123abcd/diff/usr/share/zoneinfo/America/Ciudad_Falsa"; echo "TZif2 Ciudad_Falsa" >"$t/$o/overlay2/0123abcd/work/usr/share/zoneinfo/x"
done
python3 -I "$R/release/sd-image/world.py" "$t" >"$tmp/out" || fail "world.py failed: $(tail -2 "$tmp/out")"
gone() { [ ! -e "$t/$1" ] && ok "$2" || fail "$2: still there"; }; kept() { [ -e "$t/$1" ] && ok "$2" || fail "$2: taken out"; }
gone x.d/abc.tar.d/usr/share/zoneinfo "the zone catalog in a layer: out"
kept usr/share/zoneinfo/Ciudad_Falsa "a zone catalog outside a layer: kept"
gone var/lib/docker/overlay2/0123abcd/diff/usr/share/zoneinfo "the zone catalog in an unpacked layer of the engine (overlay2/<id>/diff): out"
kept var/lib/docker/overlay2/0123abcd/work/usr/share/zoneinfo/x "under overlay2/<id>, only diff is a layer: kept"
kept srv/xvar/lib/docker/overlay2/0123abcd/diff/usr/share/zoneinfo "a decoy diff outside the root's var/lib/docker (srv/xvar/…): kept"
kept raiz/var/lib/docker/overlay2/0123abcd/diff/usr/share/zoneinfo "a var/lib/docker nested deeper than the root: kept"
gone x.d/abc.tar.d/usr/share/doc/tzdata/changelog.gz "tzdata's changelog: out"
gone x.d/abc.tar.d/usr/share/doc/tzdata/changelog.gz.d "and its unpacked copy: out"
kept x.d/abc.tar.d/usr/share/doc/otro/changelog.gz "another package's changelog: kept"
gone x.d/abc.tar.d/var/lib/dpkg/status.d/tzdata.md5sums "tzdata's file list: out"
kept x.d/abc.tar.d/var/lib/dpkg/status.d/otro.md5sums "another package's file list: kept"
kept x.d/abc.tar.d/etc/hostname "anything else in the layer: kept"
if [ -n "${oui:-}" ]; then gone x.d/abc.tar.d/usr/share/ieee-data/oui.txt "the pinned OUI registry: out"; else fail "release/tools/fetch.sh oui did not give the registry"; fi
kept y.d/def.tar.d/usr/share/ieee-data/oui.txt "an oui.txt that is not the pinned one: kept"
grep -q Ciudad_Falsa "$t/go.bin" && fail "Go's zone catalog was not cut out of the ELF" || ok "Go's zone catalog: cut out of the ELF"
grep -q '^.ELF head  tail$' "$t/go.bin" && ok "and the rest of the ELF is kept" || fail "the rest of the ELF changed"
grep -q Ciudad_Falsa "$t/notz.bin" && ok "a zip with an entry that is not TZif: kept" || fail "a zip that is not the zone catalog was cut"
grep -q Ciudad_Falsa "$t/few.bin" && ok "a zip of only a few TZif entries: kept" || fail "a small zip was cut"
[ ! -e "$t/p.tar" ] && grep -qx Ciudad_Falsa "$t/p.tar.headers.txt" && ok "an unpacked tar: read through its headers (the owner's name)" || fail "the tar's headers: $(cat "$t/p.tar.headers.txt" 2>&1)"
[ ! -e "$t/q.gz" ] && grep -qx Ciudad_Falsa.txt "$t/q.gz.headers.txt" && ok "an unpacked gzip: read through its header (its name)" || fail "the gzip's header: $(cat "$t/q.gz.headers.txt" 2>&1)"
grep -q 'zoneinfo/America/Ciudad_Falsa$' "$t/x.d/lay.tar.headers.txt" && ok "a layer's headers: a link from outside the catalog into it is read" || fail "etc/localtime's target was not in the headers"
! grep -qx 'usr/share/zoneinfo/America/Ciudad_Falsa' "$t/x.d/lay.tar.headers.txt" && ! grep -qx 'America/Ciudad_Falsa' "$t/x.d/lay.tar.headers.txt" &&
  ok "a layer's headers: the catalog's own names and link targets are not" || fail "the catalog's names are in the headers: $(cat "$t/x.d/lay.tar.headers.txt")"
kept r.tar "a tar that was not unpacked: kept, packed bytes and all"
v=$(sed -n 's/^ *oui) *v=\([0-9]*\);.*/\1/p' "$R/release/tools/fetch.sh")
grep -q "^OUI = (\"$v\"," "$R/release/sd-image/world.py" && ok "world.py pins the oui.txt of fetch.sh's version ($v)" || fail "world.py's OUI is not fetch.sh's version $v: change its sum with it"

echo; [ "$failures" = 0 ] && echo "world: all green" || echo "world: $failures failed"; exit "$failures"
