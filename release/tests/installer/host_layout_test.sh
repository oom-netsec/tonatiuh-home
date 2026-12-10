#!/bin/bash
# 0.4 (glossary «host folders», «host files», «Host secrets», «tonatiuh.env and compose variables», «Host names the CLI writes»): a
# fresh install lays out the host in English, and nothing under its 0.3 names.
source "$(dirname "$0")/common.sh"
echo "host layout"
setup debian-13; with_docker
tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || { fail "install failed"; cat "$tmp/s"; }

for d in secrets data anchor archives agents mqtt settings pin wsd store executor edge mosquitto syslog config compose backups \
  secrets/core secrets/collector secrets/executor secrets/go2rtc secrets/mosquitto; do
  [ -d "$ROOT/$d" ] || fail "missing folder $d"
done
for f in install.json tonatiuh.env config/core.json config/collector.json config/executor.json config/discovery.json \
  config/core.json.installed config/baked.env compose/compose.yml secrets/core/collector-key secrets/core/executor-key \
  secrets/collector/core-key secrets/collector/collector.env secrets/executor/core-key secrets/executor/executor.env \
  secrets/executor/protected.json secrets/go2rtc/cameras.yaml secrets/mosquitto/passwd agents/agents.passwd agents/agents.acl; do
  [ -f "$ROOT/$f" ] || fail "missing file $f"
done
old=$(cd "$ROOT" && ls -d secretos datos ancla copias agentes ajustes almacen ejecutor puerta respaldos instalacion.json \
  config/nucleo.json config/horneado.env secretos/nucleo 2>/dev/null)
[ -z "$old" ] && ok "the folders and files have their English names, none of the 0.3 ones" || fail "0.3 names: $old"
diff -q "$ROOT/secrets/core/collector-key" "$ROOT/secrets/collector/core-key" >/dev/null && ok "the core↔collector key is the same on both sides" || fail "collector key"

# the manifest: {"version", "items": [{"type", "value"}]}
grep -q '^{"version": "0.1.0", "items": \[$' "$ROOT/install.json" && grep -q '^  {"type": "dir", "value": ' "$ROOT/install.json" &&
  grep -q '^  {"type": "image", "value": "tonatiuh-product/core:0.1.0"},$' "$ROOT/install.json" &&
  grep -q '^  {"type": "done", "value": "complete"},$' "$ROOT/install.json" && ok "install.json: items with type and value" || fail "install.json: $(head -5 "$ROOT/install.json")"

# tonatiuh.env: the English variables
for v in TONATIUH_VERSION TONATIUH_ROOT IP_LAN LAN_NETWORK NAME TZ NETWORK_BASE HTTPS_PORT HTTP_PORT SYSLOG_PORT WEBRTC_PORT \
  MQTT_PORT AGENTS_MQTT_PORT HTTPS_COLON SELINUX_TMPFS TONATIUH_ENGINE LIMIT; do
  grep -q "^$v=" "$ROOT/tonatiuh.env" || fail "tonatiuh.env lacks $v"
done
grep -qE '^(PUERTO_|RED_|NOMBRE|DOS_PUNTOS|LIMITAR|TONATIUH_RAIZ|TONATIUH_MOTOR)' "$ROOT/tonatiuh.env" && fail "tonatiuh.env has 0.3 names: $(cat "$ROOT/tonatiuh.env")" || ok "tonatiuh.env: English variables only"

# the configuration, baked from site/*.json
grep -q '"listen": "0.0.0.0:8080"' "$ROOT/config/core.json" && grep -q '"hosts": \["192.0.2.10", "tonatiuh.local", "127.0.0.1"\]' "$ROOT/config/core.json" &&
  grep -q '"trustedProxies": \["172.31.250.16/28"\]' "$ROOT/config/core.json" && ok "config/core.json baked with this machine's values" || fail "core.json: $(cat "$ROOT/config/core.json")"
grep -q '"announce": "tonatiuh.local"' "$ROOT/config/discovery.json" && ok "discovery.json: announces tonatiuh.local without avahi" || fail "discovery.json: $(cat "$ROOT/config/discovery.json")"
grep -q '"lan": \["192.0.2.0/24"\]' "$ROOT/config/executor.json" && ok "executor.json: the LAN network" || fail "executor.json: $(cat "$ROOT/config/executor.json")"
grep -q '^IP_LAN=192.0.2.10$' "$ROOT/config/baked.env" && ok "config/baked.env" || fail "baked.env"

# images, compose and the unit
grep -qx 'docker load -q -i .*' "$LOG" && grep -q 'tonatiuh-product/mosquitto:0.1.0 -c' "$LOG" && ok "images tonatiuh-product/*" || fail "images: $(grep -E 'docker (load|run)' "$LOG")"
grep -q '^  core:$' "$ROOT/compose/compose.yml" && ok "compose: service core" || fail "compose services"
grep -q 'tonatiuh limit$' "$SYS/etc/systemd/system/tonatiuh.service" && ok "the unit calls «tonatiuh limit»" || fail "unit"

# uninstall reads the new manifest
echo "delete data" >"$TONATIUH_TTY"; s=$(env LANG=C sh "$PKG/tonatiuh" uninstall --yes --delete-data 2>&1)
grep -q "Uninstalled, data included." <<<"$s" && [ ! -e "$ROOT" ] && ok "uninstall --delete-data leaves nothing" || fail "uninstall: $s"
finish "host layout"
