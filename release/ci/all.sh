#!/bin/bash
# The CI on the laptop (there is no paid CI): on a clean clone of the current commit, with its history; it stops at the first
# failure and installs nothing global. Usage: all.sh [--list]   (0.3's --lista still works until 1.0)
set -euo pipefail
STEPS='guardian|.|release/guardian/guardian.sh --blocklist "$TONATIUH_BLOCKLIST" --range HEAD
guardian|.|release/guardian/guardian.sh --blocklist "$TONATIUH_BLOCKLIST" --tree .
contract|release/contract|npm ci --no-fund
contract|release/contract|npm test
contract|release/contract|npm run generate
contract|.|release/tests/contract-red.sh
docs-site|release/docs-site|npm ci --no-fund
docs-site|release/docs-site|npm test
backend|.|release/ci/backend.sh
frontend|.|release/ci/frontend.sh
browser|frontend|npm run browser
release|.|release/ci/release.sh
secrets|.|release/ci/secrets.sh'
case "${1:-}" in --list | --lista) echo "$STEPS"; exit;; '') ;; *) sed -n '2,3p' "$0" >&2; exit 2;; esac
unset TONATIUH_OFFLINE TONATIUH_SIN_RED   # the maintainer's CI always checks for vulnerabilities (audit 0.4, R32): never skipped from outside
TONATIUH_BLOCKLIST=${TONATIUH_BLOCKLIST:-${TONATIUH_LISTA_NEGRA:-}}   # 0.4: TONATIUH_LISTA_NEGRA is an alias until 1.0
# the blocklist is required: without it the house's data would not be looked for (audit 0.3, G1)
[ -r "${TONATIUH_BLOCKLIST:-}" ] || { echo "all.sh is for maintainers: it needs their private blocklist (TONATIUH_BLOCKLIST=<readable file>). Contributors: run release/ci/backend.sh, release/ci/frontend.sh, release/ci/release.sh and release/guardian/guardian.sh --tree . (see CONTRIBUTING.md)" >&2; exit 1; }
export TONATIUH_BLOCKLIST
ROOT=$(readlink -f "$(dirname "$(readlink -f "$0")")/../.."); cd "$ROOT"
# the hooks have to be on: without core.hooksPath a commit, a merge or a push skips the guardian (audit 0.3)
[ "$(git config core.hooksPath)" = .githooks ] || { echo "all.sh: the hooks are off; maintainers turn them on with: git config core.hooksPath .githooks" >&2; exit 1; }
# shellcheck source=../env.sh
source release/env.sh
[ -z "$(git status --porcelain)" ] || { echo "all.sh: there are uncommitted changes; the CI runs on a commit" >&2; exit 1; }
T=$(mktemp -d "$TONATIUH_CACHE/tmp/all.XXXXXX"); trap 'rm -rf "${T:?}"' EXIT
git clone -q --no-hardlinks "$ROOT" "$T/repo"; git -C "$T/repo" checkout -q --detach "$(git rev-parse HEAD)"
echo "CI on the laptop: $(git rev-parse --short HEAD) · $(go env GOVERSION) · node $(node --version) · $(python3 --version)"
# every step's whole output is kept, the green ones too, in one folder per run: a red step shows where its own failure is
# (audit 0.5, G7): the owner's alone (mktemp: 700, files 600; the runs' names too), unique however close two runs are, and only the
# last 10 runs kept, the oldest by time
mkdir -p "$TONATIUH_CACHE/ci"; chmod 700 "$TONATIUH_CACHE/ci"; logs=$(mktemp -d "$TONATIUH_CACHE/ci/$(git rev-parse --short HEAD)-$(date -u +%Y%m%dT%H%M%SZ)-XXXXXX"); n=0
find "$TONATIUH_CACHE/ci" -mindepth 1 -maxdepth 1 -type d -printf '%T@ %p\0' | sort -zrn | tail -zn +11 | cut -zd' ' -f2- | xargs -0r rm -rf
while IFS='|' read -r job dir cmd <&3; do
  t0=$SECONDS; n=$((n + 1)); out=$logs/$(printf %02d "$n")-$job.log; install -m 600 /dev/null "$out"
  if (cd "$T/repo/$dir" && bash -eo pipefail -c "$cmd") >"$out" 2>&1 </dev/null; then echo "  ✓ $job: $cmd ($((SECONDS - t0)) s)"
  else echo "  ✗ $job: $cmd"; { grep -E '^ *✗' "$out" || true; } | head -20 | sed 's/^ */    /'   # the step's own failed checks first (it may have none)
    echo "  (its last 40 lines:)"; tail -40 "$out"; echo "  (its whole output: $out)"; exit 1; fi
done 3<<<"$STEPS"
echo "  (every step's output: $logs)"
[ -z "$(git -C "$T/repo" status --porcelain)" ] || { echo "  ✗ the CI changed files in the repo:"; git -C "$T/repo" status --short | head; exit 1; }
echo "CI on the laptop: all OK ($SECONDS s)"
