#!/bin/sh
# Primer arranque de la imagen de SD (corre una vez, como root, con tonatiuh-primer-arranque.service): instala Tonatiuh del paquete
# que viene en la imagen (sus imágenes se cargan del paquete); el motor lo baja de los repos de Raspberry Pi OS, así que hace falta
# internet esta vez (el Wi-Fi o el cable de Raspberry Pi Imager). Sin red, la nota lo pide y se reintenta. Deja en la partición de arranque
# lo que hace falta para entrar: la dirección, el código de un uso y la huella del certificado. Si algo falla, lo deja escrito ahí y
# sale mal: la unidad lo reintenta y, como el instalador retoma por su manifiesto, un corte a la mitad sigue donde se quedó.
# Al terminar se deshabilita y borra la copia del paquete (sus imágenes ya están en el motor).
# Para las pruebas: TONATIUH_SISTEMA antepone una carpeta a /boot, /opt y /etc.
set -u
SIS=${TONATIUH_SISTEMA:-}
PAQ=$SIS/opt/tonatiuh-paquete
A=$SIS/boot/firmware/tonatiuh-primer-arranque.txt
escribir() { # el archivo se cambia entero de una vez (nunca queda a medias en la tarjeta) y solo si su texto cambió: la FAT se cuida
  printf '%s\n' "$@" | cmp -s - "$A" 2>/dev/null && return 0
  printf '%s\n' "$@" >"$A.nuevo" && mv "$A.nuevo" "$A"
}
# --nota (tonatiuh-nota.timer, cada rato): cuando el asistente se termina, el núcleo borra el código; la nota pasa a «ya se usó», sin
# el código, y el temporizador se apaga. Mientras siga pendiente, no cambia nada.
if [ "${1:-}" = --nota ]; then
  [ -f "$A" ] && grep -q 'One-time code' "$A" || exit 0
  [ ! -e "$SIS/opt/tonatiuh/datos/primer-arranque.txt" ] || exit 0
  nueva=$(sed 's|^One-time code / Código de un uso:.*|One-time code / Código de un uso:   already used / ya se usó|; /works once/d' "$A")
  escribir "$nueva"
  systemctl disable --now tonatiuh-nota.timer >/dev/null 2>&1 || true
  exit 0
fi
v=$(ls "$PAQ" 2>/dev/null | head -1)
[ -n "$v" ] && [ -r "$PAQ/$v/instalar.sh" ] || { escribir "Tonatiuh: the package was not found in /opt/tonatiuh-paquete." \
  "Tonatiuh: no se encontró el paquete en /opt/tonatiuh-paquete."; exit 1; }
sinred() {
  escribir "Tonatiuh $v: connect the Pi to the internet (Wi-Fi or cable) to install the engine, just once; it retries by itself." \
    "Tonatiuh $v: conecta la Pi a internet (Wi-Fi o cable) para instalar el motor, una sola vez; se reintenta sola." "" "$@"
  exit 1
}
[ -n "$(ip -4 route show default 2>/dev/null; ip -6 route show default 2>/dev/null)" ] || sinred "(sin ruta por defecto / no default route)"   # IPv4 o IPv6
# si un corte llegó después de que la instalación terminó (los contenedores ya escuchan), no se repite: solo falta la nota
if grep -q '"tipo": "fin", "valor": "completa"' "$SIS/opt/tonatiuh/instalacion.json" 2>/dev/null; then salida=
else
escribir "Tonatiuh $v: installing… (a few minutes; this note changes when done)" "Tonatiuh $v: instalando… (unos minutos; esta nota cambia al terminar)"
if ! salida=$(TONATIUH_SISTEMA="$SIS" sh "$PAQ/$v/instalar.sh" --si --instalar-motor --cortafuegos no 2>&1); then
  # no pudo bajar el motor: un espejo caído o la Pi sin salida a internet
  printf '%s\n' "$salida" | grep -qE 'espejo de tu distro falló|mirror failed|Temporary failure resolving|Could not resolve|Network is unreachable' &&
    sinred "$(printf '%s\n' "$salida" | tail -3)"
  escribir "Tonatiuh $v: the installation failed; it retries by itself. On the Pi: sudo journalctl -u tonatiuh-primer-arranque" \
    "Tonatiuh $v: la instalación falló; se vuelve a intentar sola." "" "$(printf '%s\n' "$salida" | tail -5)"
  exit 1
fi
fi
# la IP de la Pi, de su ruta (la salida del instalador no está si se saltó)
ip=$(ip -4 route get 192.0.2.1 2>/dev/null | sed -n 's/.* src \([0-9.]*\).*/\1/p' | head -1)
# el código lo genera el núcleo en cuanto arranca: se espera hasta 5 minutos
i=0; while [ ! -s "$SIS/opt/tonatiuh/datos/primer-arranque.txt" ] && [ $i -lt 60 ]; do sleep 5; i=$((i + 1)); done
codigo=$(cat "$SIS/opt/tonatiuh/datos/primer-arranque.txt" 2>/dev/null)
# la huella, de la puerta en cuanto conteste (hasta 2 minutos)
huella='' i=0
while [ -z "$huella" ] && [ $i -lt 24 ]; do
  huella=$(curl -sk --max-time 20 --resolve tonatiuh.local:443:127.0.0.1 https://tonatiuh.local/api/v1/primer-arranque 2>/dev/null |
    sed -n 's/.*"huellaCA":"\([0-9a-f]*\)".*/\1/p')
  [ -n "$huella" ] || sleep 5; i=$((i + 1))
done
escribir "Tonatiuh $v" "" \
  "Open / Abre:            https://tonatiuh.local   (or / o https://${ip:-<the Pi IP / la IP de la Pi>})" \
  "One-time code / Código de un uso:   ${codigo:-(sudo tonatiuh estado)}" \
  "Certificate fingerprint / Huella del certificado (SHA-256):" "  ${huella:-(shown by the wizard / la muestra el asistente)}" "" \
  "The code works once and expires in 24 hours. / El código sirve una sola vez y vence en 24 horas."
systemctl disable tonatiuh-primer-arranque.service >/dev/null 2>&1 || true
systemctl enable --now tonatiuh-nota.timer >/dev/null 2>&1 || true   # para que la nota diga «ya se usó» cuando se termine el asistente
rm -rf "$PAQ"
