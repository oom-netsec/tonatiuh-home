#!/bin/bash
# Audit 0.4 follow-up: the Go toolchain every build uses is pinned in release/env.sh (go1.27.5, with the standard library's fixes for
# GO-2026-7037/7038/7039/7049/7051/7052); the third-party builds declare it and use golang.org/x/net ≥ v0.64.0 (GO-2026-7051/7052).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); failures=0
tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
ok() { echo "  ✓ $1"; }; bad() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "toolchain"
grep -q 'GOTOOLCHAIN=go1.27.5\b' "$R/release/env.sh" && ok "env.sh pins GOTOOLCHAIN=go1.27.5" || bad "env.sh does not pin go1.27.5"
for t in age caddy go2rtc health webrtc-probe; do
  v=$(sed -n 's/^go \([0-9.]*\)$/\1/p' "$R/release/tools/$t/go.mod")
  [ "$(printf '%s\n1.27.5\n' "$v" | sort -V | head -1)" = 1.27.5 ] && ok "tools/$t declares go $v" || bad "tools/$t declares go $v (< 1.27.5)"
done
# the backend may declare an older language version, as long as its toolchain line asks for the pinned one or newer
v=$(sed -n 's/^toolchain go\([0-9.]*\)$/\1/p; s/^go \([0-9.]*\)$/\1/p' "$R/backend/go.mod" | sort -V | tail -1)
[ "$(printf '%s\n1.27.5\n' "$v" | sort -V | head -1)" = 1.27.5 ] && ok "backend asks for go $v" || bad "backend asks for go ${v:-?} (< 1.27.5)"
# verification 0.4, VR6: where the toolchain comes from and who checks it does not depend on the caller's environment or go env file
out=$(env -i HOME="$tmp/h" PATH="$PATH" GOPROXY=file:///x GOSUMDB=off GONOSUMDB='*' GOPRIVATE='*' GOINSECURE='*' GOFLAGS=-insecure \
  bash -c 'source "$1/release/env.sh"; echo "$GOENV|$GOPROXY|$GOSUMDB|${GONOSUMDB-}|${GOPRIVATE-}|${GOINSECURE-}|$GOFLAGS"' _ "$R" 2>&1)
[ "$out" = "off|https://proxy.golang.org|sum.golang.org||||-p=4 -trimpath" ] && ok "env.sh pins the proxy and sumdb, ignores go env -w, clears the exemptions" || bad "env.sh leaves the Go environment to the caller: $out"
# the unpacked toolchain is checked again on every use: a changed file stops env.sh and no go command runs
t=$tmp/h/.cache/tonatiuh-producto/mod/golang.org/toolchain@v0.0.1-go1.27.5.linux-amd64; mkdir -p "$t/bin"; echo tampered >"$t/bin/go"
out=$(env -i HOME="$tmp/h" PATH="$PATH" bash -c 'source "$1/release/env.sh"; echo "rc=$? $GOTOOLCHAIN $GOPROXY"' _ "$R" 2>&1)
[[ $out == *"not the pinned toolchain"*"rc=1 go1.27.5-failed-its-check off" ]] && ok "a changed toolchain in the cache is refused" || bad "a changed toolchain in the cache is used: $out"
n=$(sed -n 's|^\s*golang.org/x/net v\([0-9.]*\).*|\1|p' "$R/release/tools/caddy/go.mod" | head -1)
[ -n "$n" ] && [ "$(printf '%s\n0.64.0\n' "$n" | sort -V | head -1)" = 0.64.0 ] && ok "caddy uses golang.org/x/net v$n" || bad "caddy uses golang.org/x/net v${n:-?} (< 0.64.0)"
# go2rtc 1.10 (ADR 0010): pion/dtls v3, so none of v2's advisories (GO-2026-4479, 7040, 7056, 7057, 7066, 7068, 7069) is built in
g=$(sed -n 's|^\s*github.com/AlexxIT/go2rtc v\([0-9.]*\).*|\1|p' "$R/release/tools/go2rtc/go.mod" | head -1)
[ "$(printf '%s\n1.10.0\n' "$g" | sort -V | head -1)" = 1.10.0 ] && ! grep -q 'pion/dtls/v2' "$R/release/tools/go2rtc/go.mod" &&
  ok "go2rtc $g, without pion/dtls v2" || bad "go2rtc ${g:-?} still carries pion/dtls v2"
echo; [ "$failures" = 0 ] && echo "toolchain: all green" || echo "toolchain: $failures red"; [ "$failures" = 0 ]
