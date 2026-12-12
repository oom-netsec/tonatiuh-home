"""The engine in the SD image (design 0.5 §1), for check.sh: it holds exactly the sealed package's images, by digest (the image ID is
the sha256 of its config) and by tag, nothing extra and nothing missing, so the image carries nothing the package did not; and nothing
of an engine that ran: no containers (nor their logs), volumes, networks, runtimes or builder cache.
Usage: python3 -I engine_check.py <image's root> <the package's images-arm64.tar.gz>   (exit 1 with one line per problem)"""
import hashlib, json, os, sys, tarfile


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
    for x in ("network", "runtimes", "buildkit"):
        if os.path.lexists(os.path.join(d, x)):
            problems.append(f"{x}: left by an engine that ran")
    return problems


if __name__ == "__main__":
    p = main(*sys.argv[1:3])
    print("\n".join(p) if p else "the engine holds exactly the package's images, and nothing of an engine that ran")
    sys.exit(1 if p else 0)
