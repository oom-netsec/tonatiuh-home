#!/bin/bash
# The «nothing is left» checks of a cell never read a failed SSH as «nothing» (audit 0.3): each one fails the cell if the SSH failed.
# And the Pi cell keeps the Pi's host key between runs (a changed key stops it), and never puts an unchecked value in a remote command.
set -u
here=$(cd "$(dirname "$0")" && pwd); failures=0
for f in cell.sh pi-real.sh; do
  for v in leftover docker_net remaining; do
    # the whole statement, from «v=$(» to the line where its $( … ) closes
    s=$(awk -v v="$v" 'index($0, v "=$(\"${S[@]}\"") { on = 1 } on { print; if ($0 ~ /\)( \|\| fail .*)?$/ || $0 ~ /\) \|\| fail/) exit }' "$here/$f")
    grep -q '|| fail' <<<"$s" && echo "  ✓ $f: $v fails when the SSH fails" || { echo "  ✗ $f: $v=\$(ssh …) without «|| fail»"; failures=1; }
  done
done
grep -q 'UserKnownHostsFile="$T/known_hosts"' "$here/pi-real.sh" && { echo "  ✗ pi-real.sh: the Pi's host key lives only for one run"; failures=1; } || echo "  ✓ pi-real.sh: the Pi's host key is kept between runs"
grep -q 'PI_NEW_KEY" != 1 ] || ssh-keygen -q -R' "$here/pi-real.sh" && echo "  ✓ pi-real.sh: a re-flashed Pi is accepted only on purpose (PI_NEW_KEY=1)" || { echo "  ✗ no PI_NEW_KEY"; failures=1; }
grep -q 'is not a valid version' "$here/pi-real.sh" && echo "  ✓ pi-real.sh: the version and the package name are checked before going into a remote command" || { echo "  ✗ the version goes unchecked into remote commands"; failures=1; }
exit "$failures"
