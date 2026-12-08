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
v=$(ls "$PAQ" 2>/dev/null | head -1)
escribir() { # el archivo se cambia entero de una vez: nunca queda a medias en la tarjeta
  printf '%s\n' "$@" >"$A.nuevo" && mv "$A.nuevo" "$A"
}
[ -n "$v" ] && [ -r "$PAQ/$v/instalar.sh" ] || { escribir "Tonatiuh: no se encontró el paquete en /opt/tonatiuh-paquete." \
  "Tonatiuh: the package was not found in /opt/tonatiuh-paquete."; exit 1; }
sinred() {
  escribir "Tonatiuh $v: conecta la Pi a internet (Wi-Fi o cable) para instalar el motor, una sola vez; se reintenta sola." \
    "Tonatiuh $v: connect the Pi to the internet (Wi-Fi or cable) to install the engine, just once; it retries by itself." "" "$@"
  exit 1
}
[ -n "$(ip -4 route show default 2>/dev/null)" ] || sinred "(sin ruta por defecto / no default route)"
# si un corte llegó después de que la instalación terminó (los contenedores ya escuchan), no se repite: solo falta la nota
if grep -q '"tipo": "fin", "valor": "completa"' "$SIS/opt/tonatiuh/instalacion.json" 2>/dev/null; then salida=
else
escribir "Tonatiuh $v: instalando… (unos minutos; esta nota cambia al terminar)" "Tonatiuh $v: installing… (a few minutes; this note changes when done)"
if ! salida=$(TONATIUH_SISTEMA="$SIS" sh "$PAQ/$v/instalar.sh" --si --instalar-motor --cortafuegos no 2>&1); then
  # no pudo bajar el motor: un espejo caído o la Pi sin salida a internet
  printf '%s\n' "$salida" | grep -qE 'espejo de tu distro falló|Temporary failure resolving|Could not resolve|Network is unreachable' &&
    sinred "$(printf '%s\n' "$salida" | tail -3)"
  escribir "Tonatiuh $v: la instalación falló; se vuelve a intentar sola. En la Pi: sudo journalctl -u tonatiuh-primer-arranque" \
    "Tonatiuh $v: the installation failed; it retries by itself." "" "$(printf '%s\n' "$salida" | tail -5)"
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
  "Abre / Open:            https://tonatiuh.local   (o / or https://${ip:-<IP de la Pi>})" \
  "Código de un uso / One-time code:   ${codigo:-(sudo tonatiuh estado)}" \
  "Huella del certificado / Certificate fingerprint (SHA-256):" "  ${huella:-(la muestra el asistente / shown by the wizard)}" "" \
  "El código sirve una sola vez y vence en 24 horas. / The code works once and expires in 24 hours."
systemctl disable tonatiuh-primer-arranque.service >/dev/null 2>&1 || true
rm -rf "$PAQ"
