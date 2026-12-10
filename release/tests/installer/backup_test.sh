#!/bin/bash
# tonatiuh backup: nobody else can read it, not even while it is written, it holds everything a restore needs (also the PIN,
# secrets, the MQTT certificate and settings) and, if there are age recipients in core.json, it comes out encrypted.
source "$(dirname "$0")/common.sh"
echo "backup"
setup debian-13; with_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "install failed"
echo "PIN_HASH=x" >"$ROOT/pin/pin.env"; echo "ca" >"$ROOT/mqtt/ca.crt"; echo '{}' >"$ROOT/settings/settings.json"
# 0.2: the connectors' blocks (the core writes them) and their secrets encrypted with their key (in the collector's store)
echo '{}' >"$ROOT/settings/connectors.json"; echo x >"$ROOT/store/connector-secrets"; echo k >"$ROOT/store/connector-secrets.key"
tonatiuh respaldar >"$tmp/s" 2>&1 || fail "backup failed: $(cat "$tmp/s")"
f=$(ls "$ROOT"/backups/tonatiuh-*.tar.gz 2>/dev/null | head -1)
[ -n "$f" ] && [ "$(stat -c %a "$f")" = 600 ] && ok "backup in the clear, for root only (600)" || fail "backup: ${f:-none} $(stat -c %a "$f" 2>/dev/null)"
grep -q '^ *umask 077' <(sed -n '/^cmd_backup() {/,/^}/p' "$PKG/tonatiuh") && ok "umask 077 from the start (never readable half written)" || fail "no umask 077"
for x in pin/pin.env secrets mqtt/ca.crt settings/settings.json settings/connectors.json store/connector-secrets store/connector-secrets.key data config tonatiuh.env; do
  tar -tzf "$f" 2>/dev/null | grep -q "^$x" && ok "holds $x" || fail "lacks $x"
done
# with age recipients: encrypted with the age in the core image, without network
sed -i 's|"recipients": \[\]|"recipients": ["age1test"]|' "$ROOT/config/core.json"; : >"$LOG"
tonatiuh respaldar >"$tmp/s" 2>&1 || fail "encrypted backup failed: $(cat "$tmp/s")"
ls "$ROOT"/backups/tonatiuh-*.tar.gz.age >/dev/null 2>&1 && ok "with recipients, it comes out .age" || fail "no .age: $(ls "$ROOT/backups")"
grep -q -- '--entrypoint /age .*core:0.1.0 -r age1test' "$LOG" && grep -q -- '--network none' "$LOG" && ok "encrypts with the image's age, without network" || fail "age: $(grep run "$LOG")"
[ "$(ls "$ROOT"/backups/*.tar.gz 2>/dev/null | wc -l)" = 1 ] && ok "and leaves no tar in the clear" || fail "left a tar in the clear besides the .age"
finish backup
