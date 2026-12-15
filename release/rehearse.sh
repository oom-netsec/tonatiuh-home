#!/bin/bash
# Rehearses the current commit and, only if everything comes out green, leaves the seal release/output/rehearsed-<commit>.
# Runs from a clean clone of THAT commit: the CI on the laptop, the package for both architectures and the VM matrix.
# Usage: rehearse.sh
set -euo pipefail
# clean environment: no variable of the caller trims or changes the rehearsal
# (the blacklist goes through: the CI requires it, audit 0.3 G1)
if [ "${REHEARSAL_CLEAN_ENV:-}" != "$$" ]; then exec env -i REHEARSAL_CLEAN_ENV="$$" HOME="${HOME:-}" PATH="$PATH" USER="${USER:-}" LOGNAME="${LOGNAME:-}" LANG="${LANG:-C.UTF-8}" TERM="${TERM:-dumb}" XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-}" TONATIUH_BLOCKLIST="${TONATIUH_BLOCKLIST:-${TONATIUH_LISTA_NEGRA:-}}" TONATIUH_REPO_URL="${TONATIUH_REPO_URL:-}" TONATIUH_FROM="${TONATIUH_FROM:-}" TONATIUH_FROM_04="${TONATIUH_FROM_04:-}" TONATIUH_FROM_02="${TONATIUH_FROM_02:-}" bash "$(readlink -f "$0")" "$@"; fi
[ -r "${TONATIUH_BLOCKLIST:-}" ] || { echo "missing blocklist: TONATIUH_BLOCKLIST=<readable file> (TONATIUH_LISTA_NEGRA also works until 1.0)" >&2; exit 1; }
export TONATIUH_BLOCKLIST
# a release carries the public repository's URL (the core's guides and «Report a device» links); it never lives in the tree:
# the maintainer keeps it next to the blocklist. build.sh checks its form
[ -n "${TONATIUH_REPO_URL:-}" ] || { echo "missing TONATIUH_REPO_URL=<the public repository's URL, ending in />: a release is built with it" >&2; exit 1; }
export TONATIUH_REPO_URL
# the matrix's update cells update from the sealed 0.3.1 package (kept outside the repo; cell.sh checks it against its pin)
[ -r "${TONATIUH_FROM:-}" ] || { echo "missing TONATIUH_FROM=<the sealed tonatiuh-0.3.1.tar.gz>: the matrix's update cells update from it" >&2; exit 1; }
export TONATIUH_FROM
# and from the published 0.4.0 package (design 0.5 §4), checked against from-0.4.0.sha256 by cell.sh
[ -r "${TONATIUH_FROM_04:-}" ] || { echo "missing TONATIUH_FROM_04=<the published tonatiuh-0.4.0.tar.gz>: the matrix's update04 cells update from it" >&2; exit 1; }
export TONATIUH_FROM_04
# and from 0.2.0, built from its tag (a fixture, never published; verification 0.5b XT1), checked against from-0.2.0.sha256 by cell.sh
[ -r "${TONATIUH_FROM_02:-}" ] || { echo "missing TONATIUH_FROM_02=<tonatiuh-0.2.0.tar.gz built from v0.2.0>: the matrix's getupdate02 cells begin with it" >&2; exit 1; }
export TONATIUH_FROM_02
unset REHEARSAL_CLEAN_ENV
ROOT=$(readlink -f "$(dirname "$(readlink -f "$0")")/.."); cd "$ROOT"
# shellcheck source=env.sh
source release/env.sh
[ -z "$(git status --porcelain)" ] || { echo "uncommitted changes: a commit is what gets rehearsed" >&2; exit 1; }
for x in podman docker node go python3 jq; do command -v "$x" >/dev/null || { echo "$x is missing: without it there is no seal" >&2; exit 1; }; done
commit=$(git rev-parse HEAD); T=$(mktemp -d "$TONATIUH_CACHE/tmp/rehearsal.XXXXXX"); trap 'chmod -R u+w "${T:?}" 2>/dev/null; rm -rf "${T:?}"' EXIT
git clone -q --no-hardlinks "$ROOT" "$T/repo"; git -C "$T/repo" checkout -q --detach "$commit"; git -C "$T/repo" config core.hooksPath .githooks; cd "$T/repo"
release/ci/all.sh
release/build.sh
# reproducible: the same commit built again in another clone (another path) gives the same package, byte for byte
git clone -q --no-hardlinks "$ROOT" "$T/other"; git -C "$T/other" checkout -q --detach "$commit"
(cd "$T/other" && release/build.sh >/dev/null)
v=$(cat release/version); a=$(sha256sum <"release/output/tonatiuh-$v.tar.gz"); b=$(sha256sum <"$T/other/release/output/tonatiuh-$v.tar.gz")
[ "$a" = "$b" ] || { echo "the package is not reproducible: two builds of the same commit give ${a%% *} and ${b%% *}" >&2; exit 1; }
echo "  ✓ reproducible: two builds in two clones, the same package (${a%% *})"
rm -rf "${T:?}/other"
# the package that is published carries its sum next to it, and the sum matches (what whoever downloads it will do)
(cd release/output && sha256sum -c "tonatiuh-$(cat ../version).tar.gz.sha256")
# the distro matrix (Task 7): without it there is no seal
[ -x release/matrix/matrix.sh ] || { echo "release/matrix/matrix.sh is missing: without the full matrix there is no seal" >&2; exit 1; }
release/matrix/matrix.sh --full "release/output/tonatiuh-$(cat release/version).tar.gz"
# the SD image from this package, its check and both offline cells (audit 0.5 S5): part of the seal, not a step that can be skipped.
# check.sh reads the seal's «paquete» line: a provisional seal in the clone, until the real one below
v=$(cat release/version); img=tonatiuh-$v-raspberrypi-arm64.img.xz
release/sd-image/build.sh "release/output/tonatiuh-$v.tar.gz"
printf 'paquete %s %s\n' "$(cut -d' ' -f1 "release/output/tonatiuh-$v.tar.gz.sha256")" "tonatiuh-$v.tar.gz" >"release/output/rehearsed-provisional"
sudo --preserve-env=TONATIUH_BLOCKLIST,TONATIUH_REPO_URL release/sd-image/check.sh "release/output/$img" "release/output/tonatiuh-$v.tar.gz"
rm -f release/output/rehearsed-provisional
release/sd-image/offline-test.sh "release/output/$img"
release/sd-image/offline-test.sh "release/output/$img" --no-router
# the tested package and its sum, next to the seal: the clone is deleted on exit, and what gets published is this, not a rebuilt one
mkdir -p "$ROOT/release/output"
cp "release/output/tonatiuh-$v.tar.gz" "release/output/tonatiuh-$v.tar.gz.sha256" "$ROOT/release/output/"
# and the get.sh build.sh made for the repository's Releases: a Release asset (release/assemble.sh; audit 0.5 T2)
cp release/output/get.sh "$ROOT/release/output/get.sh"
cp "release/output/$img" "release/output/$img.sha256" "release/output/${img%.img.xz}.engine.txt" "$ROOT/release/output/"
# and the matrix's results (audit 0.5 G4): written in the clone, they would die with it
res=result-${v%.*}.md; cp "release/matrix/$res" "$ROOT/release/output/"
(cd "$ROOT/release/output" && sha256sum -c "tonatiuh-$v.tar.gz.sha256" && sha256sum -c "$img.sha256")
# the seal's format is read by release/sd-image/check.sh («paquete <sum> <file>») and release/assemble.sh (the image's line and its
# offline cells, audit 0.5 S5/G4); «matriz <sum> <file>» names the matrix's results kept next to it
{ printf 'CI, paquete y matriz %s\npaquete %s %s\n' "$(date -u +%Y-%m-%dT%H:%MZ)" "$(cut -d' ' -f1 "$ROOT/release/output/tonatiuh-$v.tar.gz.sha256")" "tonatiuh-$v.tar.gz"   # which package was sealed
  printf 'imagen %s %s\noffline pi-imagen-sin-red green\noffline pi-imagen-sin-red-sin-router green\n' "$(cut -d' ' -f1 "$ROOT/release/output/$img.sha256")" "$img"
  printf 'matriz %s %s\n' "$(sha256sum <"$ROOT/release/output/$res" | cut -d' ' -f1)" "$res"; } >"$ROOT/release/output/rehearsed-$commit"
echo "rehearsed $commit in $((SECONDS / 60)) min"
