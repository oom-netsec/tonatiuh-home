#!/bin/bash
# The guides describe the version being released (audit 0.5 W2, G3): the READMEs teach get.sh; every package and folder they name
# (tonatiuh-<x.y.z>, ./<x.y.z>/) is release/version's; every key fingerprint they print is the release key's, the same as get.sh's PINNED_KEY.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "the guides and the version"
v=$(cat "$R/release/version")
docs=(README.md README.es.md docs/installation.md docs/es/instalacion.md)
for f in README.md README.es.md; do
  grep -q 'get\.sh' "$R/$f" && ok "$f teaches get.sh" || fail "$f does not mention get.sh"
done
for f in "${docs[@]}"; do
  # an older version may be named only on a line about updating from it (Updating from 0.3, «¿Ya tienes la 0.3 o la 0.4?»)
  bad=$(grep -nE 'tonatiuh-[0-9]+\.[0-9]+\.[0-9]+|\./[0-9]+\.[0-9]+\.[0-9]+/' "$R/$f" | grep -viE 'updat|actualiz' |
    grep -oE '^[0-9]+:|tonatiuh-[0-9]+\.[0-9]+\.[0-9]+|\./[0-9]+\.[0-9]+\.[0-9]+/' | awk -v v="$v" '/^[0-9]+:$/ { l = $0; next }
      { x = $0; sub(/^tonatiuh-/, "", x); gsub(/^\.\/|\/$/, "", x); if (x != v) printf "%s%s ", l, $0 }')
  [ -z "$bad" ] && ok "$f names only $v" || fail "$f names another version than $v: $bad"
done
key=$(ssh-keygen -lf "$R/release/signing/tonatiuh-release.pub" | cut -d' ' -f2)
pinned=$(sed -n "s/^PINNED_KEY='\(.*\)'$/\1/p" "$R/release/get.sh" | ssh-keygen -lf - | cut -d' ' -f2)
[ -n "$key" ] && [ "$key" = "$pinned" ] && ok "get.sh's PINNED_KEY is the release key ($key)" || fail "get.sh's PINNED_KEY ($pinned) is not the release key ($key)"
for f in "${docs[@]}"; do
  fps=$(grep -oE 'SHA256:[A-Za-z0-9+/]{43}' "$R/$f" | sort -u)
  [ -n "$fps" ] && [ "$fps" = "$key" ] && ok "$f prints the release key's fingerprint" || fail "$f prints ${fps//$'\n'/ }, not $key"
done
# verification 0.5 W8: the docs site is published and fetched before the Release goes up (Help and the guides link to it from day one)
for f in CONTRIBUTING.md CONTRIBUTING.es.md; do
  site=$(grep -n '^[0-9]\. .*release/docs-site/publish\.sh' "$R/$f" | head -1 | cut -d: -f1); up=$(grep -n '^[0-9]\. .*Release `v<' "$R/$f" | head -1 | cut -d: -f1)
  [ -n "$site" ] && [ -n "$up" ] && [ "$site" -lt "$up" ] && grep -q '^[0-9]\. .*v<[a-zó]*>/index\.html' "$R/$f" &&
    ok "$f: the docs site is published and fetched before the Release goes up" || fail "$f: the docs site step (line ${site:-none}) is not before the Release (line ${up:-none}), or it fetches no v<version>/index.html"
done
echo; [ "$failures" = 0 ] && echo "docs version: all green" || echo "docs version: $failures failed"; exit "$failures"
