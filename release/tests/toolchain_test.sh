#!/bin/bash
# Audit 0.4 follow-up: the Go toolchain every build uses is pinned in release/env.sh (go1.27.5, with the standard library's fixes for
# GO-2026-7037/7038/7039/7049/7051/7052); the third-party builds declare it and use golang.org/x/net ≥ v0.64.0 (GO-2026-7051/7052).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); failures=0
ok() { echo "  ✓ $1"; }; bad() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "toolchain"
grep -q 'GOTOOLCHAIN=go1.27.5\b' "$R/release/env.sh" && ok "env.sh pins GOTOOLCHAIN=go1.27.5" || bad "env.sh does not pin go1.27.5"
for t in age caddy go2rtc health; do
  v=$(sed -n 's/^go \([0-9.]*\)$/\1/p' "$R/release/tools/$t/go.mod")
  [ "$(printf '%s\n1.27.5\n' "$v" | sort -V | head -1)" = 1.27.5 ] && ok "tools/$t declares go $v" || bad "tools/$t declares go $v (< 1.27.5)"
done
n=$(sed -n 's|^\s*golang.org/x/net v\([0-9.]*\).*|\1|p' "$R/release/tools/caddy/go.mod" | head -1)
[ -n "$n" ] && [ "$(printf '%s\n0.64.0\n' "$n" | sort -V | head -1)" = 0.64.0 ] && ok "caddy uses golang.org/x/net v$n" || bad "caddy uses golang.org/x/net v${n:-?} (< 0.64.0)"
# go2rtc 1.10 (ADR 0010): pion/dtls v3, so none of v2's advisories (GO-2026-4479, 7040, 7056, 7057, 7066, 7068, 7069) is built in
g=$(sed -n 's|^\s*github.com/AlexxIT/go2rtc v\([0-9.]*\).*|\1|p' "$R/release/tools/go2rtc/go.mod" | head -1)
[ "$(printf '%s\n1.10.0\n' "$g" | sort -V | head -1)" = 1.10.0 ] && ! grep -q 'pion/dtls/v2' "$R/release/tools/go2rtc/go.mod" &&
  ok "go2rtc $g, without pion/dtls v2" || bad "go2rtc ${g:-?} still carries pion/dtls v2"
echo; [ "$failures" = 0 ] && echo "toolchain: all green" || echo "toolchain: $failures red"; [ "$failures" = 0 ]
