#!/bin/bash
# Lo que CI exige a release/: guiones sin avisos y todas las pruebas que no necesitan la Pi ni contenedores.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/../.."; source release/entorno.sh
mapfile -d '' guiones < <(git ls-files -z 'release/*.sh' 'experimentos/video/*.sh' ':!release/host/*')
"$(release/herramientas/traer.sh shellcheck)" -x -P SCRIPTDIR "${guiones[@]}"; echo "  ✓ shellcheck (${#guiones[@]} guiones)"
mapfile -d '' host < <(git ls-files -z 'release/host/*.sh'); "$(release/herramientas/traer.sh shellcheck)" -S warning -x -P SCRIPTDIR "${host[@]}"; echo "  ✓ shellcheck del host (${#host[@]}, avisos)"
for g in "${guiones[@]}"; do [[ $g =~ ^release/(entorno.sh|contrato/) ]] || [ -x "$g" ] || { echo "  ✗ $g no es ejecutable"; exit 1; }; done
release/pruebas/ci.sh
release/pruebas/secretos-rojo.sh
for r in 172.31.250 172.31.251 172.31.252 172.31.253; do RED_BASE=$r python3 -I release/pruebas/politica.py; done
(cd release/herramientas/salud && test -z "$(gofmt -l .)" && go vet ./... && go test ./... >/dev/null); echo "  ✓ salud"
(cd release/pruebas/simulado && test -z "$(gofmt -l .)" && go vet ./...)
node --test release/pruebas/presupuesto.test.mjs >/dev/null; echo "  ✓ medidor de peso"
T=$(mktemp -d); trap 'rm -rf "${T:?}"' EXIT   # lo de terceros que compilamos: módulos íntegros y sin vulnerabilidades conocidas
for x in caddy:github.com/caddyserver/caddy/v2/cmd/caddy go2rtc:github.com/AlexxIT/go2rtc age:filippo.io/age/cmd/age; do
  cd "release/herramientas/${x%%:*}"
  go mod verify >/dev/null
  CGO_ENABLED=0 GOARCH=arm64 go build -mod=readonly -o "$T/b" "${x#*:}"
  # Aceptada: GO-2026-4479 (pion/dtls v2, sin arreglo para la rama de go2rtc 1.9.9; solo cifra WebRTC dentro de la casa). Se quita al pasar a 1.10 (ADR 0010)
  go run golang.org/x/vuln/cmd/govulncheck@v1.10.0 -mode=binary -format=openvex "$T/b" >"$T/s"
  otras=$(jq -r '(.statements // [])[] | select(.status=="affected") | .vulnerability.name | select(. != "GO-2026-4479")' "$T/s")
  jq -e '.["@context"]' "$T/s" >/dev/null   # un informe vacío no es «sin vulnerabilidades»
  [ -z "$otras" ] || { echo "  ✗ ${x%%:*}: $otras"; exit 1; }
  cd ../../..
done; echo "  ✓ caddy, go2rtc y age: compilan para arm64 y sin vulnerabilidades alcanzables nuevas"
i=$(cat release/instalada); echo "actual v $i" >"$T/d"; if git cat-file -e "$i^{commit}" 2>/dev/null; then [ "$(TONATIUH_DESPLEGADA_REAL=$T/d release/instalada.sh)" = "$i" ]; echo "actual v $(git rev-list --max-parents=0 HEAD | head -1)" >"$T/d"; if TONATIUH_DESPLEGADA_REAL=$T/d release/instalada.sh >/dev/null 2>&1; then echo "  ✗ instalada.sh no ve que corre otra"; exit 1; fi; echo "  ✓ lo instalado se comprueba"; fi   # (un clon superficial de CI no trae ese commit)
release/pruebas/limpiar.sh >/dev/null; echo "  ✓ limpieza"
python3 release/pruebas/todo_test.py 2>/dev/null; echo "  ✓ todo.sh corre lo mismo que el workflow"
python3 release/pruebas/rellenar_test.py 2>/dev/null; python3 release/pruebas/ajustar_test.py 2>/dev/null; echo "  ✓ configuración del sitio"
release/pruebas/carriles_test.sh >/dev/null; echo "  ✓ carriles del ensayo"
release/pruebas/filtro_test.sh
release/pruebas/syslog_orden_test.sh
release/pruebas/wsd_test.sh
release/pruebas/volver_flujos_test.sh
release/pruebas/unidades_test.sh
release/pruebas/unidad_test.sh
release/pruebas/remoto_test.sh
release/pruebas/mqtt_cert_test.sh
release/pruebas/disponible_test.sh
python3 release/pruebas/agentes_test.py 2>/dev/null; echo "  ✓ agentes del MQTT"
python3 release/pruebas/visto_test.py 2>/dev/null; echo "  ✓ qué IP ve un servicio publicado (conntrack)"
python3 release/pruebas/tplink_test.py 2>/dev/null; echo "  ✓ el TP-Link de mentira: entra, lee, sale; «user conflict» sin expulsar; bloqueo a los 10"
python3 release/pruebas/ewc_test.py 2>/dev/null; echo "  ✓ lo del EWC"
python3 release/pruebas/voltaje_test.py 2>/dev/null; echo "  ✓ voltaje del firmware"
python3 release/pruebas/tomar_secretos_test.py >/dev/null 2>&1; echo "  ✓ secretos de hoy"
python3 release/pruebas/paridad_test.py 2>/dev/null; echo "  ✓ comparador de paridad"
(cd release/medir && python3 medir_test.py 2>/dev/null); echo "  ✓ medidor del §10"
python3 -m compileall -q release/*.py release/*/*.py; echo "  ✓ Python compila"
echo "release: todo OK"
