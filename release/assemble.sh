#!/bin/bash
# The Release's assets in one folder (audit 0.5 T2, G8), from what a rehearsal left (its seal, the package it sealed and get.sh) and
# the SD image built from that package: the package and the image with their .sha256, get.sh, the release public key, and one
# SHA256SUMS over the package, the image and get.sh, in sha256sum's text form, which get.sh reads and the owner signs. It signs nothing:
# it prints the owner's signing command (release/sign.sh), get.sh included. A package no rehearsal sealed, a file that does not match
# its .sha256, a get.sh not built for a Releases URL, or a publish folder that already holds something: refused, nothing written.
# Usage: assemble.sh <rehearsal output folder> <new publish folder>   (only in tests, with TONATIUH_TEST=1: TONATIUH_RELEASE_PUB)
set -euo pipefail
src=$(readlink -f "${1:?usage: assemble.sh <rehearsal output folder> <new publish folder>}"); dst=${2:?}
here=$(cd "$(dirname "$0")" && pwd); pub=$here/signing/tonatiuh-release.pub
[ "${TONATIUH_TEST:-}" != 1 ] || pub=${TONATIUH_RELEASE_PUB:-$pub}
die() { echo "assemble.sh: $*" >&2; exit 1; }
pkgs=("$src"/tonatiuh-*.tar.gz); [ "${#pkgs[@]}" = 1 ] && [ -f "${pkgs[0]}" ] || die "not exactly one tonatiuh-<version>.tar.gz in $src"
p=$(basename "${pkgs[0]}"); v=${p#tonatiuh-}; v=${v%.tar.gz}
[[ $v =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || die "$p does not name a release version"
img=tonatiuh-$v-raspberrypi-arm64.img.xz
for f in "$p" "$img"; do
  [ -f "$src/$f" ] && [ -f "$src/$f.sha256" ] || die "$f or its .sha256 is missing in $src"
  (cd "$src" && sha256sum -c "$f.sha256" >/dev/null 2>&1) || die "$f does not match its .sha256"
done
seal=$(grep -lsx "paquete $(sha256sum "$src/$p" | cut -d' ' -f1) $p" "$src"/rehearsed-* | head -1 || true)
[ -n "$seal" ] || die "$p is not one a rehearsal sealed (its sum is in no rehearsed-*)"
# the image too, with both offline cells green, in that same seal (audit 0.5 S5, G4)
grep -qx "imagen $(sha256sum "$src/$img" | cut -d' ' -f1) $img" "$seal" || die "$img is not the image the rehearsal sealed with $p (no «imagen» line with its sum)"
for c in pi-imagen-sin-red pi-imagen-sin-red-sin-router; do grep -qx "offline $c green" "$seal" || die "the seal does not record the offline cell $c green"; done
# and the matrix's results it names by their sum are next to it, unchanged: a swapped result is caught here, not by hand (verification 0.5b, G4)
res=result-${v%.*}.md; [ -f "$src/$res" ] && grep -qx "matriz $(sha256sum <"$src/$res" | cut -d' ' -f1) $res" "$seal" ||
  die "$src/$res is not the matrix's results the rehearsal sealed (no «matriz» line with its sum)"
# get.sh as build.sh makes it: an https Releases URL and the release key (a test copy, with its local URL and test key, only in tests)
url='^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~-]+){2,}/releases$'; [ "${TONATIUH_TEST:-}" != 1 ] || url="$url|^http://127\.0\.0\.1:[0-9]+/r$"
grep -qE "$url" <<<"$(sed -n "s/^RELEASES='\(.*\)'$/\1/p" "$src/get.sh" 2>/dev/null)" ||
  die "$src/get.sh is not one built for the repository's Releases (build.sh makes it from the repository URL)"
[ "$(sed -n "s/^PINNED_KEY='\(.*\)'$/\1/p" "$src/get.sh")" = "$(cut -d' ' -f1,2 "$pub")" ] ||
  die "$src/get.sh's pinned key is not the release key ($pub)"
# and the rest of it is this tree's release/get.sh (verification 0.5 VT7): an edited or stale file with those two lines right is not
# signed. The tree is the sealed commit's when the owner assembles; the seal itself does not record get.sh
"$here/tools/get-for.sh" "$here/get.sh" "$pub" "$(sed -n "s/^RELEASES='\(.*\)'$/\1/p" "$src/get.sh")" "$v" | cmp -s - "$src/get.sh" ||
  die "$src/get.sh is not this tree's release/get.sh built for its Releases URL and the version $v (an edited or stale copy): build it again"
[ ! -e "$dst" ] || [ -z "$(ls -A "$dst")" ] || die "$dst already holds something: give a new folder"
mkdir -p "$dst"; dst=$(readlink -f "$dst")
eng=${img%.img.xz}.engine.txt; [ -s "$src/$eng" ] || die "$eng is missing in $src: the engine's package versions go with the image"
cp "$src/$p" "$src/$p.sha256" "$src/$img" "$src/$img.sha256" "$src/$eng" "$src/get.sh" "$dst/"; cp "$pub" "$dst/tonatiuh-release.pub"
(cd "$dst" && sha256sum "$p" "$img" get.sh >SHA256SUMS)
echo "the Release's assets for $v in $dst; the owner signs them with:"
echo "  release/sign.sh <release private key> $dst/$p $dst/$img $dst/get.sh $dst/SHA256SUMS"
