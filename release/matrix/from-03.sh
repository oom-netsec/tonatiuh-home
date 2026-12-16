# shellcheck shell=bash disable=SC2154  # from, v, proxy_env and the rest come from cell.sh, which sources this
# The update cell (sourced by cell.sh when FROM is set; design §A.4): FROM's version (0.3.x) is installed and given data (the
# account, a device and its agent v1, which publishes; a diagram layout, a camera with its password, a wall panel with a metric and an
# «Other device» backup), then updated to this package with the 0.3 command, «tonatiuh actualizar», which hands over to the new CLI.
# First an update made to fail on purpose has to go back to 0.3 with its data; then the real one. Green only if every piece of data
# survives under its 0.4 name (audit 0.4, M1-M7), the host has its 0.4 names, a copy of the 0.3 tree was kept, and agents are heard:
# the v1 agent on its Spanish topic, the same agent on the v2 topic, and a new agent enrolled on 0.4 (M3).
# Three steps; cell.sh goes on with «On your network», the reboot and the uninstall.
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

# M2: a camera (rtsp, example path) with its video password, which 0.3 keeps in almacen/<device>.json
api /equipos -d '{"nombre":"Cámara de prueba","tipo":"camara","flujos":[{"tipo":"rtsp","ruta":"/stream1","canal":null,"secreto":"falta"}]}' >"$T/camara.json"
cam=$(jq -r .id "$T/camara.json"); [[ $cam =~ ^[A-Za-z0-9-]{1,64}$ ]] || fail "$fv: creating a camera gave: $(head -c 300 "$T/camara.json")"
campw=$(head -c 12 /dev/urandom | base64 | tr -dc 'A-Za-z0-9')
r=$(api "/equipos/$cam/secreto" -X PUT -o /dev/null -w '%{http_code}' -d "{\"usuario\":\"visor\",\"contrasena\":\"$campw\"}")
[ "$r" = 204 ] && [ "$(api "/equipos/$cam" | jq -r '.flujos[0].secreto')" = puesto ] || fail "$fv: setting the camera's password gave $r"
# M1: the «principal» diagram: one group, both devices placed (the PC inside the group)
gid=$(cat /proc/sys/kernel/random/uuid)
rev=$(api /red/diagramas/principal | jq -r .revision); [[ $rev =~ ^[0-9]+$ ]] || fail "$fv: reading the diagram gave no revision"
api /red/diagramas/principal -X PUT -d "{\"revision\":$rev,\"grupos\":[{\"id\":\"$gid\",\"titulo\":\"Estudio\",\"color\":\"#3366CC\",\"x\":40,\"y\":40,\"ancho\":400,\"alto\":300}],
  \"nodos\":[{\"equipo\":\"$device\",\"x\":120,\"y\":100,\"grupo\":\"$gid\"},{\"equipo\":\"$cam\",\"x\":600,\"y\":100,\"grupo\":null}]}" >"$T/diagrama.json"
[ "$(jq -r '.nodos | length' "$T/diagrama.json" 2>/dev/null)" = 2 ] || fail "$fv: saving the diagram gave: $(head -c 300 "$T/diagrama.json")"
# M6: a wall panel with a number piece showing the download (net.bajada)
api /paneles -d '{"nombre":"Pared de prueba","piezas":[{"id":"bajada","tipo":"cifra","ancho":1,"alto":1,"metrica":"net.bajada"}]}' >"$T/panel.json"
panel=$(jq -r .id "$T/panel.json"); [ "$(jq -r '.piezas[0].metrica' "$T/panel.json" 2>/dev/null)" = net.bajada ] || fail "$fv: creating a panel gave: $(head -c 300 "$T/panel.json")"
# M7: a backup uploaded to «Otro equipo» (key otro), example content
bk64=$(printf 'hostname nas-de-prueba\naddress 192.0.2.20/24\n' | base64 -w0)
api /respaldos/otro -X PUT -d "{\"base64\":\"$bk64\"}" >"$T/respaldo.json"
bid=$(jq -r .id "$T/respaldo.json"); [[ $bid =~ ^[A-Za-z0-9._-]{1,64}$ ]] || fail "$fv: uploading a backup to «otro» gave: $(head -c 300 "$T/respaldo.json")"
# M4 (scheduled change) is not created: «programar» needs a switch the executor writes to, and it reads the port's description from
# that switch before granting the permission (0.3.1 ejecutor/permisos.go:208); the cell has no switch

