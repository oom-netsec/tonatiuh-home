#!/bin/bash
# cell.sh FROM=<older package> (the 0.3 → 0.4 update cell): an unreadable FROM stops it before any VM, and the update steps parse.
set -u
here=$(cd "$(dirname "$0")" && pwd); failures=0
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/9.9.9"; printf 'version=9.9.9\n' >"$tmp/9.9.9/version.txt"; tar -C "$tmp" -czf "$tmp/p.tar.gz" 9.9.9   # the package under test: newer than 0.4
out=$(FROM=$tmp/missing.tar.gz HOME=$tmp "$here/cell.sh" debian13-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'FROM' <<<"$out" && echo "  ✓ an unreadable FROM stops the cell before the VM" || { echo "  ✗ FROM unreadable: exit $e: $out"; failures=1; }
[ -f "$here/from-03.sh" ] && bash -n "$here/from-03.sh" && echo "  ✓ from-03.sh parses" || { echo "  ✗ from-03.sh missing or does not parse"; failures=1; }
grep -q 'source "$here/from-03.sh"' "$here/cell.sh" && echo "  ✓ cell.sh runs the update steps when FROM is set" || { echo "  ✗ cell.sh does not source from-03.sh"; failures=1; }
# the base image is re-checked against its pin on every use (audit 0.4, R25), through fetch.sh, never just found on disk
grep -q '"$here/fetch.sh" "$cell"' "$here/cell.sh" && ! grep -q '\[ -f "$base" \] ||' "$here/cell.sh" && echo "  ✓ cell.sh re-checks the base image's pin (fetch.sh) before using it" || { echo "  ✗ cell.sh uses a cached image without re-checking its pin"; failures=1; }
# the seal's own cells (audit 0.4, R9): «update:<cell>» and «camera:<cell>» are rows of cells.txt, run by matrix.sh --full; the update
# cell takes the 0.3.1 package from TONATIUH_FROM, checked against its pinned sum before any VM
grep -qx 'update:debian13-amd64' "$here/cells.txt" && grep -qx 'update:fedora45-amd64' "$here/cells.txt" && grep -qx 'camera:debian13-amd64' "$here/cells.txt" && grep -qx 'camera:fedora45-amd64' "$here/cells.txt" &&
  echo "  ✓ cells.txt has the update and camera cells on debian13 and fedora45" || { echo "  ✗ cells.txt lacks the update/camera cells"; failures=1; }
printf 'not the package\n' >"$tmp/fake-0.3.1.tar.gz"
out=$(TONATIUH_FROM=$tmp/fake-0.3.1.tar.gz HOME=$tmp "$here/cell.sh" update:debian13-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'pinned sum' <<<"$out" && echo "  ✓ an update cell with a 0.3.1 package that does not match its pin stops before the VM" || { echo "  ✗ wrong 0.3.1 package: exit $e: $out"; failures=1; }
out=$(HOME=$tmp "$here/cell.sh" camera:nowhere-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'unknown cell: nowhere-amd64' <<<"$out" && echo "  ✓ a prefixed cell names its distro cell (camera:nowhere-amd64 → unknown cell nowhere-amd64)" || { echo "  ✗ prefixed unknown cell: $e: $out"; failures=1; }
grep -q 'source "$here/camera.sh"' "$here/cell.sh" && echo "  ✓ the camera cell runs camera.sh" || { echo "  ✗ cell.sh does not run camera.sh"; failures=1; }
# 0.5 (design §4): «update04:<cell>» updates from the sealed 0.4.0 package with data (from-04.sh), next to the 0.3.1 one; the package
# comes from TONATIUH_FROM_04 and is checked against from-0.4.0.sha256 before any VM
grep -qx 'update04:debian13-amd64' "$here/cells.txt" && grep -qx 'update04:fedora45-amd64' "$here/cells.txt" &&
  echo "  ✓ cells.txt has the 0.4.0 update cells on debian13 and fedora45" || { echo "  ✗ cells.txt lacks update04:debian13-amd64 / update04:fedora45-amd64"; failures=1; }
[ "$(cut -d' ' -f1 "$here/from-0.4.0.sha256" 2>/dev/null)" = ba600901421e029733f613dc47a1684cbd33e86d883519085903ae4bcb847bd1 ] &&
  echo "  ✓ from-0.4.0.sha256 pins the published 0.4.0 package" || { echo "  ✗ from-0.4.0.sha256 does not pin the published 0.4.0 package"; failures=1; }
printf 'not the package\n' >"$tmp/fake-0.4.0.tar.gz"
out=$(TONATIUH_FROM_04=$tmp/fake-0.4.0.tar.gz TONATIUH_FROM=$tmp/fake-0.3.1.tar.gz HOME=$tmp "$here/cell.sh" update04:debian13-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'from-0.4.0.sha256' <<<"$out" && echo "  ✓ an update04 cell with a 0.4.0 package that does not match its pin stops before the VM" || { echo "  ✗ wrong 0.4.0 package: exit $e: $out"; failures=1; }
# audit 0.5 G3: the package under test must be newer than 0.4: a 0.4.x one (the tip still calling itself 0.4.0) stops before any VM
mkdir -p "$tmp/same/0.4.0"; echo version=0.4.0 >"$tmp/same/0.4.0/version.txt"; tar -C "$tmp/same" -czf "$tmp/same.tar.gz" 0.4.0
for c in update04 getupdate04; do
  out=$(TONATIUH_FROM_04=$tmp/fake-0.4.0.tar.gz HOME=$tmp "$here/cell.sh" "$c:debian13-amd64" "$tmp/same.tar.gz" 2>&1); e=$?
  [ $e = 2 ] && grep -q 'not newer than 0.4' <<<"$out" && echo "  ✓ a $c cell given a 0.4.0 package to update to: refused before any VM" || { echo "  ✗ $c to 0.4.0: exit $e: $out"; failures=1; }
done
# verification 0.5, VG4: pre-releases are not sealed (release.sh and assemble.sh take only x.y.z): an rc package is refused by name
mkdir -p "$tmp/rc/0.5.0-rc.1"; echo version=0.5.0-rc.1 >"$tmp/rc/0.5.0-rc.1/version.txt"; tar -C "$tmp/rc" -czf "$tmp/rc.tar.gz" 0.5.0-rc.1
out=$(TONATIUH_FROM_04=$tmp/fake-0.4.0.tar.gz HOME=$tmp "$here/cell.sh" update04:debian13-amd64 "$tmp/rc.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'pre-releases are not sealed' <<<"$out" && echo "  ✓ an update04 cell given a 0.5.0-rc.1 package: refused, pre-releases are not sealed" || { echo "  ✗ rc package: exit $e: $out"; failures=1; }
[ -f "$here/from-04.sh" ] && bash -n "$here/from-04.sh" && echo "  ✓ from-04.sh parses" || { echo "  ✗ from-04.sh missing or does not parse"; failures=1; }
grep -q 'source "$here/from-04.sh"' "$here/cell.sh" && echo "  ✓ cell.sh runs the 0.4 update steps for update04" || { echo "  ✗ cell.sh does not source from-04.sh"; failures=1; }
# 0.5 (design §2): «get:<cell>» installs with get.sh, every install cell has one; the fake Release is served on the simulated LAN and
# signed with the cell's one-time key; the get.sh it runs is generated from the shipped one (tools/get-for.sh), never a copy kept by hand
missing=$(grep -v '^#' "$here/cells.txt" | awk 'NF >= 2 { print $1 }' | while read -r c; do grep -qx "get:$c" "$here/cells.txt" || echo "$c"; done)
[ -z "$missing" ] && echo "  ✓ cells.txt has a get: cell for every install cell" || { echo "  ✗ no get: cell for: $(tr '\n' ' ' <<<"$missing")"; failures=1; }
out=$(HOME=$tmp "$here/cell.sh" get:nowhere-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'unknown cell: nowhere-amd64' <<<"$out" && echo "  ✓ get:<cell> names its distro cell" || { echo "  ✗ get:nowhere-amd64: $e: $out"; failures=1; }
grep -q 'get-for.sh" "$here/../get.sh"' "$here/cell.sh" &&
  echo "  ✓ the get: cell generates its get.sh from the shipped one" || { echo "  ✗ cell.sh does not generate get.sh with tools/get-for.sh"; failures=1; }
python3 -I -m py_compile "$here/release-server.py" 2>/dev/null && grep -q 'device release 10.66.0.30' "$here/simulated-lan.sh" &&
  echo "  ✓ the fake Release: release-server.py on the simulated LAN (10.66.0.30)" || { echo "  ✗ no release-server.py or no release device in simulated-lan.sh"; failures=1; }
grep -q "is not the release key" "$here/cell.sh" && echo "  ✓ the get: cell checks install.sh warned that its key is not the release key" || { echo "  ✗ the get: cell does not check the --key warning"; failures=1; }
# audit 0.5 T1/T5: «getupdate04:<cell>» updates the published 0.4.0, with data, through get.sh run with a PATH that has no tonatiuh on it
grep -qx 'getupdate04:debian13-amd64' "$here/cells.txt" && grep -qx 'getupdate04:fedora45-amd64' "$here/cells.txt" &&
  echo "  ✓ cells.txt has the get.sh update cells on debian13 and fedora45" || { echo "  ✗ cells.txt lacks getupdate04: cells"; failures=1; }
out=$(TONATIUH_FROM_04=$tmp/fake-0.4.0.tar.gz HOME=$tmp "$here/cell.sh" getupdate04:debian13-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'from-0.4.0.sha256' <<<"$out" && echo "  ✓ a getupdate04 cell checks its 0.4.0 package against the pin before the VM" || { echo "  ✗ getupdate04 wrong package: exit $e: $out"; failures=1; }
grep -q 'env -i PATH=/usr/bin:/bin' "$here/from-04.sh" && grep -q 'fake_release' "$here/from-04.sh" &&
  echo "  ✓ from-04.sh updates through get.sh from the fake Release with a reduced PATH for getupdate04" || { echo "  ✗ from-04.sh has no get.sh update with a reduced PATH"; failures=1; }
# audit 0.5 T12: FROM never stands in for the pinned package of the seal's update cells (a cell that does not exist: a regression
# stops at «unknown cell», never at a download); and from-04.sh checks a metric's history and a settings value across the update
for c in update update04 getupdate04 getupdate02; do
  out=$(FROM=$tmp/p.tar.gz HOME=$tmp "$here/cell.sh" "$c:nowhere-amd64" "$tmp/p.tar.gz" 2>&1); e=$?
  [ $e = 2 ] && grep -q "FROM is not taken" <<<"$out" || { echo "  ✗ FROM with $c:<cell>: exit $e: $out"; failures=1; }
done
[ "$failures" = 0 ] && echo "  ✓ FROM with an update:, update04:, getupdate04: or getupdate02: cell: refused before any VM (their package is the pinned one)"
grep -q 'metric=pc.$device.cpu' "$here/from-04.sh" && grep -q 'points 24 "$t_update" ||' "$here/from-04.sh" &&
  grep -q 'api /session/preferences -X PUT' "$here/from-04.sh" && grep -q "api /session | jq '.preferences' | mine" "$here/from-04.sh" &&
  echo "  ✓ from-04.sh records a metric and a settings value before the update and reads both back after" || { echo "  ✗ from-04.sh does not read back a metric and a setting"; failures=1; }
# verification 0.5b XT1: «getupdate02:<cell>» begins at 0.2.0 (built from v0.2.0, a fixture never published), pinned in from-0.2.0.sha256
# and given by TONATIUH_FROM_02; then the pinned 0.3.1 and 0.4.0, as a user did; then get.sh. Every package checked before any VM
grep -qx 'getupdate02:debian13-amd64' "$here/cells.txt" && grep -qx 'getupdate02:fedora45-amd64' "$here/cells.txt" &&
  echo "  ✓ cells.txt has the root-begun-at-0.2.0 cells on debian13 and fedora45" || { echo "  ✗ cells.txt lacks getupdate02: cells"; failures=1; }
p02=$(cut -d' ' -f1 "$here/from-0.2.0.sha256" 2>/dev/null)
[ "$(wc -l <"$here/from-0.2.0.sha256" 2>/dev/null)" = 1 ] && [ "$p02" = ba812ca58c5bfbfd3a83ff5f627ee54a890a6ae021289aad256ab56ddb5f7cf8 ] &&
  echo "  ✓ from-0.2.0.sha256 pins the 0.2.0 build (from v0.2.0 at 2e97b0f)" || { echo "  ✗ from-0.2.0.sha256 does not pin the 0.2.0 build"; failures=1; }
printf 'not the package\n' >"$tmp/fake-0.2.0.tar.gz"
out=$(TONATIUH_FROM_02=$tmp/fake-0.2.0.tar.gz TONATIUH_FROM=$tmp/fake-0.3.1.tar.gz TONATIUH_FROM_04=$tmp/fake-0.4.0.tar.gz HOME=$tmp "$here/cell.sh" getupdate02:debian13-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'from-0.2.0.sha256' <<<"$out" && echo "  ✓ a getupdate02 cell with a 0.2.0 package that does not match its pin stops before the VM" || { echo "  ✗ wrong 0.2.0 package: exit $e: $out"; failures=1; }
# with a 0.2.0 that matches (a copy of the matrix with a test-only pin), the 0.3.1 and 0.4.0 pins are still checked, in that order
mkdir -p "$tmp/m"; cp -r "$here" "$tmp/m/matrix"; sha256sum "$tmp/fake-0.2.0.tar.gz" | sed 's|  .*|  tonatiuh-0.2.0.tar.gz|' >"$tmp/m/matrix/from-0.2.0.sha256"
out=$(TONATIUH_FROM_02=$tmp/fake-0.2.0.tar.gz TONATIUH_FROM=$tmp/fake-0.3.1.tar.gz TONATIUH_FROM_04=$tmp/fake-0.4.0.tar.gz HOME=$tmp "$tmp/m/matrix/cell.sh" getupdate02:debian13-amd64 "$tmp/p.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -q 'from-0.3.1.sha256' <<<"$out" && echo "  ✓ then its 0.3.1 package is checked against its pin" || { echo "  ✗ getupdate02 without the 0.3.1 pin check: exit $e: $out"; failures=1; }
out=$(TONATIUH_FROM_02=$tmp/fake-0.2.0.tar.gz TONATIUH_FROM_04=$tmp/fake-0.4.0.tar.gz HOME=$tmp "$tmp/m/matrix/cell.sh" getupdate02:debian13-amd64 "$tmp/same.tar.gz" 2>&1); e=$?
[ $e = 2 ] && grep -qE 'from-0.3.1.sha256|not newer than 0.4' <<<"$out" && echo "  ✓ and it never runs without them" || { echo "  ✗ getupdate02: exit $e: $out"; failures=1; }
[ -f "$here/from-02.sh" ] && bash -n "$here/from-02.sh" && grep -q 'source "$here/from-02.sh"' "$here/cell.sh" &&
  echo "  ✓ cell.sh runs from-02.sh for getupdate02" || { echo "  ✗ from-02.sh missing, does not parse or is not sourced"; failures=1; }
grep -q 'env -i PATH=/usr/bin:/bin' "$here/from-02.sh" && grep -q 'fake_release' "$here/from-02.sh" && grep -qF '\"type\": \"done\", \"value\": \"complete\"' "$here/from-02.sh" &&
  grep -q "grep -q 'up to date'" "$here/from-02.sh" && grep -q 'fresh install over the root begun at 0.2.0' "$here/from-02.sh" &&
  echo "  ✓ from-02.sh: get.sh with a reduced PATH, never «Ready», the «done» record after, a second get.sh up to date" || { echo "  ✗ from-02.sh does not check update-not-install, «done» and up to date"; failures=1; }
# verification 0.5c: the update04 cells' package that fails on purpose still matches its SHA256SUMS, so «tonatiuh update» (which checks
# the folder first, audit 0.5 T4) takes it and the failure comes after the check: the core never gets healthy and the update goes back
eval "$(sed -n '/^break_package() {/,/^}/p' "$here/from-04.sh")"
mkdir -p "$tmp/pk/0.5.0"; cp "$here/../compose/compose.yml" "$tmp/pk/0.5.0/"; echo x >"$tmp/pk/0.5.0/other"; (cd "$tmp/pk/0.5.0" && sha256sum compose.yml other >SHA256SUMS)
if declare -F break_package >/dev/null && (break_package "$tmp/pk" 0.5.0) >/dev/null 2>&1 && grep -q no-such-path "$tmp/pk/bad/0.5.0/compose.yml" &&
   (cd "$tmp/pk/bad/0.5.0" && sha256sum -c SHA256SUMS >/dev/null 2>&1) && ! grep -q no-such-path "$tmp/pk/0.5.0/compose.yml"; then
  echo "  ✓ the package that fails on purpose (update04): core health check broken, SHA256SUMS still matching, the original untouched"
else echo "  ✗ break_package: missing, or its copy does not match its SHA256SUMS or does not break the core's health check"; failures=1; fi
grep -q 'tonatiuh update /root/bad/$v --yes' "$here/from-04.sh" && echo "  ✓ from-04.sh updates from that copy" || { echo "  ✗ from-04.sh does not update from /root/bad/<version>"; failures=1; }
exit "$failures"
