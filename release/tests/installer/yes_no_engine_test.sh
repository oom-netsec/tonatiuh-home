#!/bin/bash
# audit 0.5 S15: --yes answers the installer's questions, it does not install an engine: with no engine (or one in the image that does not
# answer) and no --install-engine, «install --yes» stops before touching anything and runs no package manager.
source "$(dirname "$0")/common.sh"
echo "--yes without --install-engine"
setup debian-13; rm -f "$STATE/docker"   # the docker command is there, but the engine does not answer
if tonatiuh install --yes --firewall no >"$tmp/s" 2>&1; then fail "it installed with no engine and no --install-engine"; else
  grep -q -- '--install-engine' "$tmp/s" && ok "no engine, --yes: «Cannot install», naming --install-engine" || fail "no engine, --yes: $(tail -3 "$tmp/s")"; fi
! grep -qE '^(apt-get|dnf|apk|pacman)' "$LOG" && ok "no package manager run" || fail "it ran: $(grep -E '^(apt-get|dnf|apk|pacman)' "$LOG" | head -3)"
setup debian-13; rm -f "$STATE/docker"; fake apt-get 'case "$1" in install) echo 27.3.1 >"$STATE/docker";; esac; exit 0'
tonatiuh install --yes --install-engine --firewall no >"$tmp/s" 2>&1; grep -q '^apt-get .*install' "$LOG" && ok "with --install-engine it does install one" || fail "--install-engine: $(tail -3 "$tmp/s")"
finish "--yes without --install-engine"