# an agent publishes from the host, with mosquitto's own client (from the image of the version running) and the broker's CA
publish() { # <image> <user> <password> <topic> <v>: one message, v1 (Spanish fields) or v2 (English fields, contract/agents.yaml)
  local now m; now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  m="{\"v\":1,\"enviado\":\"$now\",\"cpu\":12.5,\"ram\":41,\"encendido_h\":30.2,\"discos\":[{\"nombre\":\"/\",\"pct\":63,\"libre_gb\":18}]}"
  [ "$5" = 1 ] || m="{\"v\":2,\"sent\":\"$now\",\"cpu\":12.5,\"ram\":41,\"uptime_h\":30.2,\"disks\":[{\"name\":\"/\",\"pct\":63,\"free_gb\":18}]}"
  "${S[@]}" "set -e; . /opt/tonatiuh/tonatiuh.env; e=\${TONATIUH_ENGINE:-\$TONATIUH_MOTOR}; port=\${AGENTS_MQTT_PORT:-\${PUERTO_MQTT_AGENTES:-8883}}
    mkdir -p /root/agente; cp /opt/tonatiuh/mqtt/ca.crt /root/agente/ca.crt
    \$e run --rm --network host -v /root/agente:/agente:ro,z --entrypoint mosquitto_pub $1 -h \"\$IP_LAN\" -p \"\$port\" \
      --cafile /agente/ca.crt -u '$2' -P '$3' -q 0 -t '$4' -m '$m'" >>"$T/agente.log" 2>&1
}
heard() { # <path> <field> <after>: the core took a message later than <after>
  local t; t=$(api "$1" | jq -r ".$2 // empty"); [ -n "$t" ] && [[ $t > $3 ]]
}
until_heard() { # <image> <path> <field> <after> <user> <password> <topic> <v>: publish every 35 s (the core takes one every 30 s at most) until it is taken
  local until_s=$((SECONDS + 300))
  until heard "$2" "$3" "$4"; do
    [ $SECONDS -lt $until_s ] || return 1
    publish "$1" "${@:5}"; sleep 35
  done
}
until_heard "tonatiuh-producto/mosquitto:$fv" "/equipos/$device/agente" ultimo 0 "$auser" "$apass" "$atopic" 1 || fail "$fv: the agent v1's messages never reached the core (see agente.log)"
last03=$(api "/equipos/$device/agente" | jq -r .ultimo)
ok "$fv with data" "account, device $device and its agent v1, last message $last03; camera $cam with its password; diagram «principal» with 2 nodes and group $gid; panel $panel with net.bajada; backup $bid in «otro»; no scheduled change (needs a writable switch)"

# a failed update first (M9): a 0.3 connectors file core -upgrade cannot read makes it fail; it has to go back to 0.3 with its data
"${S[@]}" 'cp -p /opt/tonatiuh/ajustes/conectores.json /root/conectores.json.orig && echo "[]" >/opt/tonatiuh/ajustes/conectores.json' || fail "could not break conectores.json for the failed update"
"${S[@]}" "cd /root && tonatiuh actualizar /root/$v --si" >"$T/actualizar-falla.log" 2>&1 && fail "the update with a broken conectores.json did not fail: $(tail -3 "$T/actualizar-falla.log" | tr '\n' ' ')"
failed=$(grep -oE "(half-migrated tree is in|Lo migrado a medias quedó en) /opt/tonatiuh\.$v-failed-[0-9-]+" "$T/actualizar-falla.log" | sed 's/.* //')
grep -qE "(went back to $fv with its data|se volvió a $fv con sus datos)" "$T/actualizar-falla.log" && [ -n "$failed" ] ||
  fail "the failed update did not say it went back to $fv and where the failed tree is: $(tail -3 "$T/actualizar-falla.log" | tr '\n' ' ')"
