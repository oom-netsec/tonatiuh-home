#!/bin/bash
# La unidad de primer arranque de la imagen de SD, contra un sistema de mentira (TONATIUH_SISTEMA): instala del paquete local sin
# internet, deja el código y la huella en la partición de arranque, retoma si se corta y se deshabilita al terminar.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; fallos=0
bien() { echo "  ✓ $1"; }; mal() { echo "  ✗ $1"; fallos=$((fallos + 1)); }
echo "primer arranque de la imagen"
preparar() { # $1: cuántas veces falla instalar antes de salir bien
  rm -rf "$tmp/c"; S=$tmp/c/sis F=$tmp/c/falsos E=$tmp/c/estado; mkdir -p "$S/boot/firmware" "$S/opt/tonatiuh-paquete/9.9.9" "$S/etc/systemd/system" "$F" "$E"
  echo "${1:-0}" >"$E/fallas"; : >"$E/log"
  printf 'version=9.9.9\n' >"$S/opt/tonatiuh-paquete/9.9.9/version.txt"
  # instalar.sh de mentira: falla las primeras veces (un corte); luego escribe lo que deja el instalador y el código del núcleo
  cat >"$S/opt/tonatiuh-paquete/9.9.9/instalar.sh" <<'I'
echo "instalar $*" >>"$E/log"
n=$(cat "$E/fallas"); if [ "$n" -gt 0 ]; then echo $((n - 1)) >"$E/fallas"; echo "tonatiuh: el motor no contesta" >&2; exit 1; fi
mkdir -p "$TONATIUH_SISTEMA/opt/tonatiuh/datos"; echo QWERTY23 >"$TONATIUH_SISTEMA/opt/tonatiuh/datos/primer-arranque.txt"
echo "Listo: https://192.0.2.10 (o https://tonatiuh.local)"
I
  printf '#!/bin/sh\necho "systemctl $*" >>"$E/log"\n' >"$F/systemctl"
  printf '#!/bin/sh\necho "curl $*" >>"$E/log"\necho %s\n' "'{\"huellaCA\":\"0123abcd\",\"pendiente\":true}'" >"$F/curl"
  printf '#!/bin/sh\nexit 0\n' >"$F/sleep"
  # ip de mentira: con red, una ruta por defecto (salvo que $E/sinred exista)
  printf '#!/bin/sh\n[ -e "$E/sinred" ] && exit 0\ncase "$*" in *"route get"*) echo "192.0.2.1 dev eth0 src 192.0.2.10 uid 0";; *) echo "default via 192.0.2.1 dev eth0";; esac\n' >"$F/ip"
  chmod +x "$F"/*
}
correr() { env PATH="$F:$PATH" E="$E" TONATIUH_SISTEMA="$S" sh "$R/release/imagen-sd/primer-arranque.sh" >"$tmp/s" 2>&1; }
a() { cat "$S/boot/firmware/tonatiuh-primer-arranque.txt" 2>/dev/null; }

preparar 0
correr && bien "sale bien" || mal "salió mal: $(tail -2 "$tmp/s")"
grep -q '^instalar --si --instalar-motor --cortafuegos no$' "$E/log" && bien "instala del paquete local, con el motor, sin preguntar" || mal "instalar: $(grep instalar "$E/log")"
a | grep -q 'QWERTY23' && a | grep -q '0123abcd' && a | grep -q 'https://tonatiuh.local' && bien "código, huella y dirección en /boot/firmware" || mal "archivo: $(a)"
a | grep -q '192.0.2.10' && bien "y la IP, por si tonatiuh.local no resuelve" || mal "sin la IP: $(a)"
grep -q 'systemctl disable tonatiuh-primer-arranque.service' "$E/log" && bien "se deshabilita al terminar" || mal "no se deshabilitó"
[ ! -e "$S/opt/tonatiuh-paquete" ] && bien "borra la copia del paquete (sus imágenes ya están en el motor)" || mal "dejó el paquete"

# un corte: la primera vez falla, deja escrito por qué y no se deshabilita; la siguiente retoma y termina
preparar 1
correr && mal "con instalar fallando debía salir mal" || bien "si instalar falla, sale mal (la unidad lo reintenta)"
a | grep -q 'el motor no contesta' && bien "y deja escrito el error en /boot/firmware" || mal "sin el error: $(a)"
! grep -q 'systemctl disable' "$E/log" && [ -d "$S/opt/tonatiuh-paquete" ] && bien "sin deshabilitarse ni borrar el paquete" || mal "se deshabilitó o borró tras fallar"
correr && a | grep -q 'QWERTY23' && grep -q 'systemctl disable' "$E/log" && bien "la siguiente vez retoma y termina" || mal "no retomó: $(a)"

# sin red (ni cable ni Wi-Fi): la nota lo dice, no se intenta instalar y la unidad reintenta; con red, sigue
preparar 0; touch "$E/sinred"
correr && mal "sin red debía salir mal" || bien "sin red sale mal (la unidad lo reintenta)"
a | grep -q 'conecta la Pi a internet' && a | grep -qi 'connect the Pi to the internet' && bien "y la nota pide conectarla a internet (es y en)" || mal "nota sin red: $(a)"
! grep -q '^instalar' "$E/log" && bien "sin intentar instalar" || mal "intentó instalar sin red"
rm "$E/sinred"; correr && a | grep -q 'QWERTY23' && bien "con red, la siguiente vez termina" || mal "con red no terminó: $(a)"
# el motor no se pudo bajar (un espejo caído o sin salida a internet): la nota también pide internet
preparar 0
printf '#!/bin/sh\necho "instalar $*" >>"$E/log"\necho "tonatiuh: el espejo de tu distro falló (apt-get, 3 intentos); vuelve a intentar en unos minutos." >&2; exit 1\n' >"$S/opt/tonatiuh-paquete/9.9.9/instalar.sh"
correr; a | grep -q 'conecta la Pi a internet' && bien "si no pudo bajar el motor, también pide internet" || mal "sin internet para el motor: $(a)"

# la unidad: de una sola vez, después de la red, reintenta si falla y nunca sin el paquete
u=$R/release/imagen-sd/tonatiuh-primer-arranque.service
grep -q '^After=.*network-online.target' "$u" && grep -q '^Wants=network-online.target' "$u" && bien "unidad: después de la red" || mal "unidad sin network-online"
grep -q '^ConditionPathExists=/opt/tonatiuh-paquete' "$u" && bien "unidad: solo si está el paquete" || mal "unidad sin ConditionPathExists"
grep -q '^Restart=on-failure' "$u" && grep -q '^StartLimitIntervalSec=0' "$u" && bien "unidad: reintenta si falla" || mal "unidad sin reintentos"
grep -q '^WantedBy=multi-user.target' "$u" && bien "unidad: arranca con el sistema" || mal "unidad sin WantedBy"
echo; [ "$fallos" = 0 ] && echo "primer arranque: todo verde" || echo "primer arranque: $fallos rojos"; exit "$fallos"
