#!/bin/bash
# Signs what is published (the package, the SD image, SHA256SUMS) with the release key, with ssh-keygen -Y and the namespace
# tonatiuh-release: a <file>.sig next to each one. It gets the PATH of the private key and hands it to ssh-keygen; it never reads
# or copies it. The public key is release/signing/tonatiuh-release.pub; install.sh and the manual check with it, and so does this
# script with each .sig it makes: one made by another key is removed and it stops.
# Usage: sign.sh <private key path> <file>...   (only in tests, with TONATIUH_TEST=1: TONATIUH_RELEASE_PUB=<test public key>)
set -euo pipefail
[ $# -ge 2 ] || { sed -n '2,6p' "$0" >&2; exit 2; }
key=$1; shift
[ -e "$key" ] || { echo "no key at $key" >&2; exit 1; }
pub=$(cd "$(dirname "$0")" && pwd)/signing/tonatiuh-release.pub
[ "${TONATIUH_TEST:-}" != 1 ] || pub=${TONATIUH_RELEASE_PUB:-$pub}
signers=$(mktemp); trap 'rm -f "$signers"' EXIT
printf 'tonatiuh-release namespaces="tonatiuh-release" %s\n' "$(cut -d' ' -f1,2 "$pub")" >"$signers"
for f in "$@"; do
  [ -f "$f" ] || { echo "no file $f" >&2; exit 1; }
  rm -f "$f.sig"
  ssh-keygen -q -Y sign -f "$key" -n tonatiuh-release "$f"
  ssh-keygen -q -Y verify -f "$signers" -I tonatiuh-release -n tonatiuh-release -s "$f.sig" <"$f" >/dev/null 2>&1 ||
    { rm -f "$f.sig"; echo "  ✗ $f: $key is not the release key ($pub): not signed" >&2; exit 1; }
  echo "  ✓ $f.sig"
done
