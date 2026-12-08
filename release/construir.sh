#!/bin/bash
# Arma el paquete de una versión en release/salida/<versión>/: imágenes amd64 y arm64, SBOM, compose, plantillas de configuración,
# instalar.sh, la CLI y SHA256SUMS; y el mismo paquete en release/salida/tonatiuh-<versión>.tar.gz, con su .sha256 al lado. Nada sale de la laptop.
# Uso: construir.sh [--arq amd64|arm64|todas]   (por defecto, todas)
# Las imágenes solo copian archivos: no corre nada ajeno ni hace falta emular. Las imágenes base salen de lo ya guardado en podman
# (por su digest y su arquitectura); si falta una, se detiene: bajarla es decisión del dueño.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/.."
# shellcheck source=entorno.sh
source release/entorno.sh
arqs="amd64 arm64"
while [ $# -gt 0 ]; do case "$1" in
  --arq) case "${2:-}" in amd64|arm64) arqs=$2;; todas) ;; *) echo "arquitectura desconocida: ${2:-}" >&2; exit 2;; esac; shift 2;;
  *) sed -n '2,4p' "$0" >&2; exit 2;; esac; done
[ -z "$(git status --porcelain)" ] || { echo "hay cambios sin commit: una versión sale de un commit" >&2; exit 1; }
for s in nucleo recolector ejecutor descubridor; do [ -d "backend/cmd/$s" ] || { echo "falta backend/cmd/$s: se construye sobre la integración" >&2; exit 1; }; done
version=$(cat release/version); commit=$(git rev-parse HEAD); epoca=$(git log -1 --format=%ct)
ETIQUETA=tonatiuh-producto
salida=release/salida/$version; rm -rf "${salida:?}"; mkdir -p "$salida/sbom" "$salida/config"; salida_abs=$PWD/$salida
T=$(mktemp -d "$TONATIUH_CACHE/tmp/construir.XXXXXX")
hechas=()
fin() { [ ${#hechas[@]} -eq 0 ] || podman rmi -f "${hechas[@]}" >/dev/null 2>&1 || true; rm -rf "${T:?}"; }
trap fin EXIT
echo "== $version ($arqs) de ${commit:0:10}"

# base <referencia con digest> <arq>: la imagen ya guardada de esa arquitectura, por su ID (con --pull=never, podman no resuelve
# el índice multiarquitectura a la que no tiene nombre)
base() {
  local digest=${1##*@} id a
  for id in $(podman images --all --no-trunc --format '{{.ID}} {{.Digest}}' | awk -v d="$digest" '$2 == d { print $1 }'); do
    a=$(podman image inspect "$id" --format '{{.Architecture}}')
    [ "$a" = "$2" ] && { echo "$id"; return; }
  done
  echo "falta la imagen base $1 para $2 en podman: bajarla necesita el permiso del dueño" >&2; return 1
}
desde() { sed -n 's/^ARG BASE=//p' "$1"; }

# 1. el sitio (igual para las dos arquitecturas)
(cd frontend && npm ci --no-fund --silent && npm run build)
cp -r frontend/build "$T/sitio"; node release/ci/presupuesto.mjs "$T/sitio" 200; node release/precomprimir.mjs "$T/sitio"
cp -r release/imagenes/puerta/instalar release/imagenes/puerta/Caddyfile release/imagenes/go2rtc/go2rtc.yaml release/imagenes/mosquitto/{mosquitto.conf,acl,vigilante.sh} "$T/"
cp "$(release/herramientas/traer.sh oui)" "$T/oui.txt"
# el Caddyfile se adapta al arrancar: aquí se comprueba que se puede, con valores de ejemplo
(cd release/herramientas/caddy && go build -trimpath -mod=readonly -o "$T/caddy-aqui" github.com/caddyserver/caddy/v2/cmd/caddy)
IP_LAN=192.0.2.10 NOMBRE=tonatiuh.local DOS_PUNTOS_HTTPS="" "$T/caddy-aqui" adapt --config "$T/Caddyfile" --adapter caddyfile >/dev/null 2>"$T/avisos" ||
  { cat "$T/avisos" >&2; exit 1; }
rm "$T/caddy-aqui"

# 2. por arquitectura: binarios estáticos e imágenes
for arq in $arqs; do
  export CGO_ENABLED=0 GOOS=linux GOARCH=$arq
  (cd release/herramientas/salud && go build -trimpath -ldflags '-s -w' -o "$T/salud" .)
  (cd release/herramientas/caddy && go build -trimpath -mod=readonly -ldflags '-s -w' -o "$T/caddy" github.com/caddyserver/caddy/v2/cmd/caddy)
  (cd release/herramientas/go2rtc && go build -trimpath -mod=readonly -ldflags '-s -w' -o "$T/go2rtc" github.com/AlexxIT/go2rtc)
  (cd release/herramientas/age && go build -trimpath -mod=readonly -ldflags '-s -w' -o "$T/age" filippo.io/age/cmd/age)   # cifra «tonatiuh respaldar»
  for s in nucleo recolector ejecutor descubridor; do
    (cd backend && go build -trimpath -ldflags "-s -w -X tonatiuh/backend/internal/arranque.Version=$version -X tonatiuh/backend/internal/arranque.Commit=${commit:0:10}" -o "$T/$s" "./cmd/$s")
  done
  find "$T" -type d -exec chmod 755 {} +; find "$T" -type f -exec chmod u=rw,go=r {} +; chmod 755 "$T"/{salud,caddy,go2rtc,age,nucleo,recolector,ejecutor,descubridor}
  imagenes=()
  armar() { # servicio, Dockerfile
    local b; b=$(base "$(desde "$2")" "$arq")
    podman build -q --platform "linux/$arq" --pull=never --layers=false --timestamp "$epoca" --build-arg "BASE=$b" --build-arg "SERVICIO=$1" \
      --label "proyecto=$ETIQUETA" --label "org.opencontainers.image.version=$version" --label "org.opencontainers.image.revision=$commit" \
      -t "$ETIQUETA/$1:$version" -f "$2" "$T" >/dev/null
    hechas+=("localhost/$ETIQUETA/$1:$version"); imagenes+=("localhost/$ETIQUETA/$1:$version"); echo "  ✓ $arq $ETIQUETA/$1"
  }
  armar puerta release/imagenes/puerta/Dockerfile
  if [ "$arq" = "$(go env GOHOSTARCH)" ]; then   # la CA que entrega /ca.crt está donde el Caddyfile la busca
    c=$(podman run -d --label "proyecto=$ETIQUETA" --network none --user 0 -e IP_LAN=192.0.2.10 -e NOMBRE=tonatiuh.local -e DOS_PUNTOS_HTTPS= "$ETIQUETA/puerta:$version")
    sleep 5; ca=$(sed -n 's/^[[:space:]]*root \* \(\/data\/pki[^ ]*\)$/\1/p' release/imagenes/puerta/Caddyfile)/root.crt
    podman cp "$c:$ca" "$T/ca.crt" >/dev/null 2>&1 && ok=1 || ok=; podman rm -f "$c" >/dev/null
    [ -n "$ok" ] || { echo "la puerta no deja su CA en $ca, que es lo que entrega /ca.crt" >&2; exit 1; }
    rm "$T/ca.crt"; echo "  ✓ la puerta crea su CA donde /ca.crt la busca"
  fi
  armar nucleo release/imagenes/nucleo.Dockerfile
  for s in recolector ejecutor descubridor; do armar "$s" release/imagenes/servicio.Dockerfile; done
  armar go2rtc release/imagenes/go2rtc/Dockerfile
  armar mosquitto release/imagenes/mosquitto/Dockerfile
  podman save -q --format docker-archive -m -o "$T/imagenes.tar" "${imagenes[@]}"
  # podman nombra localhost/…; docker y podman las cargan sin ese prefijo
  python3 -I release/renombrar_imagenes.py "$T/imagenes.tar" "$T/imagenes-$arq.tar" "$salida/imagenes-$arq.txt"
  gzip -n -9 -f "$T/imagenes-$arq.tar"; rm "$T/imagenes.tar"
  syft=$(release/herramientas/traer.sh syft)
  for i in "${imagenes[@]}"; do n=${i##*/}; podman save -q --format docker-archive -o "$T/una.tar" "$i"
    # con nombre y versión propios: sin ellos, syft nombra el documento con la ruta local del tar (el $HOME de quien construye)
    SYFT_CHECK_FOR_APP_UPDATE=false "$syft" scan -q --source-name "tonatiuh-producto/${n%%:*}" --source-version "$version" \
      "docker-archive:$T/una.tar" -o "spdx-json=$salida/sbom/${n%%:*}-$arq.spdx.json"; rm "$T/una.tar"
    python3 -I release/sbom_fijo.py "$salida/sbom/${n%%:*}-$arq.spdx.json" "$epoca" "${n%%:*}" "$version" "$arq"; done   # the same SBOM from the same commit
  podman rmi -f "${imagenes[@]}" >/dev/null; hechas=()   # quedan en el paquete; la siguiente arquitectura usa los mismos nombres
done
# un solo archivo con las imágenes de todas las arquitecturas; instalar.sh carga la suya
(cd "$T" && tar --sort=name --mtime="@$epoca" --owner=0 --group=0 --numeric-owner -cf "$salida_abs/tonatiuh-imagenes-$version.tar" imagenes-*.tar.gz)

# 3. lo demás que viaja
cp release/compose/compose.yml release/compose/compose.tftp.yml release/instalar.sh release/tonatiuh "$salida/"
cp release/sitio/{nucleo,recolector,ejecutor,descubridor}.json "$salida/config/"
# the release public key travels with the package: instalar.sh checks the signature with it (firmar.sh signs after the seal)
if [ -f release/firma/tonatiuh-release.pub ]; then mkdir -p "$salida/firma"; cp release/firma/tonatiuh-release.pub "$salida/firma/"; fi
printf 'version=%s\ncommit=%s\narquitecturas=%s\n' "$version" "$commit" "$arqs" >"$salida/version.txt"
chmod -R u=rwX,go=rX "$salida"; chmod 755 "$salida/instalar.sh" "$salida/tonatiuh"
(cd "$salida" && find . -type f ! -name SHA256SUMS -printf '%P\0' | sort -z | xargs -0 sha256sum) >"$T/sumas"; mv "$T/sumas" "$salida/SHA256SUMS"
tar -C release/salida --sort=name --mtime="@$epoca" --owner=0 --group=0 --numeric-owner -cf - "$version" | gzip -n -9 >"release/salida/tonatiuh-$version.tar.gz"   # -n: no time in the gzip
# nada de esta laptop ni rutas de construcción en lo que se publica (también dentro de los tar)
release/limpio.sh "release/salida/tonatiuh-$version.tar.gz" || { echo "el paquete trae algo de esta laptop: no se publica" >&2; rm -f "release/salida/tonatiuh-$version.tar.gz"; exit 1; }
# la suma del paquete, junto a él, para la Release: quien lo baja la comprueba con «sha256sum -c tonatiuh-<versión>.tar.gz.sha256»
(cd release/salida && sha256sum "tonatiuh-$version.tar.gz" >"tonatiuh-$version.tar.gz.sha256")
echo "$salida ($(du -sh "$salida" | cut -f1)), release/salida/tonatiuh-$version.tar.gz y su .sha256"
