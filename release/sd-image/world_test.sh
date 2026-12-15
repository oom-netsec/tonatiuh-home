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
# a minimal valid TZif (version 2): header, no transitions, one type (UTC), its abbreviation, then the same for v2 and a footer
import struct
def tzif():
    h = lambda: b"TZif2" + bytes(15) + struct.pack(">6l", 0, 0, 0, 0, 1, 4)
    body = struct.pack(">lBB", 0, 0, 0) + b"UTC\0"
    return h() + body + h() + body + b"\nUTC0\n"
TZ = tzif()
def z(n, bad=False):
    b = io.BytesIO()
    with zipfile.ZipFile(b, "w", zipfile.ZIP_STORED) as f:
        for i in range(n):
            f.writestr("America/Ciudad_Falsa" if i == 7 else f"Area/City_{i}", b"NOTZ" if bad and i == 3 else TZ)
    return b.getvalue()
# audit 0.5 S10: a zip whose entries only start with «TZif» (text after it, not a TZif header) is not Go's catalog, and neither is
# one with bytes between its last entry and its central directory
def fake(n):
    b = io.BytesIO()
    with zipfile.ZipFile(b, "w", zipfile.ZIP_STORED) as f:
        for i in range(n): f.writestr(f"Area/City_{i}", b"TZif wifi Ciudad_Falsa")
    return b.getvalue()
def gap(n):
    d = z(n); e = d.rfind(b"PK\x01\x02"); first_cd = d.find(b"PK\x01\x02")
    import struct as st
    size, off = st.unpack("<II", d[-22 + 12:-22 + 20])
    d = d[:first_cd] + b"Ciudad_Falsa hidden" + d[first_cd:]
    return d[:-22] + d[-22:-22 + 16] + st.pack("<I", off + 19) + d[-2:]
open(f"{sys.argv[1]}/notes.bin", "wb").write(b"\x7fELF head " + fake(101) + b" tail")
# verification 0.5 VS5: valid TZif data with the term after it: a minimal version-1 header (one type, one character), and a whole v2
def after(data):
    b = io.BytesIO()
    with zipfile.ZipFile(b, "w", zipfile.ZIP_STORED) as f:
        for i in range(101): f.writestr(f"Area/City_{i}", data + b"Ciudad_Falsa")
    return b.getvalue()
v1 = b"TZif\0" + bytes(15) + struct.pack(">6l", 0, 0, 0, 0, 1, 1) + struct.pack(">lBB", 0, 0, 0) + b"\0"
open(f"{sys.argv[1]}/tail1.bin", "wb").write(b"\x7fELF head " + after(v1) + b" tail")
open(f"{sys.argv[1]}/tail2.bin", "wb").write(b"\x7fELF head " + after(TZ) + b" tail")
open(f"{sys.argv[1]}/gap.bin", "wb").write(b"\x7fELF head " + gap(150) + b" tail")
# verification 0.5b XS4: the term as a v2 footer (free text, or letters too long for a zone name): not a TZ string, not Go's catalog
for name, foot in (("foot1", b"Ciudad_Falsa"), ("foot2", b"CiudadFalsa3")):
    b = io.BytesIO()
    with zipfile.ZipFile(b, "w", zipfile.ZIP_STORED) as f:
        for i in range(101): f.writestr(f"Area/City_{i}", TZ[:-6] + b"\n" + foot + b"\n")
    open(f"{sys.argv[1]}/{name}.bin", "wb").write(b"\x7fELF head " + b.getvalue() + b" tail")
for name, data in (("go", z(150)), ("notz", z(150, True)), ("few", z(20))):
    open(f"{sys.argv[1]}/{name}.bin", "wb").write(b"\x7fELF head " + data + b" tail")
import os   # the same binary inside a packed layer and inside an engine layer
for d in ("x.d/abc.tar.d/servicio", "var/lib/docker/overlay2/0123abcd/diff/servicio"):
    os.makedirs(os.path.dirname(f"{sys.argv[1]}/{d}"), exist_ok=True); open(f"{sys.argv[1]}/{d}", "wb").write(b"\x7fELF head " + z(150) + b" tail")
