#!/bin/sh
# Starts mosquitto and watches it: when the core changes agents.json (with the passwd and the ACL) or renews the 8883 certificate,
# it reloads it with SIGHUP and acknowledges agents.json's «changed» in applied.json (the core reads it). If mosquitto dies, it exits.
# AGENTS and INTERVAL (for the tests) also take their old names, AGENTES and CADA.
AGENTS=${AGENTS:-${AGENTES:-/agents}} MQTT=${MQTT:-/mqtt} INTERVAL=${INTERVAL:-${CADA:-5}}
${MOSQUITTO:-/usr/sbin/mosquitto -c /etc/tonatiuh/mosquitto.conf} &
m=$!
trap 'kill -TERM $m 2>/dev/null' TERM INT
seen=
while kill -0 "$m" 2>/dev/null; do
  now=$(cat "$AGENTS/agents.json" "$MQTT/server.crt" 2>/dev/null | cksum)
  if [ "$now" != "$seen" ]; then
    [ -z "$seen" ] || kill -HUP "$m"   # what was there at startup it already read
    c=$(sed -n 's/.*"changed": *"\([^"]*\)".*/\1/p' "$AGENTS/agents.json" 2>/dev/null)
    if [ -n "$c" ]; then
      printf '{"changed":"%s","applied":"%s"}\n' "$c" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >"$AGENTS/.applied.new" &&
        mv "$AGENTS/.applied.new" "$AGENTS/applied.json"
    fi
    seen=$now
  fi
  sleep "$INTERVAL"
done
wait "$m"
