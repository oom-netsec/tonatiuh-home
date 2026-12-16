# shellcheck shell=bash disable=SC2154  # from, from02, from03, v, proxy_env and the rest come from cell.sh, which sources this
# The root begun at 0.2.0 cell (sourced by cell.sh for «getupdate02:<cell>»; verification 0.5b XT1). 0.2.0 never wrote the manifest's
# «done» record and neither 0.3's «actualizar» nor 0.4.0's migration adds it. So: 0.2.0 (built from v0.2.0 at
# 2e97b0f262316d043a0c2ad0031fe7f1805ccb45 with that tag's release/construir.sh, both architectures: a test fixture, never published,
# pinned in from-0.2.0.sha256, whose one-line format takes no comment) is installed with its own installer and given data (the account and a device); its own
# «actualizar» goes to the sealed 0.3.1 and 0.3.1's to the published 0.4.0, as a user did; then get.sh, with a PATH that has no
# tonatiuh on it, must update it, never install over it. Green only if the data is kept, the «done» record is there afterwards and a
# second get.sh says it is up to date. Three steps; cell.sh goes on with «On your network», the reboot and the uninstall.
for f in "$from02" "$from03" "$from"; do
  scp -q -i "$T/llave" -P "$PSSH" -o StrictHostKeyChecking=no -o UserKnownHostsFile=/dev/null "$f" root@127.0.0.1:/root/ || fail "${f##*/} was not copied"
  "${S[@]}" "cd /root && tar xzf ${f##*/}" || fail "${f##*/} was not unpacked"
done
"${S[@]}" "cd /root && env $proxy_env sh 0.2.0/instalar.sh --si --instalar-motor --cortafuegos si" >>"$T/instalar.log" 2>&1 ||
  fail "installing 0.2.0 failed: $(tail -3 "$T/instalar.log" | tr '\n' ' ')"