PY
# archives check.sh unpacked (with <file>.d): a tar with an owner's name in its header, a gzip with a name in its header
mkdir -p "$tmp/w"; echo hi >"$tmp/w/f"; tar -C "$tmp/w" --owner=Ciudad_Falsa:1000 --group=0 -cf "$t/p.tar" f; mkdir "$t/p.tar.d"
cp "$tmp/w/f" "$tmp/w/Ciudad_Falsa.txt"; gzip -c "$tmp/w/Ciudad_Falsa.txt" >"$t/q.gz"; mkdir "$t/q.gz.d"
mkdir -p "$tmp/w/usr/share/zoneinfo/America" "$tmp/w/etc"; echo TZif2 >"$tmp/w/usr/share/zoneinfo/America/Ciudad_Falsa"
ln -s ../usr/share/zoneinfo/America/Ciudad_Falsa "$tmp/w/etc/localtime"; ln -s America/Ciudad_Falsa "$tmp/w/usr/share/zoneinfo/Otra"
tar -C "$tmp/w" -cf "$t/x.d/lay.tar" usr etc; mkdir -p "$t/x.d/lay.tar.d"
tar -C "$tmp/w" -cf "$t/r.tar" f   # no r.tar.d: it was not unpacked, it stays as it is
# audit 0.5 S9: a plain tar's header with bytes after the NUL that ends its owner's name: they are read too
tar -C "$tmp/w" --owner=root:0 --group=0 -cf "$t/n.tar" f; mkdir "$t/n.tar.d"
python3 -I - "$t/n.tar" <<'PY3'
import sys
p = sys.argv[1]; b = bytearray(open(p, "rb").read()); b[265 + 5:265 + 17] = b"Ciudad_Falsa"; b[148:156] = b"        "
b[148:156] = b"%06o\0 " % sum(b[0:512]); open(p, "wb").write(b)
PY3
# verification 0.5 VS5: the same in a GNU header (after 345, and its last bytes) and in an old v7 header (everything after 257)
for c in gnu-345 gnu-spare v7-tail; do
  tar -C "$tmp/w" --owner=root:0 --group=0 -cf "$t/$c.tar" f; mkdir "$t/$c.tar.d"
  python3 -I - "$t/$c.tar" "$c" <<'PY4'
import sys
p, c = sys.argv[1:]; b = bytearray(open(p, "rb").read())
if c == "v7-tail": b[257:265] = bytes(8); b[400:412] = b"Ciudad_Falsa"
else: b[257:265] = b"ustar  \0"; o = 345 if c == "gnu-345" else 499; b[o:o + 13] = b"\0Ciudad_Falsa"   # after a NUL: tarfile stops there
b[148:156] = b"        "; b[148:156] = b"%06o\0 " % sum(b[0:512]); open(p, "wb").write(b)
PY4
done
# audit 0.5 S4: an archive whose <file>.d check.sh did not unpack (not in its list) is not read through its headers: it stays whole
tar -C "$tmp/w" -cf "$t/u.tar" f; mkdir "$t/u.tar.d"
# verification 0.5 VS4: a layer whose usr is a symlink out of the tree: nothing is deleted through it
mkdir -p "$t/x.d/sym.tar.d" "$tmp/outside3/share/zoneinfo" "$tmp/outside3/share/doc/tzdata" "$tmp/outside3/share/ieee-data"
echo TZif2 >"$tmp/outside3/share/zoneinfo/x"; echo x | gzip >"$tmp/outside3/share/doc/tzdata/changelog.gz"
[ -z "${oui:-}" ] || cp "$oui" "$tmp/outside3/share/ieee-data/oui.txt"; ln -s "$tmp/outside3" "$t/x.d/sym.tar.d/usr"
# 0.5: the engine in the image keeps each layer unpacked, var/lib/docker/overlay2/<id>/diff: a layer too
# only the image root's var/lib/docker: decoys elsewhere (srv/xvar/…, or a var/lib/docker nested deeper) keep their zoneinfo
for o in var/lib/docker srv/xvar/lib/docker raiz/var/lib/docker; do
  mkdir -p "$t/$o/overlay2/0123abcd/diff/usr/share/zoneinfo/America" "$t/$o/overlay2/0123abcd/work/usr/share/zoneinfo"
  echo "TZif2 Ciudad_Falsa" >"$t/$o/overlay2/0123abcd/diff/usr/share/zoneinfo/America/Ciudad_Falsa"; echo "TZif2 Ciudad_Falsa" >"$t/$o/overlay2/0123abcd/work/usr/share/zoneinfo/x"