"${S[@]}" "[ -d '$failed' ]" || fail "the failed update named $failed, which is not there"
# the restored tree is the one from before the update, with the connectors file this cell broke on purpose: put it back and let 0.3
# start again from it («tonatiuh recuperar»), so what is checked is the rollback, not the file the cell broke
"${S[@]}" 'cat /root/conectores.json.orig >/opt/tonatiuh/ajustes/conectores.json && tonatiuh recuperar' >>"$T/actualizar-falla.log" 2>&1 || fail "could not put conectores.json back and restart $fv"
wait_for 300 healthy_03 || fail "after the failed update, $fv's home page or /viva do not answer"
[ "$(api /sesion -o /dev/null -w '%{http_code}' -d "{\"usuario\":\"jefe\",\"contrasena\":\"$password\"}")" = 200 ] || fail "after the failed update the $fv account does not log in"
[ "$(api "/equipos/$device" | jq -r .nombre)" = "PC de prueba" ] || fail "after the failed update the device is gone on $fv: $(api "/equipos/$device" | head -c 300)"

# the update, with the 0.3 command: it hands over to the new CLI
t_update=$("${S[@]}" 'date -u +%Y-%m-%dT%H:%M:%SZ')   # the VM's clock, the one the core stamps with
"${S[@]}" "cd /root && tonatiuh actualizar /root/$v --si" >"$T/actualizar.log" 2>&1 || fail "the update failed: $(tail -3 "$T/actualizar.log" | tr '\n' ' ')"
grep -qE "^(Actualizado a|Updated to) $v" "$T/actualizar.log" || fail "the update did not say «Updated to $v»: $(tail -3 "$T/actualizar.log" | tr '\n' ' ')"
wait_for 300 healthy || fail "after the update, the home page or /api/v1/live do not answer"
engine=$("${S[@]}" '. /opt/tonatiuh/tonatiuh.env; [ "$TONATIUH_ENGINE" = docker ] && docker version --format "docker {{.Server.Version}}" || podman version --format "podman {{.Client.Version}}"' 2>/dev/null)
[ -n "$engine" ] || fail "after the update, tonatiuh.env has no TONATIUH_ENGINE"
ok "updated to $v" "a first update with a broken conectores.json failed, went back to $fv (home page, /viva, login, device) and named ${failed##*/}; then «tonatiuh actualizar» handed over; $engine; home page 200 and /api/v1/live 200"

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
# the data under its 0.4 names; every loss is listed, by finding, before failing
lost=()
api /network/diagrams/main >"$T/diagrama-04.json"
jq -e --arg a "$device" --arg b "$cam" --arg g "$gid" '([.nodes[].device] | sort) == ([$a, $b] | sort) and any(.groups[]; .id == $g)' "$T/diagrama-04.json" >/dev/null 2>&1 ||
  lost+=("M1: the diagram «main» lost the «principal» layout (nodes: $(jq -c '[.nodes[]?.device]' "$T/diagrama-04.json" 2>/dev/null | head -c 200))")
[ "$(api "/devices/$cam" | jq -r '.streams[0].secret')" = set ] && "${S[@]}" "cat /opt/tonatiuh/store/$cam.json" 2>/dev/null |
  jq -e --arg p "$campw" '.user == "visor" and .password == $p' >/dev/null 2>&1 ||
  lost+=("M2: the camera's password is no longer readable as {user, password} in store/$cam.json (or its stream says it is not set)")
[ "$(api /panels | jq -r --arg id "$panel" '.panels[] | select(.id == $id) | .pieces[0].metric')" = net.download ] ||
  lost+=("M6: the panel's piece does not show net.download: $(api /panels | jq -c --arg id "$panel" '[.panels[]? | select(.id == $id) | .pieces[0].metric]' | head -c 200)")
api /backups | jq -e --arg b "$bid" 'any(.[]; .device == "other" and any(.backups[]; .id == $b))' >/dev/null 2>&1 &&
  [ "$(api "/backups/other/$bid/file" -H "X-Pin: $pin" | base64 -w0)" = "$bk64" ] ||
  lost+=("M7: the «otro» backup $bid is not listed or downloadable under «other»")
[ ${#lost[@]} = 0 ] || fail "after the update data was lost: $(printf '%s; ' "${lost[@]}")"
# agents (M3): the v1 agent on its v1 topic, the same agent on the v2 topic, and a new agent enrolled on 0.4 (v2 topic)
img="tonatiuh-product/mosquitto:$v"
until_heard "$img" "/devices/$device/agent" last "$t_update" "$auser" "$apass" "$atopic" 1 ||
  fail "after the update the agent v1's messages do not reach the 0.4 core (see agente.log; last: $(api "/devices/$device/agent" | jq -r .last))"
last_v1=$(api "/devices/$device/agent" | jq -r .last)
until_heard "$img" "/devices/$device/agent" last "$last_v1" "$auser" "$apass" "tonatiuh/agent/$auser/state" 2 ||
  fail "M3: after the update the same agent's v2 messages (tonatiuh/agent/…/state) do not reach the core (see agente.log; last: $(api "/devices/$device/agent" | jq -r .last))"
api /devices -d '{"name":"Servidor de prueba","type":"server"}' >"$T/equipo2.json"
device2=$(jq -r .id "$T/equipo2.json"); [[ $device2 =~ ^[A-Za-z0-9-]{1,64}$ ]] || fail "after the update creating a device gave: $(head -c 300 "$T/equipo2.json")"
api "/devices/$device2/agent" -X POST -H "X-Pin: $pin" >"$T/agente2.json"
auser2=$(jq -r .user "$T/agente2.json") apass2=$(jq -r .password "$T/agente2.json") atopic2=$(jq -r .topic "$T/agente2.json")
[[ $auser2 =~ ^agente-[0-9a-f]{32}$ ]] && [[ $apass2 =~ ^[A-Za-z0-9._~+/=-]{32,}$ ]] && [ "$atopic2" = "tonatiuh/agent/$auser2/state" ] ||
  fail "after the update enrolling a new agent gave: $(jq -c 'del(.password)' "$T/agente2.json" 2>/dev/null | head -c 300)"
until_heard "$img" "/devices/$device2/agent" last 0 "$auser2" "$apass2" "$atopic2" 2 ||
  fail "M3: an agent enrolled on $v, publishing v2 on $atopic2, is never heard (see agente.log)"
ok "data and agents after the update" "account logs in, wizard closed, device and agent kept, 0.4 host names, 0.3 copy kept; diagram «main» with its 2 nodes and group; camera password in store/ as {user, password}; panel shows net.download; «other» backup listed and downloaded intact; agent v1 heard at $last_v1, the same agent on v2 at $(api "/devices/$device/agent" | jq -r .last), a new 0.4 agent on v2 at $(api "/devices/$device2/agent" | jq -r .last)"
