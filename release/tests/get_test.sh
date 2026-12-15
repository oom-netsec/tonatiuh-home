#!/bin/bash
# get.sh (design 0.5 §2): against a fake Release served here, signed with a test key. It installs only what the pinned key signed and
# SHA256SUMS lists, and stops on anything else: a bad signature, a bad sum, a version that does not exist, another key. On a machine
# that already has Tonatiuh it updates instead. The test copy differs from get.sh only in the key, the Releases URL and http
# (release/tools/get-for.sh, the same one the matrix uses).
# It also runs get.sh under dash (Debian's /bin/sh): without dash it is red, unless TONATIUH_NO_DASH=1 says so on purpose.
set -u
R=$(cd "$(dirname "$0")/../.." && pwd); tmp=$(mktemp -d); failures=0; srv=
trap '[ -z "$srv" ] || kill "$srv" 2>/dev/null; rm -rf "$tmp"' EXIT
ok() { echo "  ✓ $1"; }; fail() { echo "  ✗ $1"; failures=$((failures + 1)); }
echo "get.sh"
get=$R/release/get.sh; variant=$R/release/tools/get-for.sh
[ -f "$get" ] && [ -x "$variant" ] || { fail "release/get.sh or release/tools/get-for.sh is missing"; exit 1; }

# keys: the test's release key and another one
ssh-keygen -q -t ed25519 -N '' -C test -f "$tmp/key"; ssh-keygen -q -t ed25519 -N '' -C other -f "$tmp/other"
sign() { rm -f "$2.sig"; ssh-keygen -q -Y sign -f "$1" -n tonatiuh-release "$2"; }
# a fake package 9.9.9: its install.sh and CLI only say what they were called with
pkg() { # <dir> <version>
  mkdir -p "$1/$2"; printf 'version=%s\n' "$2" >"$1/$2/version.txt"
  printf '#!/bin/sh\necho "install.sh $*" >>"%s/ran"\n[ "$2" != --key ] || cat "$3" >"%s/key-given"\n' "$tmp" "$tmp" >"$1/$2/install.sh"
  printf '#!/bin/sh\necho "pkg-tonatiuh $* root=${TONATIUH_ROOT:-}" >>"%s/ran"\n' "$tmp" >"$1/$2/tonatiuh"   # the package's own CLI
  (cd "$1" && tar -czf "tonatiuh-$2.tar.gz" "$2" && rm -rf "$2" && sha256sum "tonatiuh-$2.tar.gz" >SHA256SUMS)
  sign "$tmp/key" "$1/tonatiuh-$2.tar.gz"; sign "$tmp/key" "$1/SHA256SUMS"
}
rel=$tmp/www/r; pkg "$rel/download/v9.9.9" 9.9.9; pkg "$rel/download/v9.9.6" 9.9.6; mkdir -p "$rel/latest"; ln -s ../download/v9.9.9 "$rel/latest/download"
port=$(python3 -I -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')
(cd "$tmp/www" && exec python3 -I -m http.server --bind 127.0.0.1 "$port" >/dev/null 2>&1) & srv=$!
for _ in $(seq 50); do curl -fs "http://127.0.0.1:$port/r/download/v9.9.9/SHA256SUMS" >/dev/null && break; sleep 0.1; done
"$variant" "$get" "$tmp/key.pub" "http://127.0.0.1:$port/r" >"$tmp/get.sh" || fail "get-for.sh failed"

# root is faked (id -u says 0) so nothing here needs sudo; the CLI of an installation already here is faked too
mkdir -p "$tmp/bin" "$tmp/t"; printf '#!/bin/sh\n[ "$1" = -u ] && echo 0 || exec /usr/bin/id "$@"\n' >"$tmp/bin/id"
printf '#!/bin/sh\nprintf "%%s\\n" "$*" >>"%s/curl-args"\nexec %s "$@"\n' "$tmp" "$(command -v curl)" >"$tmp/bin/curl"   # what get.sh asks curl
chmod +x "$tmp/bin/"*   # no «tonatiuh» on the PATH: get.sh must not need one (audit 0.5 T1)
run() { # <get.sh> [args…]: in a clean environment, with no installation (TONATIUH_ROOT empty) unless $root is set
  rm -f "$tmp/ran" "$tmp/curl-args"; env -i PATH="$tmp/bin:/usr/bin:/bin" HOME="$tmp" TMPDIR="$tmp/t" TONATIUH_ROOT="${root:-$tmp/none}" ${SH:-sh} "$@" >"$tmp/out" 2>&1
}
says() { grep -qi -- "$1" "$tmp/out"; }

run "$tmp/get.sh" --yes && grep -qx 'install.sh --require-signature --key /[^ ]*/tonatiuh-release.pub --yes' "$tmp/ran" &&
  ok "the latest Release, signed and summed: install.sh runs (--require-signature, with the key get.sh checked with)" || fail "a good Release: $(tail -3 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
[ "$(cut -d' ' -f1,2 "$tmp/key-given" 2>/dev/null)" = "$(cut -d' ' -f1,2 "$tmp/key.pub")" ] && ok "install.sh is given the key get.sh checked with" || fail "install.sh got another key: $(cat "$tmp/key-given" 2>/dev/null)"
run "$tmp/get.sh" --version 9.9.9 --yes && [ -s "$tmp/ran" ] && ok "--version 9.9.9: installs that one" || fail "--version 9.9.9: $(tail -3 "$tmp/out")"
nothing() { [ ! -e "$tmp/ran" ]; }
run "$tmp/get.sh" --version 1.2.3 --yes; e=$?
[ $e != 0 ] && nothing && says 1.2.3 && ok "a version that does not exist: stops, naming it" || fail "a version that does not exist: exit $e: $(tail -3 "$tmp/out")"
# curl: -q first (no ~/.curlrc), and redirects only to the Releases URL's own scheme, https for a built get.sh (audit 0.5 T13, T8)
run "$tmp/get.sh" --yes; [ -s "$tmp/curl-args" ] && ! grep -qv '^-q .*--proto =http --proto-redir =http ' "$tmp/curl-args" &&
  ok "curl: -q first, and --proto/--proto-redir the Releases URL's scheme" || fail "curl called with: $(cat "$tmp/curl-args" 2>/dev/null)"
"$variant" "$get" "$tmp/key.pub" "https://127.0.0.1:9/r" >"$tmp/get-https.sh"
run "$tmp/get-https.sh" --yes; grep -q '^-q .*--proto =https --proto-redir =https ' "$tmp/curl-args" && ok "and =https for an https Releases URL" || fail "https: curl called with: $(cat "$tmp/curl-args" 2>/dev/null)"
# the key and the signature requirement are get.sh's own: never among the options for install.sh, refused before downloading (T6)
for o in --key --llave --require-signature --exigir-firma; do
  run "$tmp/get.sh" --yes "$o" "$tmp/other.pub"; e=$?
  [ $e != 0 ] && nothing && [ ! -e "$tmp/curl-args" ] && says "$o" && ok "$o among the extra options: refused before downloading" || fail "$o: exit $e: $(tail -2 "$tmp/out"; cat "$tmp/curl-args" 2>/dev/null)"
done
# a --version that is not X.Y.Z: refused before downloading (T8)
for w in 1.2 x; do
  run "$tmp/get.sh" --version "$w" --yes; e=$?
  [ $e != 0 ] && nothing && [ ! -e "$tmp/curl-args" ] && says 'not X.Y.Z' && ok "--version $w: refused before downloading" || fail "--version $w: exit $e: $(tail -2 "$tmp/out"; cat "$tmp/curl-args" 2>/dev/null)"
done
# the package comes from download/v<version>/, the folder of the version SHA256SUMS names, not from latest/ (T8)
rm "$rel/latest/download"; mkdir "$rel/latest/download"; cp "$rel/download/v9.9.9/SHA256SUMS" "$rel/download/v9.9.9/SHA256SUMS.sig" "$rel/latest/download/"
for x in '' .sig; do cp "$rel/download/v9.9.6/tonatiuh-9.9.6.tar.gz$x" "$rel/latest/download/tonatiuh-9.9.9.tar.gz$x"; done
run "$tmp/get.sh" --yes && grep -q '^install\.sh ' "$tmp/ran" && ok "the package is downloaded from download/v9.9.9/, not from latest/download/" || fail "package from latest/: $(tail -2 "$tmp/out")"
rm -rf "$rel/latest/download"; ln -s ../download/v9.9.9 "$rel/latest/download"

broken() { # <case> <what to break in the Release, run in it> <word expected in the message>: v9.9.9 broken, then put back
  rm -rf "$tmp/keep"; cp -a "$rel/download/v9.9.9" "$tmp/keep"
  (cd "$rel/download/v9.9.9" && eval "$2")
  run "$tmp/get.sh" --version 9.9.9 --yes; e=$?
  rm -rf "$rel/download/v9.9.9"; mv "$tmp/keep" "$rel/download/v9.9.9"
  [ $e != 0 ] && nothing && says "$3" && ok "$1: stops before installing" || fail "$1: exit $e, ran: $(cat "$tmp/ran" 2>/dev/null): $(tail -3 "$tmp/out")"
}
broken "SHA256SUMS signed by another key" 'rm -f SHA256SUMS.sig; ssh-keygen -q -Y sign -f "$tmp/other" -n tonatiuh-release SHA256SUMS' signature
broken "SHA256SUMS changed after it was signed" 'sed -i "s/^[0-9a-f]*/$(printf %064d 0)/" SHA256SUMS' signature
broken "no SHA256SUMS.sig" 'rm -f SHA256SUMS.sig' SHA256SUMS.sig
broken "a package that does not match SHA256SUMS" 'echo x >>tonatiuh-9.9.9.tar.gz' sum
broken "the package signed by another key (its sum right)" 'rm -f tonatiuh-9.9.9.tar.gz.sig; ssh-keygen -q -Y sign -f "$tmp/other" -n tonatiuh-release tonatiuh-9.9.9.tar.gz' signature
broken "the signed SHA256SUMS of another release (9.9.6) in this one" 'cp ../v9.9.6/SHA256SUMS ../v9.9.6/SHA256SUMS.sig .' 9.9.6
# a signed SHA256SUMS naming two packages, or none: exactly one or nothing (T8); the latest Release, so no --version to compare with
one() { # <case> <SHA256SUMS, a printf format given the package's sum>
  rm -rf "$tmp/keep"; cp -a "$rel/download/v9.9.9" "$tmp/keep"
  # shellcheck disable=SC2059
  (cd "$rel/download/v9.9.9" && printf "$2" "$(sha256sum <tonatiuh-9.9.9.tar.gz | cut -d' ' -f1)" >SHA256SUMS); sign "$tmp/key" "$rel/download/v9.9.9/SHA256SUMS"
  run "$tmp/get.sh" --yes; e=$?
  rm -rf "$rel/download/v9.9.9"; mv "$tmp/keep" "$rel/download/v9.9.9"
  [ $e != 0 ] && nothing && says 'exactly one' && ok "$1: stops" || fail "$1: exit $e, ran: $(cat "$tmp/ran" 2>/dev/null): $(tail -2 "$tmp/out")"
}
one "a signed SHA256SUMS naming two packages" "%s  tonatiuh-9.9.9.tar.gz\n$(printf %064d 0)  tonatiuh-9.9.8.tar.gz\n"
one "a signed SHA256SUMS naming no package" "%s  other.tar.gz\n"
# verification 0.5 T3: get.sh never installs a release older than its own version (stamped from release/version at build time),
# on any machine, a fresh one too, unless --allow-downgrade
grep -qx "OWN_VERSION='$(cat "$R/release/version")'" "$tmp/get.sh" && ok "get-for.sh stamps get.sh with release/version" || fail "get.sh's OWN_VERSION is not release/version: $(grep '^OWN_VERSION=' "$tmp/get.sh")"
"$variant" "$get" "$tmp/key.pub" "http://127.0.0.1:$port/r" 9.9.7 >"$tmp/get-997.sh"
run "$tmp/get-997.sh" --version 9.9.6 --yes; e=$?
[ $e != 0 ] && nothing && says 'older' && ok "a get.sh of 9.9.7 on a fresh machine: release 9.9.6 refused" || fail "older than get.sh: exit $e: $(tail -2 "$tmp/out")"
run "$tmp/get-997.sh" --version 9.9.6 --allow-downgrade --yes && grep -q '^install\.sh .*--allow-downgrade' "$tmp/ran" && ok "with --allow-downgrade it installs it" || fail "older with --allow-downgrade: $(tail -2 "$tmp/out")"
run "$tmp/get-997.sh" --yes && grep -q '^install\.sh ' "$tmp/ran" && ok "a release newer than get.sh's own version: installs" || fail "newer than get.sh: $(tail -2 "$tmp/out")"
# the key swapped: the shipped get.sh (the pinned release key) against this Release, signed with the test key
"$variant" "$get" - "http://127.0.0.1:$port/r" >"$tmp/get-pinned.sh"
grep -qF "$(cut -d' ' -f1,2 "$R/release/signing/tonatiuh-release.pub")" "$tmp/get-pinned.sh" || fail "get-for.sh with «-» did not keep the pinned key"
run "$tmp/get-pinned.sh" --yes; e=$?
[ $e != 0 ] && nothing && says signature && ok "a Release signed with another key than the pinned one: stops" || fail "swapped key: exit $e: $(tail -3 "$tmp/out")"

# the shipped one: build.sh makes it with the pinned key and the repository's https Releases URL
"$variant" "$get" - "https://example.com/someone/tonatiuh/releases" >"$tmp/get-shipped.sh" &&
  grep -qx "RELEASES='https://example.com/someone/tonatiuh/releases'" "$tmp/get-shipped.sh" && 
  grep -qx "PINNED_KEY='$(cut -d' ' -f1,2 "$R/release/signing/tonatiuh-release.pub")'" "$tmp/get-shipped.sh" &&
  ok "for an https Releases URL and «-»: the pinned key, https only" || fail "the shipped form: $(grep -E '^(RELEASES|PROTO|PINNED_KEY)=' "$tmp/get-shipped.sh")"
grep -q 'release/tools/get-for.sh release/get.sh - "${repo_url}releases" >release/output/get.sh' "$R/release/build.sh" &&
  ok "build.sh makes release/output/get.sh that way, from the repository URL" || fail "build.sh does not make release/output/get.sh with get-for.sh"
# the test copy is generated from the shipped one and differs from it only in the two constants: the key and the Releases URL
d=$(diff "$tmp/get-shipped.sh" "$tmp/get.sh" | grep '^[<>]' | sed 's/^[<>] //' | cut -d= -f1 | sort -u | tr '\n' ' ')
[ "$d" = "PINNED_KEY RELEASES " ] && ok "the test copy differs from the shipped get.sh only in PINNED_KEY and RELEASES" || fail "the test copy also differs in: $d"
# already installed: it updates with the package's own CLI, never installs again, whatever the PATH (audit 0.5 T1). Installed is what
# «tonatiuh install» calls installed: the manifest's «done» record, or a 0.3 root (verification 0.5 VT1)
manifest() { # <version> [finished]: an install.json as the CLI writes it
  printf '{"version": "%s", "items": [\n  {"type": "dir", "value": "/x"},\n' "$1"; [ -z "${2:-}" ] || printf '  {"type": "done", "value": "complete"},\n'; printf ']}\n'; }
mkdir -p "$tmp/installed"; manifest 9.9.6 finished >"$tmp/installed/install.json"
root=$tmp/installed run "$tmp/get.sh" --yes && grep -q "^pkg-tonatiuh update /.*/9\.9\.9 --require-signature --key /[^ ]*/tonatiuh-release.pub --yes root=$tmp/installed$" "$tmp/ran" && ! grep -q install.sh "$tmp/ran" &&
  ok "with Tonatiuh installed and no «tonatiuh» on the PATH: the package's CLI updates it, checking the signature with get.sh's key (audit 0.5 T4), install.sh never runs" || fail "already installed: $(tail -3 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
mkdir -p "$tmp/installed03"; echo '[]' >"$tmp/installed03/instalacion.json"; echo TONATIUH_VERSION=0.3.1 >"$tmp/installed03/tonatiuh.env"
root=$tmp/installed03 run "$tmp/get.sh" --yes && grep -q "^pkg-tonatiuh update .* root=$tmp/installed03$" "$tmp/ran" && ! grep -q install.sh "$tmp/ran" &&
  ok "a 0.3 installation (instalacion.json): updated too" || fail "0.3 installed: $(tail -3 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
# what 0.3's uninstall keeps, instalacion.json and no tonatiuh.env, is not an installation: install.sh, whose CLI says what to do (XT2)
mkdir -p "$tmp/kept03"; echo '[]' >"$tmp/kept03/instalacion.json"
root=$tmp/kept03 run "$tmp/get.sh" --yes && grep -q '^install\.sh --require-signature' "$tmp/ran" && ! grep -q '^pkg-tonatiuh' "$tmp/ran" &&
  ok "the data a 0.3 uninstall kept: install.sh, never «update» (it has nothing to update)" || fail "0.3 kept data: $(tail -2 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
run "$tmp/get.sh" --yes --root "$tmp/installed" && grep -q "^pkg-tonatiuh update .* root=$tmp/installed$" "$tmp/ran" && ! grep -q install.sh "$tmp/ran" &&
  ok "--root <an installation>: decided on that root, and updated" || fail "--root installed: $(tail -3 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
# the root of an installation made with another --root, when neither --root nor TONATIUH_ROOT is given again (verification 0.5 VT4):
# 0.3's TONATIUH_RAIZ, which the CLI still honours, and the root the CLI's wrapper (/usr/local/bin/tonatiuh) names
bare() { rm -f "$tmp/ran"; env -i PATH="$tmp/bin:/usr/bin:/bin" HOME="$tmp" TMPDIR="$tmp/t" "$@" sh "$tmp/get.sh" --yes >"$tmp/out" 2>&1; }
bare TONATIUH_RAIZ="$tmp/installed" && grep -q "^pkg-tonatiuh update .* root=$tmp/installed$" "$tmp/ran" && ok "TONATIUH_RAIZ (0.3's name) names the root too" || fail "TONATIUH_RAIZ: $(tail -2 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
mkdir -p "$tmp/sys/usr/local/bin"; printf '#!/bin/sh\nTONATIUH_ROOT=%s exec sh %s/tonatiuh "$@"\n' "$tmp/installed" "$tmp/installed" >"$tmp/sys/usr/local/bin/tonatiuh"
bare TONATIUH_SYSROOT="$tmp/sys" && grep -q "^pkg-tonatiuh update .* root=$tmp/installed$" "$tmp/ran" && ! grep -q install.sh "$tmp/ran" &&
  ok "an installation in another root, named by the CLI's wrapper: updated there, not installed again in /opt/tonatiuh" || fail "wrapper root: $(tail -2 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
printf '#!/bin/sh\nTONATIUH_RAIZ=%s exec sh %s/tonatiuh "$@"\n' "$tmp/installed03" "$tmp/installed03" >"$tmp/sys/usr/local/bin/tonatiuh"
bare TONATIUH_SYSROOT="$tmp/sys" && grep -q "^pkg-tonatiuh update .* root=$tmp/installed03$" "$tmp/ran" && ok "and 0.3's wrapper (TONATIUH_RAIZ)" || fail "0.3 wrapper root: $(tail -2 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
# a manifest with no «done» record is a cut install, or the data a default uninstall kept: install.sh carries on over it, as
# «tonatiuh install» does; never «up to date», never «update» (VT1)
mkdir -p "$tmp/cut"; manifest 9.9.9 >"$tmp/cut/install.json"; echo TONATIUH_VERSION=9.9.9 >"$tmp/cut/tonatiuh.env"
root=$tmp/cut run "$tmp/get.sh" --yes && grep -q '^install\.sh --require-signature' "$tmp/ran" && ! says 'up to date' &&
  ok "a cut install of the same version (no «done» record): install.sh carries it on, not «up to date»" || fail "cut install: $(tail -2 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
mkdir -p "$tmp/kept"; manifest 9.9.6 >"$tmp/kept/install.json"   # what «uninstall» leaves: the manifest of the data, no tonatiuh.env
root=$tmp/kept run "$tmp/get.sh" --yes && grep -q '^install\.sh --require-signature' "$tmp/ran" && ! grep -q '^pkg-tonatiuh' "$tmp/ran" &&
  ok "the data an uninstall kept: install.sh installs over it" || fail "kept data: $(tail -2 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"

# never backwards (T11, T3, VT6): the same version installed is «up to date», exit 0; an older release is never put over an
# installation («tonatiuh update» only goes forward), and over the data an uninstall kept only with --allow-downgrade
mkdir -p "$tmp/same"; manifest 9.9.6 finished >"$tmp/same/install.json"; echo TONATIUH_VERSION=9.9.9 >"$tmp/same/tonatiuh.env"
root=$tmp/same run "$tmp/get.sh" --yes && nothing && says 'up to date' && ok "the same version installed: up to date, exit 0, nothing run" || fail "same version: exit $?: $(tail -2 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
mkdir -p "$tmp/newer"; manifest 9.9.6 finished >"$tmp/newer/install.json"; echo TONATIUH_VERSION=10.0.0 >"$tmp/newer/tonatiuh.env"
for o in '' --allow-downgrade; do
  root=$tmp/newer run "$tmp/get.sh" --yes $o; e=$?
  [ $e != 0 ] && nothing && says 'only goes forward' && ok "a release older than the installed one${o:+, even with $o}: refused before downloading the package" || fail "downgrade $o: exit $e: $(tail -2 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
done
mkdir -p "$tmp/keptnewer"; manifest 10.0.0 >"$tmp/keptnewer/install.json"
root=$tmp/keptnewer run "$tmp/get.sh" --yes; e=$?
[ $e != 0 ] && nothing && says 'allow-downgrade' && says '10.0.0' && ok "the data of a newer version kept by an uninstall: refused, naming --allow-downgrade (T3)" || fail "kept newer data: exit $e: $(tail -2 "$tmp/out")"
root=$tmp/keptnewer run "$tmp/get.sh" --yes --allow-downgrade && grep -q '^install\.sh --require-signature .* --allow-downgrade' "$tmp/ran" &&
  ok "with --allow-downgrade: install.sh, told so" || fail "kept newer, --allow-downgrade: $(tail -2 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
# verification 0.5b XT6: a manifest only root can read (a root umask of 077): get.sh cannot tell what is here, so it stops and asks
# for root before downloading the package, instead of calling an installation «not installed»
if [ "$(/usr/bin/id -u)" != 0 ]; then
  mkdir -p "$tmp/private"; manifest 9.9.6 finished >"$tmp/private/install.json"; echo TONATIUH_VERSION=9.9.9 >"$tmp/private/tonatiuh.env"; chmod 600 "$tmp/private/install.json"
  chmod 000 "$tmp/private/install.json"; root=$tmp/private run "$tmp/get.sh" --yes; e=$?; chmod 600 "$tmp/private/install.json"
  [ $e != 0 ] && nothing && says 'cannot read' && says 'sudo' && ! grep -q 'tonatiuh-9.9.9.tar.gz' "$tmp/curl-args" &&
    ok "a manifest it cannot read: stops before the package, asking for root" || fail "unreadable manifest: exit $e: $(tail -2 "$tmp/out")"
else echo "  - running as root: the unreadable manifest case cannot be made"; fi
# verification 0.5 T3: a get.sh with a Releases URL but no stamped version (only a hand edit makes one) is not a release's either
sed "s/^OWN_VERSION=.*/OWN_VERSION='@VERSION@'/" "$tmp/get.sh" >"$tmp/get-unstamped.sh"
run "$tmp/get-unstamped.sh" --yes; e=$?
[ $e != 0 ] && nothing && [ ! -e "$tmp/curl-args" ] && says 'not built' && ok "a Releases URL without a stamped version: refuses before downloading" || fail "unstamped version: exit $e: $(tail -2 "$tmp/out")"
# wget: https only, like curl; a wget that cannot (BusyBox) stops and asks for curl
mkdir -p "$tmp/wbin"; for x in sh sed grep cut tar sha256sum ssh-keygen mktemp rm cat printf id env tr head; do ln -sf "$(command -v "$x")" "$tmp/wbin/$x"; done
"$variant" "$get" "$tmp/key.pub" "https://127.0.0.1:9/r" >"$tmp/get-https.sh"
printf '#!/bin/sh\n[ "$1" = --help ] && { echo "  --https-only"; exit 0; }\necho "wget $*" >>"%s/wget-args"; exit 1\n' "$tmp" >"$tmp/wbin/wget"; chmod +x "$tmp/wbin/wget"
rm -f "$tmp/wget-args"; env -i PATH="$tmp/wbin" HOME="$tmp" sh "$tmp/get-https.sh" --yes >"$tmp/out" 2>&1
grep -q -- '--https-only' "$tmp/wget-args" 2>/dev/null && ok "wget (no curl): asked for https only" || fail "wget without --https-only: $(cat "$tmp/wget-args" 2>/dev/null)"
printf '#!/bin/sh\n[ "$1" = --help ] && { echo "BusyBox wget"; exit 0; }\necho "wget $*" >>"%s/wget-args"; exit 1\n' "$tmp" >"$tmp/wbin/wget"
rm -f "$tmp/wget-args"; env -i PATH="$tmp/wbin" HOME="$tmp" sh "$tmp/get-https.sh" --yes >"$tmp/out" 2>&1; e=$?
[ $e != 0 ] && [ ! -e "$tmp/wget-args" ] && grep -qi curl "$tmp/out" && ok "a wget that cannot keep to https: stops before downloading, asking for curl" || fail "busybox wget: exit $e: $(tail -2 "$tmp/out")"

# not root: sudo only when asked for; without a terminal to ask on, only with --yes
printf '#!/bin/sh\n[ "$1" = -u ] && echo 1000 || exec /usr/bin/id "$@"\n' >"$tmp/bin/id"
printf '#!/bin/sh\necho "sudo $*" >>"%s/ran"\n' "$tmp" >"$tmp/bin/sudo"; chmod +x "$tmp/bin/sudo"
SH="setsid -w sh" run "$tmp/get.sh" </dev/null; e=$?   # setsid: no controlling terminal
[ $e != 0 ] && nothing && says --yes && ok "not root, no terminal and no --yes: stops and says how (sudo)" || fail "not root without --yes: exit $e: $(tail -3 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"
run "$tmp/get.sh" --yes && grep -q "^sudo env TONATIUH_ROOT=$tmp/none sh /.*/9\.9\.9/install\.sh --require-signature --key /[^ ]*/tonatiuh-release\.pub --yes$" "$tmp/ran" && says 'sudo' &&
  ok "not root with --yes: install.sh through sudo, said first, given the root (sudo resets the environment; VT4)" || fail "not root with --yes: $(tail -3 "$tmp/out"; cat "$tmp/ran" 2>/dev/null)"

# the shipped file: unbuilt it refuses; POSIX sh; the same key as install.sh and release/signing
run "$get" --yes; e=$?
[ $e != 0 ] && nothing && says 'not built' && ok "get.sh as it is in the tree (no Releases URL): refuses" || fail "unbuilt get.sh: exit $e: $(tail -3 "$tmp/out")"
head -1 "$get" | grep -qx '#!/bin/sh' && shellcheck -s sh "$get" && ok "POSIX sh (shellcheck -s sh)" || fail "get.sh is not clean POSIX sh"
for s in dash "busybox sh"; do
  command -v "${s%% *}" >/dev/null || { if [ "$s" != dash ] || [ "${TONATIUH_NO_DASH:-}" = 1 ]; then echo "  - $s not here"
    else fail "dash is not installed: get.sh was not run under a POSIX shell (TONATIUH_NO_DASH=1 to go without it on purpose)"; fi; continue; }
  SH=$s run "$tmp/get.sh" --yes; :   # (id says 1000 now: through the fake sudo)
  grep -q 'install.sh --require-signature --key' "$tmp/ran" 2>/dev/null && ok "runs under $s" || fail "under $s: $(tail -3 "$tmp/out")"
done
[ -z "$(ls -A "$tmp/t")" ] && ok "no temporary folder left behind, whether it installed or stopped" || fail "left in TMPDIR: $(ls -A "$tmp/t")"
k=$(sed -n "s/^PINNED_KEY='\(.*\)'$/\1/p" "$get")
[ -n "$k" ] && [ "$k" = "$(sed -n "s/^PINNED_KEY='\(.*\)'$/\1/p" "$R/release/install.sh")" ] && [ "$k" = "$(cut -d' ' -f1,2 "$R/release/signing/tonatiuh-release.pub")" ] &&
  ok "the pinned key: the same in get.sh, install.sh and release/signing" || fail "get.sh's pinned key differs from install.sh's or release/signing's"

echo; [ "$failures" = 0 ] && echo "get: all green" || echo "get: $failures failed"; exit "$failures"
