#!/bin/bash
# Downloads a tool at a pinned version, checks its SHA256 and prints where it is (outside the repo, in ~/.cache/tonatiuh-producto/tools,
# a folder name kept so existing caches stay valid).
# Usage: $(release/tools/fetch.sh gitleaks)   To move to a new version: change the version and hash here, in a PR.
set -euo pipefail
case "${1:-}" in
  gitleaks)   v=8.30.1; h=551f6fc83ea457d62a0d98237cbad105af8d557003051f41f3e7ca7b3f2470eb; inner=gitleaks
              u="https://github.com/gitleaks/gitleaks/releases/download/v$v/gitleaks_${v}_linux_x64.tar.gz";;
  shellcheck) v=0.11.0; h=8c3be12b05d5c177a04c29e3c78ce89ac86f1595681cab149b65b97c4e227198; inner=shellcheck-v$v/shellcheck
              u="https://github.com/koalaman/shellcheck/releases/download/v$v/shellcheck-v$v.linux.x86_64.tar.xz";;
  syft)       v=1.57.2; h=ad92bd3ec1b94a3df01d4d0aec199afa9c42b72e86da436ff5f837914d32706b; inner=syft
              u="https://github.com/anchore/syft/releases/download/v$v/syft_${v}_linux_amd64.tar.gz";;
  oui)        v=20260625; h=02aa2497d996577615f9cabe68678bf72976560709455abe7dbf5a8f6ae807a3; inner=./usr/share/ieee-data/oui.txt
              u="https://snapshot.debian.org/archive/debian/20260915T000000Z/pool/main/i/ieee-data/ieee-data_${v}_all.deb";;
  *) echo "usage: fetch.sh gitleaks|shellcheck|syft|oui" >&2; exit 2;;
esac
# the pinned binaries are Linux x86-64 (audit 0.3.1, R9): elsewhere, the tool on PATH, and only at the pinned version
if [ "$1" != oui ] && [ "$(uname -sm)" != "Linux x86_64" ]; then
  b=$(command -v "$1" || true)
  if [ -n "$b" ] && grep -qwE "v?${v//./\\.}" <<<"$("$b" version 2>/dev/null; "$b" --version 2>/dev/null)"; then echo "$b"; exit 0; fi
  echo "fetch.sh: the pinned $1 is for Linux x86-64 and this is $(uname -sm): install $1 $v (that exact version) and put it on your PATH${b:+ (the one at $b is another version)}" >&2
  exit 1
fi
d="${HOME:?}/.cache/tonatiuh-producto/tools"; dest="$d/$1-$v"; mkdir -p "$d"
# the folder was «herramientas» until 0.4: a copy there is taken (copied: other checkouts may still read the old folder) and checked below
o="$HOME/.cache/tonatiuh-producto/herramientas"; [ -e "$dest" ] || [ ! -x "$o/$1-$v" ] || cp -p "$o/$1-$v" "$o/$1-$v.sha256" "$d/" 2>/dev/null || true
# the cached copy is checked again on every use (its sum, written when it was fetched and verified): a changed one is fetched again
[ -x "$dest" ] && (cd "$d" && sha256sum -c --quiet --status "${dest##*/}.sha256" 2>/dev/null) || rm -f "$dest" "$dest.sha256"
if [ ! -x "$dest" ]; then
  t=$(mktemp -d "$d/.fetching.XXXXXX"); trap 'rm -rf "${t:?}"' EXIT
  curl -sSfL --retry 3 --proto '=https' -o "$t/a" "$u"
  echo "$h  $t/a" | sha256sum -c --quiet >&2 || { echo "$1 $v: the SHA256 does not match; not used" >&2; exit 1; }
  if [ "$1" = oui ]; then ar p "$t/a" data.tar.xz >"$t/d"; mv "$t/d" "$t/a"; fi
  tar -xf "$t/a" -C "$t" "$inner"; chmod 755 "$t/$inner"; mv -f "$t/$inner" "$dest"   # mv at the end: it is never left half done
  (cd "$d" && sha256sum "${dest##*/}" >"${dest##*/}.sha256")
fi
echo "$dest"
