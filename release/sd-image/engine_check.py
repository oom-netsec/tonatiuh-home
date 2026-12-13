"""The engine in the SD image (design 0.5 §1), for check.sh: it holds exactly the sealed package's images, by digest (the image ID is
the sha256 of its config) and by tag, nothing extra and nothing missing, so the image carries nothing the package did not; and nothing
of an engine that ran: no containers (nor their logs), volumes, networks, runtimes or builder cache. By content (audit 0.5 S8):
each image's file is its digest, its layers chain from its config to the layer store and the overlay2 folders, and nothing else is
there (no dangling layer, no stray repository reference, nothing at the top of the store but image/, overlay2/ and an empty
containers/ or plugins/).
Usage: python3 -I engine_check.py <image's root> <the package's images-arm64.tar.gz>   (exit 1 with one line per problem)"""
import hashlib, json, os, sys, tarfile

TOP = {"image", "overlay2", "containers", "plugins"}   # what holding images needs; containers/ and plugins/ empty


def package(path):
    # {image ID: set of tags} from a docker-archive
    with tarfile.open(path, "r:gz") as a:
        manifest = json.load(a.extractfile("manifest.json"))
        return {hashlib.sha256(a.extractfile(m["Config"]).read()).hexdigest(): set(m.get("RepoTags") or []) for m in manifest}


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


def store(d, want):
    # the store by content: digests, layers, overlay2 folders, repository references, what sits at its top
    problems, content = [], os.path.join(d, "image/overlay2/imagedb/content/sha256")
    used, caches = set(), set()
    for i in sorted(os.listdir(content)):
        b = open(os.path.join(content, i), "rb").read()
        if hashlib.sha256(b).hexdigest() != i:
            problems.append(f"image {i}: its content is not its digest"); continue
        try:
            diffs = json.loads(b)["rootfs"]["diff_ids"]
        except (ValueError, KeyError, TypeError):
            continue
        for c in chains(diffs):
            used.add(c.removeprefix("sha256:"))
            try:
                caches.add(open(os.path.join(d, "image/overlay2/layerdb/sha256", c.removeprefix("sha256:"), "cache-id")).read().strip())
            except OSError:
                problems.append(f"image {i}: its layer {c} is not in the layer store")
    ldb = os.path.join(d, "image/overlay2/layerdb/sha256")
    for x in sorted(set(os.listdir(ldb)) - used if os.path.isdir(ldb) else []):
        problems.append(f"layer {x}: no image uses it")
    ov = os.path.join(d, "overlay2")
    for x in sorted(set(os.listdir(ov)) - caches - {"l"} if os.path.isdir(ov) else []):
        problems.append(f"overlay2/{x}: no image uses it")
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
    want, have = package(images), engine(d)
    for i in sorted(have.keys() - want.keys()):
        problems.append(f"an image the package does not have: {i} {sorted(have[i])}")
    for i in sorted(want.keys() - have.keys()):
        problems.append(f"a package image missing: {i} {sorted(want[i])}")
    for i in sorted(want.keys() & have.keys()):
        if want[i] != have[i]:
            problems.append(f"{i}: tags {sorted(have[i])} in the engine, {sorted(want[i])} in the package")
    for x in ("containers", "volumes"):
        p = os.path.join(d, x)
        if os.path.isdir(p) and os.listdir(p):
            problems.append(f"{x}: not empty ({', '.join(sorted(os.listdir(p))[:5])})")
    for x in ("containers", "plugins"):
        p = os.path.join(d, x)
        if x == "plugins" and os.path.isdir(p) and os.listdir(p):
            problems.append(f"{x}: not empty ({', '.join(sorted(os.listdir(p))[:5])})")
    return problems + store(d, want)


if __name__ == "__main__":
    p = main(*sys.argv[1:3])
    print("\n".join(p) if p else "the engine holds exactly the package's images, and nothing of an engine that ran")
    sys.exit(1 if p else 0)