done
# 0.5: the engine's tar-split (layerdb/sha256/<id>/tar-split.json.gz, unpacked by check.sh to <file>.d/): the layer's tar headers,
# base64 in JSON. Read as decoded headers instead (the world's members left out), and each entry has to be in the layer's diff
tarsplit() { # <layer id> <cache id> <case>: a layer tar → its tar-split, as the engine writes it
  python3 -I - "$t" "$1" "$2" "$3" <<'PY2'
import base64, io, json, os, sys, tarfile
t, lid, cache, case = sys.argv[1:]
diff = f"{t}/var/lib/docker/overlay2/{cache}/diff"; os.makedirs(f"{diff}/etc", exist_ok=True)
open(f"{diff}/etc/hostname", "w").write("box\n")
import gzip as _gz; gz = _gz.compress(b"inner\n", mtime=0); open(f"{diff}/etc/notes.gz", "wb").write(gz); os.makedirs(f"{diff}/etc/notes.gz.d", exist_ok=True)
b = io.BytesIO()
with tarfile.open(fileobj=b, mode="w", format=tarfile.PAX_FORMAT) as a:
    def add(name, data=b"", kind=tarfile.REGTYPE, uname="root"):
        i = tarfile.TarInfo(name); i.type = kind; i.size = len(data); i.uname = uname; a.addfile(i, io.BytesIO(data) if data else None)
    add("etc", kind=tarfile.DIRTYPE); add("etc/hostname", b"box\n", uname="Ciudad_Falsa" if case == "term" else "root")
    add("etc/notes.gz", gz)   # an archive check.sh unpacked in the layer: world.py reads it through its headers later, the match comes first
    add("usr/share/zoneinfo/America/Ciudad_Falsa", b"TZif2")   # the world's: left out of the decoded headers
    if case == "extra": add("etc/riding-along", b"x")
    if case == "size": add("etc/hostname", b"box, but longer\n")
    if case == "worldowner": add("usr/share/zoneinfo/Europe/Otra", b"TZif2", uname="Ciudad_Falsa")   # a catalog member's owner is still read
    # audit 0.5 S19: entries the layer's diff does not match in kind, and header fields that must reach the decoded headers
    if case == "whiteout": add("etc/.wh.gone")                       # hides a name the diff does not hold
    if case == "dirmismatch": add("etc/hostname", kind=tarfile.DIRTYPE)   # a directory entry where the diff has a file
    if case == "symmismatch": i = tarfile.TarInfo("etc/hostname"); i.type = tarfile.SYMTYPE; i.linkname = "x"; a.addfile(i)
    if case == "hardmissing": i = tarfile.TarInfo("etc/hard"); i.type = tarfile.LNKTYPE; i.linkname = "etc/hostname"; a.addfile(i)
    if case == "paxterm": i = tarfile.TarInfo("etc/hostname"); i.size = 4; i.pax_headers = {"comment": "wifi Ciudad_Falsa"}; a.addfile(i, io.BytesIO(b"box\n"))
    if case == "gnameterm": i = tarfile.TarInfo("etc/hostname"); i.size = 4; i.gname = "Ciudad_Falsa"; a.addfile(i, io.BytesIO(b"box\n"))
    if case == "dotdot":   # and a file of that size where it would land, next to the diff: without the name check it would match
        add("../escape", b"x"); open(f"{diff}/../escape", "w").write("x")
    # verification 0.5b XS3: a member behind a chain of extended headers (GNU long name, pax), the term where tarfile reads nothing:
    # after the NUL of the pax header's name (first or middle block), after the long name's NUL, in the pax data's padding; «xname»:
    # as the pax header's own name, which tarfile never gives back (it must reach the decoded headers)
    if case in ("firstterm", "midterm", "longtail", "xpad", "xname"):
        long, body = "etc/" + "l" * 120, b"long\n"; open(f"{diff}/{long}", "wb").write(body); open(f"{diff}/etc/l", "wb").write(body)
        def ext(kind, data, term=b"", at=15):   # an extended header block and its data, padded; term at «at» in its name field
            i = tarfile.TarInfo("././@LongLink" if kind == tarfile.GNUTYPE_LONGNAME else "././@PaxHeader"); i.type = kind; i.size = len(data)
            h = bytearray(i.tobuf(tarfile.GNU_FORMAT)); h[at:at + len(term)] = term; h[148:156] = b"        "; h[148:156] = b"%06o\0 " % sum(h)
            return bytes(h) + data + bytes(-len(data) % 512)
        x = ext(tarfile.XHDTYPE, b"16 comment=okay\n", b"Ciudad_Falsa" if case in ("firstterm", "midterm") else b"")
        if case == "xname": x = ext(tarfile.XHDTYPE, b"16 comment=okay\n", b"Ciudad_Falsa\0\0\0", 0)
        if case == "xpad": x = x[:530] + b"Ciudad_Falsa" + x[542:]
        L = ext(tarfile.GNUTYPE_LONGNAME, long.encode() + (b"\0Ciudad_Falsa" if case == "longtail" else b"\0"))
        i = tarfile.TarInfo("etc/l"); i.size = len(body)
        chain = (b"" if case == "firstterm" else L) + x + i.tobuf(tarfile.USTAR_FORMAT) + body + bytes(-len(body) % 512)
        a.fileobj.write(chain); a.offset += len(chain)
raw = bytearray(b.getvalue())
if case in ("pad", "trailer"):   # a byte that is no header's, where tarfile does not read: in a file's padding, or after the end
    ms = tarfile.open(fileobj=io.BytesIO(bytes(raw))).getmembers(); f = [m for m in ms if m.name == "etc/hostname"][0]
    if case == "pad": raw[f.offset_data + f.size] = ord("X")
    else: pass   # the trailer: separate segments after the last one (below), which tarfile never asks for
def patch(name, off, data):   # change a member's header bytes in place and fix its checksum, so tarfile still reads it
    m = [x for x in tarfile.open(fileobj=io.BytesIO(bytes(raw))).getmembers() if x.name == name][0]; h = m.offset_data - 512
    raw[h + off:h + off + len(data)] = data; raw[h + 148:h + 156] = b"        "
    raw[h + 148:h + 156] = b"%06o\0 " % sum(raw[h:h + 512])
if case == "regsymlink": os.rename(f"{diff}/etc/hostname", f"{diff}/../hostname.same"); os.symlink(os.path.abspath(f"{diff}/../hostname.same"), f"{diff}/etc/hostname")   # a file entry, a symlink in the diff (to a file of the same size)
if case == "nulname": patch("etc/hostname", 13, b"\0Ciudad_Falsa")   # after the NUL that ends the name field
if case == "spare": patch("etc/hostname", 500, b"Ciudad_Fals")       # the 12 spare bytes at the end of a ustar header
if case == "v7tail": patch("etc/hostname", 257, bytes(8)); patch("etc/hostname", 400, b"Ciudad_Falsa")   # an old header, bytes after 257
raw = bytes(raw); out = []; end = 0
for m in tarfile.open(fileobj=io.BytesIO(raw)).getmembers():
    out.append({"type": 2, "payload": base64.b64encode(raw[end:m.offset_data]).decode()})
    out.append({"type": 1, "name": m.name, "size": m.size}); end = m.offset_data + m.size
out.append({"type": 2, "payload": base64.b64encode(raw[end:]).decode()})
if case == "jsonname": [e.update(name="etc/Ciudad_Falsa") for e in out if e.get("name") == "etc/hostname"]   # a JSON name that is not the header's
if case == "jsonkey": [e.update(note="Ciudad_Falsa") for e in out if e.get("name") == "etc/hostname"]   # an extra key in a JSON entry
if case == "unknown": out.insert(-1, {"type": 3, "payload": base64.b64encode(b"Ciudad_Falsa").decode()})   # an entry of an unknown type
if case == "trailer":
    out += [{"type": 2, "payload": base64.b64encode(bytes(20480)).decode()}, {"type": 2, "payload": base64.b64encode(b"X" + bytes(511)).decode()}]
d = f"{t}/var/lib/docker/image/overlay2/layerdb/sha256/{lid}"; os.makedirs(f"{d}/tar-split.json.gz.d", exist_ok=True)
open(f"{d}/cache-id", "w").write(cache)
open(f"{d}/tar-split.json.gz.d/tar-split.json", "w").write("".join(json.dumps(e) + "\n" for e in out))
PY2
}
tarsplit aaaa1111 cache1 term
# audit 0.5 S11, S12: only the folders check.sh unpacked count (its list, the second argument); a plain folder named *.tar.d is not a
# layer, and a symlink named diff or *.tar.d is never followed (its target, outside the tree, stays untouched)
mkdir -p "$t/etc/decoy.tar.d/usr/share/zoneinfo" "$tmp/outside/usr/share/zoneinfo"; echo "TZif2 Ciudad_Falsa" >"$t/etc/decoy.tar.d/usr/share/zoneinfo/x"
echo "TZif2 Ciudad_Falsa" >"$tmp/outside/usr/share/zoneinfo/x"
mkdir -p "$t/var/lib/docker/overlay2/link1" "$t/opt"; ln -s "$tmp/outside" "$t/var/lib/docker/overlay2/link1/diff"; ln -s "$tmp/outside" "$t/opt/pkg.tar.d"
mkdir -p "$tmp/outside2" "$t/var/lib/docker/overlay2/zl/diff/usr/share"; echo TZif2 >"$tmp/outside2/x"; ln -s "$tmp/outside2" "$t/var/lib/docker/overlay2/zl/diff/usr/share/zoneinfo"
{ find "$t" -type d \( -name '*.tar.d' -o -name '*.gz.d' \) ! -path "$t/etc/decoy.tar.d" ! -path "$t/u.tar.d" | sort; echo "$t/opt/pkg.tar.d"; echo "$t/x.d/sym.tar.d"; } >"$tmp/unpacked"
python3 -I "$R/release/sd-image/world.py" "$t" "$tmp/unpacked" >"$tmp/out" || fail "world.py failed: $(tail -2 "$tmp/out")"
[ -e "$t/etc/decoy.tar.d/usr/share/zoneinfo/x" ] && ok "a plain folder named *.tar.d that check.sh did not unpack: not a layer, kept" || fail "a plain *.tar.d folder was taken as a layer"
[ -e "$tmp/outside/usr/share/zoneinfo/x" ] && ok "a symlink named diff or *.tar.d is not followed: its target outside the tree is untouched" || fail "world.py deleted outside the tree through a symlink"
[ -e "$tmp/outside2/x" ] && [ -L "$t/var/lib/docker/overlay2/zl/diff/usr/share/zoneinfo" ] && ok "a layer's usr/share/zoneinfo that is a symlink is not followed (S19)" || fail "world.py followed a zoneinfo symlink out of the tree"
[ -e "$tmp/outside3/share/zoneinfo/x" ] && [ -e "$tmp/outside3/share/doc/tzdata/changelog.gz" ] && { [ -z "${oui:-}" ] || [ -e "$tmp/outside3/share/ieee-data/oui.txt" ]; } &&
  ok "a layer's usr that is a symlink out of the tree: nothing deleted through it (verification 0.5 VS4)" || fail "world.py deleted outside the tree through a symlinked usr"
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
! grep -q Ciudad_Falsa "$t/x.d/abc.tar.d/servicio" "$t/var/lib/docker/overlay2/0123abcd/diff/servicio" && ok "and inside a packed layer and an engine layer" || fail "Go's catalog left in a layer's binary"
grep -q Ciudad_Falsa "$t/notes.bin" && ok "a zip of «TZif» text entries (no TZif header): not Go's catalog, kept" || fail "a fake zone catalog was cut out"
grep -q 'Ciudad_Falsa hidden' "$t/gap.bin" && ok "bytes between the last entry and the central directory: not cut with the catalog" || fail "a gap before the central directory was cut"
grep -q Ciudad_Falsa "$t/notz.bin" && ok "a zip with an entry that is not TZif: kept" || fail "a zip that is not the zone catalog was cut"
grep -q Ciudad_Falsa "$t/few.bin" && ok "a zip of only a few TZif entries: kept" || fail "a small zip was cut"
[ ! -e "$t/p.tar" ] && grep -qx Ciudad_Falsa "$t/p.tar.headers.txt" && ok "an unpacked tar: read through its headers (the owner's name)" || fail "the tar's headers: $(cat "$t/p.tar.headers.txt" 2>&1)"
[ ! -e "$t/q.gz" ] && grep -qx Ciudad_Falsa.txt "$t/q.gz.headers.txt" && ok "an unpacked gzip: read through its header (its name)" || fail "the gzip's header: $(cat "$t/q.gz.headers.txt" 2>&1)"
grep -q 'zoneinfo/America/Ciudad_Falsa$' "$t/x.d/lay.tar.headers.txt" && ok "a layer's headers: a link from outside the catalog into it is read" || fail "etc/localtime's target was not in the headers"
! grep -qx 'usr/share/zoneinfo/America/Ciudad_Falsa' "$t/x.d/lay.tar.headers.txt" && ! grep -qx 'America/Ciudad_Falsa' "$t/x.d/lay.tar.headers.txt" &&
  ok "a layer's headers: the catalog's own names and link targets are not" || fail "the catalog's names are in the headers: $(cat "$t/x.d/lay.tar.headers.txt")"
