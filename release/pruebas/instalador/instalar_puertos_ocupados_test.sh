#!/bin/bash
# 80 o 443 ocupados: el plan lo dice antes de tocar nada, sugiere otros, y no deja nada a medias. Con otros puertos libres, sigue.
source "$(dirname "$0")/comun.sh"
echo "puertos ocupados"
escucha() { # puerto: alguien escucha en él (formato de /proc/net/tcp)
  printf '  0: 00000000:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' "$1" >>"$SIS/proc/net/${2:-tcp}"
}
for caso in "443 tcp" "80 tcp" "443 tcp6"; do
  preparar debian-13; con_docker; escucha $caso; antes=$(foto)
  if s=$(tonatiuh instalar --si 2>&1); then mal "puerto ${caso% *} ($caso) ocupado: debía no instalar"
  else grep -q "el puerto ${caso% *}/tcp ya está ocupado: usa --puerto-http" <<<"$s" && bien "$caso ocupado: lo dice y ofrece otro" || mal "$caso: $(grep puerto <<<"$s")"; fi
  grep -q 'No se tocó nada' <<<"$s" && [ "$(foto)" = "$antes" ] && [ -z "$(mutantes)" ] && bien "$caso: nada a medias" || mal "$caso: tocó algo"
done
# todos los publicados, no solo 80 y 443: un mosquitto del host en 1883 es común
udp() { printf '  0: 00000000:%04X 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 1 2 0\n' "$1" >>"$SIS/proc/net/udp"; }
for caso in "1883 tcp --puerto-mqtt" "8883 tcp --puerto-mqtt-agentes" "8555 tcp --puerto-webrtc" "8555 udp --puerto-webrtc" "5514 udp --puerto-syslog"; do
  set -- $caso; preparar debian-13; con_docker; if [ "$2" = udp ]; then udp "$1"; else escucha "$1"; fi; antes=$(foto)
  if s=$(tonatiuh instalar --si 2>&1); then mal "$1/$2 ocupado: debía no instalar"
  else grep -q "el puerto $1/$2 ya está ocupado: usa $3" <<<"$s" && bien "$1/$2 ocupado: lo dice y ofrece $3" || mal "$1/$2: $(grep puerto <<<"$s")"; fi
  [ "$(foto)" = "$antes" ] && [ -z "$(mutantes)" ] && bien "$1/$2: nada a medias" || mal "$1/$2: tocó algo"
done
preparar debian-13; con_docker; escucha 1883
tonatiuh instalar --si --puerto-mqtt 11883 >/dev/null 2>&1 && grep -qx 'PUERTO_MQTT=11883' "$RAIZ/tonatiuh.env" && bien "con --puerto-mqtt 11883 instala y lo anota" || mal "--puerto-mqtt"
preparar debian-13; con_docker; escucha 443; escucha 80
if tonatiuh instalar --si --puerto-https 8443 --puerto-http 8080 >"$tmp/s" 2>&1; then
  grep -q '^PUERTO_HTTPS=8443$' "$RAIZ/tonatiuh.env" && grep -q '^DOS_PUNTOS_HTTPS=:8443$' "$RAIZ/tonatiuh.env" && bien "con 8443 y 8080 instala" || mal "tonatiuh.env sin los puertos"
  grep -q 'https://192.0.2.10:8443' "$tmp/s" && bien "y da la dirección con el puerto" || mal "dirección: $(tail -3 "$tmp/s")"
else mal "con otros puertos debía instalar"; cat "$tmp/s"; fi
# puertos inválidos o repetidos: error claro antes de tocar nada
for caso in "--puerto-mqtt 0|entero entre 1 y 65535" "--puerto-mqtt 70000|entero entre 1 y 65535" "--puerto-https abc|entero entre 1 y 65535" \
  "--puerto-mqtt -5|entero entre 1 y 65535" "--puerto-https 1883|repetido" "--puerto-http 8443 --puerto-https 8443|repetido"; do
  preparar debian-13; con_docker; antes=$(foto)
  # shellcheck disable=SC2086
  if s=$(tonatiuh instalar --si ${caso%|*} 2>&1); then mal "${caso%|*}: debía dar error"
  else grep -q "${caso#*|}" <<<"$s" && [ "$(foto)" = "$antes" ] && [ -z "$(mutantes)" ] && bien "${caso%|*}: error claro y nada tocado" || mal "${caso%|*}: $(tail -2 <<<"$s" | tr '\n' ' ')"; fi
done
fin "puertos ocupados"
