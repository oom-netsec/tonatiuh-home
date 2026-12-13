#!/bin/bash
# Audit 0.5 T4: «tonatiuh update <folder>» checks the folder before anything runs as root, as install.sh does: every file against its
# SHA256SUMS and, when the release signature is next to the package, that signature with the pinned key (or --key on purpose, said);
# --require-signature stops without one. The check is the installed CLI's: the folder's own CLI never runs before it.
source "$(dirname "$0")/common.sh"
echo "update checks the folder"
setup debian-13; with_docker
tonatiuh install --yes --firewall no >"$tmp/s" 2>&1 || { fail "install failed"; cat "$tmp/s"; }
ssh-keygen -q -t ed25519 -N '' -C test -f "$tmp/key"; ssh-keygen -q -t ed25519 -N '' -C other -f "$tmp/other"
newpkg() { # a 0.1.1 next to its tar.gz, in $tmp/u; its CLI leaves a mark when it runs
  rm -rf "$tmp/u"; mkdir -p "$tmp/u"; cp -r "$PKG" "$tmp/u/0.1.1"; local n=$tmp/u/0.1.1
  sed -i 's/^version=.*/version=0.1.1/' "$n/version.txt"; sed -i 's/:0.1.0 /:0.1.1 /' "$n"/images-*.txt; mv "$n/tonatiuh-images-0.1.0.tar" "$n/tonatiuh-images-0.1.1.tar"
  printf '\n# test: the new CLI ran\ntouch "%s/new-cli-ran"\n' "$tmp" >>"$n/tonatiuh"; resum "$n"; rm -f "$tmp/new-cli-ran"
  tar -C "$tmp/u" -czf "$tmp/u/tonatiuh-0.1.1.tar.gz" 0.1.1
}
up() { s=$(LANG=C.UTF-8 sh "$ROOT/tonatiuh" update "$tmp/u/0.1.1" --yes "$@" 2>&1 </dev/null); rc=$?; }
newpkg; echo tampered >>"$tmp/u/0.1.1/compose.yml"; up
[ "$rc" != 0 ] && grep -q 'SHA256SUMS' <<<"$s" && [ ! -e "$tmp/new-cli-ran" ] && grep -q 'TONATIUH_VERSION=0.1.0' "$ROOT/tonatiuh.env" &&
  ok "a changed file in the folder: refused before its CLI runs, nothing changed" || fail "tampered ($rc): $(tail -2 <<<"$s")"
newpkg; up --require-signature
[ "$rc" != 0 ] && grep -q 'require-signature' <<<"$s" && [ ! -e "$tmp/new-cli-ran" ] && ok "--require-signature without a signature: refused" || fail "require without sig ($rc): $(tail -2 <<<"$s")"
newpkg; ssh-keygen -q -Y sign -f "$tmp/other" -n tonatiuh-release "$tmp/u/tonatiuh-0.1.1.tar.gz"; up --key "$tmp/key.pub"
[ "$rc" != 0 ] && grep -q 'NOT valid' <<<"$s" && [ ! -e "$tmp/new-cli-ran" ] && ok "a signature by a key that is not the one given: refused" || fail "other key ($rc): $(tail -2 <<<"$s")"
newpkg; ssh-keygen -q -Y sign -f "$tmp/key" -n tonatiuh-release "$tmp/u/tonatiuh-0.1.1.tar.gz"; up --require-signature --key "$tmp/key.pub"
[ "$rc" = 0 ] && grep -q 'not the release key' <<<"$s" && [ -e "$tmp/new-cli-ran" ] && grep -q 'TONATIUH_VERSION=0.1.1' "$ROOT/tonatiuh.env" &&
  ok "signed and checked with --key: updates, saying the key is not the release key" || fail "signed with --key ($rc): $(tail -3 <<<"$s")"
setup debian-13; with_docker; tonatiuh install --yes --firewall no >"$tmp/s" 2>&1
newpkg; up
[ "$rc" = 0 ] && grep -qi 'signature was not checked' <<<"$s" && grep -q 'TONATIUH_VERSION=0.1.1' "$ROOT/tonatiuh.env" && ok "summed, no signature next to it: updates, warning that only the sums were checked" || fail "no sig ($rc): $(tail -3 <<<"$s")"
# the same key written another way is the same key (T7): with the test key pinned in both CLIs, --key with it in a file with a comment
# line, a tab and CRLF updates without the warning; another key written that way is still named
read -r kt kb _ <"$tmp/key.pub"; read -r ot ob _ <"$tmp/other.pub"
printf '# the release key\r\n%s\t%s\r\n' "$kt" "$kb" >"$tmp/k-odd"; printf '%s\t%s\r\n' "$ot" "$ob" >"$tmp/o-odd"
pinned() { # <signing key>: a fresh install and a new package whose CLIs pin the test key, signed by <signing key>
  setup debian-13; with_docker; tonatiuh install --yes --firewall no >"$tmp/s" 2>&1; newpkg
  sed -i "s|^PINNED_KEY=.*|PINNED_KEY='$kt $kb'|" "$ROOT/tonatiuh" "$tmp/u/0.1.1/tonatiuh"; resum "$tmp/u/0.1.1"
  tar -C "$tmp/u" -czf "$tmp/u/tonatiuh-0.1.1.tar.gz" 0.1.1; ssh-keygen -q -Y sign -f "$1" -n tonatiuh-release "$tmp/u/tonatiuh-0.1.1.tar.gz"
}
pinned "$tmp/key"; up --require-signature --key "$tmp/k-odd"
[ "$rc" = 0 ] && ! grep -q 'not the release key' <<<"$s" && grep -q 'TONATIUH_VERSION=0.1.1' "$ROOT/tonatiuh.env" &&
  ok "--key with the pinned key in a file with a comment line, a tab and CRLF: updates, no warning" || fail "pinned key, odd file ($rc): $(tail -3 <<<"$s")"
pinned "$tmp/other"; up --require-signature --key "$tmp/o-odd"
[ "$rc" = 0 ] && grep -q 'not the release key' <<<"$s" && ok "another key in such a file: still warned" || fail "other key, odd file ($rc): $(tail -3 <<<"$s")"
grep -q "^PINNED_KEY='$(sed -n "s/^PINNED_KEY='\(.*\)'$/\1/p" "$REPO/release/install.sh")'$" "$REPO/release/tonatiuh" && ok "the CLI pins the same release key as install.sh" || fail "the CLI's PINNED_KEY differs from install.sh's"
finish "update checks the folder"
