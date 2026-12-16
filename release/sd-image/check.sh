#!/bin/bash
# Checks an SD image already built, read-only and with no block device (fs.sh: fuse2fs and mtools on the file): it carries the Tonatiuh package of its version, the first-run unit
# (enabled) and its script, and the engine with exactly the package's images (Tonatiuh itself not installed: the first run does it);
# nothing from the home and no secrets: the guardian with the blocklist over what could carry them (ours, etc, boot, root, home,
# cloud-init's, the engine's store, and whatever the build added or changed anywhere) and no private key or SSH host key
# (a shared image cannot carry keys: they would be the same on every Pi). What the package carries packed (the images: tar → tar.gz
# layers) is opened, so the blocklist is looked for inside it too; what cannot be opened is red.
# Also, the package the image carries has to be the one sealed by a rehearsal (its sum in a release/output/rehearsed-*), and the
# image's copy has to equal that package. A guardian that does not get to run (exits ≥2) is a failure.
# Usage: TONATIUH_BLOCKLIST=<file> check.sh <…-raspberrypi-arm64.img.xz> <sealed tonatiuh-<version>.tar.gz>   (sudo: fuse2fs as root reads every file)
# It needs the pinned base image the build started from (release/matrix/images.sha256, in the cache build.sh uses; under sudo, the
# invoking user's): what the build added or changed anywhere is checked against it (audit 0.5 S2).
# Only in tests (with TONATIUH_TEST=1, or the old TONATIUH_PRUEBA=1): TONATIUH_SEALS=<folder> (or TONATIUH_SELLOS) instead of release/output,
# and TONATIUH_BASE_XZ=<file> instead of the pinned base image.
set -uo pipefail
export LC_ALL=C
here=$(cd "$(dirname "$0")" && pwd); root=$(cd "$here/../.." && pwd)
xzimg=$(readlink -f "${1:?usage: check.sh <.img.xz image> <sealed package>}"); package=$(readlink -f "${2:?usage: check.sh <.img.xz image> <sealed package>}")
seals=$root/release/output; [ "${TONATIUH_TEST:-${TONATIUH_PRUEBA:-}}" != 1 ] || seals=${TONATIUH_SEALS:-${TONATIUH_SELLOS:-$seals}}
v=$(basename "$xzimg" | sed -n 's/^tonatiuh-\(.*\)-raspberrypi-arm64\.img\.xz$/\1/p'); [ -n "$v" ] || { echo "unexpected image name" >&2; exit 2; }
# under sudo HOME is root's, which may not have the cache folder yet; without a temporary folder nothing below is safe
mkdir -p "$HOME/.cache/tonatiuh-producto/tmp" && T=$(mktemp -d "$HOME/.cache/tonatiuh-producto/tmp/revisar-sd.XXXXXX") && [ -d "$T" ] ||
  { echo "could not make a temporary folder in $HOME/.cache/tonatiuh-producto/tmp" >&2; exit 2; }
M=$T/raiz; mkdir -p "$M"; failures=0
# shellcheck source=SCRIPTDIR/fs.sh
. "$here/fs.sh"
clean_up() { for m in "$M" "$T/base"; do mountpoint -q "$m" && sudo umount -l "$m"; done; rm -rf "$T"; }
trap clean_up EXIT
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "SD image $v"
sum=$(sha256sum "$package" | cut -d' ' -f1)
# «paquete <sum> <name>» is the seal's line format (release/rehearse.sh writes it)
grep -qsx "paquete $sum $(basename "$package")" "$seals"/rehearsed-* && ok "the package is one sealed by a rehearsal" || fail "the package is not one sealed by a rehearsal (its sum is in no rehearsed-*)"
(cd "$(dirname "$xzimg")" && sha256sum -c "$(basename "$xzimg").sha256" >/dev/null 2>&1) && ok "its .sha256 matches" || fail "its .sha256 does not match or is missing"
xz -dc "$xzimg" >"$T/imagen.img"
read -r s1 _ < <(part "$T/imagen.img" 1) || true; read -r s2 z2 < <(part "$T/imagen.img" 2) || true
[ -n "${s1:-}" ] && [ -n "${z2:-}" ] || { echo "no partitions 1 and 2 in the image" >&2; exit 2; }
p_out "$T/imagen.img" "$s2" "$z2" "$T/p2.ext4" || { echo "could not copy the root file system out of the image" >&2; exit 2; }   # fs.sh
# ext4 keeps where the root file system was last mounted: only / (or nothing) may be there, never a build path (audit 0.5 S1)
lm=$(dumpe2fs -h "$T/p2.ext4" 2>/dev/null | sed -n 's/^Last mounted on: *//p')
case $lm in '') fail "could not read the root file system's last-mounted field" ;;
  / | "<not available>") ok "the root file system's last-mounted field holds no build path" ;;
  *) fail "the root file system's last-mounted field holds a path (${#lm} characters): the build's mount point" ;; esac
