#!/bin/bash
# TONATIUH_REPO_URL (the public repository's URL; never in the tree): build.sh links it into the binaries as bootstrap.Repo when it
# is set, refuses a malformed one before building anything, and builds without it (dev and CI builds: the fields are just absent).
# With a copy of build.sh in an empty repo: it stops before building («backend/cmd is missing»), so nothing is built here.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; bad() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "repository URL"
r=$tmp/repo; mkdir -p "$r/release"; cp "$R/release/build.sh" "$R/release/env.sh" "$r/release/"; echo 9.9.9 >"$r/release/version"
git -C "$r" init -q; git -C "$r" add -A; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -qm x
build() { env -u TONATIUH_REPO_URL "$@" "$r/release/build.sh" >"$tmp/s" 2>&1; }
for u in "https://example.com/someone/" "http://example.com/someone/tonatiuh/" "https://example.com/someone/tonatiuh" "https://example.com/some one/tonatiuh/" "https://example.com/a'b/" 'https://example.com/$x/'; do
  build TONATIUH_REPO_URL="$u"; e=$?
  [ $e = 2 ] && grep -q 'TONATIUH_REPO_URL' "$tmp/s" && ok "refused before building: $u" || bad "not refused ($e): $u: $(tail -1 "$tmp/s")"
done
build TONATIUH_REPO_URL=https://example.com/someone/tonatiuh/; grep -q 'backend/cmd' "$tmp/s" && ok "a well-formed URL goes on to build" || bad "well-formed: $(tail -1 "$tmp/s")"
build; grep -q 'backend/cmd' "$tmp/s" && ok "without it (dev and CI builds) it goes on too" || bad "without it: $(tail -1 "$tmp/s")"
grep -q 'bootstrap.Repo=' "$R/release/build.sh" && ok "the Go builds link it as bootstrap.Repo" || bad "build.sh does not link bootstrap.Repo"
echo; [ "$failures" = 0 ] && echo "repository URL: all green" || echo "repository URL: $failures red"; [ "$failures" = 0 ]
