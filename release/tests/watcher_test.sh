#!/bin/bash
# The mosquitto watcher with a fake mosquitto: it acknowledges what it already read at startup, reloads (SIGHUP) when the core
# changes agents.json or the certificate, acknowledges each «changed» in applied.json and exits if mosquitto dies.
set -u
V=$(cd "$(dirname "$0")/.." && pwd)/images/mosquitto/watcher.sh
tmp=$(mktemp -d); trap 'kill $pid 2>/dev/null; rm -rf "$tmp"' EXIT
failures=0; ok() { echo "  ✓ $1"; }; bad() { echo "  ✗ $1"; failures=$((failures + 1)); }
mkdir -p "$tmp/agentes" "$tmp/mqtt"
cat >"$tmp/mosquitto" <<'M'
#!/bin/sh
trap 'echo hup >>"$LOG"' HUP
echo start >>"$LOG"
while [ ! -f "$KILL" ]; do sleep 0.2; done
M
chmod +x "$tmp/mosquitto"
export LOG=$tmp/log KILL=$tmp/kill AGENTS=$tmp/agentes MQTT=$tmp/mqtt MOSQUITTO=$tmp/mosquitto INTERVAL=0.3
wait_for() { for _ in $(seq 50); do eval "$1" && return 0; sleep 0.1; done; return 1; }
echo '{"changed":"2026-12-04T10:00:00Z","agents":[]}' >"$tmp/agentes/agents.json"; echo cert1 >"$tmp/mqtt/server.crt"
sh "$V" & pid=$!
wait_for 'grep -q 2026-12-04T10:00:00Z "$tmp/agentes/applied.json" 2>/dev/null' && ok "acknowledges what it read at startup" || bad "no initial acknowledgement"
wait_for '[ "$(grep -c . "$LOG")" -ge 1 ]'; [ "$(grep -c hup "$LOG")" = 0 ] && ok "no reload at startup" || bad "reloaded too much"
echo '{"changed":"2026-12-04T11:00:00Z","agents":[{"user":"a","hash":"h"}]}' >"$tmp/agentes/.n"; mv "$tmp/agentes/.n" "$tmp/agentes/agents.json"
wait_for 'grep -q 2026-12-04T11:00:00Z "$tmp/agentes/applied.json"' && wait_for 'grep -q hup "$LOG"' && ok "new agents: reloads and acknowledges" || bad "did not reload or acknowledge: $(cat "$LOG" "$tmp/agentes/applied.json")"
grep -q '"applied":' "$tmp/agentes/applied.json" && ok "the acknowledgement says when" || bad "acknowledgement: $(cat "$tmp/agentes/applied.json")"
n=$(grep -c hup "$LOG"); echo cert2 >"$tmp/mqtt/server.crt"
wait_for '[ "$(grep -c hup "$LOG")" -gt '"$n"' ]' && ok "certificate renewed: reloads" || bad "did not reload with the certificate"
touch "$KILL"
wait_for '! kill -0 $pid 2>/dev/null' && ok "if mosquitto dies, the watcher does too (and the engine restarts it)" || bad "the watcher is still alive"
# the old variable names still work
rm -f "$KILL" "$tmp/agentes/applied.json"
env -u AGENTS -u INTERVAL AGENTES="$tmp/agentes" CADA=0.3 sh "$V" & pid=$!
wait_for 'grep -q 2026-12-04T11:00:00Z "$tmp/agentes/applied.json" 2>/dev/null' && ok "AGENTES and CADA, the old names, still work" || bad "the old names AGENTES and CADA no longer work"
touch "$KILL"; wait_for '! kill -0 $pid 2>/dev/null'
echo; [ "$failures" -eq 0 ] && echo "watcher: all green" || echo "watcher: $failures red"; [ "$failures" -eq 0 ]