# an orphan file named in the superblock (its inode at 0x280) with the feature off (compat 0x1000, at 0x5C): the kernel refuses whatever
# file later gets that inode (0.5b, the real image: e2fsck turned the feature off and kept the inode; SSH never came up). dumpe2fs does not print it
sb() { od -An -tu4 -j $((1024 + $1)) -N4 "$T/p2.ext4" 2>/dev/null | tr -d ' '; }
oi=$(sb 0x280); fc=$(sb 0x5C)
if [ -z "$oi" ] || [ -z "$fc" ]; then fail "could not read the root file system's superblock"
elif [ "$oi" != 0 ] && [ $((fc & 0x1000)) = 0 ]; then fail "the root file system's superblock names an orphan file (inode $oi) with the feature off: the kernel refuses that inode"
else ok "the root file system's superblock names no orphan file without its feature"; fi
# and the raw bytes of the whole image (verification 0.5 VS1): a copy of the superblock in the journal, a deleted file in free blocks
# or slack is in no file the guardian reads. Counted, never printed. Under sudo the home and the user are the caller's; root's own would
# match Raspberry Pi OS itself. Any case, only the forms that point at the build machine (0.5b ruling on XS1): the home, /home/<user>,
# ~<user>, <user>@<this host>, the build cache, and where a desktop automounts (/run/media/<user>, /media/<user>); the bare user name
# alone is no term
testing=; [ "${TONATIUH_TEST:-${TONATIUH_PRUEBA:-}}" != 1 ] || testing=1
h=$HOME; [ "$(id -u)" != 0 ] || [ -z "${SUDO_USER:-}" ] || h=$(getent passwd "$SUDO_USER" | cut -d: -f6)
u=$(id -un); [ "$(id -u)" != 0 ] || [ -z "${SUDO_USER:-}" ] || u=$SUDO_USER; host=$(hostname 2>/dev/null)
terms=${TONATIUH_PRIVATE_TERMS:-${TONATIUH_PRIVADOS:-}}; [ -n "$testing" ] || terms=
{ echo .cache/tonatiuh-producto; if [ -n "$terms" ]; then printf '%s\n' $terms; else case $h in / | /root | '') ;; *) echo "$h" ;; esac
  case $u in root | '') ;; *) printf '%s\n' "/home/$u" "~$u" "/run/media/$u" "/media/$u"; [ -z "$host" ] || echo "$u@$host" ;; esac; fi; } >"$T/raw-terms"
n=$(grep -caiF -f "$T/raw-terms" "$T/imagen.img"); e=$?
if [ "$e" -ge 2 ]; then fail "could not read the image's raw bytes"
elif [ "$n" = 0 ]; then ok "the image's raw bytes hold no build path nor the home (journal and free blocks included)"
else fail "the image's raw bytes hold $n build path(s) or the home, outside any file (the root file system's journal or free blocks)"; fi
# the root file system read-only (its journal not replayed: nothing written), the boot partition copied out
fs_up "$T/p2.ext4" "$M" ro,norecovery && boot_out "$T/imagen.img" $((s1 * 512)) "$T/boot" || { echo "could not read the image" >&2; exit 2; }

grep -qx "version=$v" "$M/opt/tonatiuh-package/$v/version.txt" 2>/dev/null && [ -s "$M/opt/tonatiuh-package/$v/tonatiuh-images-$v.tar" ] &&
  ok "the $v package, with its images" || fail "the $v package is not complete"
[ -f "$M/etc/systemd/system/tonatiuh-first-run.service" ] && [ -L "$M/etc/systemd/system/multi-user.target.wants/tonatiuh-first-run.service" ] &&
  cmp -s "$here/tonatiuh-first-run.service" "$M/etc/systemd/system/tonatiuh-first-run.service" && ok "the first-run unit, enabled" || fail "no enabled first-run unit"
