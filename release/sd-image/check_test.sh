#!/bin/bash
# check.sh without root: a fake mount copies a tree built here. Green with everything in order; red if the guardian does not get to run
# (unreadable blocklist: exits 2), if the package is not one sealed by a rehearsal, or if the image's copy does not equal the sealed one.
set -u
# the maintainer's own blocklist (all.sh exports it) and private terms would win over the test's: the test uses only its own
unset TONATIUH_BLOCKLIST TONATIUH_LISTA_NEGRA TONATIUH_PRIVATE_TERMS TONATIUH_PRIVADOS
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'chmod -R u+rwX "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "check the SD image (without root)"
F=$tmp/fakes; mkdir -p "$F" "$tmp/home/.cache/tonatiuh-producto/tmp"
fake() { printf '#!/bin/bash\n%s\n' "${2:-exit 0}" >"$F/$1"; chmod +x "$F/$1"; }
fake sudo 'exec "$@"'; fake umount; fake mountpoint 'exit 1'
# no block device (0.5b ruling, fs.sh): the partition table of the image file, its ext4 through fuse2fs, its vfat through mtools.
# By the file argument itself, never by «$*»: a temporary path can hold anything by chance (verification 0.5 VS6)
# partition 2 at sector 16 of the fake image, where tree() writes its superblock ($P2START: elsewhere, past the end)
fake sfdisk '[ "$1" = -d ] && printf "%s1 : start=        8192, size=      524288, type=c\n%s2 : start=%12s, size=     1000000, type=83\n" "$2" "$2" "${P2START:-16}"'
fake fuse2fs "echo \"\$*\" >>'$tmp/fuse2fs.log'"'; case "${1##*/}" in base2.ext4) cp -a "$TREE/base/." "$2";; p2.ext4) cp -a "$TREE/root/." "$2";; esac'
fake mcopy 'for x; do t=$x; done; cp -a "$TREE/boot/." "$t"'
# the root file system's superblock: its last-mounted field ($TREE/lastmounted, if there is one) as dumpe2fs prints it; «EMPTY»: nothing
fake dumpe2fs '[ "$(cat "$TREE/lastmounted" 2>/dev/null)" = EMPTY ] || echo "Last mounted on:          $(cat "$TREE/lastmounted" 2>/dev/null || echo "<not available>")"'
tree() { # $1: if «other», the image's package is not the sealed one; «layer», the blocklist inside a layer of the images; «7z», a 7z in it
  rm -rf "$tmp/tree" "$tmp/p" "$tmp/l"; local r=$tmp/tree/root; mkdir -p "$r/opt/tonatiuh-package/9.9.9" "$r/etc/systemd/system/multi-user.target.wants" "$r/usr/local/lib/tonatiuh" "$r/boot/firmware" "$r/etc/ssh" "$tmp/tree/boot"
  echo version=9.9.9 >"$r/opt/tonatiuh-package/9.9.9/version.txt"; echo layer >"$tmp/layer"; tar -C "$tmp" --owner=0 --group=0 -cf "$r/opt/tonatiuh-package/9.9.9/tonatiuh-images-9.9.9.tar" layer
  if [ "${1:-}" = layer ]; then # the images as they go: a tar of tar.gz layers, the term inside a layer
    mkdir -p "$tmp/l/etc"; echo "wifi Ciudad_Falsa" >"$tmp/l/etc/wpa.conf"; tar -C "$tmp/l" --owner=0 --group=0 -czf "$tmp/l/abc.tar.gz" etc
    tar -C "$tmp/l" --owner=0 --group=0 -cf "$r/opt/tonatiuh-package/9.9.9/tonatiuh-images-9.9.9.tar" abc.tar.gz
  fi
  case ${1:-} in world*) # a layer as the real ones go (images tar → tar.gz → <layer>.tar) with the world's data in it, and a CA bundle
    mkdir -p "$tmp/l/L/usr/share/zoneinfo/America" "$tmp/l/L/usr/share/ca-certificates/mozilla" "$tmp/l/L/etc/ssl/certs"
    echo "TZif2" >"$tmp/l/L/usr/share/zoneinfo/America/Ciudad_Falsa"
    case $1 in world) ca="MIIB aslaF_daduiC xyz" ;; world-plain) ca="MIIB Ciudad_Falsa xyz" ;; world-other) ca="MIIB aslaF_daduiC xyz"; mkdir -p "$tmp/l/L/etc/otra" ;; esac
    if [ "$1" = world-other ]; then echo "$ca" >"$tmp/l/L/etc/otra/x.crt"; else echo "$ca" >"$tmp/l/L/usr/share/ca-certificates/mozilla/X.crt"; fi
    tar -C "$tmp/l/L" --owner=0 --group=0 -cf "$tmp/l/L.tar" usr etc; tar -C "$tmp/l" --owner=0 --group=0 -czf "$tmp/l/images.tar.gz" L.tar
    tar -C "$tmp/l" --owner=0 --group=0 -cf "$r/opt/tonatiuh-package/9.9.9/tonatiuh-images-9.9.9.tar" images.tar.gz ;;
  esac
  case ${1:-} in initrd*) # an initramfs as Raspberry Pi OS ships it: an early cpio, then a zstd cpio after its trailer
    mkdir -p "$tmp/i1/kernel" "$tmp/i2/etc"; echo fw >"$tmp/i1/kernel/fw"; echo ok >"$tmp/i2/etc/conf"
    if [ "$1" = initrd-second ]; then echo "wifi Ciudad_Falsa" >"$tmp/i2/etc/conf"; elif [ "$1" = initrd-first ]; then echo "wifi Ciudad_Falsa" >"$tmp/i1/kernel/fw"; fi
    { (cd "$tmp/i1" && printf '%s\n' kernel kernel/fw | cpio -o -H newc 2>/dev/null); (cd "$tmp/i2" && printf '%s\n' etc etc/conf | cpio -o -H newc 2>/dev/null) | zstd -q; } >"$tmp/tree/boot/initramfs8" ;;
  esac
  [ "${1:-}" = 7z ] && printf '7z\274\257\047\034\000\004algo' >"$r/opt/tonatiuh-package/9.9.9/extra.7z"
  [ "${1:-}" = gz ] && printf '\037\213\010\000broken' >"$r/opt/tonatiuh-package/9.9.9/broken.gz"
  # its one layer, unpacked (overlay2/<cache id>/diff), as it is in the package's images (verification 0.5 S8: the same files)
  e=$r/var/lib/docker/overlay2/c0ffee000000/diff; mkdir -p "$e/etc"; echo ID=x >"$e/etc/os-release"
  # zone-catalog links the build added, a city as the target (0.5b, the real image): inside a catalog to inside it (a layer's, the
  # root's) is the world's; a target out of the catalog, or a name out of it, is not
  case ${1:-} in
    zone-link) mkdir -p "$e/usr/share/zoneinfo/Mexico"; ln -s ../America/Ciudad_Falsa "$e/usr/share/zoneinfo/Mexico/General"
      mkdir -p "$r/usr/share/zoneinfo/Mexico"; ln -s ../America/Ciudad_Falsa "$r/usr/share/zoneinfo/Mexico/General" ;;
    zone-out) mkdir -p "$e/usr/share/zoneinfo"; ln -s ../../../etc/Ciudad_Falsa "$e/usr/share/zoneinfo/x" ;;
    zone-name) mkdir -p "$r/etc"; ln -s ../usr/share/zoneinfo/America/Ciudad_Falsa "$r/etc/localtime" ;;
  esac
  # «engine-ca»: the CA bundle in an engine layer with an encoded form of the blocklist by chance (the world's); «engine-ca-other»: the same elsewhere
  # «repo-url»: the engine's binary carries the repository URL build.sh links in (its owner on the blocklist); «repo-handle»: and the handle alone
  case ${1:-} in repo-*) printf '\177ELF\0\0https://example.com/Ciudad_Falsa/tonatiuh/\0\0' >"$e/servicio"
    [ "$1" = repo-handle ] && printf 'user\0Ciudad_Falsa\0' >>"$e/servicio" ;; esac
  case ${1:-} in engine-ca*) mkdir -p "$e/etc/ssl/certs" "$e/etc/otra"
    if [ "$1" = engine-ca ]; then echo "MIIB aslaF_daduiC xyz" >"$e/etc/ssl/certs/ca-certificates.crt"; else echo "MIIB aslaF_daduiC xyz" >"$e/etc/otra/x.crt"; fi ;; esac
  # 0.5: the engine in the image, holding the package's arm64 images (a docker-archive appended to the images tar); «engine-extra»: one more
  python3 -I - "$tmp" "$r" "${1:-}" <<'PY2'
