#!/bin/bash
# --plan y decir «no» no tocan nada: ni archivos del sistema ni órdenes que cambien algo.
source "$(dirname "$0")/common.sh"
echo "plan sin tocar"
for d in debian-13 fedora-45 alpine-3.23; do
  preparar "$d"; con_docker; echo firewalld >"$ESTADO/cortafuegos"; mkdir -p "$SIS/etc/avahi/services"
  antes=$(foto)
  tonatiuh instalar --plan >/dev/null 2>&1 || mal "$d: --plan falló"
  [ "$(foto)" = "$antes" ] && bien "$d: --plan no cambia archivos" || mal "$d: --plan cambió archivos"
  [ -z "$(mutantes)" ] && bien "$d: --plan no ordena cambios" || mal "$d: --plan ordenó: $(mutantes)"
  echo n >"$TONATIUH_TTY"
  if tonatiuh instalar >/dev/null 2>&1; then mal "$d: con «no» debía salir con error"; fi
  [ "$(foto)" = "$antes" ] && [ -z "$(mutantes)" ] && bien "$d: con «no» tampoco" || mal "$d: con «no» tocó algo"
done
fin "plan sin tocar"
