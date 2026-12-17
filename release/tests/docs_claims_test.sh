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
# one-line install (in the READMEs since the launch review: right after the copy-paste block, below)
for f in docs/installation.md docs/es/instalacion.md; do
  a=$(grep -n -m1 'apk add curl' "$R/$f" | cut -d: -f1); b=$(grep -n -m1 'download/get.sh | sh' "$R/$f" | cut -d: -f1)
  [ -n "$a" ] && [ -n "$b" ] && [ "$a" -lt "$b" ] && ok "$f: «apk add curl» for Alpine, before the one-line install" || fail "$f: no «apk add curl» before the one-line install"
done
# the READMEs for the launch (0.5 launch review): no placeholder URL; Install leads with one copy-paste block and a few short lines,
# the long get.sh paragraph and the manual signature check live in the installation guide; who it's for; the docs site linked;
# plain badges only; Status and Next, not a roadmap of past releases; a short Pi section; English file names in English docs
sec() { awk -v h="$2" 'f && /^#{1,3} / { exit } $0 ~ h { f = 1; next } f' "$R/$1"; }   # the lines under a heading, up to the next one
v=$(cat "$R/release/version")
for f in README.md README.es.md docs/installation.md docs/es/instalacion.md; do
  grep -qE '<(owner|repository|dueño|repositorio)>' "$R/$f" && fail "$f: a <owner>/<repository> placeholder" || ok "$f: no placeholder URL"
done
lead='^curl -fsSLO https://github\.com/[A-Za-z0-9-]+/[A-Za-z0-9._-]+/releases/latest/download/get\.sh && less get\.sh && sh get\.sh$'
for x in "README.md|^## Install$|^## Who it's for$|docs/installation.md#by-hand|^### Raspberry Pi|^## Status$|Next" \
         "README.es.md|^## Instalar$|^## Para quién es$|docs/es/instalacion.md#a-mano|^### Raspberry Pi|^## Estado$|Siguiente"; do
  IFS='|' read -r f inst who byhand pi status next <<<"$x"
  first=$(sec "$f" "$inst" | awk '/^```/ { if (b) exit; b = 1; next } b')
  grep -qE "$lead" <<<"$first" && [ "$(wc -l <<<"$first")" = 1 ] && ok "$f: Install leads with the one copy-paste block" || fail "$f: Install does not lead with «curl -fsSLO …/get.sh && less get.sh && sh get.sh»"
  sec "$f" "$inst" | awk '/^```/ { n++; next } n == 2' | head -6 | grep -q '`apk add curl`' && ok "$f: the Alpine note right after it" || fail "$f: no «apk add curl» right after the block"
  [ "$(sec "$f" "$inst" | awk '/^```/ { n++ } n >= 2' | awk 'length > 400' | wc -l)" = 0 ] && ok "$f: no wall of text in Install" || fail "$f: a paragraph over 400 characters in Install"
  sec "$f" "$inst" | grep -q "$byhand" && ok "$f: links to installing by hand in the guide" || fail "$f: no link to $byhand"
  ! grep -qE 'firmantes|allowed_signers|ssh-keygen -Y' "$R/$f" && ok "$f: the manual signature check is in the guide" || fail "$f: still carries the manual signature check"
  ! grep -qE -- '--allow-downgrade|--require-signature' "$R/$f" && ok "$f: get.sh's options are in the guide" || fail "$f: still carries get.sh's options"
  w=$(grep -nE "$who" "$R/$f" | cut -d: -f1); i=$(grep -nE "$inst" "$R/$f" | cut -d: -f1)
  [ -n "$w" ] && [ "$w" -lt "$i" ] && [ "$(sec "$f" "$who" | grep -c .)" -le 3 ] && ok "$f: a short «who it's for» before Install" || fail "$f: no short «who it's for» before Install"
  site=$(grep -oE 'https://[a-z0-9-]+\.github\.io/[A-Za-z0-9._-]+/' "$R/$f" | sort -u)
  [ "$(wc -l <<<"$site")" = 1 ] && [ -n "$site" ] && awk '/^<p align="center">/ { p = ""; c = 1 } c { p = p $0 } /^<\/p>/ && c { c = 0; if (p ~ /href="#inst/) print p }' "$R/$f" | grep -qF "$site" &&
    sec "$f" '^## Document' | grep -qF "$site" && ok "$f: the docs site in the top links and in Documentation" || fail "$f: the docs site is not in both the top links and Documentation"
  # badges as files here: the docs site serves no image from another site (site.mjs), where nothing proxies the visitor
  [ "$(grep -cE '<img src="docs/img/badges/(release|license|docs)\.svg"' "$R/$f")" = 3 ] && ! grep -qE '(src="|!\[[^]]*\]\()https?:' "$R/$f" &&
    ok "$f: three plain badges, local files, no image from another site" || fail "$f: not the three local badges, or an image from another site"
  ! grep -qiE 'roadmap|hoja de ruta|^- \*\*0\.[34]' "$R/$f" && sec "$f" "$status" | grep -q "\*\*$next" && ok "$f: Status and $next, no roadmap of past releases" || fail "$f: a roadmap of past releases, or no Status with $next"
  [ "$(sec "$f" "$pi" | grep -c .)" -le 4 ] && [ "$(sec "$f" "$pi" | wc -c)" -le 700 ] && sec "$f" "$pi" | grep -q '\*\*Beta:\*\*' && ok "$f: a short Pi section with its beta note" || fail "$f: the Pi section is over 4 lines or 700 characters, or has no beta note"
