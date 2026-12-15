#!/bin/bash
# The release signature (ssh-keygen -Y, namespace tonatiuh-release): sign.sh signs with the key whose PATH it gets, and
# install.sh checks the package's SHA256SUMS always and, when the .sig is next to the package, its signature with the key pinned in
# install.sh itself (or --key), showing its fingerprint; without a .sig it warns and goes on, and with --exigir-firma it stops.
# sign.sh checks what it signed against the release public key. A TEST key, made here in a temporary folder: the copy of install.sh
# pins it, and sign.sh gets it as TONATIUH_RELEASE_PUB (test mode only).
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT
failures=0; ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "signing"
ssh-keygen -q -t ed25519 -N '' -C test -f "$tmp/key"; ssh-keygen -q -t ed25519 -N '' -C other -f "$tmp/other"
export TONATIUH_TEST=1 TONATIUH_RELEASE_PUB="$tmp/key.pub"
fpr=$(ssh-keygen -lf "$tmp/key.pub" | cut -d' ' -f2)
build() { # a package 9.9.9 next to its tar.gz, with a fake «tonatiuh» that only says it ran
  rm -rf "$tmp/d"; mkdir -p "$tmp/d/9.9.9"
  sed "s|^PINNED_KEY=.*|PINNED_KEY='$(cut -d' ' -f1,2 "$tmp/key.pub")'|" "$R/release/install.sh" >"$tmp/d/9.9.9/install.sh"; printf '#!/bin/sh\necho "install ran: $*"\n' >"$tmp/d/9.9.9/tonatiuh"
  printf 'version=9.9.9\n' >"$tmp/d/9.9.9/version.txt"; cp "$tmp/key.pub" "$tmp/d/tonatiuh-release.pub"   # a Release asset, downloaded next to the package
  (cd "$tmp/d/9.9.9" && find . -type f ! -name SHA256SUMS -printf '%P\0' | sort -z | xargs -0 sha256sum >SHA256SUMS)
  tar -C "$tmp/d" -czf "$tmp/d/tonatiuh-9.9.9.tar.gz" 9.9.9
}
run() { LANG=C.UTF-8 sh "$tmp/d/9.9.9/install.sh" "$@" >"$tmp/s" 2>&1; }
build; "$R/release/sign.sh" "$tmp/key" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1 || fail "sign.sh failed"
[ -s "$tmp/d/tonatiuh-9.9.9.tar.gz.sig" ] && ok "sign.sh leaves the .sig next to the file" || fail "no .sig"
run --plan && grep -q 'install ran: install --plan' "$tmp/s" && grep -qi 'signature.*ok\|good signature' "$tmp/s" && ok "a good signature: it installs, and says so" || fail "good signature: $(cat "$tmp/s")"
grep -qF "$fpr" "$tmp/s" && ok "and it shows the key's fingerprint" || fail "no fingerprint: $(cat "$tmp/s")"
run --exigir-firma --plan && grep -q 'install ran: install --plan$' "$tmp/s" && ok "--exigir-firma with a good signature: goes on, without passing the option along" || fail "--exigir-firma: $(cat "$tmp/s")"
# audit 0.4, R23: a key that merely sits next to the package is not trusted; the one pinned in install.sh is
build; cp "$tmp/other.pub" "$tmp/d/tonatiuh-release.pub"; ssh-keygen -q -Y sign -f "$tmp/other" -n tonatiuh-release "$tmp/d/tonatiuh-9.9.9.tar.gz" 2>/dev/null
run --plan; ! grep -q 'install ran' "$tmp/s" && ok "another key next to the package, and a signature by it: stops" || fail "a key next to the package was trusted: $(cat "$tmp/s")"
[ "$(sed -n "s/^PINNED_KEY='\(.*\)'$/\1/p" "$R/release/install.sh")" = "$(cut -d' ' -f1,2 "$R/release/signing/tonatiuh-release.pub")" ] &&
  ok "install.sh pins release/signing/tonatiuh-release.pub" || fail "install.sh does not pin release/signing/tonatiuh-release.pub"
