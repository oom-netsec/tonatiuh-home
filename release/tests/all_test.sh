#!/bin/bash
# The laptop CI requires the blocklist and hands it to the guardian (audit 0.3, G1).
set -u
# the maintainer's own blocklist (all.sh exports it) would win over the test's: the test uses only its own
unset TONATIUH_BLOCKLIST TONATIUH_LISTA_NEGRA
R=$(cd "$(dirname "$0")/../.." && pwd); failures=0
if s=$(env -u TONATIUH_LISTA_NEGRA -u TONATIUH_BLOCKLIST "$R/release/ci/all.sh" 2>&1); then echo "  ✗ without the blocklist all.sh should stop"; failures=1
else grep -q 'for maintainers' <<<"$s" && grep -q 'CONTRIBUTING' <<<"$s" && echo "  ✓ without the blocklist all.sh stops, says it is for maintainers and points contributors to CONTRIBUTING" || { echo "  ✗ stopped for something else: $s"; failures=1; }; fi
"$R/release/ci/all.sh" --lista | grep '^guardian' | grep -vq -- '--blocklist "$TONATIUH_BLOCKLIST"' && { echo "  ✗ a guardian step without the blocklist"; failures=1; } || echo "  ✓ every guardian step gets the blocklist"
# the hooks have to be on (core.hooksPath): without them a commit skips the guardian (audit 0.3)
t=$(mktemp -d); git clone -q --no-hardlinks "$R" "$t/r" 2>/dev/null; git -C "$t/r" checkout -q --detach "$(git -C "$R" rev-parse HEAD)" 2>/dev/null
cp "$R/release/ci/all.sh" "$t/r/release/ci/all.sh"; git -C "$t/r" config core.hooksPath ""; git -C "$t/r" update-index --assume-unchanged release/ci/all.sh
if s=$(TONATIUH_LISTA_NEGRA=/dev/null "$t/r/release/ci/all.sh" 2>&1); then echo "  ✗ without the hooks on all.sh should stop"; failures=1
else grep -q 'the hooks are off.*core.hooksPath' <<<"$s" && echo "  ✓ without the hooks on (core.hooksPath) all.sh stops" || { echo "  ✗ stopped for something else: $(tail -1 <<<"$s")"; failures=1; }; fi
rm -rf "$t"
grep -q 'config core.hooksPath .githooks' "$R/release/rehearse.sh" && echo "  ✓ rehearse.sh turns the hooks on in its clone" || { echo "  ✗ rehearse.sh does not turn the hooks on in its clone"; failures=1; }
# the steps themselves (audit 0.4, R11): a fake repo whose steps log their command line; the one named in $f/fail fails
f=$(mktemp -d); trap 'rm -rf "$f"' EXIT; r=$f/repo; mkdir -p "$r/frontend" "$r/release/ci"  "$r/release/guardian" "$r/release/tests" "$r/release/contract" "$r/release/docs-site" "$f/bin" "$f/home"
touch "$r/frontend/.keep"; cp "$R/release/ci/all.sh" "$r/release/ci/"; cp "$R/release/env.sh" "$r/release/"; echo '{}' >"$r/release/contract/package.json"; echo "{}" >"$r/release/docs-site/package.json"
for s in guardian/guardian.sh tests/contract-red.sh ci/backend.sh ci/frontend.sh ci/release.sh ci/secrets.sh; do
  printf '#!/bin/sh\necho "${0#./}" "$@" >>"%s/steps"\necho "${0##*/} offline=${TONATIUH_OFFLINE:-}${TONATIUH_SIN_RED:-}" >>"%s/env"\n[ "${0##*/}" != "$(cat "%s/fail" 2>/dev/null)" ]\n' "$f" "$f" "$f" >"$r/release/$s"; chmod +x "$r/release/$s"
