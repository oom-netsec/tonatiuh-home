#!/bin/bash
# secrets.sh over the whole history judges each commit with its parent's .gitleaks.toml (as the guardian does): an exemption removed
# later still covers the commits it was written for (verification 0.4, VN2), and one a commit adds never covers that commit.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); t=$(mktemp -d); trap 'rm -rf "$t"' EXIT; failures=0
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "secrets over the history"
r=$t/r; git init -q -b main "$r"; c() { git -C "$r" add -A; git -C "$r" -c user.name=t -c user.email=t@example.invalid commit -q -m "$1"; }
key=$(printf 'aws_access_key_id = "%s"' "AKIA""Z7QWERTYUIOPLKJH")
conf() { printf '[extend]\nuseDefault = true\n'; [ -z "${1:-}" ] || printf "[[allowlists]]\npaths = ['''(^|/)%s$''']\n" "$1"; }
conf 'gen\.go' >"$r/.gitleaks.toml"; echo start >"$r/gen.go"; c "Start, with an exemption for gen.go"
printf '%s\n' "$key" >"$r/gen.go"; c "Generated, inside the exemption"
echo regenerated >"$r/gen.go"; conf >"$r/.gitleaks.toml"; c "The exemption goes with what it was for"
"$R/release/ci/secrets.sh" "$r" >"$t/out" 2>&1 && ok "an exemption removed later still covers the commits it was written for" || { fail "the old commit is flagged"; tail -3 "$t/out"; }
conf 'other\.go' >"$r/.gitleaks.toml"; printf '%s\n' "$key" >"$r/other.go"; c "A key and its own exemption, together"
"$R/release/ci/secrets.sh" "$r" >"$t/out" 2>&1 && fail "a commit's own new exemption covered it" || ok "a commit's own new exemption does not cover it"
echo "failures: $failures"; [ "$failures" = 0 ]