build; "$R/release/sign.sh" "$tmp/other" "$tmp/d/tonatiuh-9.9.9.tar.gz" >"$tmp/s" 2>&1 && fail "sign.sh with a key that is not the release key should fail" ||
  { [ ! -e "$tmp/d/tonatiuh-9.9.9.tar.gz.sig" ] && ok "sign.sh with another key: fails, and leaves no .sig" || fail "sign.sh left a .sig made by another key"; }
env -u TONATIUH_TEST -u TONATIUH_RELEASE_PUB "$R/release/sign.sh" "$tmp/key" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1 &&
  fail "outside test mode sign.sh should check against release/signing/tonatiuh-release.pub" || ok "outside test mode, a test key is not the release key"
echo changed >>"$tmp/d/9.9.9/tonatiuh"; run --plan; ! grep -q 'install ran' "$tmp/s" && grep -q SHA256SUMS "$tmp/s" && ok "a changed file in the folder: stops (SHA256SUMS)" || fail "changed file: $(cat "$tmp/s")"
build; ssh-keygen -q -Y sign -f "$tmp/other" -n tonatiuh-release "$tmp/d/tonatiuh-9.9.9.tar.gz" 2>/dev/null
run --plan; ! grep -q 'install ran' "$tmp/s" && ok "a signature by another key: stops" || fail "another key: $(cat "$tmp/s")"
build; ssh-keygen -q -Y sign -f "$tmp/key" -n other-namespace "$tmp/d/tonatiuh-9.9.9.tar.gz" 2>/dev/null
run --plan; ! grep -q 'install ran' "$tmp/s" && ok "a signature in another namespace: stops" || fail "another namespace: $(cat "$tmp/s")"
build; run --plan; grep -q 'install ran' "$tmp/s" && grep -qi "signature was not checked" "$tmp/s" && ok "without a .sig: warns and goes on with SHA-256" || fail "no sig: $(cat "$tmp/s")"
run --exigir-firma --plan; ! grep -q 'install ran' "$tmp/s" && ok "without a .sig and --exigir-firma: stops" || fail "no sig + --exigir-firma: $(cat "$tmp/s")"
# without tonatiuh-release.pub next to the package: the key pinned in install.sh checks it; --llave uses another one
build; "$R/release/sign.sh" "$tmp/key" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1; rm "$tmp/d/tonatiuh-release.pub"
run --exigir-firma --plan && grep -q 'install ran: install --plan$' "$tmp/s" && grep -qF "$fpr" "$tmp/s" && ok "without a .pub next to the package: the pinned key checks it" || fail "pinned key: $(cat "$tmp/s")"
run --llave "$tmp/missing.pub" --exigir-firma --plan; ! grep -q 'install ran' "$tmp/s" && grep -q 'missing.pub' "$tmp/s" && ok "--llave with a missing file and --exigir-firma: stops, and says which file is missing" || fail "missing --llave: $(cat "$tmp/s")"
run --llave "$tmp/key.pub" --exigir-firma --plan && grep -q 'install ran: install --plan$' "$tmp/s" && ok "--llave <path>: checks with that key, and neither option is passed along" || fail "--llave: $(cat "$tmp/s")"
# 0.4: the English options; the Spanish ones above stay as aliases until 1.0
run --key "$tmp/key.pub" --require-signature --plan && grep -q 'install ran: install --plan$' "$tmp/s" && ok "--key and --require-signature (0.4 names): checked, and neither passed along" || fail "--key: $(cat "$tmp/s")"
# --key with a key other than the pinned one (a fork's): it checks with it, but warns, naming both fingerprints, in en and es
ofpr=$(ssh-keygen -lf "$tmp/other.pub" | cut -d' ' -f2)
build; ssh-keygen -q -Y sign -f "$tmp/other" -n tonatiuh-release "$tmp/d/tonatiuh-9.9.9.tar.gz" 2>/dev/null
run --key "$tmp/other.pub" --plan && grep -q 'install ran' "$tmp/s" && grep -qi 'warning.*not the release key' "$tmp/s" && grep -qF "$ofpr" "$tmp/s" && grep -qF "$fpr" "$tmp/s" &&
  ok "--key with another key than the pinned one: checks with it and warns, naming both fingerprints" || fail "--key other, no warning: $(cat "$tmp/s")"
