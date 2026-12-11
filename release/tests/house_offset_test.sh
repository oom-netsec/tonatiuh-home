#!/bin/bash
# The house's UTC offset is house data: no form of it in the tree (the zone named by offset, the offset in a date or a time, in
# any sign style). Tests use another fixed zone (Asia/Kolkata, Etc/GMT-9). Tree only: the published history already carries it
# in its dates, which only the owner can change. The forms are built from the hour so that this file does not carry them.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); h=6
forms="(UTC|GMT)[[:space:]]*[-−]0?$h([^0-9:]|$)|Etc/GMT\\+$h([^0-9]|$)|[-−]0$h:?00([^0-9]|$)|CST$h([^0-9]|$)"
echo "the house's offset"
hits=$(cd "$R" && git ls-files -z | grep -zv '\.png$' | xargs -0 grep -nIE -- "$forms" 2>/dev/null | cut -c1-160)
[ -z "$hits" ] && { echo "  ✓ no form of it in the tree"; exit 0; }
echo "  ✗ the house's offset in the tree:"; echo "$hits"; exit 1