cmp -s "$here/first-run.sh" "$M/usr/local/lib/tonatiuh/first-run.sh" && ok "its script" || fail "no first-run script"
cmp -s "$here/tonatiuh-notice.service" "$M/etc/systemd/system/tonatiuh-notice.service" && cmp -s "$here/tonatiuh-notice.timer" "$M/etc/systemd/system/tonatiuh-notice.timer" &&
  ok "the note's unit and timer" || fail "no tonatiuh-notice.service or .timer"
mkdir -p "$T/sellado"; tar -xzf "$package" -C "$T/sellado" --no-same-owner
diff -r "$T/sellado/$v" "$M/opt/tonatiuh-package/$v" >/dev/null 2>&1 && ok "the image's package equals the sealed one" || fail "the image's package does not equal the sealed one"
[ ! -e "$M/opt/tonatiuh" ] && ok "Tonatiuh not installed (the first run installs it)" || fail "it already carries /opt/tonatiuh"
# 0.5: the engine in the image holds exactly the sealed package's images and nothing of an engine that ran (engine_check.py)
tar -xf "$T/sellado/$v/tonatiuh-images-$v.tar" -C "$T" images-arm64.tar.gz 2>/dev/null || fail "the sealed package has no images-arm64.tar.gz"
# shellcheck disable=SC2024  # root reads the engine's files; the report is this user's own file
sudo python3 -I "$here/engine_check.py" "$M" "$T/images-arm64.tar.gz" >"$T/engine" 2>&1 &&
  ok "the engine holds exactly the sealed package's images (by digest and tag), and nothing of an engine that ran" || fail "the engine: $(head -3 "$T/engine" | tr '\n' ' ')"

# no keys: neither SSH host keys nor private keys in what does not belong to a system package
found=; for k in "$M"/etc/ssh/ssh_host_*key; do [ -e "$k" ] && found=1; done
[ -z "$found" ] && ok "no SSH host keys (each Pi makes its own)" || fail "it carries SSH host keys"
private=$(sudo grep -rlE -- '-----BEGIN ([A-Z]+ )?PRIVATE KEY-----' "$M/etc" "$M/root" "$M/home" "$M/opt" "$M/usr/local" "$T/boot" "$M/var/lib/cloud" 2>/dev/null | sed "s|^$M||; s|^$T/boot|/boot/firmware|")
[ -z "$private" ] && ok "no private keys" || fail "private keys: $(tr '\n' ' ' <<<"$private")"

# nothing from the home: the guardian, with the blocklist, over what could carry it; the blocklist and gitleaks count
a=$T/arbol; mkdir -p "$a"
mkdir -p "$a/boot/firmware" && cp -a "$T/boot/." "$a/boot/firmware/" || fail "could not copy boot/firmware from the image: the check would see only part of it"
for d in opt/tonatiuh-package usr/local/lib/tonatiuh etc root home var/lib/cloud var/lib/docker; do
  [ -e "$M/$d" ] || continue
  (cd "$M" && sudo cp -a --parents "$d" "$a") 2>/dev/null || fail "could not copy $d from the image: the check would see only part of it"   # relative: without the mount's path
done
# what the build added or changed anywhere in the image, against the pinned base image it started from (audit 0.5 S2): the folders
# above are not all it writes (apt and dpkg, the engine, logs); what the base shipped untouched stays out
if [ -n "$testing" ] && [ -n "${TONATIUH_BASE_XZ:-}" ]; then basexz=$TONATIUH_BASE_XZ
else
  read -r bsum _ _ < <(grep ' raspios-trixie-arm64 ' "$root/release/matrix/images.sha256")
  basexz=$HOME/.cache/tonatiuh-producto/vm/raspios-trixie-arm64.xz
  [ -f "$basexz" ] || [ -z "${SUDO_USER:-}" ] || basexz=$(getent passwd "$SUDO_USER" | cut -d: -f6)/.cache/tonatiuh-producto/vm/raspios-trixie-arm64.xz
  [ -f "$basexz" ] && [ "$(sha256sum "$basexz" | cut -d' ' -f1)" = "$bsum" ] || basexz=
