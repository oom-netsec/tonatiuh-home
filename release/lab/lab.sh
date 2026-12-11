#!/bin/bash
# The vendor lab: real vendor systems in VMs or containers, on an isolated simulated network, for the read-only connectors.
# Usage: lab.sh <target> [up|smoke|down|all]   (all, the default: up, smoke and down; KEEP=1 leaves it running after «all»)
# Targets: openwrt routeros opnsense unifi omada snmp. See README.md for what each one proves and what it needs.
set -uo pipefail
aqui=$(cd "$(dirname "$0")" && pwd)
TARGET=${1:-}; accion=${2:-all}
[ -f "$aqui/targets/$TARGET.sh" ] && [ -n "$TARGET" ] || { echo "lab.sh: unknown target: ${TARGET:-(none)} (see README.md)" >&2; exit 2; }
# shellcheck source=release/lab/common.sh
. "$aqui/common.sh"
# shellcheck disable=SC1090
. "$aqui/targets/$TARGET.sh"
# Ctrl-C or TERM while it starts or runs: what this run started is stopped (down_all checks each pid is still ours)
stop() { trap - INT TERM; echo "lab: $TARGET interrupted: stopping what it started" >&2; down_all; exit 130; }
case $accion in
  up) estado; trap stop INT TERM; up ;;
  smoke) estado; smoke ;;
  down) down_all ;;
  all)
    estado; trap stop INT TERM
    inicio=$SECONDS
    up && smoke; rc=$?
    [ "${KEEP:-}" = 1 ] || down_all
    [ "$rc" = 0 ] && echo "lab: $TARGET green ($(( (SECONDS - inicio) / 60 )) min)" || echo "lab: $TARGET red"
    exit "$rc" ;;
  *) echo "lab.sh: unknown action: $accion" >&2; exit 2 ;;
esac
