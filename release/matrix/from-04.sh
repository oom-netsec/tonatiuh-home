# shellcheck shell=bash disable=SC2154  # from, v, proxy_env and the rest come from cell.sh, which sources this
# The 0.4.0 → this version update cell (sourced by cell.sh for «update04:<cell>» and «getupdate04:<cell>», the latter updating through
# get.sh with a PATH that has no tonatiuh on it; design 0.5 §4, audit 0.5 T1/T5): the published 0.4.0 package is
# installed and given data (the account, a device and its agent, which publishes; a diagram layout, a camera with its password, a wall
# panel with a metric and an «Other device» backup), then updated to this package with «tonatiuh update». First an update made to fail
# on purpose (this package with its core's health check pointed at a path that does not answer) has to go back to 0.4.0 with its
# data; then the real one. Green only if every piece of data survives and the agent is heard before and after.
# Three steps; cell.sh goes on with «On your network», the reboot and the uninstall.
fv=$(tar -xzOf "$from" --wildcards '*/version.txt' | sed -n 's/^version=//p')
[[ $fv =~ ^0\.4\.[0-9]+$ ]] || fail "FROM: $fv is not a 0.4 version"
scp -q -i "$T/llave" -P "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$from" root@127.0.0.1:/root/ || fail "the $fv package was not copied"
"${S[@]}" "cd /root && tar xzf ${from##*/}" || fail "the $fv package was not unpacked"
"${S[@]}" "cd /root && env $proxy_env sh $fv/install.sh --yes --install-engine --firewall yes" >>"$T/instalar.log" 2>&1 ||
  fail "installing $fv failed: $(tail -3 "$T/instalar.log" | tr '\n' ' ')"
wait_for 300 healthy || fail "$fv: the home page or /api/v1/live do not answer"

