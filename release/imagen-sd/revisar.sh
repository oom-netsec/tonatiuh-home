#!/bin/bash
# Revisa una imagen de SD ya armada, montada de solo lectura: trae el paquete de Tonatiuh de su versión, la unidad de primer arranque
# (habilitada) y su guion, el motor (docker, compose e iptables), y nada de la casa ni secretos: el guardián con la lista negra sobre
# lo que podría traerlos (lo nuestro, etc, boot, root, home y lo de cloud-init) y ninguna llave privada ni llave SSH de host
# (una imagen compartida no puede traer llaves: serían las mismas en todas las Pi).
# Uso: TONATIUH_LISTA_NEGRA=<archivo> revisar.sh <tonatiuh-<versión>-raspberrypi-arm64.img.xz>   (sudo sin contraseña: loop y montar)
set -uo pipefail
aqui=$(cd "$(dirname "$0")" && pwd); raiz=$(cd "$aqui/../.." && pwd)
xzimg=$(readlink -f "${1:?uso: revisar.sh <imagen .img.xz>}")
v=$(basename "$xzimg" | sed -n 's/^tonatiuh-\(.*\)-raspberrypi-arm64\.img\.xz$/\1/p'); [ -n "$v" ] || { echo "nombre de imagen inesperado" >&2; exit 2; }
T=$(mktemp -d "$HOME/.cache/tonatiuh-producto/tmp/revisar-sd.XXXXXX"); M=$T/raiz; mkdir -p "$M"; loop=; fallos=0
limpiar() { for m in "$M/boot/firmware" "$M"; do mountpoint -q "$m" && sudo umount -l "$m"; done; [ -n "$loop" ] && sudo losetup -d "$loop"; rm -rf "$T"; }
trap limpiar EXIT
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "imagen de SD $v"
(cd "$(dirname "$xzimg")" && sha256sum -c "$(basename "$xzimg").sha256" >/dev/null 2>&1) && bien "su .sha256 coincide" || mal "su .sha256 no coincide o falta"
xz -dc "$xzimg" >"$T/imagen.img"
loop=$(sudo losetup -rfP --show "$T/imagen.img")
[[ $loop =~ ^/dev/loop[0-9]+$ ]] || { echo "loop inesperado: $loop" >&2; exit 2; }
sudo mount -o ro "${loop}p2" "$M" && sudo mount -o ro "${loop}p1" "$M/boot/firmware" || { echo "no se pudo montar la imagen" >&2; exit 2; }

grep -qx "version=$v" "$M/opt/tonatiuh-paquete/$v/version.txt" 2>/dev/null && [ -s "$M/opt/tonatiuh-paquete/$v/tonatiuh-imagenes-$v.tar" ] &&
  bien "el paquete $v, con sus imágenes" || mal "sin el paquete $v completo"
[ -f "$M/etc/systemd/system/tonatiuh-primer-arranque.service" ] && [ -L "$M/etc/systemd/system/multi-user.target.wants/tonatiuh-primer-arranque.service" ] &&
  cmp -s "$aqui/tonatiuh-primer-arranque.service" "$M/etc/systemd/system/tonatiuh-primer-arranque.service" && bien "la unidad de primer arranque, habilitada" || mal "sin la unidad de primer arranque habilitada"
cmp -s "$aqui/primer-arranque.sh" "$M/usr/local/lib/tonatiuh/primer-arranque.sh" && bien "su guion" || mal "sin el guion de primer arranque"
for b in usr/bin/docker usr/sbin/dockerd usr/bin/docker-compose usr/sbin/iptables; do [ -e "$M/$b" ] || mal "sin /$b"; done
[ -L "$M/etc/systemd/system/multi-user.target.wants/docker.service" ] || [ -L "$M/etc/systemd/system/sockets.target.wants/docker.socket" ] &&
  bien "el motor (docker, compose e iptables), habilitado" || mal "docker no queda habilitado al arrancar"
[ ! -e "$M/usr/sbin/policy-rc.d" ] && bien "sin el bloqueo de servicios del armado" || mal "quedó /usr/sbin/policy-rc.d (los servicios no arrancarían)"
[ ! -e "$M/opt/tonatiuh" ] && bien "Tonatiuh sin instalar (lo instala el primer arranque)" || mal "ya trae /opt/tonatiuh"

# ninguna llave: ni SSH de host ni privadas en lo que no es de un paquete del sistema
hay=; for k in "$M"/etc/ssh/ssh_host_*key; do [ -e "$k" ] && hay=1; done
[ -z "$hay" ] && bien "sin llaves SSH de host (cada Pi hace las suyas)" || mal "trae llaves SSH de host"
privadas=$(sudo grep -rlE -- '-----BEGIN ([A-Z]+ )?PRIVATE KEY-----' "$M/etc" "$M/root" "$M/home" "$M/opt" "$M/usr/local" "$M/boot/firmware" "$M/var/lib/cloud" 2>/dev/null | sed "s|^$M||")
[ -z "$privadas" ] && bien "sin llaves privadas" || mal "llaves privadas: $(tr '\n' ' ' <<<"$privadas")"

# nada de la casa: el guardián, con la lista negra, sobre lo que podría traerlo; cuentan la lista negra y gitleaks
a=$T/arbol; mkdir -p "$a"
for d in opt/tonatiuh-paquete usr/local/lib/tonatiuh etc boot/firmware root home var/lib/cloud; do
  [ -e "$M/$d" ] && sudo cp -a --parents "$M/$d" "$a" 2>/dev/null
done
sudo chown -R "$(id -u):$(id -g)" "$a"; chmod -R u+rwX "$a"
negra=(); [ -n "${TONATIUH_LISTA_NEGRA:-}" ] && negra=(--lista-negra "$TONATIUH_LISTA_NEGRA")
[ ${#negra[@]} -gt 0 ] || mal "sin TONATIUH_LISTA_NEGRA: no se puede revisar la lista negra"
"$raiz/release/guardian/guardian.sh" "${negra[@]}" --arbol "$a" >"$T/guardian" 2>&1
casa=$(grep -E ':(lista-negra[a-z0-9-]*|gitleaks-[A-Za-z0-9-]+)$' "$T/guardian" | sed "s|$a||")
[ -z "$casa" ] && bien "nada de la casa ni secretos (guardián con la lista negra)" || mal "el guardián encontró: $(head -5 <<<"$casa" | tr '\n' ' ')"

echo; [ "$fallos" = 0 ] && echo "imagen de SD: todo verde" || echo "imagen de SD: $fallos rojos"; exit "$fallos"
