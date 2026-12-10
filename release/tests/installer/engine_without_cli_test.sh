#!/bin/bash
# The engine got installed but without what it needs (Debian 13 without docker-cli, or without compose): the installer stops with
# an error that says what is missing, and does not go on half done (it loads no images and writes no configuration).
source "$(dirname "$0")/common.sh"
echo "engine without CLI"
check() { # name, what the error must say
  fake sleep 'exit 0'
  if tonatiuh instalar --si --instalar-motor --cortafuegos no >"$tmp/s" 2>&1; then fail "$1: went on as if nothing happened"; return; fi
  grep -qF "$2" "$tmp/s" && ok "$1: «$2»" || fail "$1: $(grep tonatiuh: "$tmp/s")"
  ! grep -q '^docker load' "$LOG" && [ ! -e "$ROOT/compose.yml" ] && ok "$1: did not go on half done" || fail "$1: went on half done"
}
setup debian-13; rm -f "$FAKES/docker"   # apt installs docker.io, but the docker command does not show up
check "without the docker command" "no está la orden docker"
setup debian-13; with_docker 27.3.1   # the daemon answers, but compose does not
fake docker 'case "$1 ${2:-}" in "version "*) cat "$STATE/docker";; "compose version") exit 1;; esac; exit 0'
rm -f "$STATE/docker"; fake apt-get 'case "$1" in install) echo 27.3.1 >"$STATE/docker";; esac; exit 0'
check "without compose" "falta «docker compose»"
finish "engine without CLI"