import hashlib, io, json, os, sys, tarfile
t, r, case = sys.argv[1:]; cache = "c0ffee000000"; e = f"{r}/var/lib/docker/overlay2/{cache}/diff"
lt = io.BytesIO()   # the layer as the package carries it: a tar of its diff (one layer: its chain id is its diff id)
with tarfile.open(fileobj=lt, mode="w", format=tarfile.PAX_FORMAT) as a:
    for p in sorted(os.path.relpath(os.path.join(w, n), e) for w, ds, fs in os.walk(e) for n in ds + fs):
        a.add(os.path.join(e, p), arcname=p, recursive=False, filter=lambda i: i.replace(uname="root", gname="root", mtime=0))   # its owners: the files' (0.5b XS2 compares them)
layer = lt.getvalue(); diff = "sha256:" + hashlib.sha256(layer).hexdigest()
body = json.dumps({"rootfs": {"type": "layers", "diff_ids": [diff]}}).encode(); h = hashlib.sha256(body).hexdigest(); b = io.BytesIO()
with tarfile.open(fileobj=b, mode="w:gz") as a:
    for n, d in ((f"{diff[7:]}.tar", layer), (f"{h}.json", body), ("manifest.json", json.dumps([{"Config": f"{h}.json", "RepoTags": ["tonatiuh-product/core:9.9.9"], "Layers": [f"{diff[7:]}.tar"]}]).encode())):
        i = tarfile.TarInfo(n); i.size = len(d); a.addfile(i, io.BytesIO(d))
open(f"{t}/images-arm64.tar.gz", "wb").write(b.getvalue())
d = f"{r}/var/lib/docker/image/overlay2"; os.makedirs(f"{d}/imagedb/content/sha256")
open(f"{d}/imagedb/content/sha256/{h}", "wb").write(body)
if case == "engine-extra": open(f"{d}/imagedb/content/sha256/{'7' * 64}", "w").write("{}")
json.dump({"Repositories": {"tonatiuh-product/core": {"tonatiuh-product/core:9.9.9": f"sha256:{h}"}}}, open(f"{d}/repositories.json", "w"))
# its tar-split (the layer's tar headers, base64 in gzipped JSON); «tarsplit-term»: the blocklist inside an encoded header (an owner)
import base64, gzip
lb = io.BytesIO()
with tarfile.open(fileobj=lb, mode="w", format=tarfile.PAX_FORMAT) as lt:
    # «tarsplit-extra»: one more member, which the layer's diff does not have
    for n, data, kind in (("etc", b"", tarfile.DIRTYPE), ("etc/os-release", b"ID=x\n", tarfile.REGTYPE)) + ((("etc/riding-along", b"x", tarfile.REGTYPE),) if case == "tarsplit-extra" else ()):
        i = tarfile.TarInfo(n); i.type = kind; i.size = len(data); i.uname = "Ciudad_Falsa" if case == "tarsplit-term" else "root"
        lt.addfile(i, io.BytesIO(data) if data else None)
