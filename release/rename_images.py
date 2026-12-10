"""Removes «localhost/» from the names in a podman docker-archive and writes the list name → fingerprint of its layers.
Usage: rename_images.py <input.tar> <output.tar> <imagenes.txt>"""
import hashlib, io, json, sys, tarfile

source, output, listing = sys.argv[1:]
with tarfile.open(source) as e, tarfile.open(output, "w") as s:
    lines = []
    for m in e:
        if m.name == "repositories":   # old format, not needed
            continue
        if m.name == "manifest.json":
            man = json.load(e.extractfile(m))
            for i in man:
                i["RepoTags"] = [t.removeprefix("localhost/") for t in i["RepoTags"]]
                layers = json.load(e.extractfile(i["Config"]))["rootfs"]["diff_ids"]
                lines.append(f'{i["RepoTags"][0]} {hashlib.sha256(chr(10).join(layers).encode()).hexdigest()}\n')
            b = json.dumps(man).encode(); m.size = len(b)
            s.addfile(m, io.BytesIO(b))
        else:
            s.addfile(m, e.extractfile(m) if m.isreg() else None)
open(listing, "w").writelines(sorted(lines))
