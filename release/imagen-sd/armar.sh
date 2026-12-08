#!/bin/bash
# Arma la imagen de SD para Raspberry Pi: tonatiuh-<versión>-raspberrypi-arm64.img.xz (y su .sha256) en release/salida/, a partir de
# la imagen oficial de Raspberry Pi OS Lite Trixie arm64 (su SHA-256 fijado en release/matriz/imagenes.sha256) y del paquete normal de
# la versión. Solo agrega el paquete (con sus imágenes de contenedor) en /opt/tonatiuh-paquete y la unidad de primer arranque,
# habilitada con un enlace: sin chroot ni qemu, nada se ejecuta dentro de la imagen. El motor lo instala el primer arranque, de los
# repos de Raspberry Pi OS (por eso necesita internet esa vez). Rellena con ceros, encoge y comprime. Nada de la casa entra.
# Uso: armar.sh <tonatiuh-<versión>.tar.gz>   (con sudo sin contraseña: loop y montar). La imagen base se baja, si falta,
# solo de downloads.raspberrypi.com, a ~/.cache/tonatiuh-producto/vm.
# Seguridad: el único dispositivo que se toca es el loop de ESTA imagen (se comprueba antes); se desmonta y se suelta siempre (trap).
# Solo en las pruebas (con TONATIUH_PRUEBA=1): TONATIUH_IMAGENES y TONATIUH_SALIDA cambian las sumas fijadas y dónde queda la imagen.
set -euo pipefail
export LC_ALL=C   # se lee la salida de resize2fs, dumpe2fs y sfdisk: en otro idioma no se entendería
prueba=; [ "${TONATIUH_PRUEBA:-}" != 1 ] || prueba=1
aqui=$(cd "$(dirname "$0")" && pwd); raiz=$(cd "$aqui/../.." && pwd)
paquete=$(readlink -f "${1:?uso: armar.sh <tonatiuh-<versión>.tar.gz>}")
v=$(tar -xzOf "$paquete" --wildcards '*/version.txt' | sed -n 's/^version=//p'); [ -n "$v" ] || { echo "el paquete no dice su versión" >&2; exit 1; }
cache=$HOME/.cache/tonatiuh-producto; base=$cache/vm/raspios-trixie-arm64.xz
fijas=$raiz/release/matriz/imagenes.sha256; [ -z "$prueba" ] || fijas=${TONATIUH_IMAGENES:-$fijas}
read -r suma _ url < <(grep ' raspios-trixie-arm64 ' "$fijas")
case $url in https://downloads.raspberrypi.com/*) ;; *) echo "la imagen base solo se baja de downloads.raspberrypi.com: $url" >&2; exit 1 ;; esac

if [ ! -f "$base" ] || [ "$(sha256sum "$base" | cut -d' ' -f1)" != "$suma" ]; then
  curl -fSL --retry 3 --proto '=https' --proto-redir '=https' --max-time 3600 -o "$base.parte" "$url"   # una redirección tampoco sale de https
  [ "$(sha256sum "$base.parte" | cut -d' ' -f1)" = "$suma" ] || { rm -f "$base.parte"; echo "la imagen base no coincide con su SHA-256 fijado" >&2; exit 1; }
  mv "$base.parte" "$base"
fi

T=$(mktemp -d "$cache/tmp/imagen-sd.XXXXXX"); img=$T/imagen.img; M=$T/raiz; mkdir -p "$M"; loop=
es_nuestro() { # el loop es /dev/loopN y su archivo es esta imagen
  [[ ${1:-} =~ ^/dev/loop[0-9]+$ ]] && [ "$(sudo losetup -nO BACK-FILE "$1" 2>/dev/null | sed 's/ (deleted)$//')" = "$(readlink -f "$img")" ]
}
limpiar() { # al revés de como se montó; nunca deja montajes ni el loop propio, y nunca suelta uno ajeno
  set +e
  for m in "$M/boot/firmware" "$M"; do mountpoint -q "$m" && sudo umount -l "$m"; done
  es_nuestro "$loop" && sudo losetup -d "$loop" 2>/dev/null
  rm -rf "$T"
}
trap limpiar EXIT
xz -dc "$base" >"$img"
truncate -s +512M "$img"   # espacio para el paquete; al primer arranque, Raspberry Pi OS agranda la partición a la tarjeta («resize»)
conectar() { # se guarda en cuanto existe (un Ctrl-C ya no lo deja colgado); el trap solo lo suelta si es nuestro
  loop=$(sudo losetup -fP --show "$img")
  es_nuestro "$loop" || { echo "el loop $loop no es el de la imagen: no se toca nada" >&2; exit 1; }
}
conectar
sudo parted -s "$loop" resizepart 2 100%
fsck() { sudo e2fsck -fy "${loop}p2" >/dev/null || [ $? -le 1 ]; }   # 1 = corrigió algo: está bien
fsck; sudo resize2fs "${loop}p2" >/dev/null
sudo mount "${loop}p2" "$M"; sudo mount "${loop}p1" "$M/boot/firmware"