kept r.tar "a tar that was not unpacked: kept, packed bytes and all"
[ -e "$t/u.tar" ] && [ ! -e "$t/u.tar.headers.txt" ] && ok "a tar with a <file>.d check.sh did not unpack: kept whole, not read as one it opened (audit 0.5 S4)" || fail "a <file>.d outside check.sh's list counted as unpacked"
for c in gnu-345 gnu-spare v7-tail; do grep -aq Ciudad_Falsa "$t/$c.tar.headers.txt" 2>/dev/null && ok "a $c header's unread bytes are read too (verification 0.5 VS5)" || fail "$c: the header's unread bytes were dropped"; done
grep -q Ciudad_Falsa "$t/foot1.bin" && grep -q CiudadFalsa3 "$t/foot2.bin" && ok "TZif entries whose footer is not a POSIX TZ string (free text, a name past 6 letters): not Go's catalog, kept (verification 0.5b XS4)" || fail "TZif entries with a free-text footer were cut out"
grep -q Ciudad_Falsa "$t/tail1.bin" && grep -q Ciudad_Falsa "$t/tail2.bin" && ok "TZif data followed by anything (v1 and v2): not Go's catalog, kept (verification 0.5 VS5)" || fail "TZif entries with bytes after them were cut out"
grep -aq Ciudad_Falsa "$t/n.tar.headers.txt" 2>/dev/null && ok "a plain tar's header: bytes after a field's NUL are read too" || fail "bytes after a header field's NUL were dropped"
h=$t/var/lib/docker/image/overlay2/layerdb/sha256/aaaa1111/tar-split.headers.txt
[ ! -e "$t/var/lib/docker/image/overlay2/layerdb/sha256/aaaa1111/tar-split.json.gz.d" ] && grep -qx 'etc/hostname' "$h" && grep -qx 'Ciudad_Falsa' "$h" &&
  ok "the engine's tar-split: read as its decoded headers (names, owners), the base64 JSON out" || fail "tar-split: $(cat "$h" 2>&1 | head -5)"
