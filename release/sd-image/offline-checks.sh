#!/bin/bash
# The offline cell's assertions on what the VM answers (offline-test.sh sources this; build_test.sh drives it with a fake ssh in S).
# Each is false when ssh fails or answers something that is not a number: a failed ssh is never 0 (verification 0.5b S6).
# shellcheck disable=SC2154  # S, the ssh command, is the caller's
# the Pi's clock at least 25 days behind the host's; sets lag (seconds)
clock_behind() { local now; now=$("${S[@]}" 'date +%s') && [[ $now =~ ^[0-9]+$ ]] || return 1; lag=$(($(date +%s) - now)); [ "$lag" -ge $((25 * 86400)) ]; }
# the latest date systemd moved the clock up to at boot (its built-in epoch, the timesync clock file, clock-epoch), read from the
# console <file> in seconds; 0 if it moved nothing (all below the RTC); false if there is no console or a date cannot be read
clock_floor() { local f=0 d s; [ -r "$1" ] || return 1
  while IFS= read -r d; do s=$(date -u -d "$d" +%s 2>/dev/null) && [[ $s =~ ^[0-9]+$ ]] || return 1; [ "$s" -le "$f" ] || f=$s
  done < <(tr -d '\r' <"$1" | sed -n 's/.*System time advanced to \(built-in epoch\|timestamp on [^:]*\): //p'); echo "$f"; }
# that floor at least 25 days back (else the clock-behind check means nothing): 0; newer: 1, floor set; unreadable: 2 (verification 0.5c)
# shellcheck disable=SC2034  # floor is for the caller's message
floor_old() { local f; f=$(clock_floor "$1") || return 2; floor=$f; [ $(($(date +%s) - f)) -ge $((25 * 86400)) ]; }
# the first-run unit's restarts, printed; false if ssh did not answer with a number
restarts() { local n; n=$("${S[@]}" 'systemctl show -p NRestarts --value tonatiuh-first-run' 2>/dev/null) && [[ $n =~ ^[0-9]+$ ]] && echo "$n"; }
first_run_once() { local n; n=$(restarts) && [ "$n" = 0 ]; }
# how many lines of the first run's journal show a download; false if ssh or journalctl failed (grep -c exits 1 on none: not a failure)
downloads() { local n; n=$("${S[@]}" 'j=$(journalctl -u tonatiuh-first-run --no-pager) || exit 1; printf "%s\n" "$j" | grep -c "apt-get\|Get:[0-9]"; true') &&
  [[ $n =~ ^[0-9]+$ ]] && echo "$n"; }
downloaded_nothing() { local n; n=$(downloads) && [ "$n" = 0 ]; }
