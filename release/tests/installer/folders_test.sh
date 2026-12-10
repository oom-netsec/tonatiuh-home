#!/bin/bash
# What Backend 0.1 needs on disk: folders with their owner and group, the agents' files so mosquitto starts,
# and «tonatiuh crear-admin» with the core stopped.
source "$(dirname "$0")/common.sh"
echo "folders and create-admin"
setup debian-13; with_docker
tonatiuh instalar --si --cortafuegos no >"$tmp/s" 2>&1 || { fail "install failed"; cat "$tmp/s"; }
while read -r path owner mode; do
  [ -d "$ROOT/$path" ] || { fail "missing $path"; continue; }
  grep -qx "chown $owner $ROOT/$path" "$LOG" && [ "$(stat -c %a "$ROOT/$path")" = "$mode" ] && ok "$path: $owner $mode" ||
    fail "$path: $(grep " $ROOT/$path\$" "$LOG" | grep chown) $(stat -c %a "$ROOT/$path"), expected $owner $mode"
done <<'C'
pin 2003:2003 700
mqtt 2001:2006 2750
agents 2001:2006 2770
settings 2001:2002 2750
archives 2001:2001 700
wsd 2007:2107 2770
C
for f in agents.passwd agents.acl; do
  [ -f "$ROOT/agents/$f" ] && [ "$(stat -c %a "$ROOT/agents/$f")" = 640 ] && grep -qxE "chown 2001:2006 $ROOT/agents/$f\\.[A-Za-z0-9]{6}" "$LOG" &&
    ok "agents/$f empty, 0640, so mosquitto starts" || fail "agents/$f"
done
grep -q '"announce": "tonatiuh.local"' "$ROOT/config/discovery.json" && ok "without avahi, discovery announces tonatiuh.local" || fail "discovery.json: $(cat "$ROOT/config/discovery.json")"
: >"$LOG"; tonatiuh crear-admin boss >/dev/null 2>&1 || fail "create-admin failed"
grep 'compose' "$LOG" | grep -v 'compose version' | grep -n . | sed 's/--env-file [^ ]* -f [^ ]* //' >"$tmp/order"
grep -q '1:.*compose stop core' "$tmp/order" && grep -q '2:.*compose run --rm --no-deps core -create-admin boss' "$tmp/order" &&
  grep -q '3:.*compose start core' "$tmp/order" && ok "create-admin: stops the core, creates and starts it again" || fail "create-admin: $(cat "$tmp/order")"
if tonatiuh crear-admin >/dev/null 2>&1; then fail "create-admin without a user should fail"; else ok "create-admin asks for the user"; fi
setup debian-13; with_docker; mkdir -p "$SYS/etc/avahi/services"
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "install with avahi failed"
grep -q '"announce": ""' "$ROOT/config/discovery.json" && ok "with avahi, discovery does not announce" || fail "with avahi: $(cat "$ROOT/config/discovery.json")"
! grep -q '^chcon' "$LOG" && ok "without SELinux, nothing is labelled" || fail "chcon without SELinux"
grep -qx 'SELINUX_TMPFS=' "$ROOT/tonatiuh.env" && ok "without SELinux, the tmpfs have no label" || fail "tonatiuh.env: $(grep SELINUX "$ROOT/tonatiuh.env")"
setup fedora-45; echo 5.4.0 >"$STATE/podman"; mkdir -p "$SYS/sys/fs/selinux"; echo 1 >"$SYS/sys/fs/selinux/enforce"
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "install with SELinux failed"
grep -qx 'SELINUX_TMPFS=,context=system_u:object_r:container_file_t:s0' "$ROOT/tonatiuh.env" && ok "with SELinux, the sockets' tmpfs get the container label" || fail "with SELinux: $(grep SELINUX "$ROOT/tonatiuh.env")"
grep -qx "chcon -R -t container_file_t $ROOT" "$LOG" && ok "with SELinux, the whole root gets the container label (Podman does not apply the compose «z»)" || fail "no chcon: $(grep chcon "$LOG")"
setup alpine-3.23; rm -rf "$SYS/run/systemd"; with_docker
tonatiuh instalar --si --cortafuegos no >/dev/null 2>&1 || fail "alpine: install failed"
grep -q 'need net docker' "$SYS/etc/init.d/tonatiuh" && ok "OpenRC: need docker (starts it even if it is not in the runlevel)" || fail "OpenRC: $(grep depend "$SYS/etc/init.d/tonatiuh")"
finish "folders and create-admin"
