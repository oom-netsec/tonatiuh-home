#!/bin/bash
# --plan and saying «no» touch nothing: neither system files nor commands that change something.
source "$(dirname "$0")/common.sh"
echo "plan touches nothing"
for d in debian-13 fedora-45 alpine-3.23; do
  setup "$d"; with_docker; echo firewalld >"$STATE/firewall"; mkdir -p "$SYS/etc/avahi/services"
  before=$(snapshot)
  tonatiuh instalar --plan >/dev/null 2>&1 || fail "$d: --plan failed"
  [ "$(snapshot)" = "$before" ] && ok "$d: --plan changes no files" || fail "$d: --plan changed files"
  [ -z "$(mutations)" ] && ok "$d: --plan runs no changes" || fail "$d: --plan ran: $(mutations)"
  echo n >"$TONATIUH_TTY"
  if tonatiuh instalar >/dev/null 2>&1; then fail "$d: with «no» it should exit with an error"; fi
  [ "$(snapshot)" = "$before" ] && [ -z "$(mutations)" ] && ok "$d: with «no» neither" || fail "$d: with «no» it touched something"
done
finish "plan touches nothing"
