#!/bin/bash
# Downloads the matrix's base images (cells.txt) to ~/.cache/tonatiuh-producto/vm and checks each one against the sum its project
# publishes (sha256 or sha512, whichever file sits next to it). The sha256 is kept in images.sha256; an image that is already there
# and matches is not downloaded again. Usage: fetch.sh [filter]   (e.g. «amd64»; without a filter, all of them)
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
d=$HOME/.cache/tonatiuh-producto/vm; mkdir -p "$d"
pins=$here/images.sha256; touch "$pins"
# official <url>: «algorithm hash» of the sum published for that file, or nothing
official() {
  local u=$1 n dir s
  n=${u##*/}; dir=${u%/*}
  for s in "$u.sha256" "$u.SHA256" "$u.sha512" "$u.CHECKSUM" "$dir/SHA256SUMS" "$dir/SHA512SUMS" "$dir/CHECKSUM" \
    "$dir/$(curl -fsSL --max-time 30 "$dir/" 2>/dev/null | grep -oE '[A-Za-z0-9._-]+-CHECKSUM' | head -1)"; do
    # the sum of a single file sometimes comes without its name; in a list, the file's line is looked for
    curl -fsSL --max-time 30 "$s" 2>/dev/null | tr -d '\r' | { case $s in "$u".*) cat ;; *) grep -F "$n" ;; esac; } | grep -oE '\b[0-9a-f]{128}\b|\b[0-9a-f]{64}\b' | head -1 |
      awk '{ print (length($1) == 128 ? "sha512" : "sha256"), $1 }' | grep . && return 0
  done
  return 1
}
# one cell by its exact name, or all of them; rows without an image (the seal's update: and camera: cells) are skipped
grep -v '^#' "$here/cells.txt" | awk -v c="${1:-}" 'NF >= 2 && (c == "" || $1 == c)' | while read -r cell url; do
  f=$d/$cell.${url##*.}
  # the pinned sum (versioned in images.sha256) wins: a cached image is checked against it every time, a download has to match
  # it, and it is never overwritten (audit 0.3, G11). Without a pin, the project's published sum is used and becomes the pin.
  pin=$(awk -v c="$cell" '$2 == c { print $1 }' "$pins")
  if [ -n "$pin" ] && [ -f "$f" ]; then
    [ "$(sha256sum "$f" | cut -d' ' -f1)" = "$pin" ] && { echo "  = $cell"; continue; }
    echo "  ✗ $cell: the cached image does not match its pinned sum; it is downloaded again" >&2; rm -f "$f"
  fi
  if [ -n "$pin" ]; then o="sha256 $pin"
  else o=$(official "$url") || { echo "  ✗ $cell: its project does not publish a sum this can find; not downloaded" >&2; exit 1; }; fi
  curl -fSL --retry 3 --proto '=https' --proto-redir '=https' --max-time 3600 -o "$f.parte" "$url"
  [ "$("${o%% *}sum" "$f.parte" | cut -d' ' -f1)" = "${o#* }" ] || { rm -f "$f.parte"; echo "  ✗ $cell: the sum does not match the ${pin:+pinned}${pin:-official} one" >&2; exit 1; }
  mv "$f.parte" "$f"
  [ -n "$pin" ] || { printf '%s %s %s\n' "$(sha256sum "$f" | cut -d' ' -f1)" "$cell" "$url" >>"$pins"; sort -k2 -o "$pins" "$pins"; }
  echo "  ✓ $cell (${pin:+pinned}${pin:-${o%% *} official, now pinned})"
done
