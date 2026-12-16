#!/bin/bash
# engine_check.py: the engine in the SD image holds exactly the sealed package's images (by digest and tag: nothing extra, nothing
# missing) and nothing else of an engine that ran (no containers, volumes, networks, runtimes, builder cache or logs). With trees built here.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "the engine in the image"
# a package's images-arm64.tar.gz (docker-archive as podman saves it: manifest.json, each image's config, each layer as <diff id>.tar)
# with two images over two real layers; the engine's overlay2 diffs hold those layers unpacked
python3 -I - "$tmp" <<'PY'
import hashlib, io, json, os, sys, tarfile
t = sys.argv[1]; m = []; ids = {}; os.makedirs(f"{t}/layers")
def layer(members):   # a layer tar: (name, bytes, or a link target after «->», or None for a folder)
    b = io.BytesIO()
    with tarfile.open(fileobj=b, mode="w", format=tarfile.PAX_FORMAT) as a:
        for n, d in members:
            i = tarfile.TarInfo(n); i.uid, i.gid = os.getuid(), os.getgid()   # the owners the unpacked files get here (no root)
            if d is None: i.type = tarfile.DIRTYPE; i.mode = 0o755; a.addfile(i)
            elif d.startswith(b"->"): i.type = tarfile.SYMTYPE; i.linkname = d[2:].decode(); a.addfile(i)
            elif d.startswith(b"=>"): i.type = tarfile.LNKTYPE; i.linkname = d[2:].decode(); a.addfile(i)
            else: i.size = len(d); a.addfile(i, io.BytesIO(d))
    raw = b.getvalue(); h = hashlib.sha256(raw).hexdigest(); open(f"{t}/layers/{h}.tar", "wb").write(raw); return h
base = layer([(".", None), ("etc", None), ("etc/os-release", b"ID=x\n")])   # a root entry «.», as real layer tars have
core = layer([("usr", None), ("usr/bin", None), ("usr/bin/core", b"bin\n"), ("usr/bin/c", b"->core"), ("usr/bin/core2", b"=>usr/bin/core")])
with tarfile.open(f"{t}/images-arm64.tar.gz", "w:gz") as a:
    def add(name, data):
        i = tarfile.TarInfo(name); i.size = len(data); a.addfile(i, io.BytesIO(data))
    for h in (base, core): add(f"{h}.tar", open(f"{t}/layers/{h}.tar", "rb").read())
    for tag, layers in (("tonatiuh-product/core:9.9.9", [base, core]), ("tonatiuh-product/edge:9.9.9", [base])):
        body = json.dumps({"rootfs": {"type": "layers", "diff_ids": ["sha256:" + x for x in layers]}}, sort_keys=True).encode()
        h = hashlib.sha256(body).hexdigest(); add(f"{h}.json", body); m.append({"Config": f"{h}.json", "RepoTags": [tag], "Layers": [f"{x}.tar" for x in layers]}); ids[tag] = [h, body.decode()]
    add("manifest.json", json.dumps(m).encode())
