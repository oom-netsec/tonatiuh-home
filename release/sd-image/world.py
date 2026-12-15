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
The image's engine keeps each layer's tar headers in var/lib/docker/image/overlay2/layerdb/sha256/<id>/tar-split.json.gz (base64 in
JSON, unpacked by check.sh to <file>.d/): read as its decoded headers instead (tar-split.headers.txt, the world's members left out),
and every entry has to be in that layer's diff (overlay2/<cache-id>/diff) with its size, so nothing rides there that the layer lacks.
Usage: python3 -I world.py <tree> <the folders check.sh unpacked, one per line>   (changes the tree in place; prints what it took out)"""
import base64, hashlib, io, json, os, posixpath, re, shutil, struct, sys, tarfile, zipfile, zlib

posix_join = lambda a, b: posixpath.normpath(posixpath.join(a, b))

# release/tools/fetch.sh oui: its version and the sum of the oui.txt it yields (check_test.sh keeps the version in step)
OUI = ("20260625", "fdf24f7d7839a158093bfd24d17a1acc1d1d058eedff3f048cff8f0c80a390be")
TZDATA = ["usr/share/doc/tzdata/changelog.gz", "usr/share/doc/tzdata-legacy/changelog.gz",
          "var/lib/dpkg/status.d/tzdata.md5sums", "var/lib/dpkg/status.d/tzdata-legacy.md5sums"]


def world(name):
    # a layer path that layer() takes out (the OUI registry's name carries nothing)
    n = name.removeprefix("./")
    return n == "usr/share/zoneinfo" or n.startswith("usr/share/zoneinfo/") or n in TZDATA


def world_link(name, target):
    # a link that is the world's: its name in the catalog and its target, read from where it sits, still in it
    return world(name) and bool(target) and world(posix_join(os.path.dirname(name), target))


LAYER_NAME = re.compile(r"var/lib/docker/overlay2/[^/]+/diff/(.*)")   # a name in an engine layer, as layer() takes them


def names(tree):
    # added.py's list of names (<tree>/.added-names.txt, «<name> -> <target>» for a link): a zone-catalog link the build added, in the
    # root's catalog or a layer's, pointing inside it, is the world's like the catalog itself (0.5b: tzdata's Mexico/General → a city)
    f = os.path.join(tree, ".added-names.txt")
    if not os.path.isfile(f):
        return
    keep = []
    for line in open(f, encoding="utf-8", errors="surrogateescape").read().splitlines():
        n, arrow, t = line.partition(" -> "); m = LAYER_NAME.fullmatch(n)
        if arrow and world_link(m.group(1) if m else n, t):
            print(f"{f}: {n}\ta zone-catalog link into the catalog")
        else:
            keep.append(line)
    with open(f, "w", encoding="utf-8", errors="surrogateescape") as o:
        o.write("".join(x + "\n" for x in keep))


def gone(p, why):
    print(f"{p}\t{why}")
    shutil.rmtree(p) if os.path.isdir(p) and not os.path.islink(p) else os.remove(p)


def layer(d):
    # only what really sits in the layer: a parent that is a symlink (usr -> elsewhere) is never followed (verification 0.5 VS4)
    inside = lambda p: os.path.realpath(os.path.dirname(p)) == os.path.join(os.path.realpath(d), os.path.dirname(os.path.relpath(p, d)))
    z = os.path.join(d, "usr/share/zoneinfo")
    if os.path.isdir(z) and not os.path.islink(z) and inside(z):
        gone(z, "tzdata's zone catalog")
    for t in TZDATA:
        for p in (os.path.join(d, t), os.path.join(d, t) + ".d"):
            if os.path.lexists(p) and inside(p):
                gone(p, "the tzdata package's changelog or file list")
    o = os.path.join(d, "usr/share/ieee-data/oui.txt")
    if os.path.isfile(o) and not os.path.islink(o) and inside(o) and hashlib.sha256(open(o, "rb").read()).hexdigest() == OUI[1]:
        gone(o, f"the IEEE OUI registry (ieee-data {OUI[0]})")


def tzif_block(b, version, wide):
    # the size of one TZif header and its data (RFC 8536), or None: magic, version, reserved bytes and counts that can be
    t = 8 if wide else 4
    if len(b) < 44 or b[:4] != b"TZif" or b[4:5] != version or b[5:20] != bytes(15):
        return None
    isut, isstd, leap, timec, typec, charc = struct.unpack(">6l", b[20:44])
    if typec < 1 or charc < 1 or min(isut, isstd, leap, timec) < 0 or isut not in (0, typec) or isstd not in (0, typec):
        return None
    return 44 + timec * (t + 1) + typec * 6 + charc + leap * (t + 4) + isstd + isut


# a TZif footer (RFC 8536 3.3): empty, or a POSIX TZ string (zone names of 3 to 6 characters, as zic writes them; version 3 times
# up to ±167 h), nothing else (verification 0.5b XS4: free text there would ride out of the check with Go's catalog)
_NAME, _OFF = r"(?:[A-Za-z]{3,6}|<[A-Za-z0-9+-]{3,6}>)", r"[+-]?\d{1,3}(?::\d{2}){0,2}"
_DATE = rf"(?:J\d{{1,3}}|\d{{1,3}}|M\d{{1,2}}\.\d\.\d)(?:/{_OFF})?"
FOOTER = re.compile(rf"(?:{_NAME}{_OFF}(?:{_NAME}(?:{_OFF})?(?:,{_DATE},{_DATE})?)?)?")


def tzif(b):
    # a real TZif file (RFC 8536) and nothing after it (audit 0.5 S10, verification 0.5 VS5): a version 1 file is exactly its block;
    # version 2+ has a second block with 64-bit times and a footer, a TZ string between two newlines, and then its end
    n = tzif_block(b, b[4:5], False) if b[4:5] in (b"\0", b"2", b"3", b"4") else None
    if n is None or b[4:5] == b"\0":
        return n == len(b)
    m = tzif_block(b[n:], b[4:5], True)
    if m is None:
        return False
    f = b[n + m:]
    return len(f) >= 2 and f[:1] == f[-1:] == b"\n" and FOOTER.fullmatch(f[1:-1].decode("ascii", "replace")) is not None


def contiguous(z, data, cd):
    # the zip's local entries run from its start to its central directory, with nothing between or after them
    end = 0
    for i in sorted(z.infolist(), key=lambda x: x.header_offset):
        if i.header_offset != end or data[end:end + 4] != b"PK\x03\x04":
            return False
        n, e = struct.unpack("<HH", data[end + 26:end + 30])
        end += 30 + n + e + i.compress_size
    return end == cd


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
                if len(names) > 100 and contiguous(z, b[s:e + 22], offset) and all(tzif(z.read(n)) for n in names):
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
        with tarfile.open(f, "r:") as t, open(f, "rb") as raw:
            for i in t:
                raw.seek(i.offset_data - 512); h = raw.read(512)
                if raw_header(h):   # bytes tarfile never reads in this header (audit 0.5 S9): the whole block goes to the guardian
                    out.append(h.replace(b"\0", b"\n"))
                if f.endswith(".tar") and world(i.name):
                    continue   # a layer's member that left the copy above: its name and link target go with it
                out += [x.encode("utf-8", "surrogateescape") for x in (i.name, i.uname, i.gname, i.linkname)]
                out += [f"{k}={v}".encode("utf-8", "surrogateescape") for k, v in i.pax_headers.items()]
        return out
    except tarfile.TarError:
        return None


class TarSplit(io.RawIOBase):
    # the layer's tar stream rebuilt from its tar-split: the headers as they were, each file's body as zeros of its size (streamed);
    # it keeps every segment it gave (where it starts, its bytes), to check later that what is no header's is all NUL
    def __init__(self, lines):
        self.entries, self.left, self.zeros, self.pos, self.segments, self.names, self.odd = iter(lines), b"", 0, 0, [], [], []
    def readable(self):
        return True
    def _next(self):
        e = next(self.entries, None)
        if e is None:
            return False
        e = json.loads(e)
        if e.get("type") == 2:
            self.left = base64.b64decode(e.get("payload") or ""); self.segments.append((self.pos, self.left))
            if set(e) - {"type", "payload", "position"}:
                self.odd.append(f"an entry with a key it does not have ({', '.join(sorted(set(e) - {'type', 'payload', 'position'}))})")
        elif e.get("type") == 1:
            self.zeros = e.get("size", 0); self.names.append(str(e.get("name", "")))
            if set(e) - {"type", "name", "size", "payload", "position"}:
                self.odd.append(f"an entry with a key it does not have ({', '.join(sorted(set(e) - {'type', 'name', 'size', 'payload', 'position'}))})")
        else:
            self.odd.append(f"an entry of a type that does not exist ({e.get('type')!r})")   # its bytes would be read by nobody
        return True
    def readinto(self, buf):
        while not self.left and not self.zeros:
            if not self._next():
                return 0
        if self.left:
            n = min(len(buf), len(self.left)); buf[:n] = self.left[:n]; self.left = self.left[n:]
        else:
            n = min(len(buf), self.zeros); buf[:n] = bytes(n); self.zeros -= n
        self.pos += n
        return n
    def drain(self):
        # what tarfile does not read (after the end of the archive) is still the layer's: read to the end
        while self.readinto(bytearray(1 << 16)):
            pass


FIELDS = ((0, 100), (157, 100), (265, 32), (297, 32))   # name, linkname, uname, gname: NUL-terminated strings


GNU_NUMBERS = [(345, 12), (357, 12), (369, 12)] + [(386 + 12 * i, 12) for i in range(8)] + [(483, 12)]   # times, sparse map, size


def raw_header(h):
    # what a header holds that tarfile never reads (audit 0.5 S9): bytes after the NUL that ends a string field, and in a POSIX
    # ustar header the prefix's tail and the 12 spare bytes; in a GNU header (verification 0.5 VS5) its numbers must be octal and
    # its unused bytes NUL; an old v7 header ends at 257, and nothing may follow; returns the problems
    out, fields = [], list(FIELDS)
    if h[257:263] == b"ustar\0":
        fields.append((345, 155))
        if h[500:512].strip(b"\0"):
            out.append("bytes in the header's 12 spare bytes")
    elif h[257:265] == b"ustar  \0":
        if any(h[o:o + n].strip(b" \0").strip(b"01234567") for o, n in GNU_NUMBERS) or h[381:386].strip(b"\0") or h[482] > 1 or h[495:512].strip(b"\0"):
            out.append("bytes a GNU header does not use, or a number that is not octal")
    elif h[257:512].strip(b"\0"):
        out.append("bytes after the end of an old (v7) header")
    for o, n in fields:
        f = h[o:o + n]; i = f.find(b"\0")
        if i >= 0 and f[i:].strip(b"\0"):
            out.append(f"bytes after its end in the header field at {o}")
    return out


def tarsplit(tree):
    # every tar-split of the image's engine → its decoded headers; the problems: an entry the layer's diff does not match, a name out of
    # the layer, a byte that is no header's and is not NUL (in a padding or after the end, where tarfile reads nothing)
    base, problems = os.path.join(tree, "var", "lib", "docker", "image", "overlay2", "layerdb", "sha256"), []
    if not os.path.isdir(base):
        return problems
    for lid in sorted(os.listdir(base)):
        d = os.path.join(base, lid); u = os.path.join(d, "tar-split.json.gz.d")
        if not os.path.isdir(u):
            if os.path.lexists(os.path.join(d, "tar-split.json.gz")):
                problems.append(f"tar-split of layer {lid}: not unpacked, so not read")   # never skipped silently (audit 0.5 S9)
            continue
        cache = open(os.path.join(d, "cache-id")).read().strip()
        diff = os.path.join(tree, "var", "lib", "docker", "overlay2", cache, "diff")
        out = []
        for f in sorted(os.listdir(u)):
            heads = []
            with open(os.path.join(u, f), "rb") as h:
                ts = TarSplit(h)
                with tarfile.open(fileobj=io.BufferedReader(ts), mode="r|") as t:
                    for m in t:
                        heads.append((m.offset, m.offset_data))
                        name = m.name.removeprefix("./").rstrip("/")
                        if os.path.isabs(m.name) or ".." in name.split("/"):
                            problems.append(f"tar-split of layer {lid}: {m.name}: a name out of the layer"); continue
                        if world(name):   # the world's: only its name goes (and a link into the catalog); its owners and pax still read
                            inside = world_link(name, m.linkname)
                            out += [x.encode("utf-8", "surrogateescape") for x in (m.uname, m.gname) + (() if inside else (m.linkname,))]
                            out += [f"{k}={v}".encode("utf-8", "surrogateescape") for k, v in m.pax_headers.items() if k not in ("path", "linkpath")]
                            continue
                        out += [x.encode("utf-8", "surrogateescape") for x in (m.name, m.uname, m.gname, m.linkname)]
                        out += [f"{k}={v}".encode("utf-8", "surrogateescape") for k, v in m.pax_headers.items()]
                        p, b = os.path.join(diff, name), os.path.basename(name)
                        if b == ".wh..wh..opq":
                            continue
                        if b.startswith(".wh."):   # a whiteout: the layer's diff holds the name it hides
                            ok = os.path.lexists(os.path.join(os.path.dirname(p), b[4:]))
                        elif m.isreg():
                            ok = os.path.isfile(p) and not os.path.islink(p) and os.path.getsize(p) == m.size
                        elif m.isdir():
                            ok = os.path.isdir(p)
                        elif m.issym():
                            ok = os.path.islink(p)
                        else:
                            ok = os.path.lexists(p)
                        if not ok:
                            problems.append(f"tar-split of layer {lid}: {name} ({m.size} bytes) is not in its diff as such")
                ts.drain()
            out += [n.encode("utf-8", "surrogateescape") for n in ts.names if not world(n.removeprefix("./").rstrip("/"))]   # read too
            problems += [f"tar-split of layer {lid}: {x}" for x in ts.odd]
            at = lambda p, n: b"".join(d[max(p - st, 0):p + n - st] for st, d in ts.segments if st < p + n and p < st + len(d))
            for a, z in heads:   # every header block of the chain, raw (verification 0.5b XS3): pax and GNU long-name ones, then the member's
                p = a
                while len(blk := at(p, 512)) == 512:
                    problems += [f"tar-split of layer {lid}: {x}" for x in raw_header(blk)]
                    if p >= z - 512:
                        break
                    # an extended header: tarfile reads neither its own string fields (they go to the decoded headers) nor what follows
                    # the first NUL of its data, nor its padding: both must be NUL
                    out += [blk[o:o + n].split(b"\0")[0] for o, n in FIELDS]
                    size = int(blk[124:136].strip(b" \0") or b"0", 8); x = at(p + 512, size + -size % 512)
                    if x[size:].strip(b"\0") or b"\0" in x[:size] and x[x.index(b"\0"):size].strip(b"\0"):
                        problems.append(f"tar-split of layer {lid}: bytes after its end in an extended header's data at {p + 512}")
                    p += 512 + len(x)
            for start, data in ts.segments:   # every byte of a segment that no header covers: NUL
                left = bytearray(data)
                for a, z in heads:
                    lo, hi = max(a, start) - start, min(z, start + len(data)) - start
                    if lo < hi:
                        left[lo:hi] = bytes(hi - lo)
                if left.strip(b"\0"):
                    problems.append(f"tar-split of layer {lid}: bytes that are no header's and not NUL at {start + len(data) - len(left.lstrip(b'\0'))}")
        with open(os.path.join(d, "tar-split.headers.txt"), "wb") as o:
            o.write(b"".join(x + b"\n" for x in out if x))
        gone(u, "the engine's tar-split, read through its decoded headers")
    return problems


def main(tree, unpacked_list):
    # the folders check.sh unpacked (its list): only they are unpacked archives and layers (audit 0.5 S11); a symlink is never one (S12)
    unpacked = {os.path.normpath(x) for x in open(unpacked_list).read().splitlines() if x}
    def real(d):
        return os.path.normpath(d) in unpacked and not os.path.islink(d)
    problems = tarsplit(tree)   # first: the layers' diffs as they are, before anything below changes them
    names(tree)
    for root, dirs, files in os.walk(tree):
        for d in list(dirs):
            # a layer: one check.sh unpacked (<name>.tar.d), or one the image's engine keeps unpacked (0.5: overlay2/<id>/diff, only
            # under the root's own var/lib/docker)
            p = os.path.join(root, d)
            if (d.endswith(".tar.d") and real(p)) or (d == "diff" and not os.path.islink(p) and
                                                     os.path.relpath(os.path.dirname(root), tree) == os.path.join("var", "lib", "docker", "overlay2")):
                layer(p)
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
            if os.path.islink(f) or not real(f + ".d"):
                continue
            h = headers(f)
            if h is None:
                continue   # not an archive this reads: it stays, packed bytes and all
            with open(f + ".headers.txt", "wb") as o:
                o.write(b"".join(x + b"\n" for x in h if x))
            gone(f, "an archive, read through what it holds and its headers")
    if problems:   # after everything else printed, on the same stream: check.sh shows these lines
        sys.stdout.flush(); print("\n".join(f"problem: {p}" for p in problems)); sys.exit(1)


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2])