! grep -q zoneinfo "$h" && ok "and its world members (the zone catalog) left out, as in a layer" || fail "the zone catalog is in the decoded headers"
for c in extra size dotdot pad trailer nulname spare v7tail jsonkey unknown whiteout dirmismatch symmismatch hardmissing regsymlink firstterm midterm longtail xpad; do   # an entry the diff does not match, a name out of it, bytes read nowhere: fail
  rm -rf "$t/var/lib/docker/image/overlay2/layerdb"; tarsplit "bbbb$c" "cache-$c" "$c"
  python3 -I "$R/release/sd-image/world.py" "$t" "$tmp/unpacked" >"$tmp/out2" 2>&1 && fail "a tar-split entry that is not in the layer ($c) passed" ||
    { grep -q "tar-split of layer bbbb$c: .*\(riding-along\|hostname\|escape.*out of the layer\|not NUL\|after its end\|spare\|v7\|key\|type\|wh.gone\|etc/hard\)" "$tmp/out2" && ok "tar-split, $c: fails, naming the layer" || fail "$c: $(cat "$tmp/out2")"; }
done
# audit 0.5 S9: a zone catalog member's owner, group, link target and pax records are still read (only its name is the world's)
rm -rf "$t/var/lib/docker/image/overlay2/layerdb"; tarsplit cccc1111 cache-w worldowner; python3 -I "$R/release/sd-image/world.py" "$t" "$tmp/unpacked" >/dev/null 2>&1
grep -qx Ciudad_Falsa "$t/var/lib/docker/image/overlay2/layerdb/sha256/cccc1111/tar-split.headers.txt" 2>/dev/null &&
  ok "a zone catalog member's owner is still in the decoded headers" || fail "a catalog member's owner was dropped with its name"
