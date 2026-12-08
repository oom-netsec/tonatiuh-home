#!/bin/bash
# revisar.sh sin root: un mount de mentira copia un árbol armado aquí. Verde con todo en orden; rojo si el guardián no llega a correr
# (lista negra ilegible: sale 2), si el paquete no es uno sellado por un ensayo, o si el de la imagen no es igual al sellado.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'chmod -R u+rwX "$tmp" 2>/dev/null; rm -rf "$tmp"' EXIT; fallos=0
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "revisar la imagen de SD (sin root)"
F=$tmp/falsos; mkdir -p "$F" "$tmp/casa/.cache/tonatiuh-producto/tmp"
falso() { printf '#!/bin/bash\n%s\n' "${2:-exit 0}" >"$F/$1"; chmod +x "$F/$1"; }
falso sudo 'exec "$@"'; falso umount; falso mountpoint 'exit 1'
falso losetup 'case "$*" in *--show*) echo /dev/loop7;; esac; exit 0'
falso mount 'for x; do t=$x; done; case "$*" in *p2*) cp -a "$ARBOL/raiz/." "$t";; *p1*) cp -a "$ARBOL/boot/." "$t";; esac'
arbol() { # $1: si es «otro», el paquete de la imagen no es el sellado
  rm -rf "$tmp/arbol" "$tmp/p"; local r=$tmp/arbol/raiz; mkdir -p "$r/opt/tonatiuh-paquete/9.9.9" "$r/etc/systemd/system/multi-user.target.wants" "$r/usr/local/lib/tonatiuh" "$r/boot/firmware" "$r/etc/ssh" "$tmp/arbol/boot"
  echo version=9.9.9 >"$r/opt/tonatiuh-paquete/9.9.9/version.txt"; echo capa >"$tmp/capa"; tar -C "$tmp" --owner=0 --group=0 -cf "$r/opt/tonatiuh-paquete/9.9.9/tonatiuh-imagenes-9.9.9.tar" capa
  mkdir -p "$tmp/p"; cp -a "$r/opt/tonatiuh-paquete/9.9.9" "$tmp/p/"; tar -C "$tmp/p" --owner=0 --group=0 -czf "$tmp/tonatiuh-9.9.9.tar.gz" 9.9.9
  [ "${1:-}" = otro ] && echo cambiado >"$r/opt/tonatiuh-paquete/9.9.9/version.txt.extra"
  cp "$R/release/imagen-sd/tonatiuh-primer-arranque.service" "$r/etc/systemd/system/"; ln -s /etc/systemd/system/tonatiuh-primer-arranque.service "$r/etc/systemd/system/multi-user.target.wants/"
  cp "$R/release/imagen-sd/primer-arranque.sh" "$r/usr/local/lib/tonatiuh/"; cp "$R/release/imagen-sd/tonatiuh-nota.service" "$R/release/imagen-sd/tonatiuh-nota.timer" "$r/etc/systemd/system/"
  echo "imagen" | xz >"$tmp/s/tonatiuh-9.9.9-raspberrypi-arm64.img.xz"; (cd "$tmp/s" && sha256sum tonatiuh-9.9.9-raspberrypi-arm64.img.xz >tonatiuh-9.9.9-raspberrypi-arm64.img.xz.sha256)
}
mkdir -p "$tmp/s" "$tmp/sellos"; echo "Ciudad_Falsa" >"$tmp/negra"
sellar() { printf 'CI, paquete y matriz 2026-01-01T00:00Z\npaquete %s tonatiuh-9.9.9.tar.gz\n' "$(sha256sum "$tmp/tonatiuh-9.9.9.tar.gz" | cut -d' ' -f1)" >"$tmp/sellos/ensayado-abc"; }
gl=${GITLEAKS:-$HOME/.cache/tonatiuh-producto/herramientas/gitleaks-8.30.1}
correr() { env HOME="$tmp/casa" GITLEAKS="$gl" PATH="$F:$PATH" ARBOL="$tmp/arbol" TONATIUH_PRUEBA=1 TONATIUH_SELLOS="$tmp/sellos" TONATIUH_LISTA_NEGRA="$1" \
  "$R/release/imagen-sd/revisar.sh" "$tmp/s/tonatiuh-9.9.9-raspberrypi-arm64.img.xz" "$tmp/tonatiuh-9.9.9.tar.gz" >"$tmp/salida" 2>&1; }
arbol; sellar
correr "$tmp/negra" && bien "todo en orden: verde" || mal "debía ser verde: $(grep ✗ "$tmp/salida")"
correr "$tmp/no-existe" && mal "con la lista negra ilegible debía salir rojo" || { grep -q 'guardián no corrió' "$tmp/salida" && bien "el guardián no corrió (sale 2): rojo" || mal "rojo por otra cosa: $(grep ✗ "$tmp/salida")"; }
rm "$tmp/sellos/ensayado-abc"; correr "$tmp/negra" && mal "con un paquete sin sellar debía salir rojo" || { grep -q 'no es uno sellado' "$tmp/salida" && bien "un paquete sin sellar: rojo" || mal "rojo por otra cosa: $(grep ✗ "$tmp/salida")"; }
arbol otro; sellar; correr "$tmp/negra" && mal "con otro paquete en la imagen debía salir rojo" || { grep -q 'no es igual al sellado' "$tmp/salida" && bien "el paquete de la imagen distinto del sellado: rojo" || mal "rojo por otra cosa: $(grep ✗ "$tmp/salida")"; }
arbol; sellar; correr "$tmp/negra"; ! grep -q 'trae algo de la laptop' "$tmp/salida" && bien "el árbol revisado no trae la ruta del montaje (con el \$HOME)" || mal "copió con la ruta del montaje: $(grep laptop "$tmp/salida" | head -1)"
echo; [ "$fallos" = 0 ] && echo "revisar: todo verde" || echo "revisar: $fallos rojos"; exit "$fallos"
