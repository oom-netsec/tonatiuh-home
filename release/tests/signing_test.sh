#!/bin/bash
# The release signature (ssh-keygen -Y, namespace tonatiuh-release): sign.sh signs with the key whose PATH it gets, and
# install.sh checks the package's SHA256SUMS always and, when the .sig is next to the package, its signature; without a .sig it
# warns and goes on, and with --exigir-firma it stops. A TEST key, made here in a temporary folder.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
failures=0; ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "signing"
ssh-keygen -q -t ed25519 -N '' -C test -f "$tmp/key"; ssh-keygen -q -t ed25519 -N '' -C other -f "$tmp/other"
build() { # a package 9.9.9 next to its tar.gz, with a fake «tonatiuh» that only says it ran
  rm -rf "$tmp/d"; mkdir -p "$tmp/d/9.9.9"
  cp "$R/release/install.sh" "$tmp/d/9.9.9/"; printf '#!/bin/sh\necho "install ran: $*"\n' >"$tmp/d/9.9.9/tonatiuh"
  printf 'version=9.9.9\n' >"$tmp/d/9.9.9/version.txt"; cp "$tmp/key.pub" "$tmp/d/tonatiuh-release.pub"   # a Release asset, downloaded next to the package
  (cd "$tmp/d/9.9.9" && find . -type f ! -name SHA256SUMS -printf '%P\0' | sort -z | xargs -0 sha256sum >SHA256SUMS)
  tar -C "$tmp/d" -czf "$tmp/d/tonatiuh-9.9.9.tar.gz" 9.9.9
}
run() { LANG=C.UTF-8 sh "$tmp/d/9.9.9/install.sh" "$@" >"$tmp/s" 2>&1; }
build; "$R/release/sign.sh" "$tmp/key" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1 || fail "sign.sh failed"
[ -s "$tmp/d/tonatiuh-9.9.9.tar.gz.sig" ] && ok "sign.sh leaves the .sig next to the file" || fail "no .sig"
run --plan && grep -q 'install ran: install --plan' "$tmp/s" && grep -qi 'signature.*ok\|good signature' "$tmp/s" && ok "a good signature: it installs, and says so" || fail "good signature: $(cat "$tmp/s")"
run --exigir-firma --plan && grep -q 'install ran: install --plan$' "$tmp/s" && ok "--exigir-firma with a good signature: goes on, without passing the option along" || fail "--exigir-firma: $(cat "$tmp/s")"
echo changed >>"$tmp/d/9.9.9/tonatiuh"; run --plan; ! grep -q 'install ran' "$tmp/s" && grep -q SHA256SUMS "$tmp/s" && ok "a changed file in the folder: stops (SHA256SUMS)" || fail "changed file: $(cat "$tmp/s")"
build; ssh-keygen -q -Y sign -f "$tmp/other" -n tonatiuh-release "$tmp/d/tonatiuh-9.9.9.tar.gz" 2>/dev/null
run --plan; ! grep -q 'install ran' "$tmp/s" && ok "a signature by another key: stops" || fail "another key: $(cat "$tmp/s")"
build; ssh-keygen -q -Y sign -f "$tmp/key" -n other-namespace "$tmp/d/tonatiuh-9.9.9.tar.gz" 2>/dev/null
run --plan; ! grep -q 'install ran' "$tmp/s" && ok "a signature in another namespace: stops" || fail "another namespace: $(cat "$tmp/s")"
build; run --plan; grep -q 'install ran' "$tmp/s" && grep -qi "signature was not checked" "$tmp/s" && ok "without a .sig: warns and goes on with SHA-256" || fail "no sig: $(cat "$tmp/s")"
run --exigir-firma --plan; ! grep -q 'install ran' "$tmp/s" && ok "without a .sig and --exigir-firma: stops" || fail "no sig + --exigir-firma: $(cat "$tmp/s")"
# the public key does not travel inside the package; without it next to the package: --llave, or --exigir-firma stops
build; "$R/release/sign.sh" "$tmp/key" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1; rm "$tmp/d/tonatiuh-release.pub"
[ ! -e "$tmp/d/9.9.9/signing" ] && ! tar -tzf "$tmp/d/tonatiuh-9.9.9.tar.gz" | grep -q '\.pub$' && ok "the public key is not inside the package" || fail "a .pub inside the package"
run --exigir-firma --plan; ! grep -q 'install ran' "$tmp/s" && grep -q 'tonatiuh-release.pub' "$tmp/s" && ok "without the public key and --exigir-firma: stops, and says which file is missing" || fail "no pub: $(cat "$tmp/s")"
run --llave "$tmp/key.pub" --exigir-firma --plan && grep -q 'install ran: install --plan$' "$tmp/s" && ok "--llave <path>: checks with that key, and neither option is passed along" || fail "--llave: $(cat "$tmp/s")"
# 0.4: the English options; the Spanish ones above stay as aliases until 1.0
run --key "$tmp/key.pub" --require-signature --plan && grep -q 'install ran: install --plan$' "$tmp/s" && ok "--key and --require-signature (0.4 names): checked, and neither passed along" || fail "--key: $(cat "$tmp/s")"
run --llave "$tmp/other.pub" --plan; ! grep -q 'install ran' "$tmp/s" && ok "--llave with another key: stops" || fail "--llave other: $(cat "$tmp/s")"
"$R/release/sign.sh" "$tmp/missing" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1 && fail "sign.sh with a missing key should fail" || ok "sign.sh without the key: fails"
echo; [ "$failures" = 0 ] && echo "signing: all green" || echo "signing: $failures red"; [ "$failures" = 0 ]
