#!/bin/bash
# The offline cell's assertions on what the VM answers (offline-test.sh sources this; build_test.sh drives it with a fake ssh in S).
# Each is false when ssh fails or answers something that is not a number: a failed ssh is never 0 (verification 0.5b S6).
# shellcheck disable=SC2154  # S, the ssh command, is the caller's
# the Pi's clock at least 25 days behind the host's; sets lag (seconds)
clock_behind() { local now; now=$("${S[@]}" 'date +%s') && [[ $now =~ ^[0-9]+$ ]] || return 1; lag=$(($(date +%s) - now)); [ "$lag" -ge $((25 * 86400)) ]; }
# the first-run unit's restarts, printed; false if ssh did not answer with a number
restarts() { local n; n=$("${S[@]}" 'systemctl show -p NRestarts --value tonatiuh-first-run' 2>/dev/null) && [[ $n =~ ^[0-9]+$ ]] && echo "$n"; }
first_run_once() { local n; n=$(restarts) && [ "$n" = 0 ]; }
# how many lines of the first run's journal show a download; false if ssh or journalctl failed (grep -c exits 1 on none: not a failure)
downloads() { local n; n=$("${S[@]}" 'j=$(journalctl -u tonatiuh-first-run --no-pager) || exit 1; printf "%s\n" "$j" | grep -c "apt-get\|Get:[0-9]"; true') &&
  [[ $n =~ ^[0-9]+$ ]] && echo "$n"; }
downloaded_nothing() { local n; n=$(downloads) && [ "$n" = 0 ]; }
