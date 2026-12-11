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
# checks that would pass on empty output (audit 0.4, R26): each value read over SSH is required, and 0.3's label counts as a leftover too
grep -q '\[ -n "\$pol0" \] || fail' "$here/cell.sh" && grep -q '\[ -n "\$pol1" \] && \[ "\$pol1" = "\$pol0" \]' "$here/cell.sh" && echo "  ✓ cell.sh: the FORWARD policy must be read before and after, not compared empty" || { echo "  ✗ cell.sh compares FORWARD policies that may be empty"; failures=1; }
grep -q "tonatiuh status' >\"\$T/estado-reinicio.txt\" 2>&1 || fail" "$here/cell.sh" && grep -q 'grep -q . "\$T/estado-reinicio.txt" || fail' "$here/cell.sh" && echo "  ✓ cell.sh: after the reboot, tonatiuh status must answer" || { echo "  ✗ cell.sh reads an empty tonatiuh status as healthy"; failures=1; }
grep -q 'label=proyecto=tonatiuh-producto' "$here/cell.sh" && echo "  ✓ cell.sh: 0.3's label counts as a leftover (the update cell)" || { echo "  ✗ cell.sh ignores 0.3's label"; failures=1; }
exit "$failures"
