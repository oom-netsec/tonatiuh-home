#!/bin/bash
# simulated-lan.sh starts each simulator in the background and returns at once, holding none of its caller's output: run over ssh
# (the get: cells' fake Release), a shell left holding ssh's stdout kept the session open for ever on Fedora, whose sh is bash
# (verification 0.5c). Run here with bash as the shell, the ip and nsenter of the VM faked, the log written in a temporary folder.
set -u
here=$(cd "$(dirname "$0")" && pwd); failures=0
tmp=$(mktemp -d); trap 'pkill -f "$tmp/sim.sh" 2>/dev/null; rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/netns"
printf '#!/bin/sh\ncase "$*" in *"addr show"*) echo "inet 10.66.0.99/24" ;; esac\nexit 0\n' >"$tmp/bin/ip"
printf '#!/bin/sh\nshift\nexec "$@"\n' >"$tmp/bin/nsenter"   # drops --net=<netns>
printf '#!/bin/sh\nsleep 30\n' >"$tmp/sim.sh"; chmod +x "$tmp/bin/ip" "$tmp/bin/nsenter" "$tmp/sim.sh"
fn=$(sed -n '/^device() {/,/^}/p' "$here/simulated-lan.sh" | sed "s|/var/log/|$tmp/|g; s|/run/netns/|$tmp/netns/|g")
[ -n "$fn" ] || { echo "  ✗ simulated-lan.sh has no device()"; exit 1; }
t0=$SECONDS
# the simulator's path goes in through the environment: on a command line, device()'s own «pgrep -f» would find it there
# shellcheck disable=SC2016  # $SIM expands in the inner bash
PATH=$tmp/bin:$PATH S=$tmp SIM=$tmp/sim.sh timeout 20 bash -c "$fn"'; device x 10.66.0.99 01 sh "$SIM"' | cat
took=$((SECONDS - t0))
if [ "$took" -lt 10 ]; then echo "  ✓ device() returns at once, its output closed, with the simulator still running in the background"
else echo "  ✗ device() kept its caller's output open ${took} s (a shell holding it until the simulator ends)"; failures=1; fi
pgrep -f "$tmp/sim.sh" >/dev/null && echo "  ✓ the simulator is running" || { echo "  ✗ the simulator did not start"; failures=1; }
exit "$failures"
