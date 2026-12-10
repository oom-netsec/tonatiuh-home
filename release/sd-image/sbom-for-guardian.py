"""An SBOM (SPDX JSON) ready for the guardian: one line per value («path<TAB>value»), without the fileNames of tzdata's zone
catalog (usr/share/zoneinfo/, with right/ and posix/ under it), which carries hundreds of cities and is nobody's data. Everything else stays.
Usage: python3 -I sbom-for-guardian.py <sbom.spdx.json>   (writes to standard output)"""
import json, sys


def zone(path, value):
    # only the fileName field, the slash after zoneinfo and no «..» (which would leave the catalog)
    return path.endswith(".fileName") and isinstance(value, str) and value.startswith("usr/share/zoneinfo/") and ".." not in value.split("/")


def walk(x, path):
    if isinstance(x, dict):
        for k, v in x.items():
            yield from walk(v, f"{path}.{k}")
    elif isinstance(x, list):
        for v in x:
            yield from walk(v, f"{path}[]")
    elif not zone(path, x):
        yield f"{path}\t{x}"


if __name__ == "__main__":
    for line in walk(json.load(open(sys.argv[1], encoding="utf-8")), ""):
        print(line)
