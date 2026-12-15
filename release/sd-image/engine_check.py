"""The engine in the SD image (design 0.5 §1), for check.sh: it holds exactly the sealed package's images, by digest (the image ID is
the sha256 of its config) and by tag, nothing extra and nothing missing, so the image carries nothing the package did not; and nothing
of an engine that ran: no containers (nor their logs), volumes, networks, runtimes or builder cache. By content (audit 0.5 S8):
each image's file is its digest, its layers chain from its config to the layer store and the overlay2 folders, and nothing else is
there (no dangling layer, no stray repository reference, nothing at the top of the store but image/, overlay2/ and an empty
containers/ or plugins/). Each layer's unpacked files (overlay2/<id>/diff) are the package's layer's, byte for byte, nothing more or
less, and the store keeps only what loading writes (verification 0.5 S8).
Usage: python3 -I engine_check.py <image's root> <the package's images-arm64.tar.gz>   (exit 1 with one line per problem)"""
import hashlib, io, json, os, stat, sys, tarfile

TOP = {"image", "overlay2", "containers", "plugins"}   # what holding images needs; containers/ and plugins/ empty
IMAGE = {"imagedb", "layerdb", "repositories.json", "distribution"}   # image/overlay2/; distribution/ (pulls write it) empty
ENTRY = {"cache-id", "diff", "size", "parent", "tar-split.json.gz"}   # a layer store entry


def digest(f):
    h = hashlib.sha256()
    for b in iter(lambda: f.read(1 << 20), b""):
        h.update(b)
    return h.hexdigest()


def layer_files(f):
    # an uncompressed layer tar (as podman saves it) → (its diff id, {path: what it is}); a whiteout .wh.<name> is, in an overlay2
    # diff, <name> as a 0:0 character device; an opaque marker is an attribute of its folder, not a file
    h, out = hashlib.sha256(), {}
    class Hashing(io.RawIOBase):
        def readable(self):
            return True
        def readinto(self, b):
            d = f.read(len(b)); b[:len(d)] = d; h.update(d); return len(d)
    r = io.BufferedReader(Hashing())
    with tarfile.open(fileobj=r, mode="r|") as t:
        for m in t:
            n = m.name.removeprefix("./").rstrip("/"); b = os.path.basename(n)
            if n in ("", ".") or b == ".wh..wh..opq":   # the layer's own root («./» or «.»), or an opaque marker
                continue
            if b.startswith(".wh."):
                out[os.path.join(os.path.dirname(n), b[4:])] = ("whiteout",)
            elif m.isreg():
                out[n] = ("file", digest(t.extractfile(m)))
            elif m.islnk():
                out[n] = out.get(m.linkname.removeprefix("./").rstrip("/"), ("a hard link to nothing",))
            elif m.issym():
                out[n] = ("symlink", m.linkname)
            else:
                out[n] = ("folder",) if m.isdir() else ("other",)
    while r.read(1 << 20):   # the whole stream counts for its diff id
        pass
    for n in list(out):   # the folders a path implies
        while (n := os.path.dirname(n)):
            out.setdefault(n, ("folder",))
    return "sha256:" + h.hexdigest(), out


def diff_files(p):
    # an overlay2 diff as it is: {path: what it is}, nothing followed
    out = {}
    for root, dirs, files in os.walk(p):
        for n in dirs + files:
            q = os.path.join(root, n); st = os.lstat(q); r = os.path.relpath(q, p)
            if stat.S_ISLNK(st.st_mode):
                out[r] = ("symlink", os.readlink(q))
            elif stat.S_ISDIR(st.st_mode):
                out[r] = ("folder",)
            elif stat.S_ISREG(st.st_mode):
                with open(q, "rb") as f:
                    out[r] = ("file", digest(f))
            else:
                out[r] = ("whiteout",) if stat.S_ISCHR(st.st_mode) and st.st_rdev == 0 else ("other",)
    return out


def package(path):
    # {image ID: set of tags} and {diff id: its files} from a docker-archive
    with tarfile.open(path, "r:gz") as a:
        manifest = json.load(a.extractfile("manifest.json"))
        want = {hashlib.sha256(a.extractfile(m["Config"]).read()).hexdigest(): set(m.get("RepoTags") or []) for m in manifest}
        members = {a.getmember(n) for m in manifest for n in m.get("Layers") or []}
        layers = dict(layer_files(a.extractfile(m)) for m in sorted(members, key=lambda m: m.offset_data))   # in order: no rewinding
    return want, layers


def engine(d):
    # {image ID: set of tags} from the engine's own files
    content = os.path.join(d, "image/overlay2/imagedb/content/sha256")
    ids = {i: set() for i in os.listdir(content)}
    repos = json.load(open(os.path.join(d, "image/overlay2/repositories.json"))).get("Repositories", {})
    for refs in repos.values():
        for ref, i in refs.items():
            if "@" not in ref and i.removeprefix("sha256:") in ids:   # a tag counts only on an image the store really holds
                ids[i.removeprefix("sha256:")].add(ref)
    return ids


def chains(diffs):
    # the layer store's chain ids for a config's rootfs.diff_ids
    out, c = [], None
    for x in diffs:
        c = x if c is None else "sha256:" + hashlib.sha256(f"{c} {x}".encode()).hexdigest()
        out.append(c)
    return out


