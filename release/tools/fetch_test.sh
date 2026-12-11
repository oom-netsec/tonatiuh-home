#!/bin/bash
# A tool in the cache is checked again on every use (audit 0.3): a changed or corrupt copy is never handed out; it is fetched again.
set -u
here=$(cd "$(dirname "$0")" && pwd); tmp=$(mktemp -d); trap 'rm -rf "$tmp"' EXIT; failures=0
mkdir -p "$tmp/home/.cache/tonatiuh-producto/tools" "$tmp/bin"
printf '#!/bin/sh\necho "curl called" >>"%s/curl.log"; exit 22\n' "$tmp" >"$tmp/bin/curl"; chmod +x "$tmp/bin/curl"
d=$tmp/home/.cache/tonatiuh-producto/tools; v=$(sed -n 's/^ *shellcheck) *v=\([0-9.]*\);.*/\1/p' "$here/fetch.sh")
printf '#!/bin/sh\necho good\n' >"$d/shellcheck-$v"; chmod +x "$d/shellcheck-$v"; (cd "$d" && sha256sum "shellcheck-$v" >"shellcheck-$v.sha256")
s=$(HOME=$tmp/home PATH="$tmp/bin:$PATH" "$here/fetch.sh" shellcheck 2>&1) && [ "$s" = "$d/shellcheck-$v" ] && [ ! -f "$tmp/curl.log" ] &&
  echo "  ✓ a cached copy that matches its sum is used without downloading" || { echo "  ✗ good cache: $s"; failures=1; }
echo changed >>"$d/shellcheck-$v"
if s=$(HOME=$tmp/home PATH="$tmp/bin:$PATH" "$here/fetch.sh" shellcheck 2>&1); then echo "  ✗ a changed cached copy was handed out: $s"; failures=1
else grep -q 'curl called' "$tmp/curl.log" 2>/dev/null && echo "  ✓ a changed cached copy is not used: it is fetched again" || { echo "  ✗ changed cache: $s"; failures=1; }; fi
rm -f "$d/shellcheck-$v.sha256" "$tmp/curl.log"; printf '#!/bin/sh\necho old\n' >"$d/shellcheck-$v"; chmod +x "$d/shellcheck-$v"
HOME=$tmp/home PATH="$tmp/bin:$PATH" "$here/fetch.sh" shellcheck >/dev/null 2>&1 && { echo "  ✗ a cached copy without its sum was handed out"; failures=1; } || echo "  ✓ a cached copy without its sum is fetched again"
# the cache folder was «herramientas» until 0.4 (audit 0.4, N14): a good copy there is taken into «tools» without downloading
o=$tmp/home/.cache/tonatiuh-producto/herramientas; mkdir -p "$o"; rm -f "$d/shellcheck-$v" "$d/shellcheck-$v.sha256" "$tmp/curl.log"
printf '#!/bin/sh\necho old-folder\n' >"$o/shellcheck-$v"; chmod +x "$o/shellcheck-$v"; (cd "$o" && sha256sum "shellcheck-$v" >"shellcheck-$v.sha256")
s=$(HOME=$tmp/home PATH="$tmp/bin:$PATH" "$here/fetch.sh" shellcheck 2>&1) && [ "$s" = "$d/shellcheck-$v" ] && [ ! -f "$tmp/curl.log" ] && [ "$("$s")" = old-folder ] &&
  echo "  ✓ a good copy in the old herramientas folder is taken into tools, without downloading" || { echo "  ✗ old folder: $s"; failures=1; }
# a fresh download is checked against the pinned SHA-256 (audit 0.4, R11): a tarball with another sum is never unpacked into the cache
mkdir -p "$tmp/bad/shellcheck-v$v" "$tmp/bin2"; printf '#!/bin/sh\necho tampered\n' >"$tmp/bad/shellcheck-v$v/shellcheck"; chmod +x "$tmp/bad/shellcheck-v$v/shellcheck"
tar -cf "$tmp/bad.tar" -C "$tmp/bad" "shellcheck-v$v"
printf '#!/bin/sh\nwhile [ "$1" != -o ]; do shift; done; cp "%s/bad.tar" "$2"\n' "$tmp" >"$tmp/bin2/curl"; chmod +x "$tmp/bin2/curl"
rm -f "$d/shellcheck-$v" "$d/shellcheck-$v.sha256" "$o/shellcheck-$v"
if s=$(HOME=$tmp/home PATH="$tmp/bin2:$PATH" "$here/fetch.sh" shellcheck 2>&1); then echo "  ✗ a download with another SHA-256 was handed out: $s"; failures=1
else grep -q 'SHA256 does not match' <<<"$s" && [ ! -e "$d/shellcheck-$v" ] && echo "  ✓ a download with another SHA-256 is refused and nothing is cached" || { echo "  ✗ bad download: $s"; failures=1; }; fi
# another platform (audit 0.3.1, R9): the pinned binaries are Linux x86-64; elsewhere the tool on PATH, only at the pinned version
vg=$(sed -n 's/^ *gitleaks) *v=\([0-9.]*\);.*/\1/p' "$here/fetch.sh"); mkdir -p "$tmp/mac"
printf '#!/bin/sh\n[ "$1" = -sm ] && echo "Darwin arm64" || echo Darwin\n' >"$tmp/mac/uname"; chmod +x "$tmp/mac/uname"
rm -f "$tmp/curl.log"
other_platform() { HOME=$tmp/home PATH="$tmp/mac:$tmp/bin:$PATH" "$here/fetch.sh" gitleaks 2>&1; }
if s=$(other_platform); then echo "  ✗ on another platform without a gitleaks on PATH it should stop: $s"; failures=1
else grep -q "install gitleaks $vg" <<<"$s" && [ ! -f "$tmp/curl.log" ] && echo "  ✓ another platform, no gitleaks: it says what to install, in English, and downloads nothing" || { echo "  ✗ another platform, no gitleaks: $s"; failures=1; }; fi
printf '#!/bin/sh\necho 8.0.0\n' >"$tmp/mac/gitleaks"; chmod +x "$tmp/mac/gitleaks"
s=$(other_platform) && { echo "  ✗ a gitleaks of another version on PATH was handed out: $s"; failures=1; } || echo "  ✓ another platform: a gitleaks of another version on PATH is not used"
printf '#!/bin/sh\necho %s\n' "$vg" >"$tmp/mac/gitleaks"
s=$(other_platform) && [ "$s" = "$tmp/mac/gitleaks" ] && echo "  ✓ another platform: the gitleaks on PATH at the pinned version is used" || { echo "  ✗ another platform, gitleaks $vg on PATH: $s"; failures=1; }
exit "$failures"