done
printf '#!/bin/sh\necho "npm $*" >>"%s/steps"\n' "$f" >"$f/bin/npm"; for x in go node python3; do printf '#!/bin/sh\necho fake\n' >"$f/bin/$x"; done; chmod +x "$f"/bin/*
git -C "$r" init -q; git -C "$r" add -A; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -qm x; git -C "$r" config core.hooksPath .githooks
echo term >"$f/blocklist"
ci() { rm -f "$f/steps"; HOME=$f/home PATH="$f/bin:$PATH" TONATIUH_BLOCKLIST="$f/blocklist" "$r/release/ci/all.sh" >"$f/out" 2>&1; }
ci && echo "  ✓ every step green: the CI is green" || { echo "  ✗ the fake CI failed: $(tail -3 "$f/out")"; failures=1; }
grep -qx "release/guardian/guardian.sh --blocklist $f/blocklist --range HEAD" "$f/steps" && echo "  ✓ the guardian runs over the history (--range HEAD)" || { echo "  ✗ no guardian --range HEAD: $(cat "$f/steps")"; failures=1; }
grep -qx "release/guardian/guardian.sh --blocklist $f/blocklist --tree ." "$f/steps" && echo "  ✓ the guardian runs over the tree" || { echo "  ✗ no guardian --tree .: $(cat "$f/steps")"; failures=1; }
grep -qx "npm run browser" "$f/steps" && echo "  ✓ the whole browser suite (Playwright) runs" || { echo "  ✗ no Playwright step: $(cat "$f/steps")"; failures=1; }
[ "$(grep -cx 'npm ci --no-fund' "$f/steps")" = 2 ] && [ "$(grep -cx 'npm test' "$f/steps")" = 2 ] && echo "  ✓ the docs site's builder is installed from its lockfile and tested" || { echo "  ✗ no docs-site steps: $(cat "$f/steps")"; failures=1; }
grep -qx "release/ci/secrets.sh" "$f/steps" && echo "  ✓ the secrets step runs" || { echo "  ✗ no secrets step: $(cat "$f/steps")"; failures=1; }
# the maintainer's CI always runs govulncheck (audit 0.4, R32): an offline switch inherited from the caller does not reach the steps
rm -f "$f/env"; TONATIUH_OFFLINE=1 TONATIUH_SIN_RED=1 ci
grep -q '^backend.sh offline=$' "$f/env" && echo "  ✓ an inherited TONATIUH_OFFLINE (or TONATIUH_SIN_RED) does not reach the steps" || { echo "  ✗ the offline switch reached a step: $(cat "$f/env")"; failures=1; }
# a failing step's own «✗» lines are shown even when its output is long (the tail alone can cut them off)
cp "$r/release/ci/release.sh" "$f/release.keep"; printf '#!/bin/sh\necho "  ✗ the early check"\nseq 1 80\nexit 1\n' >"$r/release/ci/release.sh"; git -C "$r" commit -qam long -c user.name=x 2>/dev/null || git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -qam long
ci; grep -q '✗ the early check' "$f/out" && echo "  ✓ a failing step names its failed check, however long its output" || { echo "  ✗ the failed check is cut off: $(head -5 "$f/out")"; failures=1; }
# a failing step with no «✗» line of its own (a test runner's summary): its tail is still shown, and every step's whole output is kept
printf '#!/bin/sh\necho "  1 failed"\necho "  some.spec.ts:12 timed out"\nexit 1\n' >"$r/release/ci/release.sh"; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -qam quiet
ci; grep -q 'some.spec.ts:12 timed out' "$f/out" && echo "  ✓ a failing step without a «✗» line of its own: its tail is shown" || { echo "  ✗ the tail of a step without «✗» lines was not shown: $(cat "$f/out")"; failures=1; }
lg=$(sed -n 's/^  (its whole output: \(.*\))$/\1/p' "$f/out"); [ -n "$lg" ] && grep -q 'some.spec.ts:12 timed out' "$lg" && echo "  ✓ and its whole output is kept in a log, named" || { echo "  ✗ no log of the failing step: $(tail -3 "$f/out")"; failures=1; }
ls "$(dirname "${lg:-/nonexistent/x}")"/*guardian*.log >/dev/null 2>&1 && echo "  ✓ every step's output is kept, the green ones too" || { echo "  ✗ the green steps' output is not kept: $(ls "$(dirname "${lg:-/x/x}")" 2>&1)"; failures=1; }
cp "$f/release.keep" "$r/release/ci/release.sh"; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -qam back
# audit 0.5, G7: the logs are their owner's alone (folder 700, no file readable by others), two runs never share a folder (the same
# commit in the same second: date is faked), and only the last 10 runs' folders are kept
ld=$(dirname "${lg:-/x/x}"); [ "$(stat -c %a "$ld" 2>&1)" = 700 ] && [ -n "$(ls "$ld")" ] && [ -z "$(find "$ld" -type f -perm /044)" ] && echo "  ✓ the logs are readable only by their owner (folder 700)" || { echo "  ✗ the logs are readable by others: $(stat -c '%a %n' "$ld" "$ld"/* 2>&1 | head -3)"; failures=1; }
run_dir() { sed -n 's/^  (every step.s output: \(.*\))$/\1/p' "$f/out"; }
printf '#!/bin/sh\necho 20260101T000000Z\n' >"$f/bin/date"; chmod +x "$f/bin/date"; ci; a=$(run_dir); ci; b=$(run_dir); rm "$f/bin/date"
[ -n "$a" ] && [ -n "$b" ] && [ "$a" != "$b" ] && echo "  ✓ two runs of one commit in the same second get a folder each" || { echo "  ✗ two runs share a log folder: «$a» «$b»"; failures=1; }
# the oldest go by time, not by name: an old run whose name sorts last goes too (verification 0.5, G7)
cid=$f/home/.cache/tonatiuh-producto/ci; mkdir "$cid/zzzzzzz-old"; touch -d 2001-01-01 "$cid/zzzzzzz-old"
for _ in $(seq 10); do ci; done; last=$(run_dir)
n=$(find "$cid" -mindepth 1 -maxdepth 1 -type d | wc -l)
[ "$n" = 10 ] && [ -d "$last" ] && [ ! -e "$a" ] && [ ! -e "$cid/zzzzzzz-old" ] && echo "  ✓ only the last 10 runs' logs are kept, the oldest by time" || { echo "  ✗ $n log folders after 16 runs (want 10, the last one kept: $last; the old one gone: $(ls -d "$cid"/zzz* 2>/dev/null))"; failures=1; }
[ "$(stat -c %a "$cid")" = 700 ] && echo "  ✓ the folder of the runs is its owner's alone too (700)" || { echo "  ✗ the runs' folder is $(stat -c %a "$cid")"; failures=1; }
echo backend.sh >"$f/fail"
if ci; then echo "  ✗ a failing step left the CI green"; failures=1
else ! grep -q backend.sh "$f/steps" || grep -q frontend.sh "$f/steps" && { echo "  ✗ the CI went on after a failing step: $(cat "$f/steps")"; failures=1; } || echo "  ✓ a failing step stops the CI"; fi
exit "$failures"
