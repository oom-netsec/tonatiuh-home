"""The SD check's copy of the image, made ready for the guardian: what is the world's and nobody's home leaves the copy (read and
decided at 0.4's close, where each of these carried a city name or matched a term by chance). Only inside the images' layers (a
folder <name>.tar.d that check.sh unpacked, or var/lib/docker/overlay2/<id>/diff, a layer the image's engine keeps unpacked), only
at these paths:
- tzdata's zone catalog, usr/share/zoneinfo/ (as in the SBOMs), and the tzdata package's changelog and file list
- the IEEE OUI registry the discoverer ships, usr/share/ieee-data/oui.txt, only if it is the one release/tools/fetch.sh pins
And in any ELF binary, Go's copy of the zone catalog (time/tzdata: a stored zip whose every entry is TZif data) is cut out.
Every archive check.sh unpacked (<file> next to <file>.d) is then read through what it holds and its headers, written to
<file>.headers.txt (tar: names, owners, link targets, pax records; gzip: name, comment, extra; zip: comments, extra fields;
cpio: nothing, its names are its members'),
instead of its packed bytes, which carry the above again.
Usage: python3 -I world.py <tree>   (changes the tree in place; prints what it took out, one line each)"""
import hashlib, io, os, shutil, struct, sys, tarfile, zipfile, zlib

# release/tools/fetch.sh oui: its version and the sum of the oui.txt it yields (check_test.sh keeps the version in step)
OUI = ("20260625", "fdf24f7d7839a158093bfd24d17a1acc1d1d058eedff3f048cff8f0c80a390be")
TZDATA = ["usr/share/doc/tzdata/changelog.gz", "usr/share/doc/tzdata-legacy/changelog.gz",
          "var/lib/dpkg/status.d/tzdata.md5sums", "var/lib/dpkg/status.d/tzdata-legacy.md5sums"]


def world(name):
    # a layer path that layer() takes out (the OUI registry's name carries nothing)
    n = name.removeprefix("./")
    return n == "usr/share/zoneinfo" or n.startswith("usr/share/zoneinfo/") or n in TZDATA


def gone(p, why):
    print(f"{p}\t{why}")
    shutil.rmtree(p) if os.path.isdir(p) and not os.path.islink(p) else os.remove(p)


def layer(d):
    z = os.path.join(d, "usr/share/zoneinfo")
    if os.path.isdir(z) and not os.path.islink(z):
        gone(z, "tzdata's zone catalog")
    for t in TZDATA:
        for p in (os.path.join(d, t), os.path.join(d, t) + ".d"):
            if os.path.lexists(p):
                gone(p, "the tzdata package's changelog or file list")
    o = os.path.join(d, "usr/share/ieee-data/oui.txt")
    if os.path.isfile(o) and not os.path.islink(o) and hashlib.sha256(open(o, "rb").read()).hexdigest() == OUI[1]:
        gone(o, f"the IEEE OUI registry (ieee-data {OUI[0]})")


def go_tzdata(b):
    # (start, end) of Go's embedded zone catalog, or None: a zip ending at its end record whose every entry is TZif data
    e = b.rfind(b"PK\x05\x06")
    while e != -1:
        size, offset = struct.unpack("<II", b[e + 12:e + 20])
        s = e - size - offset
        if s >= 0 and b[s:s + 4] == b"PK\x03\x04":
            try:
                z = zipfile.ZipFile(io.BytesIO(b[s:e + 22]))
                names = z.namelist()
                if len(names) > 100 and all(z.read(n)[:4] == b"TZif" for n in names):
                    return s, e + 22
            except (zipfile.BadZipFile, ValueError, OSError, EOFError):
                pass
        e = b.rfind(b"PK\x05\x06", 0, e)
    return None


def headers(f):
    # what an archive carries outside its members' bytes, as text; None if it is not one of these kinds
    out = []
    with open(f, "rb") as h:
        m = h.read(6)
    if m[:2] == b"\x1f\x8b":
        with open(f, "rb") as h:   # every gzip member's header, streamed; the members' bytes are checked through <file>.d
            d = h.read(1 << 20)
            while d[:2] == b"\x1f\x8b":
                while len(d) < 1 << 16 and (more := h.read(1 << 20)):
                    d += more
                flg, p = d[3], 10
                if flg & 4:
                    n = struct.unpack("<H", d[p:p + 2])[0]; out.append(d[p + 2:p + 2 + n]); p += 2 + n
                for bit in (8, 16):
                    if flg & bit:
                        q = d.index(b"\0", p); out.append(d[p:q]); p = q + 1
                z, d = zlib.decompressobj(-15), d[p + (2 if flg & 2 else 0):]
                while not z.eof:
                    d = d or h.read(1 << 20)
                    if not d:
                        break
                    z.decompress(d, 1 << 20); d = z.unconsumed_tail
                d = (z.unused_data + h.read(1 << 20))[8:]
        return out
    if m[:4] in (b"PK\x03\x04", b"PK\x05\x06"):
        z = zipfile.ZipFile(f)
        out.append(z.comment)
        for i in z.infolist():
            out += [i.filename.encode(), i.comment, i.extra]
        return out
    if m in (b"070701", b"070702", b"070707"):
        return out   # cpio: its names are read through <file>.d, what follows its trailer through <file>.after-trailer
    if m[:6] in (b"\xfd7zXZ\0",) or m[:4] == b"\x28\xb5\x2f\xfd" or m[:3] == b"BZh":
        return out   # xz, zstd, bzip2: no names nor comments
    try:
        with tarfile.open(f, "r:") as t:
            for i in t:
                if f.endswith(".tar") and world(i.name):
                    continue   # a layer's member that left the copy above: its name and link target go with it
                out += [x.encode("utf-8", "surrogateescape") for x in (i.name, i.uname, i.gname, i.linkname)]
                out += [f"{k}={v}".encode("utf-8", "surrogateescape") for k, v in i.pax_headers.items()]
        return out
    except tarfile.TarError:
        return None


def main(tree):
    for root, dirs, files in os.walk(tree):
        for d in list(dirs):
            # a layer: one check.sh unpacked (<name>.tar.d), or one the image's engine keeps unpacked (0.5: overlay2/<id>/diff, only
            # under the root's own var/lib/docker)
            if d.endswith(".tar.d") or (d == "diff" and os.path.relpath(os.path.dirname(root), tree) == os.path.join("var", "lib", "docker", "overlay2")):
                layer(os.path.join(root, d))
    for root, dirs, files in os.walk(tree):
        for n in files:
            f = os.path.join(root, n)
            if os.path.islink(f):
                continue
            with open(f, "rb") as h:
                if h.read(4) != b"\x7fELF":
                    continue
                b = b"\x7fELF" + h.read()
            r = go_tzdata(b)
            if r:
                with open(f, "wb") as h:
                    h.write(b[:r[0]] + b[r[1]:])
                print(f"{f}\tGo's zone catalog ({r[1] - r[0]} bytes)")
    for root, dirs, files in os.walk(tree, topdown=False):
        for n in files:
            f = os.path.join(root, n)
            if os.path.islink(f) or not os.path.isdir(f + ".d"):
                continue
            h = headers(f)
            if h is None:
                continue   # not an archive this reads: it stays, packed bytes and all
            with open(f + ".headers.txt", "wb") as o:
                o.write(b"".join(x + b"\n" for x in h if x))
            gone(f, "an archive, read through what it holds and its headers")


if __name__ == "__main__":
    main(sys.argv[1])
