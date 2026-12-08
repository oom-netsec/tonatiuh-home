#!/bin/bash
# Signs what is published (the package, the SD image, SHA256SUMS) with the release key, with ssh-keygen -Y and the namespace
# tonatiuh-release: a <file>.sig next to each one. It gets the PATH of the private key and hands it to ssh-keygen; it never reads
# or copies it. The public key is release/firma/tonatiuh-release.pub; instalar.sh and the manual check with it.
# Usage: firmar.sh <private key path> <file>...
set -euo pipefail
[ $# -ge 2 ] || { sed -n '2,5p' "$0" >&2; exit 2; }
llave=$1; shift
[ -e "$llave" ] || { echo "no key at $llave" >&2; exit 1; }
for f in "$@"; do
  [ -f "$f" ] || { echo "no file $f" >&2; exit 1; }
  rm -f "$f.sig"
  ssh-keygen -q -Y sign -f "$llave" -n tonatiuh-release "$f"
  echo "  ✓ $f.sig"
done
