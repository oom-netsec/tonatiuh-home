#!/bin/bash
# A freshly installed engine takes a while to answer (Alpine: OpenRC starts dockerd and returns before it is ready):
# the installer waits for it to answer instead of giving up at the first try.
source "$(dirname "$0")/common.sh"
echo "slow engine"
setup alpine-3.23; rm -rf "$SYS/run/systemd"; : >"$STATE/packages"
# docker exists once installed, but its daemon answers only from the third question on
printf '#!/bin/bash\necho "docker $*" >>"$LOG"; grep -qx docker "$STATE/packages" 2>/dev/null || exit 127\ncase "$1 ${2:-}" in "version "*) n=$(( $(cat "$STATE/v" 2>/dev/null || echo 0) + 1 )); echo $n >"$STATE/v"; [ $n -ge 3 ] || exit 1; echo 27.0.0;; esac; exit 0\n' >"$FAKES/docker"
fake apk 'case "$1" in add) echo "$2" >>"$STATE/packages";; info) cat "$STATE/packages";; esac; exit 0'
fake sleep 'exit 0'
if tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1; then ok "waits for the daemon and goes on"; else fail "gave up: $(grep tonatiuh: "$tmp/s")"; fi
finish "slow engine"