for c in paxterm gnameterm jsonname xname; do   # a pax record, a group name and the JSON's own name (audit 0.5 S9) reach the decoded headers
  rm -rf "$t/var/lib/docker/image/overlay2/layerdb"; tarsplit "eeee$c" "cache-$c" "$c"; python3 -I "$R/release/sd-image/world.py" "$t" "$tmp/unpacked" >/dev/null 2>&1
  grep -aq Ciudad_Falsa "$t/var/lib/docker/image/overlay2/layerdb/sha256/eeee$c/tar-split.headers.txt" 2>/dev/null && ok "tar-split, $c: in the decoded headers" || fail "tar-split, $c: not in the decoded headers"
done
# a tar-split that check.sh did not unpack (no .d next to it) is a problem, not skipped
rm -rf "$t/var/lib/docker/image/overlay2/layerdb"; mkdir -p "$t/var/lib/docker/image/overlay2/layerdb/sha256/dddd1111"; echo x | gzip >"$t/var/lib/docker/image/overlay2/layerdb/sha256/dddd1111/tar-split.json.gz"
python3 -I "$R/release/sd-image/world.py" "$t" "$tmp/unpacked" >"$tmp/out2" 2>&1 && fail "a tar-split nobody unpacked passed" ||
  { grep -q 'dddd1111.*not unpacked' "$tmp/out2" && ok "a tar-split check.sh did not unpack: a problem, not skipped" || fail "no .d: $(cat "$tmp/out2")"; }
rm -rf "$t/var/lib/docker/image/overlay2/layerdb"
v=$(sed -n 's/^ *oui) *v=\([0-9]*\);.*/\1/p' "$R/release/tools/fetch.sh")
grep -q "^OUI = (\"$v\"," "$R/release/sd-image/world.py" && ok "world.py pins the oui.txt of fetch.sh's version ($v)" || fail "world.py's OUI is not fetch.sh's version $v: change its sum with it"

echo; [ "$failures" = 0 ] && echo "world: all green" || echo "world: $failures failed"; exit "$failures"
