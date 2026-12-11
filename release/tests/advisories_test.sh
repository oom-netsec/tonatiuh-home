#!/bin/bash
# Accepted advisories (release/tools/accepted-advisories.txt): only the listed IDs of the listed tool, only until their date; a fifth
# ID, an expired one, another tool's or a line without a reason or a date stays red (owner's decision on caddy, 0.4 close).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); t=$(mktemp -d); trap 'rm -rf "$t"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "accepted advisories"
f=$R/release/tools/advisories.sh
printf '%s\n' '# tool id expires reason' 'caddy GO-2026-0001 2099-01-01 pulled in by a part the config never reaches' 'caddy GO-2026-0002 2000-01-01 an old one' >"$t/list"
out=$(printf 'GO-2026-0001\n' | TONATIUH_ADVISORIES="$t/list" "$f" caddy); [ -z "$out" ] && ok "a listed ID before its date is accepted" || fail "listed ID left: $out"
out=$(printf 'GO-2026-0001\nGO-2026-0005\n' | TONATIUH_ADVISORIES="$t/list" "$f" caddy); [ "$out" = GO-2026-0005 ] && ok "a fifth ID stays red" || fail "fifth: $out"
out=$(printf 'GO-2026-0002\n' | TONATIUH_ADVISORIES="$t/list" "$f" caddy); grep -q 'GO-2026-0002' <<<"$out" && ok "an ID past its date stays red" || fail "expired: $out"
out=$(printf 'GO-2026-0001\n' | TONATIUH_ADVISORIES="$t/list" "$f" go2rtc); [ "$out" = GO-2026-0001 ] && ok "another tool's acceptance does not count" || fail "other tool: $out"
printf 'caddy GO-2026-0003 2099-01-01\n' >"$t/bad"
printf 'GO-2026-0003\n' | TONATIUH_ADVISORIES="$t/bad" "$f" caddy >/dev/null 2>&1 && fail "a line without a reason was taken" || ok "a line without a reason is an error"
printf 'caddy GO-2026-0003 someday because\n' >"$t/bad"
printf 'GO-2026-0003\n' | TONATIUH_ADVISORIES="$t/bad" "$f" caddy >/dev/null 2>&1 && fail "a line without a date was taken" || ok "a line without a date is an error"
# the real list: only the four caddy IDs the owner accepted, each with its reason and an expiry
n=$(grep -cv '^\s*\(#\|$\)' "$R/release/tools/accepted-advisories.txt" 2>/dev/null)
[ "$n" = 4 ] && ! grep -v '^\s*\(#\|$\)' "$R/release/tools/accepted-advisories.txt" | grep -qv '^caddy GO-2026-681[0-3] 2027-03-31 ' && ok "the list holds only caddy GO-2026-6810..6813, until 2027-03-31" || fail "the real list: $n lines"
grep -q 'tools/advisories.sh' "$R/release/ci/release.sh" && ok "release.sh filters through it" || fail "release.sh does not use it"
echo "failures: $failures"; [ "$failures" = 0 ]