# the data: the account, a device and its agent
code=$("${S[@]}" 'tonatiuh status' | sed -n 's/.*\(primer arranque\|first start\): \([A-Za-z0-9]\{8\}\).*/\2/p')
[ -n "$code" ] || fail "$fv: tonatiuh status gave no one-time code"
token=$(api /first-run/claim -d "{\"code\":\"$code\"}" | jq -r .token)
password=$(head -c 18 /dev/urandom | base64 | tr -d '/+=') pin=$(shuf -i 100000-999999 -n 1)
r=$(api /first-run/finish -o /dev/null -w '%{http_code}' -d "{\"token\":\"$token\",\"language\":\"es\",\"admin\":{\"user\":\"jefe\",\"password\":\"$password\"},\"pin\":\"$pin\",\"speed\":false}")
[ "$r" = 204 ] || fail "$fv: finishing the first run gave $r"
[ "$(api /session -o /dev/null -w '%{http_code}' -d "{\"user\":\"jefe\",\"password\":\"$password\"}")" = 200 ] || fail "$fv: could not log in"
[ "$(api /connectors/agent/block -X PUT -o /dev/null -w '%{http_code}' -d '{"fields":{"computer.broker":"mosquitto:1883"}}')" = 200 ] || fail "$fv: could not turn the agents connector on"
api /devices -d '{"name":"PC de prueba","type":"computer"}' >"$T/equipo.json"
device=$(jq -r .id "$T/equipo.json"); [[ $device =~ ^[A-Za-z0-9-]{1,64}$ ]] || fail "$fv: creating a device gave: $(head -c 300 "$T/equipo.json")"
api "/devices/$device/agent" -X POST -H "X-Pin: $pin" >"$T/agente.json"
auser=$(jq -r .user "$T/agente.json") apass=$(jq -r .password "$T/agente.json") atopic=$(jq -r .topic "$T/agente.json")
[[ $auser =~ ^agente-[0-9a-f]{32}$ ]] && [[ $apass =~ ^[A-Za-z0-9._~+/=-]{32,}$ ]] && [ "$atopic" = "tonatiuh/agent/$auser/state" ] ||
  fail "$fv: enrolling the agent gave: $(jq -c 'del(.password)' "$T/agente.json" 2>/dev/null | head -c 300)"
# a camera (rtsp, example path) with its video password
api /devices -d '{"name":"Cámara de prueba","type":"camera","streams":[{"type":"rtsp","path":"/stream1","channel":null,"secret":"missing"}]}' >"$T/camara.json"
cam=$(jq -r .id "$T/camara.json"); [[ $cam =~ ^[A-Za-z0-9-]{1,64}$ ]] || fail "$fv: creating a camera gave: $(head -c 300 "$T/camara.json")"
campw=$(head -c 12 /dev/urandom | base64 | tr -dc 'A-Za-z0-9')
r=$(api "/devices/$cam/secret" -X PUT -o /dev/null -w '%{http_code}' -d "{\"user\":\"visor\",\"password\":\"$campw\"}")
[ "$r" = 204 ] && [ "$(api "/devices/$cam" | jq -r '.streams[0].secret')" = set ] || fail "$fv: setting the camera's password gave $r"
# the «main» diagram: one group, both devices placed (the PC inside the group)
gid=$(cat /proc/sys/kernel/random/uuid)
rev=$(api /network/diagrams/main | jq -r .revision); [[ $rev =~ ^[0-9]+$ ]] || fail "$fv: reading the diagram gave no revision"
api /network/diagrams/main -X PUT -d "{\"revision\":$rev,\"groups\":[{\"id\":\"$gid\",\"title\":\"Estudio\",\"color\":\"#3366CC\",\"x\":40,\"y\":40,\"width\":400,\"height\":300}],
  \"nodes\":[{\"device\":\"$device\",\"x\":120,\"y\":100,\"group\":\"$gid\"},{\"device\":\"$cam\",\"x\":600,\"y\":100,\"group\":null}]}" >"$T/diagrama.json"
[ "$(jq -r '.nodes | length' "$T/diagrama.json" 2>/dev/null)" = 2 ] || fail "$fv: saving the diagram gave: $(head -c 300 "$T/diagrama.json")"
# a wall panel with a number piece showing the download
api /panels -d '{"name":"Pared de prueba","pieces":[{"id":"download","type":"number","width":1,"height":1,"metric":"net.download"}]}' >"$T/panel.json"
panel=$(jq -r .id "$T/panel.json"); [ "$(jq -r '.pieces[0].metric' "$T/panel.json" 2>/dev/null)" = net.download ] || fail "$fv: creating a panel gave: $(head -c 300 "$T/panel.json")"
# a backup uploaded to «Other device» (key other), example content
bk64=$(printf 'hostname nas-de-prueba\naddress 192.0.2.20/24\n' | base64 -w0)
api /backups/other -X PUT -d "{\"base64\":\"$bk64\"}" >"$T/respaldo.json"
bid=$(jq -r .id "$T/respaldo.json"); [[ $bid =~ ^[A-Za-z0-9._-]{1,64}$ ]] || fail "$fv: uploading a backup to «other» gave: $(head -c 300 "$T/respaldo.json")"

# an agent publishes v2 (contract/agents.yaml) from the host, with mosquitto's own client (from the image of the version running)
publish() { # <image> <user> <password> <topic>
  local now m; now=$(date -u +%Y-%m-%dT%H:%M:%SZ)
  m="{\"v\":2,\"sent\":\"$now\",\"cpu\":12.5,\"ram\":41,\"uptime_h\":30.2,\"disks\":[{\"name\":\"/\",\"pct\":63,\"free_gb\":18}]}"
  "${S[@]}" "set -e; . /opt/tonatiuh/tonatiuh.env; port=\${AGENTS_MQTT_PORT:-8883}
    mkdir -p /root/agente; cp /opt/tonatiuh/mqtt/ca.crt /root/agente/ca.crt
    \$TONATIUH_ENGINE run --rm --network host -v /root/agente:/agente:ro,z --entrypoint mosquitto_pub $1 -h \"\$IP_LAN\" -p \"\$port\" \
      --cafile /agente/ca.crt -u '$2' -P '$3' -q 0 -t '$4' -m '$m'" >>"$T/agente.log" 2>&1
}
heard() { # <path> <after>: the core took a message later than <after>
  local t; t=$(api "$1" | jq -r '.last // empty'); [ -n "$t" ] && [[ $t > $2 ]]
}
until_heard() { # <image> <path> <after> <user> <password> <topic>: publish every 35 s (the core takes one every 30 s at most) until it is taken
  local until_s=$((SECONDS + 300))
  until heard "$2" "$3"; do
    [ $SECONDS -lt $until_s ] || return 1
    publish "$1" "${@:4}"; sleep 35
  done
}
until_heard "tonatiuh-product/mosquitto:$fv" "/devices/$device/agent" 0 "$auser" "$apass" "$atopic" || fail "$fv: the agent's messages never reached the core (see agente.log)"
last04=$(api "/devices/$device/agent" | jq -r .last)
# a metric's history (audit 0.5 T12): the agent's CPU, kept in the series as pc.<device>.cpu
metric=pc.$device.cpu
points() { # <hours> <before>: the metric has a point with a value stamped before <before>
  [ "$(api "/operations/metrics/$metric?hours=$1" | jq --arg b "$2" '[.points[] | select(.v != null and .t < $b)] | length' 2>/dev/null)" -gt 0 ] 2>/dev/null
}
wait_for 300 points 1 9 || fail "$fv: the agent's CPU never reached the series: $(api "/operations/metrics/$metric?hours=1" | head -c 300)"
# a settings value (T12): the admin's own preferences, none of them the default
prefs='{"theme":"ivory","level":"plus","reduceMotion":true,"language":"en"}'
mine() { jq -S -c '{theme, level, reduceMotion, language}' 2>/dev/null; }
[ "$(api /session/preferences -X PUT -d "$prefs" | mine)" = "$(mine <<<"$prefs")" ] || fail "$fv: saving the preferences gave: $(api /session | head -c 300)"
ok "$fv with data" "account, device $device and its agent, last message $last04; $metric in the series; preferences $prefs; camera $cam with its password; diagram «main» with 2 nodes and group $gid; panel $panel with net.download; backup $bid in «other»"

# a failed update first: this package with its core's health check pointed at a path that does not answer; it has to go back to
# 0.4.0 with its data (the new version's CLI does the update and the rollback)
# break_package <dir> <version>: <dir>/bad/<version>, a copy whose core's health check points at a path that does not answer, its
# SHA256SUMS line updated: «tonatiuh update» checks the folder first (audit 0.5 T4), so the failure has to come after that check. No
# package tarball next to it: its signature is not what this tests
break_package() {
  (cd "$1" && rm -rf bad && mkdir bad && cp -a "$2" "bad/$2" && cd "bad/$2" &&
    sed -i 's|http://127.0.0.1:8080/api/v1/live"\], interval: 30s, timeout: 5s, retries: 3, start_period: 60s|http://127.0.0.1:8080/api/v1/no-such-path"], interval: 5s, timeout: 5s, retries: 1, start_period: 5s|' compose.yml &&
    grep -q no-such-path compose.yml && h=$(sha256sum compose.yml) && sed -i "s|^[0-9a-f]\{64\}  compose.yml\$|$h|" SHA256SUMS &&
    sha256sum -c SHA256SUMS >/dev/null)
}
"${S[@]}" "$(declare -f break_package); break_package /root $v" || fail "could not make the package that fails on purpose"
"${S[@]}" "cd /root && tonatiuh update /root/bad/$v --yes" >"$T/actualizar-falla.log" 2>&1 && fail "the update with a core that never gets healthy did not fail: $(tail -3 "$T/actualizar-falla.log" | tr '\n' ' ')"
grep -qE "(se volvió a|it went back to) $fv" "$T/actualizar-falla.log" || fail "the failed update did not say it went back to $fv: $(tail -3 "$T/actualizar-falla.log" | tr '\n' ' ')"
wait_for 300 healthy || fail "after the failed update, $fv's home page or /api/v1/live do not answer"
[ "$("${S[@]}" '. /opt/tonatiuh/tonatiuh.env; echo $TONATIUH_VERSION')" = "$fv" ] || fail "after the failed update tonatiuh.env does not say $fv"
[ "$(api /session -o /dev/null -w '%{http_code}' -d "{\"user\":\"jefe\",\"password\":\"$password\"}")" = 200 ] || fail "after the failed update the $fv account does not log in"
[ "$(api "/devices/$device" | jq -r .name)" = "PC de prueba" ] || fail "after the failed update the device is gone on $fv: $(api "/devices/$device" | head -c 300)"

# the update
t_update=$("${S[@]}" 'date -u +%Y-%m-%dT%H:%M:%SZ')   # the VM's clock, the one the core stamps with
if [ "$mode" = getupdate04 ]; then   # audit 0.5 T1/T5: through get.sh, with a PATH that has no tonatiuh on it: it must update, never install
  fake_release
  "${S[@]}" "cd /root && env -i PATH=/usr/bin:/bin HOME=/root no_proxy=10.66.0.30 NO_PROXY=10.66.0.30 sh get.sh --yes" >"$T/actualizar.log" 2>&1 ||
    fail "the update through get.sh failed: $(tail -3 "$T/actualizar.log" | tr '\n' ' ')"
  ! grep -qE '(Listo|Ready): https://' "$T/actualizar.log" || fail "get.sh ran a fresh install over 0.4.0 instead of updating it"
else
  "${S[@]}" "cd /root && tonatiuh update /root/$v --yes" >"$T/actualizar.log" 2>&1 || fail "the update failed: $(tail -3 "$T/actualizar.log" | tr '\n' ' ')"
fi
grep -qE "^(Actualizado a|Updated to) $v" "$T/actualizar.log" || fail "the update did not say «Updated to $v»: $(tail -3 "$T/actualizar.log" | tr '\n' ' ')"
wait_for 300 healthy || fail "after the update, the home page or /api/v1/live do not answer"
engine=$("${S[@]}" '. /opt/tonatiuh/tonatiuh.env; [ "$TONATIUH_ENGINE" = docker ] && docker version --format "docker {{.Server.Version}}" || podman version --format "podman {{.Client.Version}}"' 2>/dev/null)
[ -n "$engine" ] || fail "after the update, tonatiuh.env has no TONATIUH_ENGINE"
ok "updated to $v" "a first update whose core never got healthy failed and went back to $fv (home page, live, login, device); then «tonatiuh update»; $engine; home page 200 and /api/v1/live 200"

# what survived; every loss is listed before failing
[ "$(api /session -o /dev/null -w '%{http_code}' -d "{\"user\":\"jefe\",\"password\":\"$password\"}")" = 200 ] || fail "after the update the account does not log in"
[ "$(api /first-run | jq -r .pending 2>/dev/null)" = false ] || fail "after the update /first-run says: $(api /first-run | head -c 300)"
lost=()
[ "$(api "/devices/$device" | jq -r .name)" = "PC de prueba" ] || lost+=("the device: $(api "/devices/$device" | head -c 200)")
[ "$(api "/devices/$device/agent" | jq -r .user)" = "$auser" ] || lost+=("the agent: $(api "/devices/$device/agent" | head -c 200)")
api /network/diagrams/main >"$T/diagrama-new.json"
jq -e --arg a "$device" --arg b "$cam" --arg g "$gid" '([.nodes[].device] | sort) == ([$a, $b] | sort) and any(.groups[]; .id == $g)' "$T/diagrama-new.json" >/dev/null 2>&1 ||
  lost+=("the diagram «main» (nodes: $(jq -c '[.nodes[]?.device]' "$T/diagrama-new.json" 2>/dev/null | head -c 200))")
[ "$(api "/devices/$cam" | jq -r '.streams[0].secret')" = set ] && "${S[@]}" "cat /opt/tonatiuh/store/$cam.json" 2>/dev/null |
  jq -e --arg p "$campw" '.user == "visor" and .password == $p' >/dev/null 2>&1 || lost+=("the camera's password in store/$cam.json")
[ "$(api /panels | jq -r --arg id "$panel" '.panels[] | select(.id == $id) | .pieces[0].metric')" = net.download ] || lost+=("the panel's net.download piece")
api /backups | jq -e --arg b "$bid" 'any(.[]; .device == "other" and any(.backups[]; .id == $b))' >/dev/null 2>&1 &&
  [ "$(api "/backups/other/$bid/file" -H "X-Pin: $pin" | base64 -w0)" = "$bk64" ] || lost+=("the «other» backup $bid")
points 24 "$t_update" || lost+=("the history of $metric before the update: $(api "/operations/metrics/$metric?hours=24" | head -c 200)")
[ "$(api /session | jq '.preferences' | mine)" = "$(mine <<<"$prefs")" ] || lost+=("the preferences: $(api /session | jq -c .preferences 2>/dev/null | head -c 200)")
[ ${#lost[@]} = 0 ] || fail "after the update data was lost: $(printf '%s; ' "${lost[@]}")"
until_heard "tonatiuh-product/mosquitto:$v" "/devices/$device/agent" "$t_update" "$auser" "$apass" "$atopic" ||
  fail "after the update the agent's messages do not reach the core (see agente.log; last: $(api "/devices/$device/agent" | jq -r .last))"
ok "data and agent after the update" "account logs in, wizard closed; device, agent, $metric's history, preferences, diagram «main», camera password, panel and «other» backup kept; agent heard at $(api "/devices/$device/agent" | jq -r .last)"
