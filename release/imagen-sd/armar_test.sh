#!/bin/bash
# armar.sh sin root ni qemu, con órdenes de mentira: lo que protege al equipo. Solo baja la imagen base de downloads.raspberrypi.com,
# no usa una imagen base cuya SHA-256 no coincide con la fijada, y nunca toca un loop que no sea el de su imagen (ni para soltarlo:
# no es suyo), y limpia su carpeta al salir.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; fallos=0
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "armar la imagen de SD (sin root)"
F=$tmp/falsos; L=$tmp/log; H=$tmp/casa; mkdir -p "$F" "$H/.cache/tonatiuh-producto/vm" "$H/.cache/tonatiuh-producto/tmp"; : >"$L"
falso() { printf '#!/bin/bash\necho "%s $*" >>"%s"\n%s\n' "$1" "$L" "${2:-exit 0}" >"$F/$1"; chmod +x "$F/$1"; }
falso sudo 'exec "$@"'
for o in parted mount umount e2fsck resize2fs chroot dumpe2fs sfdisk tee install ln mkdir chown dd sync; do falso "$o"; done   # dd de mentira: el de verdad llenaría el disco
falso mountpoint 'exit 1'
# un loop que NO es el de la imagen: su archivo de respaldo es otro
falso losetup 'case "$*" in *--show*) echo /dev/loop7;; *BACK-FILE*) echo /otra/cosa.img;; esac; exit 0'
falso curl 'o=; while [ $# -gt 0 ]; do [ "$1" = -o ] && o=$2; shift; done; [ -n "$o" ] && echo "otra imagen" | xz >"$o"; exit 0'
paq=$tmp/tonatiuh-9.9.9.tar.gz; mkdir -p "$tmp/p/9.9.9"; echo version=9.9.9 >"$tmp/p/9.9.9/version.txt"; tar -C "$tmp/p" -czf "$paq" 9.9.9
base=$H/.cache/tonatiuh-producto/vm/raspios-trixie-arm64.xz; echo "imagen oficial" | xz >"$base"
mkdir -p "$tmp/salida"
correr() { env HOME="$H" PATH="$F:$PATH" TONATIUH_IMAGENES="$tmp/fijas" TONATIUH_SALIDA="$tmp/salida" "$R/release/imagen-sd/armar.sh" "$paq" >"$tmp/s" 2>&1; }

# 1. la imagen base solo de downloads.raspberrypi.com
echo "$(sha256sum "$base" | cut -d' ' -f1) raspios-trixie-arm64 https://espejo.invalid/raspios.img.xz" >"$tmp/fijas"
correr && mal "con otra URL debía no seguir" || { grep -q 'solo se baja de downloads.raspberrypi.com' "$tmp/s" && bien "solo baja de downloads.raspberrypi.com" || mal "otra URL: $(tail -1 "$tmp/s")"; }
# 2. una base que no coincide con su suma fijada: se baja otra vez y, si tampoco coincide, no se usa
echo "0000000000000000000000000000000000000000000000000000000000000000 raspios-trixie-arm64 https://downloads.raspberrypi.com/x.img.xz" >"$tmp/fijas"
: >"$L"; correr && mal "con la suma equivocada debía no seguir" || { grep -q 'no coincide con su SHA-256 fijado' "$tmp/s" && ! grep -q '^losetup' "$L" && bien "no usa una base que no coincide con su suma (ni toca un loop)" || mal "suma: $(tail -1 "$tmp/s")"; }
# 3. el loop que devuelve losetup no es el de la imagen: no se toca nada, y al salir se suelta
echo "$(sha256sum "$base" | cut -d' ' -f1) raspios-trixie-arm64 https://downloads.raspberrypi.com/x.img.xz" >"$tmp/fijas"
: >"$L"; correr && mal "con un loop ajeno debía no seguir" || { grep -q 'no es el de la imagen' "$tmp/s" && bien "con un loop ajeno se detiene" || mal "loop: $(tail -1 "$tmp/s")"; }
! grep -qE '^(parted|mount|e2fsck|resize2fs|chroot|sfdisk) ' "$L" && bien "y no toca ese dispositivo (ni parted, ni mount, ni fsck)" || mal "tocó: $(grep -E '^(parted|mount|e2fsck|resize2fs|chroot|sfdisk) ' "$L" | head -2)"
! grep -q '^losetup -d /dev/loop7' "$L" && bien "ni lo suelta al salir: un loop ajeno no es nuestro" || mal "soltó un loop ajeno"
[ -z "$(ls "$H/.cache/tonatiuh-producto/tmp")" ] && bien "y borra su carpeta de trabajo" || mal "dejó: $(ls "$H/.cache/tonatiuh-producto/tmp")"
# 4. con el loop de la imagen: sin chroot ni qemu (el motor lo instala el primer arranque), y copia el paquete y la unidad habilitada
falso losetup 'case "$*" in *--show*) echo /dev/loop7;; *BACK-FILE*) ls -1 "$HOME"/.cache/tonatiuh-producto/tmp/imagen-sd.*/imagen.img 2>/dev/null | head -1;; esac; exit 0'
falso dumpe2fs 'printf "Block count: 1000\nBlock size: 4096\n"'; falso resize2fs '[ "${1:-}" = -P ] && echo "Estimated minimum size of the filesystem: 500"; exit 0'
falso sfdisk 'case "$*" in *-d*) echo "/dev/loop7p2 : start=     1064960, size= 5013504, type=83";; esac; exit 0'
falso tar 'case "$*" in *-xzOf*) exec /usr/bin/tar "$@";; esac; exit 0'
: >"$L"; env HOME="$H" PATH="$F:$PATH" TONATIUH_IMAGENES="$tmp/fijas" TONATIUH_SALIDA="$tmp/salida" "$R/release/imagen-sd/armar.sh" "$paq" >"$tmp/s" 2>&1 || mal "armar falló: $(tail -2 "$tmp/s")"
! grep -qE '^(chroot|qemu)' "$L" && bien "sin chroot ni qemu" || mal "usó chroot: $(grep -E '^chroot' "$L" | head -1)"
grep -q '^tar -xzf .*opt/tonatiuh-paquete' "$L" && bien "copia el paquete en /opt/tonatiuh-paquete" || mal "sin el paquete: $(grep '^tar' "$L")"
grep -q '^ln -sf /etc/systemd/system/tonatiuh-primer-arranque.service .*multi-user.target.wants/' "$L" && bien "y habilita la unidad con un enlace (sin systemctl)" || mal "sin el enlace de la unidad"
grep -q '^umount ' "$L" && grep -q '^losetup -d /dev/loop7' "$L" && bien "desmonta y suelta su loop al terminar" || mal "no desmontó o no soltó su loop"

(cd "$tmp/salida" && sha256sum -c tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256 >/dev/null 2>&1) && bien "deja la imagen .img.xz con su .sha256" || mal "sin la imagen o su .sha256"

echo; [ "$fallos" = 0 ] && echo "armar: todo verde" || echo "armar: $fallos rojos"; exit "$fallos"
