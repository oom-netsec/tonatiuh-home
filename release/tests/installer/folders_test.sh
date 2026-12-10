#!/bin/bash
# Lo que Backend 0.1 necesita en el disco: carpetas con su dueño y grupo, los archivos de agentes para que mosquitto arranque,
# y «tonatiuh crear-admin» con el núcleo detenido.
source "$(dirname "$0")/common.sh"
echo "carpetas y crear-admin"
preparar debian-13; con_docker
tonatiuh instalar --si --cortafuegos no >"$tmp/s" 2>&1 || { mal "instalar falló"; cat "$tmp/s"; }
while read -r ruta dueno modo; do
  [ -d "$RAIZ/$ruta" ] || { mal "falta $ruta"; continue; }
  grep -qx "chown $dueno $RAIZ/$ruta" "$LOG" && [ "$(stat -c %a "$RAIZ/$ruta")" = "$modo" ] && bien "$ruta: $dueno $modo" ||
    mal "$ruta: $(grep " $RAIZ/$ruta\$" "$LOG" | grep chown) $(stat -c %a "$RAIZ/$ruta"), se esperaba $dueno $modo"
done <<'C'
pin 2003:2003 700
mqtt 2001:2006 2750
agentes 2001:2006 2770
ajustes 2001:2002 2750
copias 2001:2001 700
wsd 2007:2107 2770
C
for f in agentes.passwd agentes.acl; do
  [ -f "$RAIZ/agentes/$f" ] && [ "$(stat -c %a "$RAIZ/agentes/$f")" = 640 ] && grep -qxE "chown 2001:2006 $RAIZ/agentes/$f\\.[A-Za-z0-9]{6}" "$LOG" &&
    bien "agentes/$f vacío, 0640, para que mosquitto arranque" || mal "agentes/$f"
done
grep -q '"anunciar": "tonatiuh.local"' "$RAIZ/config/descubridor.json" && bien "sin avahi, el descubridor anuncia tonatiuh.local" || mal "descubridor.json: $(cat "$RAIZ/config/descubridor.json")"
: >"$LOG"; tonatiuh crear-admin jefe >/dev/null 2>&1 || mal "crear-admin falló"
grep 'compose' "$LOG" | grep -v 'compose version' | grep -n . | sed 's/--env-file [^ ]* -f [^ ]* //' >"$tmp/orden"
grep -q '1:.*compose stop nucleo' "$tmp/orden" && grep -q '2:.*compose run --rm --no-deps nucleo -create-admin jefe' "$tmp/orden" &&
  grep -q '3:.*compose start nucleo' "$tmp/orden" && bien "crear-admin: detiene el núcleo, crea y lo vuelve a arrancar" || mal "crear-admin: $(cat "$tmp/orden")"
if tonatiuh crear-admin >/dev/null 2>&1; then mal "crear-admin sin usuario debía fallar"; else bien "crear-admin pide el usuario"; fi
preparar debian-13; con_docker; mkdir -p "$SIS/etc/avahi/services"
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "instalar con avahi falló"
grep -q '"anunciar": ""' "$RAIZ/config/descubridor.json" && bien "con avahi, el descubridor no anuncia" || mal "con avahi: $(cat "$RAIZ/config/descubridor.json")"
! grep -q '^chcon' "$LOG" && bien "sin SELinux, no se etiqueta nada" || mal "chcon sin SELinux"
grep -qx 'SELINUX_TMPFS=' "$RAIZ/tonatiuh.env" && bien "sin SELinux, los tmpfs sin etiqueta" || mal "tonatiuh.env: $(grep SELINUX "$RAIZ/tonatiuh.env")"
preparar fedora-45; echo 5.4.0 >"$ESTADO/podman"; mkdir -p "$SIS/sys/fs/selinux"; echo 1 >"$SIS/sys/fs/selinux/enforce"
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "instalar con SELinux falló"
grep -qx 'SELINUX_TMPFS=,context=system_u:object_r:container_file_t:s0' "$RAIZ/tonatiuh.env" && bien "con SELinux, los tmpfs de los sockets con la etiqueta de contenedor" || mal "con SELinux: $(grep SELINUX "$RAIZ/tonatiuh.env")"
grep -qx "chcon -R -t container_file_t $RAIZ" "$LOG" && bien "con SELinux, la raíz entera con la etiqueta de contenedor (Podman no aplica la «z» del compose)" || mal "sin chcon: $(grep chcon "$LOG")"
preparar alpine-3.23; rm -rf "$SIS/run/systemd"; con_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || mal "alpine: instalar falló"
grep -q 'need net docker' "$SIS/etc/init.d/tonatiuh" && bien "OpenRC: need docker (lo arranca aunque no esté en el runlevel)" || mal "OpenRC: $(grep depend "$SIS/etc/init.d/tonatiuh")"
fin "carpetas y crear-admin"
