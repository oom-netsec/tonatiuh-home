#!/bin/bash
# Arma una versión completa en release/salida/<versión>/: imágenes, SBOM, compose y SHA256SUMS. Nada sale de la laptop.
# Uso: construir.sh [--arq arm64|amd64] [--simulado [--rota migracion|salud|ejecutor]] [--tag texto] [--sitio archivo]
#   --simulado  backend y frontend de mentira (release/pruebas/simulado)
# Lo simulado, lo que no es arm64 o lo que usa otro sitio queda marcado «solo ensayo» y desplegar.sh no lo manda a la Pi de verdad.
# Compila con los límites de entorno.sh. Las imágenes solo copian archivos: no corre nada ajeno ni hace falta emular ARM.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/.."
# shellcheck source=entorno.sh
source release/entorno.sh
arq=arm64; simulado=; rota=; tag=; sitio=release/sitio/sitio.conf
while [ $# -gt 0 ]; do case "$1" in
  --arq) arq=$2; shift 2;; --simulado) simulado=1; shift;; --rota) rota=$2; shift 2;; --tag) tag=$2; shift 2;; --sitio) sitio=$2; shift 2;;
  *) sed -n '2,6p' "$0" >&2; exit 2;; esac; done
[[ $arq =~ ^(arm64|amd64)$ ]] || { echo "arquitectura desconocida: $arq" >&2; exit 2; }
[ -z "$rota" ] || [ -n "$simulado" ] || { echo "--rota solo con --simulado" >&2; exit 2; }
ensayo=0; if [ -n "$simulado" ] || [ "$sitio" != release/sitio/sitio.conf ] || [ "$arq" != arm64 ]; then ensayo=1; fi
[[ $tag =~ ^[a-z0-9]*$ ]] || { echo "--tag: solo minúsculas y números" >&2; exit 2; }
commit=$(git rev-parse --short=10 HEAD); epoca=$(git log -1 --format=%ct); version=$(date -u -d "@$epoca" +%Y.%m.%d)-$commit
if [ -n "$simulado" ]; then version+="-simulado${tag:+-$tag}"; elif [ "$ensayo" = 1 ]; then version+="${tag:+-$tag}"; fi
if [ -n "$simulado" ]; then :
elif [ -n "$(git status --porcelain)" ]; then echo "hay cambios sin commit: una versión sale de un commit" >&2; exit 1
else for d in nucleo recolector ejecutor; do [ -d "backend/cmd/$d" ] || { echo "falta backend/cmd/$d" >&2; exit 1; }; done; [ -f frontend/package.json ] || { echo "falta frontend/" >&2; exit 1; }; fi
[ "$ensayo" = 0 ] || version+=-ensayo
salida=release/salida/$version; rm -rf "${salida:?}"; mkdir -p "$salida/sbom" "$salida/config"; salida_abs=$PWD/$salida
T=$(mktemp -d "$HOME/.cache/tonatiuh-producto/tmp/construir.XXXXXX"); trap 'rm -rf "${T:?}"' EXIT
export CGO_ENABLED=0 GOOS=linux GOARCH=$arq
echo "== $version ($arq)"
# 1. binarios
(cd release/herramientas/salud && go build -ldflags '-s -w' -o "$T/salud" .)
(cd release/herramientas/caddy && go build -mod=readonly -ldflags '-s -w' -o "$T/caddy" github.com/caddyserver/caddy/v2/cmd/caddy
 GOARCH=$(go env GOHOSTARCH) go build -mod=readonly -o "$T/caddy-aqui" github.com/caddyserver/caddy/v2/cmd/caddy)
(cd release/herramientas/go2rtc && go build -mod=readonly -ldflags '-s -w' -o "$T/go2rtc" github.com/AlexxIT/go2rtc)
(cd release/herramientas/age && go build -mod=readonly -ldflags '-s -w' -o "$salida_abs/age" filippo.io/age/cmd/age)   # cifra las copias en la Pi
for s in nucleo recolector ejecutor; do
  if [ -n "$simulado" ]; then (cd release/pruebas/simulado && go build -ldflags "-s -w -X main.servicio=$s -X main.version=$version -X main.rota=$rota" -o "$T/$s" .)
  else (cd backend && go build -ldflags "-s -w -X tonatiuh/backend/internal/arranque.Version=$version -X tonatiuh/backend/internal/arranque.Commit=$commit" -o "$T/$s" "./cmd/$s"); fi
