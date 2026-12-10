#!/bin/bash
# Downloads one piece of vendor software for the lab into ~/.cache/tonatiuh-producto/lab and checks it against pins.txt.
# A cached file is checked again on every use. A tofu pin (the vendor publishes no sum) is recorded on its first download.
# Where the vendor signs its checksum file (signatures.txt), a download must also come with a valid signature, made by the
# pinned key, over a checksum file that lists the pinned sum.
# Usage: fetch.sh <name>   prints the cached file's path
set -euo pipefail
aqui=$(cd "$(dirname "$0")" && pwd)
pins=${LAB_PINS:-$aqui/pins.txt}
cache=${LAB_CACHE:-$HOME/.cache/tonatiuh-producto/lab}
n=${1:?usage: fetch.sh <name>}
read -r suma _ url fuente < <(awk -v n="$n" '!/^#/ && $2 == n' "$pins") || { echo "fetch.sh: unknown name: $n" >&2; exit 2; }
mkdir -p "$cache"
f=$cache/${url##*/}
hash() { sha256sum "$1" | cut -d' ' -f1; }
no() { echo "fetch.sh: $n: $*" >&2; return 1; }
# firmado <sum>: the vendor's signed checksum file, verified with the pinned key, lists this sum for this file
firmado() {
  local tipo sumas firma llave pin v u
  read -r _ tipo sumas firma llave pin < <(awk -v n="$n" '!/^#/ && $1 == n' "${LAB_SIGS:-$aqui/signatures.txt}") || return 0
  v=$(mktemp -d); trap 'rm -rf "$v"' RETURN
  for u in "$sumas" "$firma" "$llave"; do
    curl -fsSL --proto '=https' --proto-redir '=https' --max-time 60 -o "$v/${u##*/}" "$u" || { no "cannot download ${u##*/}"; return 1; }
  done
  sumas=$v/${sumas##*/} firma=$v/${firma##*/} llave=$v/${llave##*/}
  case $tipo in
    gpg)
      export GNUPGHOME=$v/gnupg; mkdir -m 700 "$GNUPGHOME"
      gpg -q --batch --import "$llave" 2>/dev/null
      gpg --with-colons --list-keys | awk -F: -v k="$pin" '$1 == "fpr" && $10 == k { e = 1 } END { exit !e }' ||
        { no "the vendor key does not have the pinned fingerprint"; return 1; }
      gpg --batch --status-fd 1 --verify "$firma" "$sumas" 2>/dev/null | awk -v k="$pin" '$2 == "VALIDSIG" && ($3 == k || $NF == k) { e = 1 } END { exit !e }' ||
        { no "the checksum file's signature is not valid"; return 1; } ;;
    openssl)
      [ "$(hash "$llave")" = "$pin" ] || { no "the vendor key is not the pinned one"; return 1; }
      openssl base64 -d -in "$firma" -out "$v/firma.bin" &&
        openssl dgst -sha256 -verify "$llave" -signature "$v/firma.bin" "$sumas" >/dev/null 2>&1 ||
        { no "the checksum file's signature is not valid"; return 1; } ;;
    *) no "unknown signature kind: $tipo"; return 1 ;;
  esac
  grep -F "${url##*/}" "$sumas" | grep -qF "$1" || { no "the signed checksum file does not list this sum"; return 1; }
}
if [ -f "$f" ] && [ "$suma" != - ]; then
  [ "$(hash "$f")" = "$suma" ] && { echo "$f"; exit 0; }
  echo "fetch.sh: the cached $n does not match its pin; downloading it again" >&2; rm -f "$f"
fi
curl -fsSL --retry 3 --proto '=https' --proto-redir '=https' --max-time 3600 -o "$f.part" "$url"
if [ "$suma" = - ]; then   # tofu: the first download becomes the pin
  [ "$fuente" = tofu ] || { rm -f "$f.part"; echo "fetch.sh: $n has no sum" >&2; exit 1; }
  nueva=$(hash "$f.part")
  awk -v n="$n" -v s="$nueva" '!/^#/ && $2 == n { $1 = s } { print }' "$pins" >"$pins.new" && mv "$pins.new" "$pins"
  echo "fetch.sh: $n pinned on first download (the vendor publishes no sum): $nueva" >&2
elif [ "$(hash "$f.part")" != "$suma" ]; then
  rm -f "$f.part"; echo "fetch.sh: the download of $n does not match its pin" >&2; exit 1
fi
firmado "$(hash "$f.part")" || { rm -f "$f.part"; exit 1; }
mv "$f.part" "$f"
echo "$f"
