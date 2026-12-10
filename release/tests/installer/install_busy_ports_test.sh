#!/bin/bash
# 80 or 443 busy: the plan says so before touching anything, suggests others, and leaves nothing half done. With other free ports, it goes on.
source "$(dirname "$0")/common.sh"
echo "busy ports"
listen() { # port: someone listens on it (/proc/net/tcp format)
  printf '  0: 00000000:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1 0 100 0 0 10 0\n' "$1" >>"$SYS/proc/net/${2:-tcp}"
}
for tc in "443 tcp" "80 tcp" "443 tcp6"; do
  setup debian-13; with_docker; listen $tc; before=$(snapshot)
  if s=$(tonatiuh instalar --si 2>&1); then fail "port ${tc% *} ($tc) busy: should not install"
  else grep -q "el puerto ${tc% *}/tcp ya está ocupado: usa --http" <<<"$s" && ok "$tc busy: says so and offers another" || fail "$tc: $(grep puerto <<<"$s")"; fi
  grep -q 'No se tocó nada' <<<"$s" && [ "$(snapshot)" = "$before" ] && [ -z "$(mutations)" ] && ok "$tc: nothing half done" || fail "$tc: touched something"
done
# every published port, not just 80 and 443: a host mosquitto on 1883 is common
udp() { printf '  0: 00000000:%04X 00000000:0000 07 00000000:00000000 00:00000000 00000000     0        0 1 2 0\n' "$1" >>"$SYS/proc/net/udp"; }
for tc in "1883 tcp --mqtt-port" "8883 tcp --agents-mqtt-port" "8555 tcp --webrtc-port" "8555 udp --webrtc-port" "5514 udp --syslog-port"; do
  set -- $tc; setup debian-13; with_docker; if [ "$2" = udp ]; then udp "$1"; else listen "$1"; fi; before=$(snapshot)
  if s=$(tonatiuh instalar --si 2>&1); then fail "$1/$2 busy: should not install"
  else grep -q "el puerto $1/$2 ya está ocupado: usa $3" <<<"$s" && ok "$1/$2 busy: says so and offers $3" || fail "$1/$2: $(grep puerto <<<"$s")"; fi
  [ "$(snapshot)" = "$before" ] && [ -z "$(mutations)" ] && ok "$1/$2: nothing half done" || fail "$1/$2: touched something"
done
setup debian-13; with_docker; listen 1883
tonatiuh instalar --si --puerto-mqtt 11883 >/dev/null 2>&1 && grep -qx 'MQTT_PORT=11883' "$ROOT/tonatiuh.env" && ok "with --puerto-mqtt 11883 it installs and records it" || fail "--puerto-mqtt"
setup debian-13; with_docker; listen 443; listen 80
if tonatiuh instalar --si --puerto-https 8443 --puerto-http 8080 >"$tmp/s" 2>&1; then
  grep -q '^HTTPS_PORT=8443$' "$ROOT/tonatiuh.env" && grep -q '^HTTPS_COLON=:8443$' "$ROOT/tonatiuh.env" && ok "with 8443 and 8080 it installs" || fail "tonatiuh.env without the ports"
  grep -q 'https://192.0.2.10:8443' "$tmp/s" && ok "and gives the address with the port" || fail "address: $(tail -3 "$tmp/s")"
else fail "with other ports it should install"; cat "$tmp/s"; fi
# invalid or repeated ports: a clear error before touching anything
for tc in "--puerto-mqtt 0|entero entre 1 y 65535" "--puerto-mqtt 70000|entero entre 1 y 65535" "--puerto-https abc|entero entre 1 y 65535" \
  "--puerto-mqtt -5|entero entre 1 y 65535" "--puerto-https 1883|repetido" "--puerto-http 8443 --puerto-https 8443|repetido"; do
  setup debian-13; with_docker; before=$(snapshot)
  # shellcheck disable=SC2086
  if s=$(tonatiuh instalar --si ${tc%|*} 2>&1); then fail "${tc%|*}: should fail"
  else grep -q "${tc#*|}" <<<"$s" && [ "$(snapshot)" = "$before" ] && [ -z "$(mutations)" ] && ok "${tc%|*}: clear error and nothing touched" || fail "${tc%|*}: $(tail -2 <<<"$s" | tr '\n' ' ')"; fi
done
finish "busy ports"
