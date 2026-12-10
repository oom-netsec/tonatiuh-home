#!/bin/sh
# Arranca mosquitto y lo vigila: cuando el núcleo cambia agentes.json (con el passwd y la ACL) o renueva el certificado de 8883,
# lo recarga con SIGHUP y acusa el «cambiado» de agentes.json en aplicado.json (lo lee el núcleo). Si mosquitto muere, se va.
AGENTES=${AGENTES:-/agentes} MQTT=${MQTT:-/mqtt} CADA=${CADA:-5}
${MOSQUITTO:-/usr/sbin/mosquitto -c /etc/tonatiuh/mosquitto.conf} &
m=$!
trap 'kill -TERM $m 2>/dev/null' TERM INT
visto=
while kill -0 "$m" 2>/dev/null; do
  ahora=$(cat "$AGENTES/agentes.json" "$MQTT/servidor.crt" 2>/dev/null | cksum)
  if [ "$ahora" != "$visto" ]; then
    [ -z "$visto" ] || kill -HUP "$m"   # lo de al arrancar ya lo leyó
    c=$(sed -n 's/.*"cambiado": *"\([^"]*\)".*/\1/p' "$AGENTES/agentes.json" 2>/dev/null)
    if [ -n "$c" ]; then
      printf '{"cambiado":"%s","aplicado":"%s"}\n' "$c" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$AGENTES/.aplicado.nuevo" &&
        mv "$AGENTES/.aplicado.nuevo" "$AGENTES/aplicado.json"
    fi
    visto=$ahora
  fi
  sleep "$CADA"
done
wait "$m"