done
# the read-only connectors in «What it does» (launch review): each name is a family or brand of contract/devices.yaml read by a
# connector that is compiled in (not discovery only, not «upcoming»), and the catalog's own rule is read-only
python3 -I - "$R" <<'PY' && ok "the READMEs' read-only connectors are in the catalog, read by a compiled-in connector" || fail "a connector the READMEs name is not in the catalog as readable"
import re, sys
R = sys.argv[1]; cat = open(f"{R}/contract/devices.yaml", encoding="utf-8").read()
names = ["OpenWrt", "MikroTik", "OPNsense", "UniFi Network", "Omada", "FRITZ!Box", "TR-064", "Nighthawk and Orbi"]
upcoming = re.search(r"^upcoming: \[(.*)\]", cat, re.M)[1].replace(" ", "").split(",")
entries = re.findall(r'brand: "([^"]*)"\n\s+family: "([^"]*)"\n(?:\s+models:.*\n)?\s+connector: (\S+)', cat)
bad = []
if "Everything is read only, with a read-only user where the device has one" not in cat: bad.append("the catalog's read-only rule")
if not any(c == "snmp" and c not in upcoming for _, _, c in entries): bad.append("SNMP switches")
for n in names:
    if not any(n in b + " " + f and c not in ("discovery", *upcoming) for b, f, c in entries): bad.append(f"not in the catalog: {n}")
for f, head in (("README.md", "- **Your router, firewall, Wi-Fi controller and switches, read-only.**"), ("README.es.md", "- **Tu router, cortafuegos, controladora Wi-Fi y switches, solo lectura.**")):
    line = next((l for l in open(f"{R}/{f}", encoding="utf-8") if l.startswith(head)), "")
    said = [n.replace(" and ", " y ") if f.endswith(".es.md") else n for n in names]
    if not (line and all(n in line for n in said) and "SNMP" in line): bad.append(f"{f}: no read-only connectors bullet naming them all")
print("\n".join(bad)); sys.exit(bool(bad))
PY
grep -q ">$v</text>" "$R/docs/img/badges/release.svg" && ok "the release badge says $v" || fail "the release badge does not say $v"
! grep -q firmantes "$R/docs/installation.md" && grep -q 'allowed_signers' "$R/docs/installation.md" && ok "docs/installation.md: allowed_signers, not firmantes" || fail "docs/installation.md: the signers file is not allowed_signers"
echo "failures: $failures"; [ "$failures" = 0 ]
