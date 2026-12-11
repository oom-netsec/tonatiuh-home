#!/bin/bash
# Filters reachable advisory IDs (one per line on stdin) for one tool: prints the ones not accepted, or accepted but past their date.
# Accepted ones live in release/tools/accepted-advisories.txt, «<tool> <ID> <YYYY-MM-DD expiry> <reason>», by the owner's decision only;
# a line without a date or a reason is an error, never an acceptance. Only in tests: TONATIUH_ADVISORIES names another list.
# Usage: advisories.sh <tool> < ids
set -euo pipefail
tool=${1:?usage: advisories.sh <tool> < ids}
list=${TONATIUH_ADVISORIES:-$(dirname "$(readlink -f "$0")")/accepted-advisories.txt}
today=$(date -u +%F)
python3 -I -c '
import re, sys
tool, path, today = sys.argv[1:4]
ok = set()
for n, l in enumerate(open(path, encoding="utf-8"), 1):
    l = l.strip()
    if not l or l.startswith("#"):
        continue
    w = l.split(None, 3)
    if len(w) < 4 or not re.fullmatch(r"\d{4}-\d{2}-\d{2}", w[2]):
        sys.exit(f"{path}:{n}: needs «<tool> <ID> <YYYY-MM-DD> <reason>»")
    if w[0] == tool:
        if w[2] >= today:
            ok.add(w[1])
        else:
            print(f"{path}:{n}: {w[1]} was accepted until {w[2]}: it counts again", file=sys.stderr)
for i in filter(None, (x.strip() for x in sys.stdin)):
    if i not in ok:
        print(i)
' "$tool" "$list" "$today"
