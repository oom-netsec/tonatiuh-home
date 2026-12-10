# shellcheck shell=bash disable=SC2154  # from, v, proxy_env and the rest come from cell.sh, which sources this
# The update cell (sourced by cell.sh when FROM is set; design §A.4): FROM's version (0.3.x) is installed and given data (the
# account, a device and its agent v1, which publishes), then updated to this package with the 0.3 command, «tonatiuh actualizar»,
# which hands over to the new CLI. Green only if the account, the device and the agent's credential survive, the host has its 0.4
# names, a copy of the 0.3 tree was kept, and the agent v1 (Spanish topic and fields) still gets through to the 0.4 core.
# Three steps; cell.sh goes on with «En tu red», the reboot and the uninstall.
fv=$(tar -xzOf "$from" --wildcards '*/version.txt' | sed -n 's/^version=//p')
[[ $fv =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "FROM: $fv is not a valid version"
scp -q -i "$T/llave" -P "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$from" root@127.0.0.1:/root/ || fail "the $fv package was not copied"
"${S[@]}" "cd /root && tar xzf ${from##*/}" || fail "the $fv package was not unpacked"
"${S[@]}" "cd /root && env $proxy_env sh $fv/instalar.sh --si --instalar-motor --cortafuegos si" >>"$T/instalar.log" 2>&1 ||
  fail "installing $fv failed: $(tail -3 "$T/instalar.log" | tr '\n' ' ')"
healthy_03() { [ "$(web -o /dev/null -w '%{http_code}' "https://tonatiuh.local:$PWEB/")" = 200 ] && api /viva -o /dev/null -f; }
wait_for 300 healthy_03 || fail "$fv: the home page or /viva do not answer"

# the data: the account (Spanish API of 0.3), a device and its agent
code=$("${S[@]}" 'tonatiuh estado' | sed -n 's/.*\(primer arranque\|first start\): \([A-Za-z0-9]\{8\}\).*/\2/p')
[ -n "$code" ] || fail "$fv: tonatiuh estado gave no one-time code"
token=$(api /primer-arranque/reclamar -d "{\"codigo\":\"$code\"}" | jq -r .ficha)
password=$(head -c 18 /dev/urandom | base64 | tr -d '/+=') pin=$(shuf -i 100000-999999 -n 1)
r=$(api /primer-arranque/terminar -o /dev/null -w '%{http_code}' -d "{\"ficha\":\"$token\",\"idioma\":\"es\",\"admin\":{\"usuario\":\"jefe\",\"contrasena\":\"$password\"},\"pin\":\"$pin\",\"velocidad\":false}")
[ "$r" = 204 ] || fail "$fv: finishing the first run gave $r"
[ "$(api /sesion -o /dev/null -w '%{http_code}' -d "{\"usuario\":\"jefe\",\"contrasena\":\"$password\"}")" = 200 ] || fail "$fv: could not log in"
# agents are read by the «agente» connector, off until its block is set (the broker: the internal listener; its MQTT user comes with the install)
[ "$(api /conectores/agente/bloque -X PUT -o /dev/null -w '%{http_code}' -d '{"campos":{"computadora.broker":"mosquitto:1883"}}')" = 200 ] || fail "$fv: could not turn the agents connector on"
api /equipos -d '{"nombre":"PC de prueba","tipo":"computadora"}' >"$T/equipo.json"
device=$(jq -r .id "$T/equipo.json"); [[ $device =~ ^[A-Za-z0-9-]{1,64}$ ]] || fail "$fv: creating a device gave: $(head -c 300 "$T/equipo.json")"
api "/equipos/$device/agente" -X POST -H "X-Pin: $pin" >"$T/agente.json"
auser=$(jq -r .usuario "$T/agente.json") apass=$(jq -r .contrasena "$T/agente.json") atopic=$(jq -r .tema "$T/agente.json")
[[ $auser =~ ^agente-[0-9a-f]{32}$ ]] && [[ $apass =~ ^[A-Za-z0-9._~+/=-]{32,}$ ]] && [ "$atopic" = "tonatiuh/agente/$auser/estado" ] ||
  fail "$fv: enrolling the agent gave: $(jq -c 'del(.contrasena)' "$T/agente.json" 2>/dev/null | head -c 300)"

# an agent v1 publishes from the host, with mosquitto's own client (from the image of the version running) and the broker's CA
publish() { # <image>: one v1 message, Spanish fields, on the v1 topic
  local now; now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  "${S[@]}" "set -e; . /opt/tonatiuh/tonatiuh.env; e=\${TONATIUH_ENGINE:-\$TONATIUH_MOTOR}; port=\${AGENTS_MQTT_PORT:-\${PUERTO_MQTT_AGENTES:-8883}}
    mkdir -p /root/agente; cp /opt/tonatiuh/mqtt/ca.crt /root/agente/ca.crt
    \$e run --rm --network host -v /root/agente:/agente:ro,z --entrypoint mosquitto_pub $1 -h \"\$IP_LAN\" -p \"\$port\" \
      --cafile /agente/ca.crt -u '$auser' -P '$apass' -q 0 -t '$atopic' \
      -m '{\"v\":1,\"enviado\":\"$now\",\"cpu\":12.5,\"ram\":41,\"encendido_h\":30.2,\"discos\":[{\"nombre\":\"/\",\"pct\":63,\"libre_gb\":18}]}'" >>"$T/agente.log" 2>&1
}
heard() { # <path> <field> <after>: the core took a message later than <after>
  local t; t=$(api "$1" | jq -r ".$2 // empty"); [ -n "$t" ] && [[ $t > $3 ]]
}
until_heard() { # <image> <path> <field> <after>: publish every 35 s (the core takes one every 30 s at most) until it is taken
  local until_s=$((SECONDS + 300))
  until heard "$2" "$3" "$4"; do
    [ $SECONDS -lt $until_s ] || return 1
    publish "$1"; sleep 35
  done
}
until_heard "tonatiuh-producto/mosquitto:$fv" "/equipos/$device/agente" ultimo 0 || fail "$fv: the agent v1's messages never reached the core (see agente.log)"
last03=$(api "/equipos/$device/agente" | jq -r .ultimo)
ok "$fv with data" "account, device $device and its agent v1, last message $last03"

# the update, with the 0.3 command: it hands over to the new CLI
t_update=$("${S[@]}" 'date -u +%Y-%m-%dT%H:%M:%SZ')   # the VM's clock, the one the core stamps with
"${S[@]}" "cd /root && tonatiuh actualizar /root/$v --si" >"$T/actualizar.log" 2>&1 || fail "the update failed: $(tail -3 "$T/actualizar.log" | tr '\n' ' ')"
grep -qE "^(Actualizado a|Updated to) $v" "$T/actualizar.log" || fail "the update did not say «Updated to $v»: $(tail -3 "$T/actualizar.log" | tr '\n' ' ')"
wait_for 300 healthy || fail "after the update, the home page or /api/v1/live do not answer"
engine=$("${S[@]}" '. /opt/tonatiuh/tonatiuh.env; [ "$TONATIUH_ENGINE" = docker ] && docker version --format "docker {{.Server.Version}}" || podman version --format "podman {{.Client.Version}}"' 2>/dev/null)
[ -n "$engine" ] || fail "after the update, tonatiuh.env has no TONATIUH_ENGINE"
ok "updated to $v" "«tonatiuh actualizar» handed over; $engine; home page 200 and /api/v1/live 200"

# what survived: the account, the device, the agent's credential; the 0.4 host names, and the copy of the 0.3 tree
[ "$(api /session -o /dev/null -w '%{http_code}' -d "{\"user\":\"jefe\",\"password\":\"$password\"}")" = 200 ] || fail "after the update the account does not log in"
api /first-run -w '\n%{http_code}\n' >"$T/primer-tras-actualizar.txt"
[ "$(head -1 "$T/primer-tras-actualizar.txt" | jq -r .pending 2>/dev/null)" = false ] || fail "after the update /first-run says: $(tr '\n' ' ' <"$T/primer-tras-actualizar.txt")"
[ "$(api "/devices/$device" | jq -r .name)" = "PC de prueba" ] || fail "after the update the device is gone: $(api "/devices/$device" | head -c 300)"
[ "$(api "/devices/$device/agent" | jq -r .user)" = "$auser" ] || fail "after the update the agent is gone: $(api "/devices/$device/agent" | head -c 300)"
layout=$("${S[@]}" 'cd /opt/tonatiuh && for f in install.json tonatiuh.env secrets data settings agents/agents.passwd agents/agents.acl config/core.json; do [ -e "$f" ] || echo "missing $f"; done
  for f in instalacion.json secretos datos ajustes agentes config/nucleo.json; do [ ! -e "$f" ] || echo "left $f"; done
  ls -d /opt/tonatiuh.*-backup-* >/dev/null 2>&1 || echo "no copy of the 0.3 tree"') || fail "could not check the host layout: SSH failed"
[ -z "$layout" ] || fail "after the update the host layout is wrong: $(tr '\n' ' ' <<<"$layout")"
until_heard "tonatiuh-product/mosquitto:$v" "/devices/$device/agent" last "$t_update" ||
  fail "after the update the agent v1's messages do not reach the 0.4 core (see agente.log; last: $(api "/devices/$device/agent" | jq -r .last))"
ok "data and agent v1 after the update" "account logs in, wizard closed, device and agent kept, 0.4 host names, 0.3 copy kept; agent v1 heard at $(api "/devices/$device/agent" | jq -r .last)"
