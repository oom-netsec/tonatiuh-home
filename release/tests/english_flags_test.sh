#!/bin/bash
# Audit 0.4, N14: release's flags and npm scripts in English, with the 0.3 Spanish ones kept as aliases until 1.0:
# build.sh --arch amd64|arm64|all (--arq … todas), all.sh --list (--lista), npm run simulate|generate (simular|generar).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; bad() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "English flags"
r=$tmp/repo; mkdir -p "$r/release"; cp "$R/release/build.sh" "$R/release/env.sh" "$r/release/"; echo 9.9.9 >"$r/release/version"
git -C "$r" init -q; git -C "$r" add -A; git -C "$r" -c user.name=x -c user.email=x@x.invalid commit -qm x
build() { env -u TONATIUH_REPO_URL "$r/release/build.sh" "$@" >"$tmp/s" 2>&1; }
# with no backend/ the build stops at «backend/cmd is missing»: getting there means the flags were accepted
for a in "--arch all" "--arch amd64" "--arch arm64" "--arq todas" "--arq arm64"; do
  build $a; grep -q 'backend/cmd' "$tmp/s" && ok "build.sh $a is accepted" || bad "build.sh $a: $(tail -1 "$tmp/s")"
done
build --arch ppc; [ $? = 2 ] && grep -q 'unknown architecture' "$tmp/s" && ok "build.sh --arch ppc is refused" || bad "--arch ppc: $(tail -1 "$tmp/s")"
for f in --list --lista; do
  "$R/release/ci/all.sh" "$f" 2>/dev/null | grep -q '^guardian|' && ok "all.sh $f lists the steps" || bad "all.sh $f"
done
"$R/release/ci/all.sh" --list | grep -q 'npm run generate$' && ok "all.sh runs npm run generate" || bad "all.sh still runs the Spanish npm script"
p=$R/release/contract/package.json
for s in simulate generate simular generar; do python3 -I -c "import json,sys; sys.exit(0 if '$s' in json.load(open('$p'))['scripts'] else 1)" && ok "npm run $s exists" || bad "npm run $s is missing"; done
echo; [ "$failures" = 0 ] && echo "English flags: all green" || echo "English flags: $failures red"; [ "$failures" = 0 ]