raw, ts, end = lb.getvalue(), [], 0
for m in tarfile.open(fileobj=io.BytesIO(raw)).getmembers():
    ts += [{"type": 2, "payload": base64.b64encode(raw[end:m.offset_data]).decode()}, {"type": 1, "name": m.name, "size": m.size}]; end = m.offset_data + m.size
ts.append({"type": 2, "payload": base64.b64encode(raw[end:]).decode()})
ld = f"{d}/layerdb/sha256/{diff[7:]}"; os.makedirs(ld); open(f"{ld}/cache-id", "w").write(cache); open(f"{ld}/diff", "w").write(diff)
open(f"{ld}/tar-split.json.gz", "wb").write(gzip.compress("".join(json.dumps(e) + "\n" for e in ts).encode(), mtime=0))
PY2
  [ "${1:-}" = no-arm64 ] || tar -C "$tmp" --owner=0 --group=0 -rf "$r/opt/tonatiuh-package/9.9.9/tonatiuh-images-9.9.9.tar" images-arm64.tar.gz
  # the pinned base image the build started from (audit 0.5 S2): what it shipped untouched is not the build's (its zone catalog, say)
  mkdir -p "$tmp/tree/base/usr/share/zoneinfo/America" "$r/usr/share/zoneinfo/America"
  echo "TZif2 Ciudad_Falsa" >"$tmp/tree/base/usr/share/zoneinfo/America/Ciudad_Falsa"; cp "$tmp/tree/base/usr/share/zoneinfo/America/Ciudad_Falsa" "$r/usr/share/zoneinfo/America/"
  # «added-log»: the build wrote the blocklist in a file outside the folders checked before 0.5 (an apt log)
  [ "${1:-}" = added-log ] && { mkdir -p "$r/var/log/apt"; echo "Commandline: wifi Ciudad_Falsa" >"$r/var/log/apt/history.log"; }
  # «predot»: an archive with a folder <archive>.d already next to it in the image (audit 0.5 S4); «decoy-ca»: a plain folder named
  # *.tar.d, not an unpacked layer, with an encoded form of the blocklist in a CA bundle (S11)
  [ "${1:-}" = predot ] && { mkdir -p "$tmp/pd/etc" "$r/etc/x.tar.d"; echo "wifi Ciudad_Falsa" >"$tmp/pd/etc/wpa.conf"; tar -C "$tmp/pd" --owner=0 --group=0 -cf "$r/etc/x.tar" etc
    echo 'umask 022' >"$r/etc/profile"; mkdir -p "$r/etc/profile.d"; }   # and a plain file with its .d (not an archive: never red)
  # audit 0.5 S19: cases the guards below were never seen to catch
  case ${1:-} in
    opt-installed) mkdir -p "$r/opt/tonatiuh" ;;
    deep) mkdir -p "$tmp/dp"; echo inner >"$tmp/dp/x"; for _ in $(seq 1 13); do gzip -c "$tmp/dp/x" >"$tmp/dp/y"; mv "$tmp/dp/y" "$tmp/dp/x"; done; cp "$tmp/dp/x" "$r/etc/deep.gz" ;;
    bad-sbom) mkdir -p "$r/opt/tonatiuh-package/9.9.9/sbom"; echo '{ not json' >"$r/opt/tonatiuh-package/9.9.9/sbom/core.spdx.json" ;;
    empty-images) : >"$r/opt/tonatiuh-package/9.9.9/tonatiuh-images-9.9.9.tar" ;;
  esac
  # verification 0.5 VS3 and S2: the term under the root's own run/ and dev/, as an empty folder's or a FIFO's name; what the VM that
  # put the engine in leaves (engine-in-image.sh): its policy-rc.d, the image's resolver saved aside or the VM's in its place, apt lists
  case ${1:-} in
    run-term) mkdir -p "$r/run/x" "$r/dev"; echo "wifi Ciudad_Falsa" >"$r/run/x/y"; echo "wifi Ciudad_Falsa" >"$r/dev/note" ;;
    dir-term) mkdir -p "$r/var/lib/Ciudad_Falsa" ;;
    fifo-term) mkdir -p "$r/var/lib"; mkfifo "$r/var/lib/Ciudad_Falsa" ;;
    policy-rc) mkdir -p "$r/usr/sbin"; printf '#!/bin/sh\nexit 101\n' >"$r/usr/sbin/policy-rc.d" ;;
    resolv-saved) echo "nameserver 192.0.2.53" >"$r/etc/.resolv.conf.tonatiuh" ;;
    resolv-vm) echo "nameserver 192.0.2.53" >"$r/etc/resolv.conf" ;;
    # 0.5b ruling: the engine's packages bring only copyright files under usr/share/doc, nothing under usr/share/man
    doc-added) mkdir -p "$r/usr/share/doc/docker.io"; echo "see the guide" >"$r/usr/share/doc/docker.io/README.md" ;;
    man-added) mkdir -p "$r/usr/share/man/man1"; echo ".TH DOCKER 1" >"$r/usr/share/man/man1/docker.1" ;;
    doc-copyright) mkdir -p "$r/usr/share/doc/docker.io"; echo "Copyright: someone" >"$r/usr/share/doc/docker.io/copyright" ;;
    nodocs-left) mkdir -p "$r/etc/dpkg/dpkg.cfg.d"; echo "path-exclude=/usr/share/doc/*" >"$r/etc/dpkg/dpkg.cfg.d/tonatiuh-no-docs" ;;
    apt-lists) mkdir -p "$r/var/lib/apt/lists"; echo "Package: docker.io" >"$r/var/lib/apt/lists/archive.example_debian_dists_trixie_main_binary-arm64_Packages" ;;
    # S11: a decoy path that only ends like an engine layer, deeper in the tree, gets no CA exemption
    decoy-engine-ca) mkdir -p "$r/etc/x/var/lib/docker/overlay2/abc123/diff/etc/ssl/certs"
      echo "MIIB aslaF_daduiC xyz" >"$r/etc/x/var/lib/docker/overlay2/abc123/diff/etc/ssl/certs/ca-certificates.crt" ;;
  esac
  [ "${1:-}" = decoy-ca ] && { mkdir -p "$r/etc/decoy.tar.d/etc/ssl/certs"; echo "MIIB aslaF_daduiC xyz" >"$r/etc/decoy.tar.d/etc/ssl/certs/ca-certificates.crt"; }
  mkdir -p "$tmp/p"; cp -a "$r/opt/tonatiuh-package/9.9.9" "$tmp/p/"; tar -C "$tmp/p" --owner=0 --group=0 -czf "$tmp/tonatiuh-9.9.9.tar.gz" 9.9.9
  [ "${1:-}" = other ] && echo changed >"$r/opt/tonatiuh-package/9.9.9/version.txt.extra"
  cp "$R/release/sd-image/tonatiuh-first-run.service" "$r/etc/systemd/system/"; ln -s /etc/systemd/system/tonatiuh-first-run.service "$r/etc/systemd/system/multi-user.target.wants/"
  cp "$R/release/sd-image/first-run.sh" "$r/usr/local/lib/tonatiuh/"; cp "$R/release/sd-image/tonatiuh-notice.service" "$R/release/sd-image/tonatiuh-notice.timer" "$r/etc/systemd/system/"
  case ${1:-} in   # one line different from the repository's (S19: each of these runs as root on every Pi)
    unit-diff) echo "# x" >>"$r/etc/systemd/system/tonatiuh-first-run.service" ;; script-diff) echo "# x" >>"$r/usr/local/lib/tonatiuh/first-run.sh" ;;
    timer-diff) echo "# x" >>"$r/etc/systemd/system/tonatiuh-notice.timer" ;;
  esac
  # «raw-build», «raw-home»: a build path or the home in the image's raw bytes, 1 MiB in (a journal block of the root file system,
  # far from its superblock), in no file the guardian reads (verification 0.5 VS1)
  # the root file system's superblock, 1 KiB into partition 2: zeros but for the orphan file feature (compat 0x1000, at 0x5C) and
  # the orphan file's inode (at 0x280). «orphan-dangling»: the inode named, the feature off (0.5b, the real image); «orphan-on»: both
  local fc='\0\0\0\0' oi='\0\0\0\0'; case ${1:-} in orphan-dangling) oi='\014\0\0\0' ;; orphan-on) oi='\014\0\0\0'; fc='\0\020\0\0' ;; esac
  { echo "image"; head -c $((16 * 512 + 1024 - 6)) /dev/zero; head -c $((0x5C)) /dev/zero; printf "$fc"; head -c $((0x280 - 0x5C - 4)) /dev/zero
    printf "$oi"; head -c $((1024 - 0x280 - 4)) /dev/zero
    case ${1:-} in raw-*) head -c 1048576 /dev/zero
      case $1 in raw-build) printf '/home/someone/.cache/tonatiuh-producto/tmp/imagen-sd.AbC123/raiz\0' ;; raw-root) printf '/root/.profile\0' ;;
        raw-form-*) printf '%s\0' "$RAW" ;;
        *) printf '%s/x\0' "$tmp/home" ;; esac ;; esac; } |
    xz >"$tmp/s/tonatiuh-9.9.9-raspberrypi-arm64.img.xz"; (cd "$tmp/s" && sha256sum tonatiuh-9.9.9-raspberrypi-arm64.img.xz >tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256)
}
mkdir -p "$tmp/s" "$tmp/seals"; echo "Ciudad_Falsa" >"$tmp/blocklist"
# the seal, in the format release/rehearse.sh writes
seal() { printf 'CI, paquete y matriz 2026-01-01T00:00Z\npaquete %s tonatiuh-9.9.9.tar.gz\n' "$(sha256sum "$tmp/tonatiuh-9.9.9.tar.gz" | cut -d' ' -f1)" >"$tmp/seals/rehearsed-abc"; }
gl=${GITLEAKS:-$("$R/release/tools/fetch.sh" gitleaks)}
echo base | xz >"$tmp/base.xz"
run() { env HOME="${HOME2:-$tmp/home}" GITLEAKS="$gl" PATH="$F:$PATH" TREE="$tmp/tree" TONATIUH_TEST=1 TONATIUH_SEALS="$tmp/seals" TONATIUH_BLOCKLIST="$1" TONATIUH_BASE_XZ="${BASE-$tmp/base.xz}" \
  TONATIUH_REPO_URL="${REPO_URL-https://example.com/Ciudad_Falsa/tonatiuh/}" \
  "$R/release/sd-image/check.sh" "$tmp/s/tonatiuh-9.9.9-raspberrypi-arm64.img.xz" "$tmp/tonatiuh-9.9.9.tar.gz" >"$tmp/out" 2>&1; }
