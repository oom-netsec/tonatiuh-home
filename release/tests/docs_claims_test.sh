#!/bin/bash
# What the guides claim about the app, against the code at 0.4 (Code review's verification, VD1–VD4), in English and Spanish:
# the camera tutorial sends the reader to the camera's page for its password (the test form's is never saved); Tapo and Dahua
# can be tested before adding; TP-Link Archer is not on Network → «Routers»; no unsourced Netgear https port.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "what the guides claim"
grep -q '«Set it»' "$R/docs/tutorials/camera.md" && grep -q '«Poner»' "$R/docs/es/tutorials/camera.md" &&
  ok "the camera tutorial sets the password on the camera's page" || fail "the camera tutorial never sets the camera's password"
for f in docs/tutorials/camera.md docs/devices/cameras.md docs/es/tutorials/camera.md docs/es/devices/cameras.md; do
  grep -qiE 'cannot be tested|no se pueden? probar|that is coming|eso viene|está por llegar' "$R/$f" && fail "$f: says Tapo/Dahua cannot be tested yet" || ok "$f: no «cannot be tested yet»"
done
for f in docs/tutorials/your-router.md docs/es/tutorials/your-router.md; do
  sed -n '/«Routers»/p' "$R/$f" | grep -q 'Archer' && fail "$f: lists Archer on Network → «Routers»" || ok "$f: Archer is not on «Routers»"
done
grep -q 5555 "$R/docs/devices/netgear.md" "$R/docs/es/devices/netgear.md" && fail "netgear: the unsourced port 5555" || ok "netgear: no unsourced port"
# the teams' internal status logs are not part of what is published (owner's decision, 0.4 close): no folder, no reference
[ ! -e "$R/docs/estado" ] && ! (cd "$R" && git grep -q 'docs/estado' -- . ':!release/tests/docs_claims_test.sh') && ok "no docs/estado and nothing points at it" || fail "docs/estado or a reference to it is still in the tree"
# verification 0.5 VS2: the clock paragraph gives the real tolerance (release/tools/ca_lifetimes.py), no stale lifetimes, and the known
# limit of the edge's CA root
for f in docs/installation.md docs/es/instalacion.md; do
  grep -qE '132 (days|días)' "$R/$f" && ! grep -qE '\b(397|400) (days|días)' "$R/$f" && ok "$f: a clock up to 132 days behind, no 397/400" || fail "$f: the clock paragraph does not give 132 days, or still says 397/400"
  grep -qE '3600 (days|días)' "$R/$f" && grep -qE '7[.,]7 (years|años)' "$R/$f" && ok "$f: the CA root's limit (3600 days, about 7.7 years)" || fail "$f: no known limit for the edge's CA root"
done
# verification 0.5c: get.sh refuses BusyBox's wget, so on Alpine the reader installs curl first; said with the command, before the
# one-line install
for f in README.md README.es.md docs/installation.md docs/es/instalacion.md; do
  a=$(grep -n -m1 'apk add curl' "$R/$f" | cut -d: -f1); b=$(grep -n -m1 'download/get.sh | sh' "$R/$f" | cut -d: -f1)
  [ -n "$a" ] && [ -n "$b" ] && [ "$a" -lt "$b" ] && ok "$f: «apk add curl» for Alpine, before the one-line install" || fail "$f: no «apk add curl» before the one-line install"
done
echo "failures: $failures"; [ "$failures" = 0 ]
