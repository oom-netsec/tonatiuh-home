#!/bin/bash
# Arma la imagen de SD para Raspberry Pi: tonatiuh-<versión>-raspberrypi-arm64.img.xz (y su .sha256) en release/salida/, a partir de
# la imagen oficial de Raspberry Pi OS Lite Trixie arm64 (su SHA-256 fijado en release/matriz/imagenes.sha256) y del paquete normal de
# la versión. En un chroot arm64 (qemu-user-static) instala el motor de su repo, igual que el instalador; copia el paquete y la unidad
# de primer arranque; rellena con ceros, encoge y comprime. Nada de la casa entra: solo la imagen oficial, sus paquetes y el nuestro.
# Uso: armar.sh <tonatiuh-<versión>.tar.gz>   (con sudo sin contraseña: loop, montar y chroot). La imagen base se baja, si falta,
# solo de downloads.raspberrypi.com, a ~/.cache/tonatiuh-producto/vm.
# Seguridad: el único dispositivo que se toca es el loop de ESTA imagen (se comprueba antes); se desmonta y se suelta siempre (trap).
set -euo pipefail
aqui=$(cd "$(dirname "$0")" && pwd); raiz=$(cd "$aqui/../.." && pwd)
paquete=$(readlink -f "${1:?uso: armar.sh <tonatiuh-<versión>.tar.gz>}")
v=$(tar -xzOf "$paquete" --wildcards '*/version.txt' | sed -n 's/^version=//p'); [ -n "$v" ] || { echo "el paquete no dice su versión" >&2; exit 1; }
cache=$HOME/.cache/tonatiuh-producto; base=$cache/vm/raspios-trixie-arm64.xz
read -r suma _ url < <(grep ' raspios-trixie-arm64 ' "${TONATIUH_IMAGENES:-$raiz/release/matriz/imagenes.sha256}")   # otra, solo en las pruebas
case $url in https://downloads.raspberrypi.com/*) ;; *) echo "la imagen base solo se baja de downloads.raspberrypi.com: $url" >&2; exit 1 ;; esac
command -v qemu-aarch64-static >/dev/null || [ -e /proc/sys/fs/binfmt_misc/qemu-aarch64 ] || { echo "falta qemu-user-static (Fedora: qemu-user-static-aarch64) para el chroot arm64" >&2; exit 1; }

if [ ! -f "$base" ] || [ "$(sha256sum "$base" | cut -d' ' -f1)" != "$suma" ]; then
  curl -fSL --retry 3 --proto '=https' --max-time 3600 -o "$base.parte" "$url"
  [ "$(sha256sum "$base.parte" | cut -d' ' -f1)" = "$suma" ] || { rm -f "$base.parte"; echo "la imagen base no coincide con su SHA-256 fijado" >&2; exit 1; }
  mv "$base.parte" "$base"
fi

T=$(mktemp -d "$cache/tmp/imagen-sd.XXXXXX"); img=$T/imagen.img; M=$T/raiz; mkdir -p "$M"; loop=
limpiar() { # al revés de como se montó; nunca deja montajes ni el loop
  set +e
  for m in "$M/boot/firmware" "$M/dev/pts" "$M/dev" "$M/proc" "$M/sys" "$M"; do mountpoint -q "$m" && sudo umount -l "$m"; done
  [ -n "$loop" ] && sudo losetup -d "$loop" 2>/dev/null
  rm -rf "$T"
}
trap limpiar EXIT
xz -dc "$base" >"$img"
truncate -s +1536M "$img"   # espacio para el motor y el paquete; al primer arranque, Raspberry Pi OS agranda la partición a la tarjeta
conectar() { # el loop se da por nuestro (y el trap lo suelta) solo si su archivo es esta imagen
  local l; l=$(sudo losetup -fP --show "$img")
  [[ $l =~ ^/dev/loop[0-9]+$ ]] && [ "$(sudo losetup -nO BACK-FILE "$l" | sed 's/ (deleted)$//')" = "$(readlink -f "$img")" ] ||
    { echo "el loop $l no es el de la imagen: no se toca nada" >&2; exit 1; }
  loop=$l
}
conectar
sudo parted -s "$loop" resizepart 2 100%
fsck() { sudo e2fsck -fy "${loop}p2" >/dev/null || [ $? -le 1 ]; }   # 1 = corrigió algo: está bien
fsck; sudo resize2fs "${loop}p2" >/dev/null
sudo mount "${loop}p2" "$M"; sudo mount "${loop}p1" "$M/boot/firmware"
for d in dev dev/pts proc sys; do sudo mount --bind "/$d" "$M/$d"; done

