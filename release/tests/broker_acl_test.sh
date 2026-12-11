#!/bin/bash
# Audit 0.4, M3: the broker's ACL lets the collector's MQTT user (recolector) read the agents' v2 topics, tonatiuh/agent/#, which
# the core hands out on enroll and rotate, and the v1 topics, tonatiuh/agente/#, until 1.0. Nothing else may be read or written.
set -u
acl=$(cd "$(dirname "$0")/../.." && pwd)/release/images/mosquitto/acl; failures=0
ok() { echo "  ✓ $1"; }; bad() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "broker ACL"
rules=$(awk '/^user recolector$/ { on = 1; next } /^user / { on = 0 } on && /^topic / { print }' "$acl")
grep -qx 'topic read tonatiuh/agent/#' <<<"$rules" && ok "the collector reads the v2 topics (tonatiuh/agent/#)" || bad "no read of tonatiuh/agent/#: $rules"
grep -qx 'topic read tonatiuh/agente/#' <<<"$rules" && ok "and the v1 topics until 1.0 (tonatiuh/agente/#)" || bad "no read of tonatiuh/agente/#: $rules"
[ "$(grep -c . <<<"$rules")" = 2 ] && ! grep -qE '^topic (write|readwrite)|^topic [^ ]+$' <<<"$rules" && ok "nothing else, and no write" || bad "other rules: $rules"
echo; [ "$failures" = 0 ] && echo "broker ACL: all green" || echo "broker ACL: $failures red"; [ "$failures" = 0 ]