done
# 2. sitio
if [ -n "$simulado" ]; then mkdir -p "$T/sitio/_app/immutable"; printf '<!doctype html><title>Tonatiuh simulado</title><script src="/_app/immutable/a.js"></script>%600s\n' "" >"$T/sitio/index.html"; printf '//%2000s\n' "" >"$T/sitio/_app/immutable/a.js"
else (cd frontend && npm ci --no-fund --silent && npm run build); cp -r frontend/build "$T/sitio"; node release/ci/presupuesto.mjs "$T/sitio" 200; fi
node release/precomprimir.mjs "$T/sitio"
# 3. Caddyfile → JSON ya con los valores de la casa; el puerto de la VPN contesta con su propia IP
(set -a; # shellcheck source=sitio/sitio.conf
 source "$sitio"; export PUENTE="172.31.250.1 172.31.251.1 172.31.252.1 172.31.253.1" DOS_PUNTOS_HTTPS=; [ "$PUERTO_HTTPS" = 443 ] || DOS_PUNTOS_HTTPS=:$PUERTO_HTTPS   # el de siempre no se escribe en la dirección
 "$T/caddy-aqui" adapt --config release/imagenes/puerta/Caddyfile --adapter caddyfile 2>"$T/avisos") >"$T/adaptado.json" || { cat "$T/avisos" >&2; exit 1; }
ip_vpn=$(sed -n 's/^IP_VPN=//p' "$sitio")
jq -e --arg ip "$ip_vpn" '(.apps.http.servers[]|select(.listen==[":8444"]).tls_connection_policies[].default_sni)=$ip
  | if ([.apps.http.servers[]|select(.listen==[":8444"])]|length)==1 then . else error("no hay puerto de VPN") end' "$T/adaptado.json" >"$salida/config/caddy.json"
# la configuración de cada servicio, con los valores de la casa; una variable sin valor detiene todo
for s in nucleo recolector ejecutor; do python3 -I release/rellenar.py "$sitio" <"release/sitio/$s.json" >"$salida/config/$s.json"; done
# «sombra» (todo al doble de intervalo) es para convivir con lo de hoy: se apaga sola con el mosquitto propio (retiro-ha.md, paso 6)
if grep -qx 'MQTT=mosquitto:1883' "$sitio"; then jq '.sombra=false' "$salida/config/recolector.json" >"$T/r.json"; cp "$T/r.json" "$salida/config/recolector.json"; fi
# el bloque del EWC solo si este ejecutor lo entiende (rechaza los campos que no conoce y no arrancaría); en la Pi, además, solo con sus cuatro archivos (ajustar.py)
if ! grep -q 'json:"ewc"' backend/cmd/ejecutor/main.go; then jq 'del(.ewc)' "$salida/config/ejecutor.json" >"$T/e.json" && cp "$T/e.json" "$salida/config/ejecutor.json"; echo "  aviso: este ejecutor no lee «ewc»: va sin él"; fi
# los agentes por MQTT solo si este núcleo los sabe (contrato 1.14); sin el bloque, dar de alta da 503
if ! grep -q 'json:"agentes"' backend/cmd/nucleo/main.go; then jq 'del(.agentes)' "$salida/config/nucleo.json" >"$T/n.json" && cp "$T/n.json" "$salida/config/nucleo.json"; echo "  aviso: este núcleo no da de alta agentes"; fi
# buscar cámaras ONVIF solo si este recolector lo sabe (contrato 1.13); sin el bloque, descubrir da 503
if ! grep -q 'json:"wsd"' backend/cmd/recolector/main.go; then jq 'del(.wsd)' "$salida/config/recolector.json" >"$T/s.json" && cp "$T/s.json" "$salida/config/recolector.json"; echo "  aviso: este recolector no busca cámaras ONVIF (wsd)"; fi
# el TP-Link del estudio solo si este recolector lo sabe (contrato 1.17); en la Pi, además, solo con TPLINK_CONTRASENA (ajustar.py)
if ! grep -q 'json:"tplink"' backend/cmd/recolector/main.go; then jq 'del(.tplink)' "$salida/config/recolector.json" >"$T/s.json" && cp "$T/s.json" "$salida/config/recolector.json"; echo "  aviso: este recolector no lee el TP-Link"; fi
# los switches adicionales solo si este backend los entiende (contrato 1.12); sin SWITCHES no aparecen
for s in recolector ejecutor; do if jq -e 'has("switches")' "$salida/config/$s.json" >/dev/null && ! grep -q 'json:"switches"' "backend/cmd/$s/main.go"; then
  jq 'del(.switches)' "$salida/config/$s.json" >"$T/s.json" && cp "$T/s.json" "$salida/config/$s.json"; echo "  aviso: este $s no lee «switches»: solo el principal"; fi; done