json.dump(ids, open(f"{t}/ids.json", "w"))
PY
engine() { # a clean engine holding those two images, in $tmp/root: image store, layer store (chain ids), overlay2 layers unpacked
  rm -rf "$tmp/root"; local d=$tmp/root/var/lib/docker; mkdir -p "$d/image/overlay2/imagedb/content/sha256" "$d/overlay2/l" "$d/containers"
  python3 -I - "$tmp" "$d" <<'PY'
import hashlib, json, os, sys, tarfile
t, d = sys.argv[1:]; ids = json.load(open(f"{t}/ids.json")); repos = {}
for tag, (h, body) in ids.items():
    open(f"{d}/image/overlay2/imagedb/content/sha256/{h}", "w").write(body)
    repos.setdefault(tag.split(":")[0], {})[tag] = f"sha256:{h}"
    chain = parent = lower = None
    for diff in json.loads(body)["rootfs"]["diff_ids"]:
        chain = diff if chain is None else "sha256:" + hashlib.sha256(f"{chain} {diff}".encode()).hexdigest()
        ld = f"{d}/image/overlay2/layerdb/sha256/{chain[7:]}"; os.makedirs(ld, exist_ok=True)
        cache = hashlib.sha256(chain.encode()).hexdigest()
        open(f"{ld}/diff", "w").write(diff); open(f"{ld}/cache-id", "w").write(cache)
        if not os.path.isdir(f"{d}/overlay2/{cache}/diff"):
            tarfile.open(f"{t}/layers/{diff[7:]}.tar").extractall(f"{d}/overlay2/{cache}/diff", filter="fully_trusted")
            # what overlay2 keeps beside a diff: its short link (and l/<link> to the diff), its lower layers, an empty work/, committed
            link = cache[:26].upper(); open(f"{d}/overlay2/{cache}/link", "w").write(link); os.symlink(f"../{cache}/diff", f"{d}/overlay2/l/{link}")
            if chain != diff:
                open(f"{d}/overlay2/{cache}/lower", "w").write("l/" + lower); os.makedirs(f"{d}/overlay2/{cache}/work/work")
                open(f"{ld}/parent", "w").write(parent)
            open(f"{d}/overlay2/{cache}/committed", "w").close(); open(f"{ld}/size", "w").write("1234")
            lower = link
        parent = chain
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
# audit 0.5 S8 (verification 0.5): a config's layer missing from the layer store; plugins/ not empty
engine; c=$(ls -d "$d"/image/overlay2/layerdb/sha256/* | head -1)
rm -rf "$c"; red "a config's layer missing from the layer store" "not in the layer store"
engine; mkdir -p "$d/plugins/p1"; red "an engine plugin" "plugins: not empty"
# the layers' content (verification 0.5 S8): every file of each overlay2 diff is the package's layer's, byte for byte, and nothing more or less
diffs() { ls -d "$d"/overlay2/*/diff; }
engine; echo extra >"$(diffs | head -1)/riding-along"; red "a file added to a layer's diff" "riding-along"
engine; f=$(find "$d/overlay2" -path '*/diff/etc/os-release'); printf 'ID=y\n' >"$f"; red "a file changed in a layer's diff (same size)" "etc/os-release"
engine; rm "$(find "$d/overlay2" -path '*/diff/usr/bin/core')"; red "a file missing from a layer's diff" "usr/bin/core"
engine; ln -sfn elsewhere "$(find "$d/overlay2" -path '*/diff/usr/bin/c')"; red "a symlink pointing elsewhere in a layer's diff" "usr/bin/c"
# and nothing else in the store: what pulls, containers or a running engine leave
engine; mkdir -p "$d/image/overlay2/layerdb/mounts/abc"; echo x >"$d/image/overlay2/layerdb/mounts/abc/mount-id"; red "a container's layer (layerdb/mounts)" "mounts"
engine; mkdir -p "$d/image/overlay2/distribution/v2metadata-by-diffid/sha256"; echo '[]' >"$d/image/overlay2/distribution/v2metadata-by-diffid/sha256/x"; red "pull metadata (distribution)" "distribution"
engine; mkdir -p "$d/image/overlay2/imagedb/metadata/sha256/$(printf '%064d' 7)"; echo x >"$d/image/overlay2/imagedb/metadata/sha256/$(printf '%064d' 7)/lastUpdated"; red "metadata of an image the package does not have" "metadata"
engine; echo x >"$(ls -d "$d"/image/overlay2/layerdb/sha256/* | head -1)/riding-along"; red "an extra file in a layer store entry" "riding-along"
engine; l=$(ls -d "$d"/image/overlay2/layerdb/sha256/* | head -1); echo "sha256:$(printf '%064d' 9)" >"$l/diff"; red "a layer store entry whose diff is not its layer's" "diff"
engine; rm -rf "$d/containers"; echo x >"$d/containers"; red "containers as a file" "containers"
# what an engine that only loaded images does leave is fine: empty pull metadata, empty mounts and tmp, an image's lastUpdated
engine; mkdir -p "$d/image/overlay2/distribution/diffid-by-digest" "$d/image/overlay2/layerdb/mounts" "$d/image/overlay2/layerdb/tmp" \
  "$d/image/overlay2/imagedb/metadata/sha256/$(ls "$d/image/overlay2/imagedb/content/sha256" | head -1)"
echo 2026-01-01T00:00:00Z >"$d/image/overlay2/imagedb/metadata/sha256/$(ls "$d/image/overlay2/imagedb/content/sha256" | head -1)/lastUpdated"
check && ok "empty pull metadata, mounts and tmp, and a package image's lastUpdated: green" || fail "what loading leaves: $(cat "$tmp/out")"
# audit 0.5 S19: engine-in-image.sh takes out of the image what its loading engine left (each name engine_check.py refuses)
l=$(grep -E '^for x in .*; do rm -rf "\$\{M:\?\}/var/lib/docker/\$x"; done$' "$R/release/sd-image/engine-in-image.sh")
miss=; for x in network runtimes buildkit volumes tmp containerd engine-id swarm trust plugins; do grep -qw -- "$x" <<<"${l%%; do*}" || miss="$miss $x"; done
[ -n "$l" ] && [ -z "$miss" ] && ok "engine-in-image.sh removes what an engine that ran leaves" || fail "engine-in-image.sh does not remove:${miss:- (no cleanup line)}"
# verification 0.5 S2, S19: and nothing of the VM: the apt lists, policy-rc.d and the VM's resolver out, the image's own put back, no container
miss=; while IFS= read -r x; do grep -qxF -- "$x" "$R/release/sd-image/engine-in-image.sh" || miss="$miss «$x»"; done <<'EOF2'
c apt-get clean; rm -rf "$M/var/lib/apt/lists/"*; rm -f "$M/usr/sbin/policy-rc.d" "$r"
[ ! -e "$saved" ] && [ ! -L "$saved" ] || mv "$saved" "$r"
find "$M/var/lib/docker/containers" -mindepth 1 -delete 2>/dev/null || true
EOF2
[ -z "$miss" ] && ok "engine-in-image.sh takes out what the VM put in and puts the image's resolver back" || fail "engine-in-image.sh does not:$miss"
# verification 0.5b XS2: around the diffs, only what overlay2 and the layer store write, in their own form; the diffs' files with
# their layer's modes, owners and extended attributes; the top of image/overlay2 too
c0=$(ls -d "$d"/overlay2/*/lower | head -1); c0=${c0%/lower}
engine; echo x >"$c0/riding-along"; red "a file beside a layer's diff" "riding-along"
engine; echo "free text" >"$c0/link"; red "a layer's link that is not a short id" "/link"
engine; printf 'l/ABC:free text' >"$c0/lower"; red "a layer's lower that is not a list of links" "/lower"
# a real image: a layer with 7 or more below it has a lower longer than 200 characters (each «l/<26>», joined by «:»)
engine; k=$(cat "$c0/link"); printf 'l/%s' "$k" >"$c0/lower"; for _ in $(seq 9); do printf ':l/%s' "$k" >>"$c0/lower"; done
check && ok "a layer's lower of ten links ($(wc -c <"$c0/lower") characters): green" || fail "a long lower: $(cat "$tmp/out")"
engine; k=$(cat "$c0/link"); printf 'l/%s' "$k" >"$c0/lower"; for _ in $(seq 290); do printf ':l/%s' "$k" >>"$c0/lower"; done; printf ':free text' >>"$c0/lower"
red "a lower of valid links past 8192 characters, with text at its end" "/lower"
# the cap itself (verification 0.5c): only valid links, 300 of them (8699 characters, past Docker's 128 layers): red, never read whole
engine; k=$(cat "$c0/link"); printf 'l/%s' "$k" >"$c0/lower"; for _ in $(seq 299); do printf ':l/%s' "$k" >>"$c0/lower"; done
red "a lower of only valid links past 8192 characters ($(wc -c <"$c0/lower"))" "/lower"
engine; echo x >"$c0/committed"; red "a committed marker that is not empty" "/committed"
engine; echo x >"$c0/work/work/f"; red "something in a layer's work/" "/work"
engine; echo x >"$d/overlay2/l/note"; red "a file in overlay2/l" "overlay2/l/note"
engine; ln -s /etc "$d/overlay2/l/ABCDEFGHIJKLMNOPQRSTUVWXYZ"; red "a link in overlay2/l to something that is not a layer's diff" "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
engine; ln -s "../$(printf '%064d' 6)/diff" "$d/overlay2/l/ABCDEFGHIJKLMNOPQRSTUVWXYZ"; red "a link in overlay2/l to the diff of no image's layer" "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
engine; echo "1234 free text" >"$(ls -d "$d"/image/overlay2/layerdb/sha256/* | head -1)/size"; red "free text in a layer store entry's size" "/size"
engine; p=$(ls "$d"/image/overlay2/layerdb/sha256/*/parent | head -1); echo "free text" >"$p"; red "free text in a layer store entry's parent" "/parent"
engine; m=$d/image/overlay2/imagedb/metadata/sha256/$(ls "$d/image/overlay2/imagedb/content/sha256" | head -1); mkdir -p "$m"; echo "2026-01-01 free text" >"$m/lastUpdated"; red "free text in an image's lastUpdated" "lastUpdated"
engine; mkdir -p "$d/image/overlay2/extra"; red "a name the store does not have at the top of image/overlay2" "image/overlay2/extra"
engine; chmod u+s "$(find "$d/overlay2" -path '*/diff/usr/bin/core')"; red "a mode a layer's file does not have (setuid)" "usr/bin/core: its mode"
engine; f=$(find "$d/overlay2" -path '*/diff/etc/os-release'); python3 -I -c "import os,sys;os.setxattr(sys.argv[1],'user.note',b'free text')" "$f" &&
  red "an extended attribute the layer does not give" "etc/os-release: its mode" || fail "could not set a user xattr here (tmpfs)"
echo; [ "$failures" = 0 ] && echo "engine: all green" || echo "engine: $failures failed"; exit "$failures"