healthy_old() { [ "$(web -o /dev/null -w '%{http_code}' "https://tonatiuh.local:$PWEB/")" = 200 ] && api /viva -o /dev/null -f; }
wait_for 300 healthy_old || fail "0.2.0: the home page or /viva do not answer"
"${S[@]}" '! grep -q "\"tipo\": \"fin\"" /opt/tonatiuh/instalacion.json && grep -q "^{\"version\": \"0.2.0\", \"cosas\": \[$" /opt/tonatiuh/instalacion.json' ||
  fail "0.2.0's manifest is not what 0.2.0 writes (a «fin» record, or not 0.2.0's): this cell would prove nothing"

# the data (0.2.0's Spanish API): the account and a device
code=$("${S[@]}" 'tonatiuh estado' | sed -n 's/.*primer arranque: \([A-Za-z0-9]\{8\}\).*/\1/p')
[ -n "$code" ] || fail "0.2.0: tonatiuh estado gave no one-time code"
token=$(api /primer-arranque/reclamar -d "{\"codigo\":\"$code\"}" | jq -r .ficha)
password=$(head -c 18 /dev/urandom | base64 | tr -d '/+=') pin=$(shuf -i 100000-999999 -n 1)
r=$(api /primer-arranque/terminar -o /dev/null -w '%{http_code}' -d "{\"ficha\":\"$token\",\"idioma\":\"es\",\"admin\":{\"usuario\":\"jefe\",\"contrasena\":\"$password\"},\"pin\":\"$pin\",\"velocidad\":false}")
[ "$r" = 204 ] || fail "0.2.0: finishing the first run gave $r"
[ "$(api /sesion -o /dev/null -w '%{http_code}' -d "{\"usuario\":\"jefe\",\"contrasena\":\"$password\"}")" = 200 ] || fail "0.2.0: could not log in"
api /equipos -d '{"nombre":"PC de prueba","tipo":"servidor"}' >"$T/equipo.json"
device=$(jq -r .id "$T/equipo.json"); [[ $device =~ ^[A-Za-z0-9-]{1,64}$ ]] || fail "0.2.0: creating a device gave: $(head -c 300 "$T/equipo.json")"

# as a user did: 0.2.0's own «actualizar» (it asks on the terminal: its TONATIUH_TTY answers), then 0.3.1's, which hands over to 0.4.0's
"${S[@]}" "cd /root && echo s >/root/yes && TONATIUH_TTY=/root/yes tonatiuh actualizar /root/0.3.1" >"$T/actualizar-03.log" 2>&1 &&
  grep -q 'Actualizado a 0.3.1' "$T/actualizar-03.log" || fail "0.2.0 → 0.3.1 failed: $(tail -3 "$T/actualizar-03.log" | tr '\n' ' ')"
wait_for 300 healthy_old || fail "0.3.1: the home page or /viva do not answer"
"${S[@]}" "cd /root && tonatiuh actualizar /root/0.4.0 --si" >"$T/actualizar-04.log" 2>&1 &&
  grep -qE '(Actualizado a|Updated to) 0.4.0' "$T/actualizar-04.log" || fail "0.3.1 → 0.4.0 failed: $(tail -3 "$T/actualizar-04.log" | tr '\n' ' ')"
wait_for 300 healthy || fail "0.4.0: the home page or /api/v1/live do not answer"
"${S[@]}" '[ -f /opt/tonatiuh/install.json ] && ! grep -q "\"type\": \"done\"" /opt/tonatiuh/install.json && grep -qx TONATIUH_VERSION=0.4.0 /opt/tonatiuh/tonatiuh.env' ||
  fail "the root at 0.4.0 has a «done» record (or is not 0.4.0): this cell would not prove XT1"
[ "$(api /session -o /dev/null -w '%{http_code}' -d "{\"user\":\"jefe\",\"password\":\"$password\"}")" = 200 ] || fail "0.4.0: the 0.2.0 account does not log in"
ok "0.2.0 with data, through 0.3.1 to 0.4.0" "account and device $device made on 0.2.0; its own «actualizar» to 0.3.1, 0.3.1's to 0.4.0; install.json at 0.4.0 has no «done» record"

# get.sh, with a PATH that has no tonatiuh on it: it must update, never install over it
fake_release
getsh() { "${S[@]}" "cd /root && env -i PATH=/usr/bin:/bin HOME=/root no_proxy=10.66.0.30 NO_PROXY=10.66.0.30 sh get.sh --yes" >"$1" 2>&1; }
getsh "$T/actualizar.log" || fail "the update through get.sh failed: $(tail -3 "$T/actualizar.log" | tr '\n' ' ')"
! grep -qE '(Listo|Ready): https://' "$T/actualizar.log" || fail "get.sh ran a fresh install over the root begun at 0.2.0 instead of updating it"
grep -qE "^(Actualizado a|Updated to) $v" "$T/actualizar.log" || fail "get.sh did not say «Updated to $v»: $(tail -3 "$T/actualizar.log" | tr '\n' ' ')"
wait_for 300 healthy || fail "after the update, the home page or /api/v1/live do not answer"
engine=$("${S[@]}" '. /opt/tonatiuh/tonatiuh.env; [ "$TONATIUH_ENGINE" = docker ] && docker version --format "docker {{.Server.Version}}" || podman version --format "podman {{.Client.Version}}"' 2>/dev/null)
[ -n "$engine" ] || fail "after the update, tonatiuh.env has no TONATIUH_ENGINE"
ok "updated to $v through get.sh" "«Updated to $v», never «Ready»; $engine; home page 200 and /api/v1/live 200"

[ "$(api /session -o /dev/null -w '%{http_code}' -d "{\"user\":\"jefe\",\"password\":\"$password\"}")" = 200 ] || fail "after the update the 0.2.0 account does not log in"
[ "$(api /first-run | jq -r .pending 2>/dev/null)" = false ] || fail "after the update /first-run says: $(api /first-run | head -c 300)"
[ "$(api "/devices/$device" | jq -r .name)" = "PC de prueba" ] || fail "after the update the 0.2.0 device is gone: $(api "/devices/$device" | head -c 300)"
"${S[@]}" "grep -q '\"type\": \"done\", \"value\": \"complete\"' /opt/tonatiuh/install.json && grep -qx TONATIUH_VERSION=$v /opt/tonatiuh/tonatiuh.env" ||
  fail "after the update install.json has no «done» record (or tonatiuh.env is not $v)"
getsh "$T/actualizar-2.log" && grep -q 'up to date' "$T/actualizar-2.log" || fail "a second get.sh did not say «up to date»: $(tail -3 "$T/actualizar-2.log" | tr '\n' ' ')"
ok "data kept, «done» recorded, up to date" "the 0.2.0 account logs in, wizard closed, device $device kept; install.json has «done»; a second get.sh: up to date"