fi
if [ -z "$basexz" ]; then fail "no pinned base image to tell what the build added (release/sd-image/build.sh downloads it)"
else
  xz -dc "$basexz" >"$T/base.img"; read -r b2 bz < <(part "$T/base.img" 2) || true
  if [ -n "${bz:-}" ] && p_out "$T/base.img" "$b2" "$bz" "$T/base2.ext4" && fs_up "$T/base2.ext4" "$T/base" ro,norecovery; then
    # shellcheck disable=SC2024  # root reads the image; the report is this user's file
    sudo python3 -I "$here/added.py" "$T/base" "$M" "$a" >"$T/added" 2>&1 && ok "what the build added or changed anywhere is checked too ($(tail -1 "$T/added"))" ||
      fail "could not tell what the build added: $(tail -1 "$T/added")"
    # nothing of the VM that put the engine in (engine-in-image.sh; audit 0.5 S2): its policy-rc.d, the image's resolver saved aside or
    # the VM's in its place, apt lists; each as the base image has it, or absent as in the base
    same() { if [ -L "$M/$1" ] || [ -L "$T/base/$1" ]; then [ "$(readlink "$M/$1")" = "$(readlink "$T/base/$1")" ]
      elif [ -e "$M/$1" ] || [ -e "$T/base/$1" ]; then sudo cmp -s "$M/$1" "$T/base/$1"; fi; }
    vm=; while IFS= read -r f; do same "$f" || vm="$vm /$f"; done < <(printf '%s\n' usr/sbin/policy-rc.d etc/.resolv.conf.tonatiuh etc/resolv.conf etc/dpkg/dpkg.cfg.d/tonatiuh-no-docs
      cd "$M" && sudo find var/lib/apt/lists -type f 2>/dev/null)
    [ -z "$vm" ] && ok "nothing left of the VM that put the engine in (policy-rc.d, resolver, apt lists as the base has them)" ||
      fail "left by the VM that put the engine in:$(cut -d' ' -f1-6 <<<"$vm")"
    # the engine's packages: no docs or man pages, only copyright files (engine-in-image.sh's dpkg exclusion; 0.5b ruling)
    docs=$(cd "$a" && find usr/share/doc usr/share/man \( -type f -o -type l \) ! -path 'usr/share/doc/*/copyright' 2>/dev/null | sort)
    [ -z "$docs" ] && ok "the build added no docs or man pages (only copyright files)" ||
      fail "the build added $(wc -l <<<"$docs") docs or man pages (no dpkg exclusion?), e.g. $(head -2 <<<"$docs" | tr '\n' ' ')"
  else fail "could not read the base image"; fi
fi
sudo chown -R "$(id -u):$(id -g)" "$a"; chmod -R u+rwX "$a"
# the SBOMs, flattened and without tzdata's zone catalog (usr/share/zoneinfo/): the rest of them is checked in full
while IFS= read -r -d '' j; do python3 -I "$here/sbom-for-guardian.py" "$j" >"${j%.json}.txt" && rm "$j" || fail "could not read the SBOM ${j#"$a"/}"; done < <(find "$a" -name '*.spdx.json' -print0)
# clean.sh first, while the archives are still whole (it reads their headers, and reds what it cannot open or does not know)
"$root/release/clean.sh" "$a" >"$T/limpio" 2>&1 && ok "nothing from the laptop that built it and no build paths" || fail "it carries something from the laptop: $(head -3 "$T/limpio" | tr '\n' ' ')"
# then every tar, gzip, xz, zstd, bzip2, zip and cpio is opened next to itself (<file>.d), at any depth, for the guardian to read inside
unpack() {
  local f x n more; : >"$T/unpacked"; : >"$T/refused"   # the folders this unpacked: only they are unpacked archives and layers for world.py
  for n in $(seq 1 12); do
    more=0
    while IFS= read -r -d '' f; do
      x=$f.d k=$(od -An -tx1 -N6 "$f" 2>/dev/null | tr -d ' \n')
      case $k in 1f8b* | fd377a585a00 | 28b52ffd* | 425a68* | 504b0304* | 504b0506* | 30373037303[127]) ;;
        *) [ "$(od -An -c -j257 -N5 "$f" 2>/dev/null | tr -d ' ')" = ustar ] || continue ;; esac   # not an archive: its .d is a plain folder
      if [ -e "$x" ] || [ -L "$x" ]; then   # one this unpacked before (its list); one the image brought is red (audit 0.5 S4)
        grep -qxF "$x" "$T/unpacked" "$T/refused" ||
          { fail "${x#"$a"/} is already next to ${f#"$a"/} in the image: that archive cannot be opened and checked"; echo "$x" >>"$T/refused"; }
        continue
      fi
      case $k in
        1f8b*) mkdir "$x" && gzip -dc "$f" >"$x/x" ;; fd377a585a00) mkdir "$x" && xz -dc "$f" >"$x/x" ;;
        28b52ffd*) mkdir "$x" && zstd -qdc "$f" >"$x/x" ;; 425a68*) mkdir "$x" && bzip2 -dc "$f" >"$x/x" ;;
        504b0304* | 504b0506*) mkdir "$x" && unzip -qq "$f" -d "$x" ;;
        # cpio (an initramfs): its members in <file>.d, and what follows its trailer (another cpio, compressed) in <file>.after-trailer
        30373037303[127]) mkdir "$x" && e=$(python3 -I "$root/release/tools/cpio-end.py" "$f") &&
          (cd "$x" && cpio -id --no-absolute-filenames --no-preserve-owner --quiet) <"$f" &&
          { [ "$e" -ge "$(stat -c %s "$f")" ] || tail -c +$((e + 1)) "$f" >"$f.after-trailer"; } ;;
        *) mkdir "$x" && tar -xf "$f" -C "$x" --no-same-owner --no-same-permissions ;;   # ustar, checked above
      esac 2>/dev/null || fail "could not open ${f#"$a"/}: what is inside it cannot be checked"
      echo "$x" >>"$T/unpacked"; chmod -R u+rwX "$x" 2>/dev/null; more=1
    done < <(find "$a" -type f -print0)
    [ "$more" = 1 ] || return 0
  done
  fail "packed more than $n deep: the innermost is not checked"
}
unpack
# the world's data out of the copy (world.py: tzdata's zone catalog, the pinned OUI registry, Go's copy of the catalog; unpacked
# archives read through what they hold and their headers), as decided at 0.4's close; if it fails the check is not that one
python3 -I "$here/world.py" "$a" "$T/unpacked" >"$T/world" 2>&1 ||   # its problems, or what it crashed on: never a status line instead
  fail "could not set the world's data apart: $({ grep -E '^problem: |^[A-Za-z]*(Error|Exception)' "$T/world" || tail -3 "$T/world"; } | head -5 | tr '\n' ' ')"
