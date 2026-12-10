#!/bin/bash
# Lo que CI exige a release/: guiones sin avisos (shellcheck desde warning: las notas de estilo, SC2015/SC2016, no son defectos), el guardián y todas las pruebas que no necesitan contenedores ni VMs.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/../.."; source release/env.sh
mapfile -d '' guiones < <(git ls-files -z 'release/*.sh' 'release/tonatiuh' '.githooks/*')
"$(release/tools/fetch.sh shellcheck)" -S warning -x -P SCRIPTDIR "${guiones[@]}"; echo "  ✓ shellcheck (${#guiones[@]} guiones)"
# install.sh y la CLI corren en sh (Alpine no trae bash)
"$(release/tools/fetch.sh shellcheck)" -S warning -s sh release/install.sh release/tonatiuh release/images/mosquitto/watcher.sh; echo "  ✓ POSIX sh: install.sh, tonatiuh y el vigilante"
for g in "${guiones[@]}"; do [[ $g =~ ^release/(env.sh|contract/|tests/installer/common.sh|lab/common.sh|lab/targets/) ]] || [ -x "$g" ] || { echo "  ✗ $g no es ejecutable"; exit 1; }; done
release/guardian/guardian_test.sh >/dev/null; echo "  ✓ el guardián se pone rojo con lo que debe"
for r in 172.31.250 172.31.251; do NETWORK_BASE=$r python3 -I release/tests/policy.py >/dev/null; done; echo "  ✓ política de contenedores"
release/tests/watcher_test.sh >/dev/null; echo "  ✓ vigilante de mosquitto"
for p in release/tests/installer/*_test.sh; do "$p" >/dev/null || { echo "  ✗ $p"; "$p" | grep -v ✓; exit 1; }; done; echo "  ✓ instalador y CLI"
(cd release/tools/health && test -z "$(gofmt -l .)" && go vet ./... && go test ./... >/dev/null); echo "  ✓ salud"
node --test release/tests/budget.test.mjs >/dev/null; echo "  ✓ medidor de peso"
python3 -I release/tests/tplink_test.py 2>/dev/null; echo "  ✓ el TP-Link de mentira"
python3 -I release/matrix/read_discovery_test.py >/dev/null; echo "  ✓ lectura-descubre (pi-real-lectura)"
release/tests/rehearse_test.sh >/dev/null; echo "  ✓ ensayar deja el paquete probado junto al sello"
release/tests/reproducible_test.sh >/dev/null; echo "  ✓ reproducible: -trimpath, gzip -n, SBOM without time"
release/tests/signing_test.sh >/dev/null; echo "  ✓ release signature: sign.sh and install.sh (--exigir-firma)"
release/sd-image/first-run_test.sh >/dev/null; echo "  ✓ primer arranque de la imagen de SD"
release/sd-image/build_test.sh >/dev/null; echo "  ✓ armar la imagen de SD: base fijada y solo su loop"
release/tests/clean_test.sh >/dev/null; echo "  ✓ limpio: nada de la laptop en lo que se publica"
release/tests/all_test.sh >/dev/null; echo "  ✓ the CI requires the blacklist"
release/matrix/fetch_test.sh >/dev/null; echo "  ✓ VM images: the pinned sum wins"
release/tools/fetch_test.sh >/dev/null; echo "  ✓ cached tools: checked again on every use"
release/matrix/no_ssh_test.sh >/dev/null; echo "  ✓ cells: a failed SSH never reads as «nothing left»; the Pi keeps its host key"
release/matrix/matrix_test.sh >/dev/null; release/matrix/proxy_test.sh >/dev/null; echo "  ✓ matrix: fake cell and proxy"
release/lab/lab_test.sh >/dev/null; echo "  ✓ vendor lab: pins, signatures, targets and the SNMP seed (offline)"
release/sd-image/sbom_test.sh >/dev/null; echo "  ✓ SBOM para el guardián: solo sin el catálogo de zoneinfo"
release/sd-image/check_test.sh >/dev/null; echo "  ✓ revisar la imagen: guardián que corre y paquete sellado"
# novedades: la versión de release/version tiene su entrada, en es y en, con lo mismo en los dos
python3 -I -c 'import json,sys; v=open("release/version").read().strip(); n=json.load(open("release/release-notes.json")); e=[x for x in n["versions"] if x["version"]==v]; sys.exit(0 if len(e)==1 and e[0]["es"] and len(e[0]["es"])==len(e[0]["en"]) else "release-notes.json: sin la entrada de "+v+" en es y en")'; echo "  ✓ novedades de la versión"
T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT   # lo de terceros que compilamos: módulos íntegros y sin vulnerabilidades conocidas
for x in caddy:github.com/caddyserver/caddy/v2/cmd/caddy go2rtc:github.com/AlexxIT/go2rtc age:filippo.io/age/cmd/age; do
  cd "release/tools/${x%%:*}"
  go mod verify >/dev/null
  for a in amd64 arm64; do CGO_ENABLED=0 GOARCH=$a go build -mod=readonly -o "$T/b-$a" "${x#*:}"; done
  # the gate's Caddyfile through the Caddy we ship: it adapts, and its error routes carry the security headers
  [ "${x%%:*}" != caddy ] || IP_LAN=192.0.2.10 NAME=tonatiuh.local "$T/b-$(go env GOARCH)" adapt --config ../../images/edge/Caddyfile 2>/dev/null |
    jq -e '[.apps.http.servers[].errors.routes // empty | .. | objects | select(.handler == "headers") | .response.set["X-Frame-Options"]] | length > 0' >/dev/null
  # Aceptada: GO-2026-4479 (pion/dtls v2, sin arreglo para la rama de go2rtc 1.9.9; solo cifra WebRTC dentro de la LAN). Se quita al pasar a 1.10 (ADR 0010)
  go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -mode=binary -format=openvex "$T/b-arm64" >"$T/s"
  otras=$(jq -r '(.statements // [])[] | select(.status=="affected") | .vulnerability.name | select(. != "GO-2026-4479")' "$T/s")
  jq -e '.["@context"]' "$T/s" >/dev/null   # un informe vacío no es «sin vulnerabilidades»
  [ -z "$otras" ] || { echo "  ✗ ${x%%:*}: $otras"; exit 1; }
  cd ../../..
done; echo "  ✓ caddy, go2rtc y age: compilan para amd64 y arm64 y sin vulnerabilidades alcanzables nuevas"
python3 -m compileall -q release/tests/*.py; echo "  ✓ Python compila"
python3 -I release/tests/edge_test.py >/dev/null; echo "  ✓ puerta: cabeceras también en errores, sin HSTS, 100.64.0.0/10"
echo "release: todo OK"