# el motor, del repo de la imagen, como lo pide el instalador (sin recomendados); sin arrancar servicios dentro del chroot
dentro() { sudo chroot "$M" /usr/bin/env -i PATH=/usr/sbin:/usr/bin:/sbin:/bin DEBIAN_FRONTEND=noninteractive LANG=C.UTF-8 "$@"; }
printf '#!/bin/sh\nexit 101\n' | sudo tee "$M/usr/sbin/policy-rc.d" >/dev/null; sudo chmod 755 "$M/usr/sbin/policy-rc.d"
sudo cp --remove-destination /etc/resolv.conf "$M/etc/resolv.conf.tonatiuh"; sudo mv "$M/etc/resolv.conf" "$M/etc/resolv.conf.original" 2>/dev/null || true
sudo cp "$M/etc/resolv.conf.tonatiuh" "$M/etc/resolv.conf"
i=1; until dentro apt-get update; do [ $i -lt 3 ] || exit 1; i=$((i + 1)); sleep 10; done   # un espejo a medio sincronizar
dentro apt-get install -y --no-install-recommends docker.io docker-cli docker-compose iptables
dentro apt-get clean
dentro docker --version >/dev/null   # el CLI está (Debian 13 lo trae aparte)
sudo rm -f "$M/usr/sbin/policy-rc.d" "$M/etc/resolv.conf" "$M/etc/resolv.conf.tonatiuh"
sudo mv "$M/etc/resolv.conf.original" "$M/etc/resolv.conf" 2>/dev/null || true
sudo rm -rf "$M"/var/lib/apt/lists/* "$M"/var/cache/apt/*.bin

# el paquete y el primer arranque
sudo mkdir -p "$M/opt/tonatiuh-paquete" "$M/usr/local/lib/tonatiuh"
sudo tar -xzf "$paquete" -C "$M/opt/tonatiuh-paquete" --no-same-owner
sudo install -m 755 "$aqui/primer-arranque.sh" "$M/usr/local/lib/tonatiuh/primer-arranque.sh"
sudo install -m 644 "$aqui/tonatiuh-primer-arranque.service" "$M/etc/systemd/system/tonatiuh-primer-arranque.service"
sudo ln -sf /etc/systemd/system/tonatiuh-primer-arranque.service "$M/etc/systemd/system/multi-user.target.wants/tonatiuh-primer-arranque.service"
sudo chown -R root:root "$M/opt/tonatiuh-paquete"

# ceros en lo libre (comprime mejor), desmontar, encoger el sistema de archivos y la partición, recortar la imagen
sudo dd if=/dev/zero of="$M/cero" bs=4M status=none 2>/dev/null || true; sudo rm -f "$M/cero"; sync
for m in "$M/boot/firmware" "$M/dev/pts" "$M/dev" "$M/proc" "$M/sys" "$M"; do sudo umount "$m"; done
fsck
# no al mínimo: el primer arranque carga las imágenes del paquete y no se sabe si el sistema agranda la partición antes; 2 GiB libres
# (en ceros, casi no pesan comprimidos)
tam=$(sudo dumpe2fs -h "${loop}p2" 2>/dev/null | sed -n 's/^Block size: *//p')
minimo=$(sudo resize2fs -P "${loop}p2" 2>/dev/null | awk -F': *' '/minimum size/ { print $2 }')
bloques=$(( minimo + 2 * 1024 * 1024 * 1024 / tam ))
actual=$(sudo dumpe2fs -h "${loop}p2" 2>/dev/null | sed -n 's/^Block count: *//p'); [ "$bloques" -lt "$actual" ] || bloques=$actual
sudo resize2fs "${loop}p2" "$bloques" >/dev/null
inicio=$(sudo sfdisk -d "$loop" | sed -n "s|^${loop}p2 : start= *\([0-9]*\).*|\1|p")
sectores=$(( (bloques * tam + 16 * 1024 * 1024) / 512 ))   # el sistema de archivos más 16 MiB de holgura
echo "$inicio,$sectores" | sudo sfdisk -q --no-reread -N 2 "$loop" >/dev/null
sudo losetup -d "$loop"; loop=
truncate -s $(( (inicio + sectores + 2048) * 512 )) "$img"

mkdir -p "$raiz/release/salida"; s=$raiz/release/salida/tonatiuh-$v-raspberrypi-arm64.img.xz
xz -T0 -6 -c "$img" >"$s.parte"; mv "$s.parte" "$s"
(cd "$raiz/release/salida" && sha256sum "${s##*/}" >"${s##*/}.sha256")
echo "$s ($(du -h "$s" | cut -f1)) y su .sha256"
