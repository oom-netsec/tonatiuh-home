#!/bin/bash
# The UI against this repo's real core, collector and executor, with fake devices. Usage: npm run real [-- playwright arguments]
# Everything runs in its own network namespace with no way out: neither the home nor the internet exist in there (for the services or
# for Chromium), and in its own process namespace: when it ends, for whatever reason, nothing is left running. Addresses are
# documentation ones; keys and PIN are random each time. BACKEND=folder rehearses with another backend.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")/.."
if [ "${1:-}" = --inside ]; then
  shift
  ip link set lo up
  for i in 1 2 3 4 5 10 50 51 52 71 76 99; do ip addr add "192.0.2.$i/32" dev lo; done # the others do not answer
  ip addr add 1.1.1.1/32 dev lo
  ip route add unreachable default metric 1 # and that is known at once
  echo "0 0" >/proc/sys/net/ipv4/ping_group_range
  printf '127.0.0.1 localhost us.mqtt.bambulab.com api.bambulab.com public-cdn.bblmw.com\n' >"$REHEARSAL/hosts"
  mount --bind "$REHEARSAL/hosts" /etc/hosts
  exec node_modules/.bin/playwright test -c playwright.real.config.ts "$@"
fi
# shellcheck source=../../release/env.sh
source ../release/env.sh
command -v go >/dev/null || { echo "real: go is missing" >&2; exit 1; }
BACKEND=$(readlink -f "${BACKEND:-../backend}") # another backend/ folder, to rehearse before integrating it
REHEARSAL=$(mktemp -d "${TMPDIR:-/tmp}/tona.XXXXXX"); export REHEARSAL # short: the sockets go there
trap 'rm -rf "$REHEARSAL"' EXIT
printf '{"Replace":{"%s/cmd/devices/main.go":"%s/rehearsal/devices.go"}}' "$BACKEND" "$PWD" >"$REHEARSAL/overlay.json"
(cd "$BACKEND" && go build -mod=readonly -overlay "$REHEARSAL/overlay.json" -o "$REHEARSAL/bin/" ./cmd/core ./cmd/collector ./cmd/executor ./cmd/devices)
[ -n "${NO_BUILD:-${SIN_COMPILAR:-}}" ] || npm run build >"$REHEARSAL/build.log" 2>&1 || { cat "$REHEARSAL/build.log"; exit 1; }
unshare -rmnpf --kill-child --mount-proc bash rehearsal/real.sh --inside "$@"
