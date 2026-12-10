#!/bin/bash
# 0.4 (glossary «host folders», «host files», «Host secrets», «tonatiuh.env and compose variables», «Host names the CLI writes»): a
# fresh install lays out the host in English, and nothing under its 0.3 names.
source "$(dirname "$0")/common.sh"
echo "host layout"
preparar debian-13; con_docker
tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || { mal "install failed"; cat "$tmp/s"; }

for d in secrets data anchor archives agents mqtt settings pin wsd store executor edge mosquitto syslog config compose backups \
  secrets/core secrets/collector secrets/executor secrets/go2rtc secrets/mosquitto; do
  [ -d "$RAIZ/$d" ] || mal "missing folder $d"
done
for f in install.json tonatiuh.env config/core.json config/collector.json config/executor.json config/discovery.json \
  config/core.json.installed config/baked.env compose/compose.yml secrets/core/collector-key secrets/core/executor-key \
  secrets/collector/core-key secrets/collector/collector.env secrets/executor/core-key secrets/executor/executor.env \
  secrets/executor/protected.json secrets/go2rtc/cameras.yaml secrets/mosquitto/passwd agents/agents.passwd agents/agents.acl; do
  [ -f "$RAIZ/$f" ] || mal "missing file $f"
done
viejos=$(cd "$RAIZ" && ls -d secretos datos ancla copias agentes ajustes almacen ejecutor puerta respaldos instalacion.json \
  config/nucleo.json config/horneado.env secretos/nucleo 2>/dev/null)
[ -z "$viejos" ] && bien "the folders and files have their English names, none of the 0.3 ones" || mal "0.3 names: $viejos"
diff -q "$RAIZ/secrets/core/collector-key" "$RAIZ/secrets/collector/core-key" >/dev/null && bien "the core↔collector key is the same on both sides" || mal "collector key"

# the manifest: {"version", "items": [{"type", "value"}]}
grep -q '^{"version": "0.1.0", "items": \[$' "$RAIZ/install.json" && grep -q '^  {"type": "dir", "value": ' "$RAIZ/install.json" &&
  grep -q '^  {"type": "image", "value": "tonatiuh-product/core:0.1.0"},$' "$RAIZ/install.json" &&
  grep -q '^  {"type": "done", "value": "complete"},$' "$RAIZ/install.json" && bien "install.json: items with type and value" || mal "install.json: $(head -5 "$RAIZ/install.json")"

# tonatiuh.env: the English variables
for v in TONATIUH_VERSION TONATIUH_ROOT IP_LAN LAN_NETWORK NAME TZ NETWORK_BASE HTTPS_PORT HTTP_PORT SYSLOG_PORT WEBRTC_PORT \
  MQTT_PORT AGENTS_MQTT_PORT HTTPS_COLON SELINUX_TMPFS TONATIUH_ENGINE LIMIT; do
  grep -q "^$v=" "$RAIZ/tonatiuh.env" || mal "tonatiuh.env lacks $v"
done
grep -qE '^(PUERTO_|RED_|NOMBRE|DOS_PUNTOS|LIMITAR|TONATIUH_RAIZ|TONATIUH_MOTOR)' "$RAIZ/tonatiuh.env" && mal "tonatiuh.env has 0.3 names: $(cat "$RAIZ/tonatiuh.env")" || bien "tonatiuh.env: English variables only"

# the configuration, baked from site/*.json
grep -q '"listen": "0.0.0.0:8080"' "$RAIZ/config/core.json" && grep -q '"hosts": \["192.0.2.10", "tonatiuh.local", "127.0.0.1"\]' "$RAIZ/config/core.json" &&
  grep -q '"trustedProxies": \["172.31.250.16/28"\]' "$RAIZ/config/core.json" && bien "config/core.json baked with this machine's values" || mal "core.json: $(cat "$RAIZ/config/core.json")"
grep -q '"announce": "tonatiuh.local"' "$RAIZ/config/discovery.json" && bien "discovery.json: announces tonatiuh.local without avahi" || mal "discovery.json: $(cat "$RAIZ/config/discovery.json")"
grep -q '"lan": \["192.0.2.0/24"\]' "$RAIZ/config/executor.json" && bien "executor.json: the LAN network" || mal "executor.json: $(cat "$RAIZ/config/executor.json")"
grep -q '^IP_LAN=192.0.2.10$' "$RAIZ/config/baked.env" && bien "config/baked.env" || mal "baked.env"

# images, compose and the unit
grep -qx 'docker load -q -i .*' "$LOG" && grep -q 'tonatiuh-product/mosquitto:0.1.0 -c' "$LOG" && bien "images tonatiuh-product/*" || mal "images: $(grep -E 'docker (load|run)' "$LOG")"
grep -q '^  core:$' "$RAIZ/compose/compose.yml" && bien "compose: service core" || mal "compose services"
grep -q 'tonatiuh limit$' "$SIS/etc/systemd/system/tonatiuh.service" && bien "the unit calls «tonatiuh limit»" || mal "unit"

# uninstall reads the new manifest
echo "delete data" >"$TONATIUH_TTY"; s=$(env LANG=C sh "$PAQ/tonatiuh" uninstall --yes --delete-data 2>&1)
grep -q "Uninstalled, data included." <<<"$s" && [ ! -e "$RAIZ" ] && bien "uninstall --delete-data leaves nothing" || mal "uninstall: $s"
fin "host layout"