TONATIUH_BLOCKLIST=${TONATIUH_BLOCKLIST:-${TONATIUH_LISTA_NEGRA:-}}   # 0.4: the Spanish name is an alias until 1.0
# a release's binaries carry the repository's URL (build.sh links it in): the guardian takes out that exact string, and only it
[ -n "${TONATIUH_REPO_URL:-}" ] || fail "missing TONATIUH_REPO_URL: a release is built with the repository's URL, which the guardian has to know to take it out of the binaries (and nothing else)"
export TONATIUH_REPO_URL
blocklist=(); [ -n "$TONATIUH_BLOCKLIST" ] && blocklist=(--blocklist "$TONATIUH_BLOCKLIST")
[ ${#blocklist[@]} -gt 0 ] || fail "without TONATIUH_BLOCKLIST the blocklist cannot be checked"
"$root/release/guardian/guardian.sh" "${blocklist[@]}" --tree "$a" >"$T/guardian" 2>&1; g=$?
# in a layer's CA bundle only a term's encoded forms (reversed, hex) do not count: base64 is full of short runs that read as one
# what it could not read is not clean (audit 0.5 S3): its helper-error and newline-name findings count too
home=$(grep -E ':(blocklist[a-z0-9-]*|lista-negra[a-z0-9-]*|gitleaks-[A-Za-z0-9-]+|helper-error|newline-name)$' "$T/guardian" | sed "s|$a||" |
  python3 -I -c 'import re, sys
# the CA exemption only for a CA bundle right inside a real layer: a folder this unpacked (its list) or an engine layer under the
# root (audit 0.5 S11)
a = sys.argv[1].rstrip("/") + "/"
layers = [re.escape(x[len(a):]) for x in open(sys.argv[2]).read().splitlines() if x.endswith(".tar.d") and x.startswith(a)]
ca = re.compile("(" + "|".join(layers + [r"var/lib/docker/overlay2/[0-9a-f]+/diff"]) + r")/(etc/ssl/certs/ca-certificates\.crt|usr/share/ca-certificates/mozilla/[^/]+\.crt):[0-9]+:blocklist-encoded")
for line in sys.stdin.read().splitlines():
    if not ca.fullmatch(line):
        print(line)' "$a" "$T/unpacked")
if [ "$g" -ge 2 ]; then fail "the guardian did not run (exited $g): $(head -1 "$T/guardian")"
elif [ -z "$home" ]; then ok "nothing from the home and no secrets (guardian with the blocklist)"
else fail "the guardian found: $(head -5 <<<"$home" | tr '\n' ' ')"; fi

echo; [ "$failures" = 0 ] && echo "SD image: all green" || echo "SD image: $failures failed"; exit "$failures"