tree; seal
run "$tmp/blocklist" && ok "everything in order: green" || fail "should be green: $(grep ✗ "$tmp/out")"
# 0.5b ruling: both root file systems (the image's and the base image's) read through fuse2fs read-only, the journal not replayed
[ "$(grep -c . "$tmp/fuse2fs.log")" = 2 ] && ! grep -v 'ro,norecovery' "$tmp/fuse2fs.log" | grep -q . && grep -q '/p2.ext4 ' "$tmp/fuse2fs.log" && grep -q '/base2.ext4 ' "$tmp/fuse2fs.log" &&
  ok "check.sh reads both root file systems through fuse2fs, read-only" || fail "check.sh reads a root file system writable: $(tr '\n' ' ' <"$tmp/fuse2fs.log")"
run "$tmp/does-not-exist" && fail "with an unreadable blocklist it should fail" || { grep -q 'guardian did not run' "$tmp/out" && ok "the guardian did not run (exits 2): red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
rm "$tmp/seals/rehearsed-abc"; run "$tmp/blocklist" && fail "with an unsealed package it should fail" || { grep -q 'not one sealed' "$tmp/out" && ok "an unsealed package: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree other; seal; run "$tmp/blocklist" && fail "with another package in the image it should fail" || { grep -q 'does not equal the sealed one' "$tmp/out" && ok "the image's package differs from the sealed one: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree; seal; run "$tmp/blocklist"; ! grep -q 'carries something from the laptop' "$tmp/out" && ok "the checked tree does not carry the mount's path (with the \$HOME)" || fail "copied with the mount's path: $(grep laptop "$tmp/out" | head -1)"
# 0.5: the engine holds exactly the sealed package's images; one more image in it: red
tree engine-extra; seal; run "$tmp/blocklist" && fail "with an image the package does not have it should fail" ||
  { grep -q 'the engine: an image the package does not have' "$tmp/out" && ok "an image in the engine the package does not have: red" || fail "engine-extra red for another reason: $(grep ✗ "$tmp/out")"; }
# the repository URL build.sh links into binaries: required, and only that exact string is taken out before the guardian reads them
tree repo-url; seal; REPO_URL='' run "$tmp/blocklist" && fail "without TONATIUH_REPO_URL it should fail" ||
  { grep -q 'TONATIUH_REPO_URL' "$tmp/out" && ok "without TONATIUH_REPO_URL (a release is built with it): red" || fail "no repo URL: $(grep ✗ "$tmp/out")"; }
run "$tmp/blocklist" && ok "a binary with the repository URL in it (its owner on the blocklist): green" || fail "repo URL in a binary: $(grep ✗ "$tmp/out")"
tree repo-handle; seal; run "$tmp/blocklist" && fail "the handle outside the URL passed" ||
  { grep -q 'the guardian found: .*diff/servicio:.*blocklist' "$tmp/out" && ok "the handle alone, outside the URL: red" || fail "repo handle: $(grep ✗ "$tmp/out")"; }
# world.py's problems are shown, never a status line instead
tree tarsplit-extra; seal; run "$tmp/blocklist" && fail "a tar-split entry the layer lacks passed" ||
  { grep -q "could not set the world's data apart: .*etc/riding-along.*is not in its diff" "$tmp/out" && ok "a tar-split entry the layer lacks: red, naming it" || fail "tarsplit-extra: $(grep ✗ "$tmp/out")"; }
# audit 0.5 S2: what the build added anywhere is checked, not only the folders listed before 0.5; the base's own files are not
tree added-log; seal; run "$tmp/blocklist" && fail "the blocklist in a log the build wrote (var/log) passed" ||
  { grep -q 'the guardian found: .*var/log/apt/history.log:1:blocklist' "$tmp/out" && ok "the blocklist in a file the build wrote outside the old folders (var/log): red" || fail "added log: $(grep ✗ "$tmp/out")"; }
tree predot; seal; run "$tmp/blocklist" && fail "an archive with a <archive>.d already next to it passed" ||
  { [ "$(grep -c 'is already next to' "$tmp/out")" = 1 ] && ok "an archive with a folder <archive>.d already next to it: red, never deleted unread; a plain file's .d (etc/profile.d) is not" || fail "predot: $(grep ✗ "$tmp/out")"; }
tree decoy-ca; seal; run "$tmp/blocklist" && fail "a CA bundle in a plain *.tar.d folder got the layer's exemption" ||
  { grep -q 'the guardian found: .*decoy.tar.d/etc/ssl/certs/ca-certificates.crt:1:blocklist-encoded' "$tmp/out" && ok "a plain folder named *.tar.d is not a layer: its CA bundle gets no exemption" || fail "decoy CA: $(grep ✗ "$tmp/out")"; }
tree doc-copyright; seal; run "$tmp/blocklist" && grep -q 'added no docs or man pages' "$tmp/out" && ok "a copyright file the engine's packages brought: green" || fail "doc-copyright: $(grep ✗ "$tmp/out" | head -2)"
tree zone-link; seal; run "$tmp/blocklist" && ok "zone-catalog links the build added, a city as the target, in a layer's catalog and the root's: green" || fail "zone links: $(grep ✗ "$tmp/out" | head -2)"
# verification 0.5 VS3, S2: what the build left under run/ or dev/, or only as a name, and what the VM left, is red
for c in "zone-out|the guardian found: .*added-names.txt:[0-9]*:blocklist" "zone-name|the guardian found: .*added-names.txt:[0-9]*:blocklist" \
         "run-term|the guardian found: .*run/x/y:1:blocklist" "dir-term|the guardian found: .*added-names.txt:[0-9]*:blocklist" "fifo-term|the guardian found: .*added-names.txt:[0-9]*:blocklist" \
         "policy-rc|left by the VM that put the engine in: /usr/sbin/policy-rc.d" "resolv-saved|left by the VM that put the engine in: /etc/.resolv.conf.tonatiuh" \
         "doc-added|added 1 docs or man pages" "man-added|added 1 docs or man pages" "nodocs-left|left by the VM that put the engine in: /etc/dpkg/dpkg.cfg.d/tonatiuh-no-docs" \
         "resolv-vm|left by the VM that put the engine in: /etc/resolv.conf" "apt-lists|left by the VM that put the engine in: /var/lib/apt/lists/" \
         "decoy-engine-ca|the guardian found: .*etc/x/var/lib/docker/overlay2/abc123/diff/etc/ssl/certs/ca-certificates.crt:1:blocklist-encoded"; do
  tree "${c%%|*}"; seal; run "$tmp/blocklist" && fail "${c%%|*}: it passed" ||
    { grep -q "${c#*|}" "$tmp/out" && ok "${c%%|*}: red («${c#*|}»)" || fail "${c%%|*}: red for something else: $(grep ✗ "$tmp/out" | head -2)"; }
done
# audit 0.5 S2: without the pinned base image (none, or one whose sum is not the pinned one) it cannot tell what the build added: red
tree; seal; BASE='' run "$tmp/blocklist" && fail "with no pinned base image it passed" ||
  { grep -q 'no pinned base image' "$tmp/out" && ok "no pinned base image: red" || fail "no base: $(grep ✗ "$tmp/out" | head -2)"; }
mkdir -p "$tmp/home/.cache/tonatiuh-producto/vm"; echo other | xz >"$tmp/home/.cache/tonatiuh-producto/vm/raspios-trixie-arm64.xz"
BASE='' run "$tmp/blocklist" && fail "with a base image that is not the pinned one it passed" ||
  { grep -q 'no pinned base image' "$tmp/out" && ok "a base image whose sum is not the pinned one: red" || fail "wrong base: $(grep ✗ "$tmp/out" | head -2)"; }
rm -rf "$tmp/home/.cache/tonatiuh-producto/vm"
# audit 0.5 S19: each of these is red, naming what is wrong
for c in "opt-installed|it already carries /opt/tonatiuh" "deep|packed more than" "bad-sbom|could not read the SBOM" "empty-images|is not complete" \
         "unit-diff|no enabled first-run unit" "script-diff|no first-run script" "timer-diff|no tonatiuh-notice" "no-arm64|has no images-arm64.tar.gz"; do
  tree "${c%%|*}"; seal; run "$tmp/blocklist" && fail "${c%%|*}: it passed" ||
    { grep -q "${c#*|}" "$tmp/out" && ok "${c%%|*}: red («${c#*|}»)" || fail "${c%%|*}: red for something else: $(grep ✗ "$tmp/out" | head -2)"; }
done
# audit 0.5 S3: what the guardian could not read is not clean: its helper-error and newline-name findings are red
tree; printf 'x' >"$tmp/tree/root/etc/a
b"; seal; run "$tmp/blocklist" && fail "a file name with a newline passed" ||
  { grep -q 'newline-name' "$tmp/out" && ok "a file name with a newline (the guardian's newline-name): red" || fail "newline-name: $(grep ✗ "$tmp/out")"; }
tree; printf '\0bin' >"$tmp/tree/root/etc/blob.bin"; seal
# the guardian reads it from inside the tree (a relative path); clean.sh, earlier, by its full path: only the guardian's read fails
printf '#!/bin/bash\ncase "$*" in *TONATIUH_REPO_URL*) [ "${*: -1}" = etc/blob.bin ] && exit 1;; esac\nexec %s "$@"\n' "$(command -v python3)" >"$F/python3"; chmod +x "$F/python3"
run "$tmp/blocklist"; rc=$?; rm -f "$F/python3"
[ $rc != 0 ] && grep -q 'helper-error' "$tmp/out" && ok "a binary the guardian could not read (its helper-error): red" || fail "helper-error ($rc): $(grep ✗ "$tmp/out")"
# audit 0.5 S1: ext4 keeps the last place the root file system was mounted; a build path there (the builder's home) is red
for lm in / "<not available>"; do tree; echo "$lm" >"$tmp/tree/lastmounted"; seal; run "$tmp/blocklist" && ok "the last-mounted field «$lm»: green" || fail "last-mounted $lm: $(grep ✗ "$tmp/out")"; done
# verification 0.5b: a field that could not be read (nothing from dumpe2fs) is red, never taken as clean
tree; echo EMPTY >"$tmp/tree/lastmounted"; seal; run "$tmp/blocklist" && fail "an unreadable last-mounted field passed" ||
  { grep -q "could not read the root file system's last-mounted field" "$tmp/out" && ok "an unreadable last-mounted field: red" || fail "empty last-mounted: $(grep ✗ "$tmp/out")"; }
# the orphan file named in the superblock with its feature off: the kernel refuses whatever file later gets that inode (0.5b, the real
# image: SSH never came up in the offline cells). Named with the feature on: green. A superblock that cannot be read: red
tree orphan-dangling; seal; run "$tmp/blocklist" && fail "an orphan file named with its feature off passed" ||
  { grep -q 'superblock names an orphan file (inode 12) with the feature off' "$tmp/out" && ok "an orphan file named with its feature off: red" || fail "orphan dangling: $(grep ✗ "$tmp/out")"; }
tree orphan-on; seal; run "$tmp/blocklist" && ok "an orphan file named with its feature on: green" || fail "orphan on: $(grep ✗ "$tmp/out")"
tree; seal; P2START=99999999 run "$tmp/blocklist" && fail "an unreadable superblock passed" ||
  { grep -q "could not read the root file system's superblock" "$tmp/out" && ok "an unreadable superblock: red" || fail "unreadable superblock: $(grep ✗ "$tmp/out")"; }
tree; echo /home/someone/.cache/tonatiuh-producto/tmp/imagen-sd.AbC123/raiz >"$tmp/tree/lastmounted"; seal; run "$tmp/blocklist" && fail "a build path in the last-mounted field passed" ||
  { grep -q 'last-mounted field holds a path (64 characters):' "$tmp/out" && ! grep -q 'someone\|xxxx' "$tmp/out" && ok "a build path in the last-mounted field: red; only its length is printed, not the path nor its shape (verification 0.5 VS7)" || fail "last-mounted path: $(grep ✗ "$tmp/out")"; }
# verification 0.5 VS1: the raw bytes of the whole image too (the root file system's journal and free blocks): counted, never printed
tree raw-build; seal; run "$tmp/blocklist" && fail "a build path in the image's raw bytes passed" ||
  { grep -q 'raw bytes hold 1 build path(s)' "$tmp/out" && ! grep -q someone "$tmp/out" && ok "a build path in a journal-like block, in no file: red, and not printed" || fail "raw build path: $(grep ✗ "$tmp/out")"; }
# verification 0.5b XS1: as in production, no TONATIUH_PRIVATE_TERMS: the home itself is the term; under sudo, the caller's (getent),
# never root's; a home of / or /root is no term (it would match Raspberry Pi OS itself). Only the raw scan's own line is looked at
tree raw-home; seal; run "$tmp/blocklist" && fail "the home in the image's raw bytes passed" ||
  { grep -q 'raw bytes hold 1 build path(s)' "$tmp/out" && ! grep -q "$tmp/home" "$tmp/out" && ok "the home in the image's raw bytes, in no file: red, and not printed" || fail "raw home: $(grep ✗ "$tmp/out")"; }
fake id '[ "$1" = -u ] && echo 0 || exec /usr/bin/id "$@"'; mkdir -p "$tmp/roothome"
sudo_run() { printf '#!/bin/sh\necho "someone:x:1000:1000::%s:/bin/bash"\n' "$1" >"$F/getent"; chmod +x "$F/getent"; SUDO_USER=someone HOME2=$tmp/roothome run "$tmp/blocklist"; }
sudo_run "$tmp/home"; grep -q 'raw bytes hold 1 build path(s)' "$tmp/out" && ok "under sudo, the caller's home (not root's) in the raw bytes: red" || fail "raw home under sudo: $(grep 'raw bytes' "$tmp/out")"
tree raw-root; seal
for hh in /root /; do sudo_run "$hh"; grep -q 'raw bytes hold no build path' "$tmp/out" && ok "a home of «$hh» is no raw term: green" || fail "home $hh as a raw term: $(grep 'raw bytes' "$tmp/out")"; done
# 0.5b ruling on XS1: each form that points at the build machine, in any case, is red; the bare user name alone is green
fake hostname 'echo BuildBox'
for f in "/HOME/SomeOne/src|red" "~SOMEONE/.bashrc|red" "/Run/Media/SomeOne/rootfs|red" "/MEDIA/someone/bootfs|red" "someone@buildbox|red" "/x/.Cache/Tonatiuh-Producto/tmp|red" "the someone account|green"; do
  RAW=${f%|*} tree raw-form-x; seal; sudo_run "$tmp/hh"
  if [ "${f#*|}" = red ]; then grep -q 'raw bytes hold 1 build path(s)' "$tmp/out" && ! grep -qi 'someone' "$tmp/out" && ok "«${f%|*}» in the raw bytes: red, not printed" || fail "raw form ${f%|*}: $(grep 'raw bytes' "$tmp/out")"
  else grep -q 'raw bytes hold no build path' "$tmp/out" && ok "the bare user name alone in the raw bytes: green" || fail "bare name: $(grep 'raw bytes' "$tmp/out")"; fi
done
rm -f "$F/id" "$F/getent" "$F/hostname"
# the CA bundle in an engine layer: the same narrow exemption as in a packed layer; the same encoded form elsewhere in it: red
tree engine-ca; seal; run "$tmp/blocklist" && ok "the CA bundle in an engine layer, an encoded form by chance: green" || fail "engine CA: $(grep ✗ "$tmp/out")"
tree engine-ca-other; seal; run "$tmp/blocklist" && fail "an encoded form elsewhere in an engine layer passed" ||
  { grep -q 'the guardian found: .*overlay2/.*/diff/etc/otra/x.crt:1:blocklist-encoded' "$tmp/out" && ok "the same elsewhere in an engine layer: red" || fail "engine CA other: $(grep ✗ "$tmp/out")"; }
# the engine's tar-split is read through its decoded headers: the blocklist inside an encoded header is red, where it is
tree tarsplit-term; seal; run "$tmp/blocklist" && fail "with the blocklist in an encoded tar-split header it should fail" ||
  { grep -q 'the guardian found: .*layerdb/sha256/[0-9a-f]*/tar-split.headers.txt:[0-9]*:blocklist' "$tmp/out" && ok "the blocklist inside an encoded header of the engine's tar-split: red, in its decoded headers" || fail "tar-split term: $(grep ✗ "$tmp/out")"; }
# the engine's layers are scanned too: the blocklist in one is red
tree; echo "wifi Ciudad_Falsa" >"$(ls -d "$tmp"/tree/root/var/lib/docker/overlay2/*/diff/etc)/wpa.conf"; seal
run "$tmp/blocklist" && fail "with the blocklist in an engine layer it should fail" ||
  { grep -q 'the guardian found: .*overlay2/.*/diff/etc/wpa.conf:1:blocklist' "$tmp/out" && ok "the blocklist in a layer of the engine: red, and it says where" || fail "engine layer: $(grep ✗ "$tmp/out")"; }
# something from the blocklist in the image (0.4: the guardian's rule is «blocklist»; 0.3 called it «lista-negra»)
tree; echo "Ciudad_Falsa" >"$tmp/tree/root/etc/hostname"; seal
run "$tmp/blocklist" && fail "with the blocklist in the image it should fail" || { grep -q 'the guardian found: .*etc/hostname:1:blocklist' "$tmp/out" && ok "the blocklist in the image: red, and it says where" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
# audit 0.4, R6: the blocklist inside what the package carries packed (tar → tar.gz layer → file), and what cannot be opened, red
tree layer; seal
run "$tmp/blocklist" && fail "with the blocklist inside a layer it should fail" || { grep -q 'the guardian found: .*wpa.conf:1:blocklist' "$tmp/out" && ok "the blocklist inside an image layer: red, and it says where" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
# the close of 0.4: the world's data (world.py) leaves the copy checked, and in the CA bundle only a term's encoded forms (by chance in
# base64) do not count; the same encoded form elsewhere, or the term itself in the bundle, is red
tree world; seal; run "$tmp/blocklist" && ok "a layer's zone catalog and an encoded form in the CA bundle: green" || fail "the world's data: $(grep ✗ "$tmp/out")"
tree world-plain; seal; run "$tmp/blocklist" && fail "the term itself in the CA bundle should fail" || { grep -q 'mozilla/X.crt:1:blocklist' "$tmp/out" && ok "the term itself in the CA bundle: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree world-other; seal; run "$tmp/blocklist" && fail "an encoded form outside the CA bundle should fail" || { grep -q 'otra/x.crt:1:blocklist-encoded' "$tmp/out" && ok "an encoded form outside the CA bundle: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
# the initramfs is opened like the images: the guardian reads its members, also those of the zstd cpio after the first one
tree initrd; seal; run "$tmp/blocklist" && ok "a clean initramfs (cpio, then zstd cpio): green" || fail "a clean initramfs: $(grep ✗ "$tmp/out")"
tree initrd-second; seal; run "$tmp/blocklist" && fail "the term in the initramfs's second cpio should fail" || { grep -q 'the guardian found: .*initramfs8.*etc/conf:1:blocklist' "$tmp/out" && ok "the term in the initramfs's zstd cpio: red, and it names the member" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree initrd-first; seal; run "$tmp/blocklist" && fail "the term in the initramfs's first cpio should fail" || { grep -q 'the guardian found: .*initramfs8\.d/kernel/fw:1:blocklist' "$tmp/out" && ! grep -q 'boot/firmware/initramfs8:0:' "$tmp/out" && ok "the term in the initramfs's first cpio: red in its member, not in the packed bytes" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree 7z; seal; run "$tmp/blocklist" && fail "with something it cannot open it should fail" || ok "something packed it cannot open: red"
# verification 0.4, VR7: an archive of a known kind that does not open (a broken gzip) is red for that reason, not checked as is
tree gz; seal
run "$tmp/blocklist" && fail "with a broken gzip it should fail" || { grep -q 'could not open .*broken.gz' "$tmp/out" && ok "a broken gzip: red, and it says which" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
# audit 0.4, R11: each guard has a test that fails without it
tree; seal; echo broken >"$tmp/s/tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256"
run "$tmp/blocklist" && fail "with a wrong .sha256 it should fail" || { grep -q '.sha256 does not match' "$tmp/out" && ok "a wrong .sha256: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree; seal; run "" && fail "without TONATIUH_BLOCKLIST it should fail" || { grep -q 'without TONATIUH_BLOCKLIST' "$tmp/out" && ok "without the blocklist: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree; echo key >"$tmp/tree/root/etc/ssh/ssh_host_ed25519_key"; seal
run "$tmp/blocklist" && fail "with SSH host keys it should fail" || { grep -q 'carries SSH host keys' "$tmp/out" && ok "SSH host keys: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree; mkdir -p "$tmp/tree/root/usr/local/share"; printf -- '-----BEGIN ''PRIVATE KEY-----\nx\n' >"$tmp/tree/root/usr/local/share/k"; seal
run "$tmp/blocklist" && fail "with a private key it should fail" || { grep -q 'private keys: /usr/local/share/k' "$tmp/out" && ok "a private key: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
tree; echo "/home/fulano/src" >"$tmp/tree/root/etc/motd"; seal
TONATIUH_PRIVATE_TERMS="/home/fulano" run "$tmp/blocklist" && fail "with the laptop's home in it it should fail" || { grep -q 'carries something from the laptop' "$tmp/out" && ok "the laptop's home in the image: red" || fail "red for another reason: $(grep ✗ "$tmp/out")"; }
# audit 0.4, R21 and R22: a fresh HOME (sudo's) works; no temporary folder stops it; a partial copy is red
tree; seal; mkdir -p "$tmp/home2"; HOME2=$tmp/home2 run "$tmp/blocklist" && ok "a HOME without the cache folder (as under sudo): green" || fail "a fresh HOME: $(grep ✗ "$tmp/out" | head -3)"
mkdir -m 555 "$tmp/home3"; HOME2=$tmp/home3 run "$tmp/blocklist"; e=$?
[ "$e" = 2 ] && grep -q 'temporary folder' "$tmp/out" && ok "no temporary folder: it stops" || fail "without a temporary folder it went on (exit $e): $(tail -2 "$tmp/out")"
fake cp 'case "$*" in *--parents*etc*) exit 1;; esac; exec /usr/bin/cp "$@"'; run "$tmp/blocklist"; rm "$F/cp"
grep -q 'could not copy etc' "$tmp/out" && ok "a copy that fails: red" || fail "a failed copy was not red: $(grep ✗ "$tmp/out")"
tree; seal
# the old names (TONATIUH_PRUEBA, TONATIUH_SELLOS, TONATIUH_LISTA_NEGRA) still work
env HOME="$tmp/home" GITLEAKS="$gl" PATH="$F:$PATH" TREE="$tmp/tree" TONATIUH_PRUEBA=1 TONATIUH_SELLOS="$tmp/seals" TONATIUH_LISTA_NEGRA="$tmp/blocklist" TONATIUH_BASE_XZ="$tmp/base.xz" TONATIUH_REPO_URL=https://example.com/Ciudad_Falsa/tonatiuh/ \
  "$R/release/sd-image/check.sh" "$tmp/s/tonatiuh-9.9.9-raspberrypi-arm64.img.xz" "$tmp/tonatiuh-9.9.9.tar.gz" >"$tmp/out" 2>&1 &&
  ok "TONATIUH_PRUEBA, TONATIUH_SELLOS and TONATIUH_LISTA_NEGRA still work" || fail "old names: $(grep ✗ "$tmp/out")"
echo; [ "$failures" = 0 ] && echo "check: all green" || echo "check: $failures failed"; exit "$failures"