def store(d, want, layers):
    # the store by content: digests, layers and their files, overlay2 folders, repository references, what sits at its top
    problems, content = [], os.path.join(d, "image/overlay2/imagedb/content/sha256")
    used, caches = set(), {}
    for i in sorted(os.listdir(content)):
        b = open(os.path.join(content, i), "rb").read()
        if hashlib.sha256(b).hexdigest() != i:
            problems.append(f"image {i}: its content is not its digest"); continue
        try:
            diffs = json.loads(b)["rootfs"]["diff_ids"]
        except (ValueError, KeyError, TypeError):
            continue
        for c, x in zip(chains(diffs), diffs):
            e = os.path.join(d, "image/overlay2/layerdb/sha256", c.removeprefix("sha256:")); used.add(c.removeprefix("sha256:"))
            try:
                caches[open(os.path.join(e, "cache-id")).read().strip()] = x
            except OSError:
                problems.append(f"image {i}: its layer {c} is not in the layer store"); continue
            if open(os.path.join(e, "diff")).read().strip() != x:
                problems.append(f"layer {c}: its diff is not {x}")
            for y in sorted(set(os.listdir(e)) - ENTRY):
                problems.append(f"layer {c}: {y} is not what the layer store keeps")
    ldb = os.path.join(d, "image/overlay2/layerdb/sha256")
    for x in sorted(set(os.listdir(ldb)) - used if os.path.isdir(ldb) else []):
        problems.append(f"layer {x}: no image uses it")
    ov = os.path.join(d, "overlay2")
    for x in sorted(set(os.listdir(ov)) - set(caches) - {"l"} if os.path.isdir(ov) else []):
        problems.append(f"overlay2/{x}: no image uses it")
    for cache, x in sorted(caches.items()):   # each layer's files: the package's layer's, nothing more or less
        if x not in layers:
            problems.append(f"overlay2/{cache}: its layer {x} is not one of the package's"); continue
        have = diff_files(os.path.join(ov, cache, "diff"))
        for r in sorted(set(have) | set(layers[x])):
            if have.get(r) != layers[x].get(r):
                why = "not in its layer" if r not in layers[x] else "missing" if r not in have else "not as in its layer"
                problems.append(f"overlay2/{cache}/diff/{r}: {why}")
    # only what loading writes: no container layers (mounts), no pull records (distribution), metadata only of the package's images
    i = os.path.join(d, "image/overlay2")
    for x in sorted(set(os.listdir(i)) - IMAGE):
        problems.append(f"image/overlay2/{x}: not what loading images writes")
    for x in ("distribution", "layerdb/mounts", "layerdb/tmp"):
        if any(f for _, _, f in os.walk(os.path.join(i, x))):
            problems.append(f"image/overlay2/{x}: not empty")
    for x in sorted(set(os.listdir(os.path.join(i, "layerdb"))) - {"sha256", "mounts", "tmp"}):
        problems.append(f"image/overlay2/layerdb/{x}: not what loading images writes")
    for x in sorted(set(os.listdir(os.path.join(i, "imagedb"))) - {"content", "metadata"}):
        problems.append(f"image/overlay2/imagedb/{x}: not what loading images writes")
    meta = os.path.join(i, "imagedb/metadata/sha256")
    for x in sorted(os.listdir(meta) if os.path.isdir(meta) else []):
        if x not in want or set(os.listdir(os.path.join(meta, x))) - {"lastUpdated", "parent"}:
            problems.append(f"image/overlay2/imagedb/metadata/sha256/{x}: metadata of an image the package does not have, or more")
    names = {t.split(":")[0] for tags in want.values() for t in tags}
    repos = json.load(open(os.path.join(d, "image/overlay2/repositories.json"))).get("Repositories", {})
    for name, refs in repos.items():
        for ref, i in refs.items():
            if name not in names or i.removeprefix("sha256:") not in want:
                problems.append(f"a repository reference to an image the package does not have: {ref}")
    for x in sorted(set(os.listdir(d)) - TOP):
        problems.append(f"{x}: left by an engine that ran")
    return problems


def main(root, images):
    d = os.path.join(root, "var/lib/docker")
    if not os.path.isdir(os.path.join(d, "image/overlay2")):
        return [f"no engine at all in {d} (image/overlay2)"]
    problems = []
    (want, layers), have = package(images), engine(d)
    for i in sorted(have.keys() - want.keys()):
        problems.append(f"an image the package does not have: {i} {sorted(have[i])}")
    for i in sorted(want.keys() - have.keys()):
        problems.append(f"a package image missing: {i} {sorted(want[i])}")
    for i in sorted(want.keys() & have.keys()):
        if want[i] != have[i]:
            problems.append(f"{i}: tags {sorted(have[i])} in the engine, {sorted(want[i])} in the package")
    for x in ("containers", "volumes", "plugins"):
        p = os.path.join(d, x)
        if os.path.islink(p) or os.path.lexists(p) and not os.path.isdir(p):
            problems.append(f"{x}: not a folder")
        elif os.path.isdir(p) and os.listdir(p):
            problems.append(f"{x}: not empty ({', '.join(sorted(os.listdir(p))[:5])})")
    return problems + store(d, want, layers)


if __name__ == "__main__":
    p = main(*sys.argv[1:3])
    print("\n".join(p) if p else "the engine holds exactly the package's images, and nothing of an engine that ran")
    sys.exit(1 if p else 0)
