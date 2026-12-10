"""An SPDX SBOM that comes out the same from the same commit (reproducible builds): syft writes the time of the scan and a random
namespace; here they become the commit's time and a UUID derived from the image, version and architecture. Nothing else changes.
Usage: python3 -I sbom_pinned.py <sbom.spdx.json> <epoch> <name> <version> <arch>   (rewrites the file in place)"""
import datetime, json, sys, uuid

ruta, epoca, nombre, version, arq = sys.argv[1:]
d = json.load(open(ruta, encoding="utf-8"))
d["creationInfo"]["created"] = datetime.datetime.fromtimestamp(int(epoca), datetime.timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ")
d["documentNamespace"] = "urn:uuid:" + str(uuid.uuid5(uuid.NAMESPACE_URL, f"tonatiuh-producto/{nombre}/{version}/{arq}"))
with open(ruta, "w", encoding="utf-8") as f:
    json.dump(d, f, ensure_ascii=False, sort_keys=True, indent=1)
    f.write("\n")
