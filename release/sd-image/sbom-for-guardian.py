"""An SBOM (SPDX JSON) ready for the guardian: one line per value («path<TAB>value»), without the fileNames of tzdata's zone
catalog (usr/share/zoneinfo/, with right/ and posix/ under it), which carries hundreds of cities and is nobody's data, nor those files'
SPDXIDs (syft makes them from the path) where an ID field names them: .files[].SPDXID and the relationships. Everything else stays.
Usage: python3 -I sbom-for-guardian.py <sbom.spdx.json>   (writes to standard output)"""
import json, sys


def zone(path, value):
    # only the fileName field, the slash after zoneinfo and no «..» (which would leave the catalog)
    return path.endswith(".fileName") and isinstance(value, str) and value.startswith("usr/share/zoneinfo/") and ".." not in value.split("/")


ID_FIELDS = {".files[].SPDXID", ".relationships[].spdxElementId", ".relationships[].relatedSpdxElement"}


def zone_ids(sbom):
    files = sbom.get("files") if isinstance(sbom, dict) else None
    return {f["SPDXID"] for f in files or [] if isinstance(f, dict) and isinstance(f.get("SPDXID"), str)
            and zone(".fileName", f.get("fileName"))}


def walk(x, path, ids=frozenset()):
    if isinstance(x, dict):
        for k, v in x.items():
            yield from walk(v, f"{path}.{k}", ids)
    elif isinstance(x, list):
        for v in x:
            yield from walk(v, f"{path}[]", ids)
    elif not zone(path, x) and not (path in ID_FIELDS and x in ids):
        yield f"{path}\t{x}"


if __name__ == "__main__":
    sbom = json.load(open(sys.argv[1], encoding="utf-8"))
    for line in walk(sbom, "", zone_ids(sbom)):
        print(line)
