#!/bin/bash
# The «pi-real» cell: the same 7 steps as cell.sh on a real Raspberry Pi, freshly flashed and without an engine, plus an eighth:
# the voltage and temperature the host connector reads. Undervoltage is noted but is not a failure (it may be missing its power supply).
# CAREFUL: the Pi is on a real LAN. Nothing it sees goes into the repo: the result carries only green or red, the duration and counts.
# The logs stay in ~/.cache/tonatiuh-producto/pi-real and are deleted at the end (with KEEP=1 they stay, for diagnosis).
# pi-real-lectura (a cell whose name starts like that): with the home's devices READ ONLY and without credentials. Without a PIN, the
# executor cannot write: it checks there is no PIN and no blocks before reading and before uninstalling (if there are, it aborts).
# Reads the modem (UPnP), printer (IPP), ONVIF cameras (WS-Discovery only), mDNS/SSDP, probes and internet; of each, only counts.
# read-discovery.py sets the blocks from the Pi, through its API: the home's addresses never leave it. No reboot (that is pi-real).
# pi-imagen (a cell whose name starts like that): the Pi booted from the SD image (release/sd-image), nothing installed by hand. It
# waits for its first run (the code and fingerprint in /boot/firmware, the unit disabled and the package copy deleted) and then
# follows the same steps. With PREPARE_IMAGE=1 there is no need to write the card: on a clean Pi the package, the script
# and the unit are put just as they sit in the image (enabled with a link), it reboots and goes on the same way; at the end they are removed.
# Usage: PI_SSH=user@ip PI_KEY=<ssh key> pi-real.sh <cell name> <tonatiuh-<version>.tar.gz>
# The old Spanish names still work: PI_LLAVE, PI_LLAVE_NUEVA, CONSERVAR, PREPARAR_IMAGEN, EXIGIR_ONVIF, EXIGIR_SONDAS, RESULTADO.
set -uo pipefail
here=$(cd "$(dirname "$0")" && pwd)
cell=${1:?usage: pi-real.sh <cell> <package.tar.gz>}; package=$(readlink -f "${2:?usage: pi-real.sh <cell> <package.tar.gz>}")
PI_KEY=${PI_KEY:-${PI_LLAVE:-}}; PI_NEW_KEY=${PI_NEW_KEY:-${PI_LLAVE_NUEVA:-}}; KEEP=${KEEP:-${CONSERVAR:-}}
PREPARE_IMAGE=${PREPARE_IMAGE:-${PREPARAR_IMAGEN:-}}; REQUIRE_ONVIF=${REQUIRE_ONVIF:-${EXIGIR_ONVIF:-1}}; REQUIRE_PROBES=${REQUIRE_PROBES:-${EXIGIR_SONDAS:-1}}
: "${PI_SSH:?missing PI_SSH=user@ip}" "${PI_KEY:?missing PI_KEY=<key>}"
ip=${PI_SSH#*@}
T=$HOME/.cache/tonatiuh-producto/pi-real/$cell; rm -rf "$T"; mkdir -p "$T"; chmod 700 "$T"
v=$(tar -xzOf "$package" --wildcards '*/version.txt' | sed -n 's/^version=//p')
commit=$(tar -xzOf "$package" --wildcards '*/version.txt' | sed -n 's/^commit=//p' | cut -c1-10)
# both go into commands run on the Pi: only plain values (a package is data, not a script)
[[ $v =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "  ✗ $cell: «$v» is not a valid version" >&2; exit 1; }
[[ ${package##*/} =~ ^[A-Za-z0-9._-]+$ ]] || { echo "  ✗ $cell: the package name is not valid" >&2; exit 1; }
t0=$SECONDS step=0 read_only='' image='' total=8
case $cell in pi-real-lectura*) read_only=1 total=10 ;; pi-imagen*) image=1 ;; esac
note=/boot/firmware/tonatiuh-first-run.txt
# what the image brings on top of Raspberry Pi OS (with PREPARE_IMAGE=1 the cell puts it there, and removes it at the end)
from_image="/opt/tonatiuh-package /usr/local/lib/tonatiuh /etc/systemd/system/tonatiuh-first-run.service /etc/systemd/system/multi-user.target.wants/tonatiuh-first-run.service /etc/systemd/system/tonatiuh-notice.service /etc/systemd/system/tonatiuh-notice.timer /etc/systemd/system/timers.target.wants/tonatiuh-notice.timer $note"
ok() { step=$((step + 1)); printf '%s\t%s\t%s\n' "$step" "$1" "$2" >>"$T/pasos.tsv"; echo "  ✓ $cell $step. $1: $2"; }
finish() { # one row in the result (nothing from the LAN) and, unless KEEP=1, no logs
  local res=$1 det=$2 sec=$((SECONDS - t0)) r=${RESULT:-${RESULTADO:-$here/result-pi-real-${v%.*}.md}}
  # the results file is public: English header, green/red values (result-0.1.md and result-0.2.md keep the Spanish ones they were written with)
  [ -f "$r" ] || printf '# Matrix %s\n\n| Cell | Package | Result | Duration | Evidence |\n|---|---|---|---|---|\n' "${v%.*}" >"$r"
  grep -v "^| $cell |" "$r" >"$r.n"; mv "$r.n" "$r"
  printf '| %s | %s | %s | %d min %02d s | %s |\n' "$cell" "$commit" "$res" $((sec / 60)) $((sec % 60)) "$det" >>"$r"
  [ "$KEEP" = 1 ] || rm -rf "$T"
}
fail() { echo "  ✗ $cell: $1"; finish red "step $((step + 1)): $1"; exit 1; }
# on exit without green (a failure or a script error) after installing: it uninstalls anyway and the Pi is left clean (KEEP=1: no)
remove_prepared() { [ "$PREPARE_IMAGE" = 1 ] && [ -n "${prepared:-}" ] && "${S[@]}" "sudo systemctl disable --now tonatiuh-notice.timer; sudo rm -rf $from_image && sudo systemctl daemon-reload" >/dev/null 2>&1; true; }
clean_up() {
  [ -n "${installed:-}" ] && [ -z "${passed:-}" ] && [ "$KEEP" != 1 ] || { [ "$KEEP" = 1 ] || [ -n "${passed:-}" ] || remove_prepared; return 0; }
  local cli="sh $v/tonatiuh"; [ -z "$image" ] || cli=tonatiuh   # the image deletes its package copy when it finishes
  "${S[@]}" "[ ! -f /opt/tonatiuh/install.json ] || { echo 'borrar datos' >/tmp/respuesta && sudo env TONATIUH_TTY=/tmp/respuesta $cli uninstall --yes --delete-data; }; rm -f /tmp/respuesta ${package##*/}; rm -rf $v" >/dev/null 2>&1 ||
    echo "  ✗ $cell: could not uninstall on exit: clean the Pi by hand"
  remove_prepared
}
trap clean_up EXIT

# the Pi's host key is kept between runs (accept-new: the first time; a changed key stops the cell). A re-flashed Pi has a new key:
# PI_NEW_KEY=1 forgets the old one, on purpose. Hashed (HashKnownHosts): the file does not say the Pi's address
K=$HOME/.cache/tonatiuh-producto/pi-real-known_hosts; touch "$K"; chmod 600 "$K"
[ "$PI_NEW_KEY" != 1 ] || ssh-keygen -q -R "$ip" -f "$K" >/dev/null 2>&1
S=(ssh -q -i "$PI_KEY" -o IdentitiesOnly=yes -o StrictHostKeyChecking=accept-new -o HashKnownHosts=yes -o UserKnownHostsFile="$K" -o ConnectTimeout=10 -o BatchMode=yes "$PI_SSH")
wait_for() { local until_s=$((SECONDS + $1)); shift; until "$@" >/dev/null 2>&1; do [ $SECONDS -lt $until_s ] || return 1; sleep 5; done; }
web() { curl -sk --max-time 20 --resolve "tonatiuh.local:443:$ip" -H "Host: tonatiuh.local" -b "$T/galleta" -c "$T/galleta" "$@"; }
api() { web -H 'Content-Type: application/json' "https://tonatiuh.local/api/v1$1" "${@:2}"; }
healthy() { [ "$(web -o /dev/null -w '%{http_code}' https://tonatiuh.local/)" = 200 ] && api /live -o /dev/null -f; }
pol() { # the FORWARD policy (IPv4): from iptables if it is there; if not, from the nft table iptables-nft uses; with neither, ACCEPT
  "${S[@]}" "sudo env PATH=/usr/sbin:/usr/bin:/sbin:/bin sh -s" <<'POL'
{ command -v iptables >/dev/null && iptables -S FORWARD 2>/dev/null | sed -n "s/^-P FORWARD //p"; } || { nft list chain ip filter FORWARD 2>/dev/null | grep -q "policy drop" && echo DROP || echo ACCEPT; }
POL
}

wait_for 120 "${S[@]}" true || fail "the Pi does not answer over SSH"
if [ -n "$image" ] && [ "$PREPARE_IMAGE" = 1 ]; then
  # without writing the card: the image's files, put on a clean Pi the way build.sh puts them, and reboot
  "${S[@]}" '[ ! -e /opt/tonatiuh ] && ! command -v docker && ! command -v podman' >/dev/null 2>&1 || fail "the Pi is not clean (Tonatiuh or an engine is there)"
  scp -q -i "$PI_KEY" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o HashKnownHosts=yes -o UserKnownHostsFile="$K" "$package" "$here/../sd-image/first-run.sh" \
    "$here/../sd-image/tonatiuh-first-run.service" "$here/../sd-image/tonatiuh-notice.service" "$here/../sd-image/tonatiuh-notice.timer" "$PI_SSH:" || fail "the image's files were not copied"
  pol0=$(pol)   # the FORWARD policy before anything (the first run installs the engine)
  prepared=1
  "${S[@]}" "sudo mkdir -p /opt/tonatiuh-package /usr/local/lib/tonatiuh && sudo tar -xzf ${package##*/} -C /opt/tonatiuh-package --no-same-owner &&
    sudo install -m 755 first-run.sh /usr/local/lib/tonatiuh/ && sudo install -m 644 tonatiuh-first-run.service tonatiuh-notice.service tonatiuh-notice.timer /etc/systemd/system/ &&
    sudo ln -sf /etc/systemd/system/tonatiuh-first-run.service /etc/systemd/system/multi-user.target.wants/ &&
    rm -f ${package##*/} first-run.sh tonatiuh-first-run.service tonatiuh-notice.service tonatiuh-notice.timer" || fail "could not put the image's files in place"
  "${S[@]}" 'sudo reboot' >/dev/null 2>&1; sleep 30
  wait_for 900 "${S[@]}" true || fail "did not come back from the reboot after putting the image's files in place"
fi
if [ -n "$image" ]; then
  "${S[@]}" '[ -x /usr/local/lib/tonatiuh/first-run.sh ]' >/dev/null 2>&1 || fail "the Pi did not boot from the SD image"
else
  "${S[@]}" '[ ! -e /opt/tonatiuh ] && ! command -v docker && ! command -v podman' >/dev/null 2>&1 || fail "the Pi is not clean (Tonatiuh or an engine is there)"
fi
model=$("${S[@]}" "tr -d '\\0' </proc/device-tree/model | sed 's/ Rev.*//'")
codename=$("${S[@]}" '. /etc/os-release; echo $VERSION_CODENAME')
grep -q 'Raspberry Pi' <<<"$model" || fail "it is not a Raspberry Pi"
how="Pi ready and clean"; [ -z "$image" ] || how="Pi ready, booted from the image"
ok "$how" "$model; Raspberry Pi OS $codename; kernel $("${S[@]}" 'uname -r')"

[ -n "${pol0:-}" ] || pol0=$(pol)   # the FORWARD policy before the engine
# from here a red uninstalls — but only what this run put there (audit 0.3, G12): with an already-written card, the Pi is taken
# as ours only once we know its first start is still pending (nobody uses it yet); a Pi in use is never uninstalled
[ -n "$image" ] && [ "$PREPARE_IMAGE" != 1 ] || installed=1
if [ -n "$image" ]; then
  # the image's first run: touching nothing, until the note shows the code (or that it failed)
  ready() { "${S[@]}" "sudo grep -q 'One-time code' $note"; }
  wait_for 1800 ready || fail "the first run did not finish in 30 min: $("${S[@]}" "sudo head -1 $note" 2>/dev/null)"
  "${S[@]}" "sudo grep -qE 'falló|failed' $note" && fail "the first run failed: $("${S[@]}" "sudo head -1 $note")"
  [ "$("${S[@]}" 'systemctl is-enabled tonatiuh-first-run.service 2>/dev/null')" = disabled ] || fail "the first-run unit is still enabled"
  "${S[@]}" '[ ! -e /opt/tonatiuh-package ]' || fail "the package copy was left in /opt/tonatiuh-package"
  "${S[@]}" "sudo grep -Eq 'Certificate fingerprint|[0-9a-f]{64}' $note" || fail "the note does not carry the fingerprint"
  engine=$("${S[@]}" 'sudo docker version --format "docker {{.Server.Version}}"' 2>/dev/null)
  [ -n "$engine" ] || fail "cannot tell which engine it ended up with"
  if [ -z "${installed:-}" ]; then
    wait_for 600 healthy || fail "the home page or /live do not answer"
    [ "$(api /first-run | jq -r .pending)" = true ] || fail "the Pi is already in use (its first run was already finished): not touched"
    installed=1
  fi
  ok "first run of the image" "$engine (installed by the first run); code and fingerprint in /boot/firmware; unit disabled; package copy deleted"
else
scp -q -i "$PI_KEY" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o HashKnownHosts=yes -o UserKnownHostsFile="$K" "$package" "$PI_SSH:" || fail "the package was not copied"
"${S[@]}" "tar xzf ${package##*/} && sudo sh $v/install.sh --yes --install-engine --firewall no" >"$T/instalar.log" 2>&1 ||
  fail "install failed: $(tail -2 "$T/instalar.log" | tr '\n' ' ' | sed 's/[0-9]\{1,3\}\(\.[0-9]\{1,3\}\)\{3\}/<ip>/g')"
grep -qE '^(Listo|Ready): https://' "$T/instalar.log" || fail "install did not say «Listo» or «Ready»"
engine=$("${S[@]}" 'sudo docker version --format "docker {{.Server.Version}}"' 2>/dev/null)
[ -n "$engine" ] || fail "cannot tell which engine it ended up with"
ok "installed" "$engine; install said «Ready»"
fi

wait_for 600 healthy || fail "the home page or /live do not answer"
ok "home page and API" "home page 200 and /api/v1/live 200"

password=$(head -c 18 /dev/urandom | base64 | tr -d '/+=') pin=$(shuf -i 100000-999999 -n 1)
if [ -z "$read_only" ]; then
  code1=$("${S[@]}" 'sudo tonatiuh status' | sed -n 's/.*\(primer arranque\|first start\): \([A-Za-z0-9]\{8\}\).*/\2/p')
  if [ -n "$image" ]; then   # the one in the note on the card has to be the same the core gives
    in_note=$("${S[@]}" "sudo sed -n 's/^One-time code[^:]*: *\([A-Za-z0-9]\{8\}\).*/\1/p' $note")
    [ -n "$in_note" ] && [ "$in_note" = "$code1" ] || fail "the code in /boot/firmware is not the core's"
  fi
  [ -n "$code1" ] || fail "tonatiuh status gave no one-time code"
  token=$(api /first-run/claim -d "{\"code\":\"$code1\"}" | jq -r .token)
  [ -n "$token" ] && [ "$token" != null ] || fail "claiming with the code gave no token"
  r=$(api /first-run/finish -o /dev/null -w '%{http_code}' -d "{\"token\":\"$token\",\"language\":\"es\",\"admin\":{\"user\":\"jefe\",\"password\":\"$password\"},\"pin\":\"$pin\",\"speed\":false}")
  [ "$r" = 204 ] || fail "finishing the first run gave $r"
  how="code claimed, finish 204"
else
  # read-only: no PIN. The wizard requires one, so the account comes from the console (tonatiuh create-admin, which reads the password
  # from a terminal: ssh -tt and it is typed twice) and the executor stays without a PIN: it cannot write to anything
  # each question is answered when it shows up (the freshly installed core takes a while to ask); the password never goes to the log
  coproc CA { timeout 300 "${S[@]}" -tt 'sudo tonatiuh create-admin jefe; echo "create-admin=$?"' 2>&1; }
  ca=${CA_PID:-}   # bash clears it as soon as the coproc ends
  exec {in_fd}<&"${CA[0]}" {out_fd}>&"${CA[1]}"   # copies: bash closes the coproc's own as soon as it ends
  done_code=; asked=0; chunk=
  while IFS= read -r -t 240 -d ':' chunk <&"$in_fd"; do
    case $chunk in
      *Contraseña* | *Repítela* | *Password* | *Repeat*) printf '%s\r' "$password" >&"$out_fd"; asked=$((asked + 1)) ;;
      *create-admin=*) done_code=${chunk##*create-admin=} ;;
    esac
    case $chunk in *create-admin=*) break ;; esac
    printf '%s\n' "$chunk" | tr -d '\r' >>"$T/crear-admin.log"
  done
  # the «create-admin=N» arrives without a «:» after it: it stays in the last chunk, the one read left at the end
  [ -n "$done_code" ] || done_code=$(tr -d '\r' <<<"$chunk" | sed -n 's/.*create-admin=\([0-9]*\).*/\1/p' | head -1)
  exec {in_fd}<&- {out_fd}>&-; wait "$ca" 2>/dev/null
  [ "$asked" = 2 ] && [ "${done_code%%[!0-9]*}" = 0 ] || fail "tonatiuh create-admin did not create the account (it asked for the password $asked times)"
  wait_for 300 healthy || fail "after create-admin, the home page or /live do not answer"
  how="account by tonatiuh create-admin, no PIN"
fi
[ "$(api /session -o /dev/null -w '%{http_code}' -d "{\"user\":\"jefe\",\"password\":\"$password\"}")" = 200 ] || fail "could not log in with the new account"
ok "first run" "$how, session 200"

# executor_inert: no PIN and no configuration beyond the factory one (only the key names; no secret is read)
executor_inert() {
  "${S[@]}" 'sudo test ! -s /opt/tonatiuh/pin/pin.env && sudo python3 -I -c "import json,sys; k=set(json.load(open(\"/opt/tonatiuh/config/executor.json\"))); sys.exit(bool(k - {\"socket\",\"key\",\"secrets\",\"pin\",\"protected\",\"journal\",\"tftp\",\"ownIp\",\"lan\"}))"'
}
if [ -n "$read_only" ]; then
  executor_inert || fail "the executor has a PIN or blocks: aborting without reading the home"
  ok "inert executor" "no PIN and no blocks: it cannot write to any device"
fi

# «On your network» on a real LAN: only counted, what it shows is never kept
count() { api /network/observed | jq '[.. | objects | select(.ip?)] | length' 2>/dev/null || echo 0; }
until_s=$((SECONDS + 300)); n=0
until [ "$n" -ge 1 ]; do n=$(count); [ "$n" -ge 1 ] || { [ $SECONDS -lt $until_s ] || fail "«On your network» empty"; sleep 15; }; done
ok "«On your network»" "$n devices seen (count only)"

if [ -n "$read_only" ]; then
  # ONVIF cameras: only the WS-Discovery Probe (it writes to none)
  # required; REQUIRE_ONVIF=0 only if the wsd fix is missing (Backend b91f9fd: before it, wsd.json came out 0600 and the collector could not read it): then it is noted, not a failure
  until_s=$((SECONDS + 180)); nc=0
  until [ "$nc" -ge 1 ]; do
    nc=$(api /cameras/discover -X POST | jq '.data | length' 2>/dev/null || echo 0)
    [ "$nc" -ge 1 ] || [ $SECONDS -lt $until_s ] || [ "$REQUIRE_ONVIF" = 0 ] || fail "WS-Discovery saw no ONVIF cameras"
    [ "$nc" -ge 1 ] || [ $SECONDS -lt $until_s ] || break
    [ "$nc" -ge 1 ] || sleep 65
  done
  if [ "$nc" -ge 1 ]; then ok "ONVIF cameras" "$nc answered WS-Discovery (count only)"
  else ok "ONVIF cameras" "waiting for the wsd fix (Backend): Tonatiuh saw 0; not required"; fi
  # modem and printer: read-discovery.py looks for them and writes their blocks on the Pi; only «upnp=N ipp=N» comes back here
  scp -q -i "$PI_KEY" -o IdentitiesOnly=yes -o BatchMode=yes -o StrictHostKeyChecking=accept-new -o HashKnownHosts=yes -o UserKnownHostsFile="$K" "$here/read-discovery.py" "$PI_SSH:" || fail "read-discovery.py was not copied"
  # 0.2: the helper logs into the same Pi's API (the password goes through stdin, never on the command line), tests each
  # block and sets it; the collector reloads it live
  found=$(printf '%s\n' "$password" | "${S[@]}" 'python3 -I read-discovery.py jefe; rm -f read-discovery.py')
  [ "$found" = "upnp=1 ipp=1 test-upnp=ok test-ipp=ok" ] || fail "the UPnP modem or the IPP printer: not found or their test failed ($found)"
  # it read: state ok (or warning) and a saved delivery (largestKb); upnp needs two one-minute rounds, ipp reads every 5
  has_read() { api /settings/connectors | jq -e --arg i "$1" '[.. | objects | select(.id? == $i)][0] | (.state == "ok" or .state == "warning") and .largestKb != null' >/dev/null 2>&1; }
  for c in upnp ipp internet; do
    wait_for 600 has_read "$c" || fail "connector $c did not read in 10 min ($(api /settings/connectors | jq -r --arg i "$c" '[.. | objects | select(.id? == $i)][0] | "state \(.state), delivers \(if .largestKb == null then "none" else "yes" end)"' 2>/dev/null))"
  done
  # probes: without inventory it has nobody to measure. Backend will make it measure the default route's gateway; until then,
  # REQUIRE_PROBES=0 notes it without requiring it (no devices are approved to force it: the cell tests what a new user lives)
  if [ "$REQUIRE_PROBES" = 1 ]; then
    wait_for 300 has_read probes || fail "probes did not read in 5 min ($(api /settings/connectors | jq -r '[.. | objects | select(.id? == "probes")][0] | "state \(.state)"' 2>/dev/null))"
    # without inventory it measures 1 target, the gateway: its source's note says so and its latency comes out as a metric
    source_note=$(api /settings/sources | jq -r '[.. | objects | select(.id? == "probes")][0].note // empty' 2>/dev/null)
    [ "$source_note" = source.probes.gateway ] || fail "the probes source does not say it measures the gateway (note «$source_note»)"
    has_metric() { api /operations/metrics | jq -e 'index("net.gateway.latency") != null' >/dev/null 2>&1; }
    wait_for 120 has_metric || fail "no net.gateway.latency metric"
    probes="probes read (1 target, the gateway: note source.probes.gateway and metric net.gateway.latency)"
  else
    probes="probes waiting for the Backend fix ($(api /settings/connectors | jq -r '[.. | objects | select(.id? == "probes")][0].state' 2>/dev/null))"
  fi
  ok "read connectors" "upnp, ipp and internet read (state and saved delivery); $probes"
fi

h=$(api /operations/host)
[ "$(jq -r .isRaspberryPi <<<"$h")" = true ] || fail "the host connector does not recognize the Raspberry Pi"
temp=$(jq -r '.temperature // empty' <<<"$h"); [ -n "$temp" ] || fail "the host connector gives no temperature"
under=$(jq -r '.undervoltageNow' <<<"$h"); since=$(jq -r '.undervoltageSinceBoot' <<<"$h")
# «now» comes from the hwmon alarm (rpi_volt); «since boot» only exists with get_throttled (old kernels): it may be null
[ "$under" = true ] || [ "$under" = false ] || fail "the host connector does not give the current undervoltage"
ok "host connector" "isRaspberryPi; temperature $temp °C; undervoltage now: $under (expected without its power supply), since boot: $since"

if [ -z "$read_only" ]; then
boot1=$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id')
"${S[@]}" 'sudo reboot' >/dev/null 2>&1; sleep 30
wait_for 900 "${S[@]}" true || fail "did not come back from the reboot"
boot2=$("${S[@]}" 'cat /proc/sys/kernel/random/boot_id')
[ -n "$boot2" ] && [ "$boot1" != "$boot2" ] || fail "the Pi did not really reboot (same boot_id)"
wait_for 900 healthy || fail "after the reboot, the home page or /live do not answer"
[ "$(api /session -o /dev/null -w '%{http_code}' -d "{\"user\":\"jefe\",\"password\":\"$password\"}")" = 200 ] || fail "after the reboot the account created does not log in"
[ "$(api /first-run | jq -r .pending)" = false ] || fail "after the reboot the first run was pending again"
ok "reboot" "boot_id ${boot1:0:8} → ${boot2:0:8}; the account logs in; wizard closed"
fi
[ -z "$read_only" ] || executor_inert || fail "at the end, the executor has a PIN or blocks"

"${S[@]}" 'sed -n "s/^  {\"type\": \"\([a-z]*\)\", \"value\": \"\([^\"]*\)\"},$/\1 \2/p" /opt/tonatiuh/install.json' >"$T/manifiesto.txt"
[ -s "$T/manifiesto.txt" ] || fail "could not read the manifest"
# with the written image, the engine was already there when the cell started: the policy from before is the one the installer recorded
if [ -n "$image" ] && [ "$PREPARE_IMAGE" != 1 ]; then a=$(sed -n 's/^\(policy\|politica\) iptables:FORWARD://p' "$T/manifiesto.txt"); [ -z "$a" ] || pol0=$a; fi
"${S[@]}" "echo 'borrar datos' >/tmp/respuesta && sudo env TONATIUH_TTY=/tmp/respuesta tonatiuh uninstall --yes --delete-data; rm -f /tmp/respuesta ${package##*/}; rm -rf $v" >"$T/desinstalar.log" 2>&1 ||
  fail "uninstall failed"
# manifest types: the English ones (0.4) and the Spanish ones of older installers
leftover=$("${S[@]}" 'while read -r kind value; do
    case $kind in
      file | archivo | dir | state | estado) sudo test ! -e "$value" || echo x ;;
      group | grupo) ! grep -q "^$value:" /etc/group || echo x ;;
      package | paquete | dependency | arrastre) dpkg-query -W -f "\${Status}" "${value#*:}" 2>/dev/null | grep -q "ok installed" && echo x ;;   # on a clean Pi, nothing depends on the dependencies
    esac
  done; true' <"$T/manifiesto.txt" | wc -l) || fail "could not check what was left: SSH failed"
[ "$leftover" = 0 ] || fail "uninstall left $leftover manifest items"
# without a reboot: neither docker0 nor anything of dockerd (on the clean Pi, DOCKER-USER is not the user's either; only lines are counted),
# and the FORWARD policy as before installing
# as root and with /usr/sbin in PATH: iptables and nft live there, and without it «command -v» failed and the check was skipped
docker_net=$("${S[@]}" "sudo env PATH=/usr/sbin:/usr/bin:/sbin:/bin sh -s" <<'CHECK' | wc -l
ip link show docker0 2>/dev/null | head -1
for i in iptables ip6tables; do command -v $i >/dev/null || continue; for t in filter nat raw mangle; do $i -t $t -S 2>/dev/null | grep -i docker; done; done
command -v nft >/dev/null && nft list ruleset 2>/dev/null | grep -i docker; true
CHECK
) || fail "could not check what was left: SSH failed"
# with the image, the engine is not Tonatiuh's: it stays, and its network with it
if [ -n "$image" ] && ! grep -qE '^(package|paquete) [a-z]*:(docker\.io|docker-ce|docker|moby-engine)$' "$T/manifiesto.txt"; then docker_net=0; fi
[ "$docker_net" = 0 ] || fail "uninstall left $docker_net lines of Docker's network without a reboot"
pol1=$(pol); [ "$pol1" = "$pol0" ] || fail "the FORWARD policy was left at $pol1 (before installing: $pol0)"
remaining=$("${S[@]}" 'command -v docker >/dev/null && for o in "ps -a" images "volume ls" "network ls"; do sudo docker $o -q --filter label=project=tonatiuh-product; done; true' | wc -l) || fail "could not check what was left: SSH failed"
[ "$remaining" = 0 ] || fail "$remaining containers, images, volumes or networks were left"
ok "uninstalled and the Pi clean" "$(wc -l <"$T/manifiesto.txt") manifest items, none left; no docker0 or Docker rules; FORWARD at $pol1, as before"

[ "$step" = "$total" ] || fail "only $step of $total steps happened"
remove_prepared   # with PREPARE_IMAGE=1, the image's files are removed: the Pi is left as it was
passed=1; echo "  ✓ $cell: green"
finish green "$(cut -f3 "$T/pasos.tsv" | paste -sd ';' | sed 's/|/\//g' | cut -c1-400)"