LANG=es_MX.UTF-8 sh "$tmp/d/9.9.9/install.sh" --key "$tmp/other.pub" --plan >"$tmp/s" 2>&1; grep -qi 'aviso.*no es la llave de las versiones' "$tmp/s" && grep -qF "$ofpr" "$tmp/s" &&
  ok "and in Spanish" || fail "--key other, es: $(cat "$tmp/s")"
build; "$R/release/sign.sh" "$tmp/key" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1
run --key "$tmp/key.pub" --plan && ! grep -qi 'not the release key' "$tmp/s" && ok "--key with the pinned key itself: no warning" || fail "--key pinned: $(cat "$tmp/s")"
# the same key written another way is the same key (audit 0.5 T7): a tab, CRLF, a comment line first, the pinned key and another line
read -r kt kb _ <"$tmp/key.pub"; read -r ot ob _ <"$tmp/other.pub"
printf '%s\t%s test\n' "$kt" "$kb" >"$tmp/k-tab"; printf '%s %s\r\n' "$kt" "$kb" >"$tmp/k-crlf"
printf '# the release key\n\n  %s  %s\n' "$kt" "$kb" >"$tmp/k-comment"; printf '%s %s\n%s %s\n' "$kt" "$kb" "$ot" "$ob" >"$tmp/k-two"
for k in tab crlf comment two; do
  run --key "$tmp/k-$k" --require-signature --plan && grep -q 'install ran' "$tmp/s" && ! grep -qi 'not the release key' "$tmp/s" && ok "--key with the pinned key in a file with $k: no warning" || fail "--key $k: $(cat "$tmp/s")"
done
build; ssh-keygen -q -Y sign -f "$tmp/other" -n tonatiuh-release "$tmp/d/tonatiuh-9.9.9.tar.gz" 2>/dev/null; printf '%s\t%s\r\n' "$ot" "$ob" >"$tmp/o-tab"
run --key "$tmp/o-tab" --plan && grep -qi 'warning.*not the release key' "$tmp/s" && ok "another key in a tab and CRLF file: still warned" || fail "--key other tab: $(cat "$tmp/s")"
build; "$R/release/sign.sh" "$tmp/key" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1
run --llave "$tmp/other.pub" --plan; ! grep -q 'install ran' "$tmp/s" && ok "--llave with another key: stops" || fail "--llave other: $(cat "$tmp/s")"
"$R/release/sign.sh" "$tmp/missing" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1 && fail "sign.sh with a missing key should fail" || ok "sign.sh without the key: fails"
# verification 0.5b XT3: install.sh run through a symlinked folder: the signature next to the real folder still checks it
build; "$R/release/sign.sh" "$tmp/key" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1; echo changed >>"$tmp/d/9.9.9/tonatiuh"
(cd "$tmp/d/9.9.9" && find . -type f ! -name SHA256SUMS -printf '%P\0' | sort -z | xargs -0 sha256sum >SHA256SUMS); mkdir -p "$tmp/l"; ln -sfn "$tmp/d/9.9.9" "$tmp/l/9.9.9"
LANG=C.UTF-8 sh "$tmp/l/9.9.9/install.sh" --plan >"$tmp/s" 2>&1; ! grep -q 'install ran' "$tmp/s" && grep -q 'not the signed package' "$tmp/s" &&
  ok "through a symlinked folder: a changed package is still caught by the signature next to the real one" || fail "symlinked folder: $(cat "$tmp/s")"
# verification 0.5 VT8: --key naming no file never quietly drops the check of a .sig that is there
build; "$R/release/sign.sh" "$tmp/key" "$tmp/d/tonatiuh-9.9.9.tar.gz" >/dev/null 2>&1
run --key "$tmp/missing.pub" --plan; ! grep -q 'install ran' "$tmp/s" && grep -q 'missing.pub' "$tmp/s" && ok "--key with a missing file, without --require-signature: stops, naming it" || fail "--key missing, no require: $(cat "$tmp/s")"
echo; [ "$failures" = 0 ] && echo "signing: all green" || echo "signing: $failures red"; [ "$failures" = 0 ]