# 4. imágenes (podman sin root: sus capas no tocan el Docker de los demás proyectos)
cp "$(release/herramientas/traer.sh oui)" "$T/oui.txt"
cp -r release/imagenes/puerta/instalar release/imagenes/go2rtc/go2rtc.yaml release/imagenes/mosquitto/{mosquitto.conf,acl} "$T/"
find "$T" -type d -exec chmod 755 {} +; find "$T" -type f -exec chmod u=rw,go=r {} +; chmod 755 "$T"/{salud,caddy,go2rtc,nucleo,recolector,ejecutor}
imagenes=()
armar() { # servicio, Dockerfile
  podman build -q --platform "linux/$arq" --pull=missing --layers=false --timestamp "$epoca" --build-arg "SERVICIO=$1" \
    --label proyecto=tonatiuh-producto --label "org.opencontainers.image.version=$version" --label "org.opencontainers.image.revision=$(git rev-parse HEAD)" \
    -t "tonatiuh/$1:$version" -f "$2" "$T" >/dev/null
  imagenes+=("localhost/tonatiuh-producto/$1:$version"); echo "  ✓ tonatiuh/$1"
}
armar puerta release/imagenes/puerta/Dockerfile
armar nucleo release/imagenes/nucleo.Dockerfile
for s in recolector ejecutor; do armar "$s" release/imagenes/servicio.Dockerfile; done
armar go2rtc release/imagenes/go2rtc/Dockerfile
armar mosquitto release/imagenes/mosquitto/Dockerfile
podman save -q --format docker-archive -m -o "$T/imagenes.tar" "${imagenes[@]}"
# podman nombra localhost/tonatiuh-producto/…; en la Pi se llaman tonatiuh/…
python3 -I release/renombrar_imagenes.py "$T/imagenes.tar" "$salida/imagenes.tar" "$salida/imagenes.txt"
gzip -n "-$([ "$ensayo" = 1 ] && echo 1 || echo 9)" -f "$salida/imagenes.tar"
# 5. SBOM por imagen
syft=$(release/herramientas/traer.sh syft)
for i in "${imagenes[@]}"; do n=${i##*/}; podman save -q --format docker-archive -o "$T/una.tar" "$i"; SYFT_CHECK_FOR_APP_UPDATE=false "$syft" scan -q "docker-archive:$T/una.tar" -o "spdx-json=$salida/sbom/${n%%:*}.spdx.json"; rm "$T/una.tar"; done
podman rmi "${imagenes[@]}" >/dev/null   # quedan en el paquete
# 6. lo demás que viaja y el manifiesto
cp release/compose/*.yml "$salida/"; cp "$sitio" "$salida/sitio.conf"; cp release/pi/{operar.sh,ajustar.py,tomar_secretos.py,camaras_de_hoy.py,ewc.py,filtro.sh,retiro.sh,voltaje.sh,syslog-orden.sh,tonatiuh-syslog-orden.service,tonatiuh-syslog-orden.timer,wsd.sh,tonatiuh-wsd.service,tonatiuh-wsd.path,mqtt-cert.sh,tonatiuh-mqtt-cert.service,tonatiuh-mqtt-cert.timer,agentes.py,tonatiuh-agentes.service,tonatiuh-agentes.path,tonatiuh-respaldo.service,tonatiuh-respaldo.timer,tonatiuh-recuperar.service,tonatiuh-filtro.service,tonatiuh-filtro.timer,tonatiuh-voltaje.service,tonatiuh-voltaje.timer} release/host/mdns/tonatiuh-mdns.service release/medir/medir.py release/respaldos/{respaldo.py,incluir.txt,destinatarios.txt} "$salida/"
printf 'version=%s\ncommit=%s\narq=%s\nsolo_ensayo=%s\n' "$version" "$(git rev-parse HEAD)" "$arq" "$ensayo" >"$salida/version.txt"
# lo que Acerca dice que está lista en la laptop (contrato 1.15); desplegar.sh lo deja en avisos/ al instalar o con --aviso
python3 -I release/disponible.py "$version" "$(git rev-parse HEAD)" "$(sed -n 's/^  version: //p' contrato/openapi.yaml | head -1)" release/novedades.json >"$salida/disponible.json"
chmod -R u=rwX,go=rX "$salida"
(cd "$salida" && find . -type f -printf '%P\0' | sort -z | xargs -0 sha256sum) >"$T/sumas"; mv "$T/sumas" "$salida/SHA256SUMS"
echo "$salida ($(du -sh "$salida" | cut -f1)), manifiesto $(sha256sum "$salida/SHA256SUMS" | cut -c1-16)"
