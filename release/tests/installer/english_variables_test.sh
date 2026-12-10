#!/bin/bash
# Audit 0.4, N10: the English variables are read, and their 0.3 Spanish names still work as fallbacks until 1.0:
# LAN_NETWORK (RED_LAN) and NETWORK_BASE (RED_BASE) given to install, TONATIUH_RESTART (TONATIUH_REINICIO) for compose's restart policy.
source "$(dirname "$0")/common.sh"
echo "English variables"
setup debian-13; with_docker
LAN_NETWORK=192.0.2.0/25 NETWORK_BASE=172.31.251 tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || { fail "install failed"; cat "$tmp/s"; }
grep -q '^LAN_NETWORK=192.0.2.0/25$' "$ROOT/tonatiuh.env" && ok "LAN_NETWORK given to install is used" || fail "LAN_NETWORK: $(grep LAN_NETWORK "$ROOT/tonatiuh.env")"
grep -q '^NETWORK_BASE=172.31.251$' "$ROOT/tonatiuh.env" && ok "NETWORK_BASE given to install is used" || fail "NETWORK_BASE: $(grep NETWORK_BASE "$ROOT/tonatiuh.env")"
setup debian-13; with_docker
RED_LAN=192.0.2.0/26 RED_BASE=172.31.252 tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || { fail "install failed"; cat "$tmp/s"; }
grep -q '^LAN_NETWORK=192.0.2.0/26$' "$ROOT/tonatiuh.env" && grep -q '^NETWORK_BASE=172.31.252$' "$ROOT/tonatiuh.env" &&
  ok "RED_LAN and RED_BASE (0.3) still work" || fail "0.3 names: $(grep -E 'LAN_NETWORK|NETWORK_BASE' "$ROOT/tonatiuh.env" | tr '\n' ' ')"
# compose gets TONATIUH_RESTART; TONATIUH_REINICIO (0.3) is passed on as TONATIUH_RESTART
: >"$LOG"; TONATIUH_REINICIO=no tonatiuh recover >"$tmp/s" 2>&1
grep -q 'TONATIUH_RESTART=no' "$STATE/compose-env" 2>/dev/null && ok "TONATIUH_REINICIO reaches compose as TONATIUH_RESTART" || fail "restart: $(cat "$STATE/compose-env" 2>/dev/null)"
grep -q 'TONATIUH_RESTART:TONATIUH_REINICIO' "$PKG/tonatiuh" && ok "the 0.3 key TONATIUH_REINICIO in tonatiuh.env becomes TONATIUH_RESTART on update" || fail "ENV_03 lacks TONATIUH_RESTART"
# the SD image's build: TONATIUH_OUTPUT, and TONATIUH_SALIDA (0.3) as its fallback
grep -q 'out=${TONATIUH_OUTPUT:-${TONATIUH_SALIDA:-$out}}' "$REPO/release/sd-image/build.sh" && ok "sd-image/build.sh: TONATIUH_OUTPUT, then TONATIUH_SALIDA" || fail "sd-image/build.sh output variable"
finish "English variables"