# el paquete y el primer arranque
sudo mkdir -p "$M/opt/tonatiuh-paquete" "$M/usr/local/lib/tonatiuh"
sudo tar -xzf "$paquete" -C "$M/opt/tonatiuh-paquete" --no-same-owner
sudo install -m 755 "$aqui/primer-arranque.sh" "$M/usr/local/lib/tonatiuh/primer-arranque.sh"
sudo install -m 644 "$aqui/tonatiuh-primer-arranque.service" "$M/etc/systemd/system/tonatiuh-primer-arranque.service"
sudo install -m 644 "$aqui/tonatiuh-nota.service" "$aqui/tonatiuh-nota.timer" "$M/etc/systemd/system/"   # el primer arranque lo enciende
sudo ln -sf /etc/systemd/system/tonatiuh-primer-arranque.service "$M/etc/systemd/system/multi-user.target.wants/tonatiuh-primer-arranque.service"
sudo chown -R root:root "$M/opt/tonatiuh-paquete"

# ceros en lo libre (comprime mejor), desmontar, encoger el sistema de archivos y la partición, recortar la imagen
sudo dd if=/dev/zero of="$M/cero" bs=4M status=none 2>/dev/null || true; sudo rm -f "$M/cero"; sync
for m in "$M/boot/firmware" "$M"; do sudo umount "$m"; done
fsck
# no al mínimo: el primer arranque instala el motor y carga las imágenes; aunque Raspberry Pi OS agranda la partición, 2 GiB libres
# por si no lo hace antes (en ceros, casi no pesan comprimidos)
tam=$(sudo dumpe2fs -h "${loop}p2" 2>/dev/null | sed -n 's/^Block size: *//p')
minimo=$(sudo resize2fs -P "${loop}p2" 2>/dev/null | awk -F': *' '/minimum size/ { print $2 }')
[ -n "$tam" ] && [ -n "$minimo" ] || { echo "no se pudo leer el tamaño del sistema de archivos" >&2; exit 1; }
bloques=$(( minimo + 2 * 1024 * 1024 * 1024 / tam ))
actual=$(sudo dumpe2fs -h "${loop}p2" 2>/dev/null | sed -n 's/^Block count: *//p'); [ -n "$actual" ] || { echo "no se pudo leer el tamaño del sistema de archivos" >&2; exit 1; }
[ "$bloques" -lt "$actual" ] || bloques=$actual
sudo resize2fs "${loop}p2" "$bloques" >/dev/null
sudo losetup -d "$loop"; loop=
# la partición se ajusta en el archivo de la imagen, ya sin loop (así no hay que avisarle al kernel)
inicio=$(sfdisk -d "$img" | sed -n 's|^.*2 : start= *\([0-9]*\).*|\1|p')
sectores=$(( (bloques * tam + 16 * 1024 * 1024) / 512 ))   # el sistema de archivos más 16 MiB de holgura
ahora=$(sfdisk -d "$img" | sed -n 's|^.*2 : start= *[0-9]*, size= *\([0-9]*\).*|\1|p')
[ -n "$inicio" ] && [ -n "$ahora" ] && [ -n "$sectores" ] || { echo "sfdisk no dijo dónde está la partición 2: no se recorta" >&2; exit 1; }
[ "$sectores" -lt "$ahora" ] || sectores=$ahora   # sin nada que encoger, se queda como está
echo "$inicio,$sectores" | sfdisk -q -N 2 "$img" >/dev/null
truncate -s $(( (inicio + sectores + 2048) * 512 )) "$img"

salida=$raiz/release/salida; [ -z "$prueba" ] || salida=${TONATIUH_SALIDA:-$salida}; mkdir -p "$salida"; s=$salida/tonatiuh-$v-raspberrypi-arm64.img.xz
xz -T0 -6 -c "$img" >"$s.parte"; mv "$s.parte" "$s"
(cd "$salida" && sha256sum "${s##*/}" >"${s##*/}.sha256")
echo "$s ($(du -h "$s" | cut -f1)) y su .sha256"
