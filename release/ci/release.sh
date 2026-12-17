#!/bin/bash
# What CI requires of release/: scripts without warnings (shellcheck from warning up: the style notes, SC2015/SC2016, are not defects), the guardian and every test that needs no containers or VMs.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/../.."; source release/env.sh
mapfile -d '' scripts < <(git ls-files -z 'release/*.sh' 'release/tonatiuh' '.githooks/*')
"$(release/tools/fetch.sh shellcheck)" -S warning -x -P SCRIPTDIR "${scripts[@]}"; echo "  ✓ shellcheck (${#scripts[@]} scripts)"
# install.sh and the CLI run in sh (Alpine has no bash)
"$(release/tools/fetch.sh shellcheck)" -S warning -s sh release/install.sh release/tonatiuh release/images/mosquitto/watcher.sh; echo "  ✓ POSIX sh: install.sh, tonatiuh and the watcher"
for g in "${scripts[@]}"; do [[ $g =~ ^release/(env.sh|contract/|tests/installer/common.sh|lab/common.sh|lab/targets/|matrix/from-02.sh|matrix/from-03.sh|matrix/from-04.sh|matrix/camera.sh|sd-image/fs.sh|sd-image/offline-checks.sh) ]] || [ -x "$g" ] || { echo "  ✗ $g is not executable"; exit 1; }; done
release/guardian/guardian_test.sh >/dev/null; echo "  ✓ the guardian turns red on what it must"
for r in 172.31.250 172.31.251; do NETWORK_BASE=$r python3 -I release/tests/policy.py >/dev/null; done; echo "  ✓ container policy"
release/tests/watcher_test.sh >/dev/null; release/tests/broker_acl_test.sh >/dev/null; echo "  ✓ mosquitto watcher and the collector's ACL (agents v1 and v2)"
for p in release/tests/installer/*_test.sh; do "$p" >/dev/null || { echo "  ✗ $p"; "$p" | grep -v ✓; exit 1; }; done; echo "  ✓ installer and CLI"
(cd release/tools/health && test -z "$(gofmt -l .)" && go vet ./... && go test ./... >/dev/null); echo "  ✓ health"
node --test release/tests/budget.test.mjs >/dev/null; echo "  ✓ size budget"
python3 -I release/tests/tplink_test.py 2>/dev/null; echo "  ✓ the fake TP-Link"
python3 -I release/matrix/read_discovery_test.py >/dev/null; echo "  ✓ read-discovery (pi-real-lectura)"
release/tests/rehearse_test.sh >/dev/null; echo "  ✓ rehearsing leaves the tested package next to the seal"
release/tests/reproducible_test.sh >/dev/null; echo "  ✓ reproducible: -trimpath, gzip -n, SBOM without time"
release/tests/signing_test.sh >/dev/null; echo "  ✓ release signature: sign.sh and install.sh (--exigir-firma)"
release/sd-image/first-run_test.sh >/dev/null; echo "  ✓ the SD image's first run"
release/sd-image/build_test.sh >/dev/null; echo "  ✓ building the SD image: pinned base and only its own loop device"
release/tests/clean_test.sh >/dev/null; echo "  ✓ clean: nothing from the laptop in what is published"
release/tests/repo_url_test.sh >/dev/null; echo "  ✓ the repository URL: linked when given, refused when malformed, never in the tree"
release/tests/get_test.sh >/dev/null; echo "  ✓ get.sh: installs only what the pinned key signed and SHA256SUMS lists, updates what is installed"
release/tests/assemble_test.sh >/dev/null; echo "  ✓ the Release's assets: sealed package, image and get.sh, one SHA256SUMS over them, get.sh installs from exactly that set"
release/tests/docs_version_test.sh >/dev/null; echo "  ✓ the guides: get.sh first, only this version's package, and the release key's fingerprint"
release/tests/rewrite_history_test.sh >/dev/null; echo "  ✓ the history rewrite: +0000 dates at the same instant, cited hashes follow, trees and the source untouched"
release/tests/docs_claims_test.sh >/dev/null; echo "  ✓ what the guides claim about cameras, routers and Netgear matches the app, and the READMEs for the launch (en, es)"
python3 -I brand/social_test.py >/dev/null; echo "  ✓ the social preview: 1280×640, under 1 MB, no metadata, and it rebuilds the same (with frontend/node_modules)"
release/tests/gitleaks_exemptions_test.sh >/dev/null; echo "  ✓ gitleaks: no exemption outlives what it was for"
release/tests/advisories_test.sh >/dev/null; echo "  ✓ accepted advisories: only the listed IDs, only until their date"
release/tests/secrets_test.sh >/dev/null 2>&1; echo "  ✓ secrets over the history: each commit with its parent's gitleaks exemptions"
release/tests/house_offset_test.sh >/dev/null || { release/tests/house_offset_test.sh; exit 1; }; echo "  ✓ no form of the house's UTC offset in the tree"
release/tests/english_flags_test.sh >/dev/null; echo "  ✓ English flags and npm scripts, the 0.3 ones as aliases"
release/tests/toolchain_test.sh >/dev/null; echo "  ✓ the Go toolchain (go1.27.5) and the third-party builds' pins (x/net, go2rtc 1.10)"
python3 -I release/tests/device_matrix_test.py >/dev/null; python3 -I release/device_matrix.py --check; echo "  ✓ the device matrix: generated from the catalog, and every guide anchor exists (en, es)"
release/tests/all_test.sh >/dev/null; echo "  ✓ the CI requires the blacklist"
release/matrix/fetch_test.sh >/dev/null; echo "  ✓ VM images: the pinned sum wins"
release/tools/fetch_test.sh >/dev/null; echo "  ✓ cached tools: checked again on every use"
release/matrix/no_ssh_test.sh >/dev/null; echo "  ✓ cells: a failed SSH never reads as «nothing left»; the Pi keeps its host key"
release/matrix/matrix_test.sh >/dev/null; release/matrix/proxy_test.sh >/dev/null; release/matrix/cell_from_test.sh >/dev/null; release/matrix/camera_test.sh >/dev/null; release/matrix/simulated_lan_test.sh >/dev/null; release/matrix/release_server_test.sh >/dev/null; echo "  ✓ matrix: fake cell, proxy, the update and camera cells, the WebRTC probe, the simulated LAN and the fake Release"
release/lab/lab_test.sh >/dev/null; echo "  ✓ vendor lab: pins, signatures, targets and the SNMP seed (offline)"
release/lab/fetch_test.sh >/dev/null; echo "  ✓ vendor lab fetch: cache re-check, https only, tofu only where marked, the pinned signing key"
release/sd-image/sbom_test.sh >/dev/null; echo "  ✓ SBOM for the guardian: only without the zoneinfo catalog"
release/sd-image/world_test.sh >/dev/null; echo "  ✓ the world's data out of the SD check's copy: only the zone catalog, the pinned OUI registry, Go's catalog"
release/sd-image/engine_check_test.sh >/dev/null; echo "  ✓ the engine in the SD image: exactly the sealed package's images, by digest and tag, and nothing of an engine that ran"
release/sd-image/added_test.sh >/dev/null; echo "  ✓ the SD check reads what the build added or changed anywhere, against the pinned base image"
release/sd-image/check_test.sh >/dev/null; echo "  ✓ checking the image: a guardian that runs and a sealed package"
# release notes: the version in release/version is the newest entry, in es and en, with the same items in both, and the package the
# installation guides tell people to download, and the Pi image the READMEs do (get.sh picks the package; a build names both from release/version)
python3 -I -c 'import json,sys; v=open("release/version").read().strip(); n=json.load(open("release/release-notes.json")); e=[x for x in n["versions"] if x["version"]==v]
if not (len(e)==1 and e[0]["es"] and len(e[0]["es"])==len(e[0]["en"])): sys.exit("release-notes.json: no entry for "+v+" in es and en")
if n["versions"][0]["version"]!=v: sys.exit("release/version is "+v+" but the newest release notes are "+n["versions"][0]["version"])
bad=[f for f in ("docs/installation.md","docs/es/instalacion.md") if "tonatiuh-"+v+".tar.gz" not in open(f).read()]+[f for f in ("README.md","README.es.md") if "tonatiuh-"+v+"-raspberrypi-arm64.img.xz" not in open(f).read()]
if bad: sys.exit("they download another package than tonatiuh-"+v+".tar.gz: "+", ".join(bad))'; echo "  ✓ the version's release notes, and the package the guides name"
# audit 0.5 G3: this version is newer than the 0.4 package the update cells start from (a tip still calling itself 0.4.0 seals nothing)
v=$(cat release/version); f=$(cut -c67- release/matrix/from-0.4.0.sha256); f=${f#tonatiuh-}; f=${f%.tar.gz}
# verification 0.5 VG4: pre-releases are not sealed (assemble.sh and the matrix's update cells take only x.y.z)
[[ $v =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "release/version ($v) is not x.y.z: pre-releases are not sealed" >&2; exit 1; }
[ "$v" != "$f" ] && [ "$(printf '%s\n%s\n' "$f" "$v" | sort -V | tail -1)" = "$v" ] || { echo "release/version ($v) is not newer than $f, the version the update cells start from" >&2; exit 1; }
echo "  ✓ release/version ($v) is newer than $f, the update cells' starting version"
ROOT_RELEASE=$PWD/release; T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT   # the third-party code we build: intact modules and no known vulnerabilities
for x in caddy:github.com/caddyserver/caddy/v2/cmd/caddy go2rtc:github.com/AlexxIT/go2rtc age:filippo.io/age/cmd/age; do
  cd "release/tools/${x%%:*}"
  go mod verify >/dev/null
  for a in amd64 arm64; do CGO_ENABLED=0 GOARCH=$a go build -mod=readonly -o "$T/b-$a" "${x#*:}"; done
  # the edge's Caddyfile through the Caddy we ship: it adapts, and its error routes carry the security headers
  [ "${x%%:*}" != caddy ] || IP_LAN=192.0.2.10 NAME=tonatiuh.local "$T/b-$(go env GOARCH)" adapt --config ../../images/edge/Caddyfile 2>/dev/null |
    jq -e '[.apps.http.servers[].errors.routes // empty | .. | objects | select(.handler == "headers") | .response.set["X-Frame-Options"]] | length > 0' >/dev/null
  go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -mode=binary -format=openvex "$T/b-arm64" >"$T/s"
  # less the ones the owner accepted, each until its date (release/tools/accepted-advisories.txt)
  others=$(jq -r '(.statements // [])[] | select(.status=="affected") | .vulnerability.name ' "$T/s" | "$ROOT_RELEASE/tools/advisories.sh" "${x%%:*}") ||
    { echo "  ✗ ${x%%:*}: the advisory check or release/tools/accepted-advisories.txt failed"; exit 1; }
  jq -e '.["@context"]' "$T/s" >/dev/null   # an empty report is not «no vulnerabilities»
  [ -z "$others" ] || { echo "  ✗ ${x%%:*}: $others"; exit 1; }
  cd ../../..
done; echo "  ✓ caddy, go2rtc and age: they build for amd64 and arm64, with no new reachable vulnerabilities"
python3 -m compileall -q release/tests/*.py; echo "  ✓ Python compiles"
python3 -I release/tests/edge_test.py >/dev/null; echo "  ✓ edge: headers on errors too, no HSTS, 100.64.0.0/10"
echo "release: all OK"
