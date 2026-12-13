#!/bin/bash
# engine_check.py: the engine in the SD image holds exactly the sealed package's images (by digest and tag: nothing extra, nothing
# missing) and nothing else of an engine that ran (no containers, volumes, networks, runtimes, builder cache or logs). With trees built here.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "the engine in the image"
# a package's images-arm64.tar.gz (docker-archive: manifest.json, each image's config) with two images
python3 -I - "$tmp" <<'PY'
import hashlib, io, json, sys, tarfile
t = sys.argv[1]; m = []; ids = {}
with tarfile.open(f"{t}/images-arm64.tar.gz", "w:gz") as a:
    def add(name, data):
        i = tarfile.TarInfo(name); i.size = len(data); a.addfile(i, io.BytesIO(data))
    def sha(x): return "sha256:" + hashlib.sha256(x).hexdigest()
    for tag, diffs in (("tonatiuh-product/core:9.9.9", [sha(b"base"), sha(b"core")]), ("tonatiuh-product/edge:9.9.9", [sha(b"base")])):
        body = json.dumps({"rootfs": {"type": "layers", "diff_ids": diffs}}, sort_keys=True).encode()
        h = hashlib.sha256(body).hexdigest(); add(f"{h}.json", body); m.append({"Config": f"{h}.json", "RepoTags": [tag], "Layers": []}); ids[tag] = [h, body.decode()]
    add("manifest.json", json.dumps(m).encode())
json.dump(ids, open(f"{t}/ids.json", "w"))
PY
engine() { # a clean engine holding those two images, in $tmp/root: image store, layer store (chain ids), overlay2 layers
  rm -rf "$tmp/root"; local d=$tmp/root/var/lib/docker; mkdir -p "$d/image/overlay2/imagedb/content/sha256" "$d/overlay2/l" "$d/containers"
  python3 -I - "$tmp" "$d" <<'PY'
import hashlib, json, os, sys
t, d = sys.argv[1:]; ids = json.load(open(f"{t}/ids.json")); repos = {}
for tag, (h, body) in ids.items():
    open(f"{d}/image/overlay2/imagedb/content/sha256/{h}", "w").write(body)
    repos.setdefault(tag.split(":")[0], {})[tag] = f"sha256:{h}"
    chain = None
    for diff in json.loads(body)["rootfs"]["diff_ids"]:
        chain = diff if chain is None else "sha256:" + hashlib.sha256(f"{chain} {diff}".encode()).hexdigest()
        ld = f"{d}/image/overlay2/layerdb/sha256/{chain[7:]}"; os.makedirs(ld, exist_ok=True)
        cache = hashlib.sha256(chain.encode()).hexdigest()
        open(f"{ld}/diff", "w").write(diff); open(f"{ld}/cache-id", "w").write(cache); os.makedirs(f"{d}/overlay2/{cache}/diff", exist_ok=True)
json.dump({"Repositories": repos}, open(f"{d}/image/overlay2/repositories.json", "w"))
PY
}

check() { python3 -I "$R/release/sd-image/engine_check.py" "$tmp/root" "$tmp/images-arm64.tar.gz" >"$tmp/out" 2>&1; }
red() { # <case> <word in the output>
  if check; then fail "$1: it passed"; elif grep -q -- "$2" "$tmp/out"; then ok "$1: red, naming it"; else fail "$1: red for something else: $(cat "$tmp/out")"; fi
}
d=$tmp/root/var/lib/docker
engine; check && ok "exactly the package's images, by digest and tag, and a clean engine: green" || fail "clean: $(cat "$tmp/out")"
engine; echo '{}' >"$d/image/overlay2/imagedb/content/sha256/$(printf '%064d' 7)"; red "an image the package does not have" "$(printf '%064d' 7)"
engine; rm "$d/image/overlay2/imagedb/content/sha256/$(python3 -c "import json;print(json.load(open('$tmp/ids.json'))['tonatiuh-product/edge:9.9.9'][0])")"; red "a package image missing" "edge"
engine; sed -i 's/edge:9.9.9/edge:6.6.6/' "$d/image/overlay2/repositories.json"; red "a package image under another tag" "edge"
engine; mkdir -p "$d/containers/abc"; echo log >"$d/containers/abc/abc-json.log"; red "a container (and its log)" "containers"
engine; mkdir -p "$d/volumes/v1"; red "a volume" "volumes"
engine; mkdir -p "$d/network/files"; red "an engine network" "network"
engine; mkdir -p "$d/runtimes"; red "the engine's runtimes" "runtimes"
engine; mkdir -p "$d/buildkit"; red "a builder cache" "buildkit"
engine; rm -rf "$d"; red "no engine at all" "no engine"
# audit 0.5 S8: by content, not names; and only what holding those images needs
engine; f=$(ls "$d/image/overlay2/imagedb/content/sha256" | head -1); echo ' ' >>"$d/image/overlay2/imagedb/content/sha256/$f"; red "an image whose content is not its digest" "not its digest"
engine; mkdir -p "$d/image/overlay2/layerdb/sha256/$(printf '%064d' 5)"; red "a layer no image uses (dangling)" "no image uses"
engine; mkdir -p "$d/overlay2/$(printf '%064d' 6)/diff"; red "an overlay2 layer no image uses" "no image uses"
engine; echo id >"$d/engine-id"; red "the engine's id (left by an engine that ran)" "engine-id"
engine; mkdir -p "$d/containerd/daemon"; red "containerd's state" "containerd"
engine; mkdir -p "$d/tmp"; red "the engine's tmp" "tmp"
engine; python3 -I -c "import json,sys;p=sys.argv[1];r=json.load(open(p));r['Repositories']['someone/other']={'someone/other:1':'sha256:'+'7'*64};json.dump(r,open(p,'w'))" "$d/image/overlay2/repositories.json"
red "a repository reference to an image the package does not have" "someone/other"
engine; python3 -I -c "import json,sys;p=sys.argv[1];r=json.load(open(p));c=r['Repositories']['tonatiuh-product/core'];c['tonatiuh-product/core@sha256:'+'8'*64]=c['tonatiuh-product/core:9.9.9'];json.dump(r,open(p,'w'))" "$d/image/overlay2/repositories.json"
check && ok "a digest reference to a package image: not a tag, green" || fail "a digest ref: $(cat "$tmp/out")"
# audit 0.5 S19: engine-in-image.sh takes out of the image what its loading engine left (each name engine_check.py refuses)
l=$(grep -E '^for x in .*; do rm -rf "\$\{M:\?\}/var/lib/docker/\$x"; done$' "$R/release/sd-image/engine-in-image.sh")
miss=; for x in network runtimes buildkit volumes tmp containerd engine-id swarm trust plugins; do grep -qw -- "$x" <<<"${l%%; do*}" || miss="$miss $x"; done
[ -n "$l" ] && [ -z "$miss" ] && ok "engine-in-image.sh removes what an engine that ran leaves" || fail "engine-in-image.sh does not remove:${miss:- (no cleanup line)}"
echo; [ "$failures" = 0 ] && echo "engine: all green" || echo "engine: $failures failed"; exit "$failures"
