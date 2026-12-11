#!/bin/bash
# Guardian test with synthetic data. The values that must turn it red are built from pieces at run time,
# so this file does not flag itself when the guardian checks the repo.
set -u
# the maintainer's own blocklist (all.sh exports it) would win over the test's in the hooks: the test uses only its own
unset TONATIUH_BLOCKLIST TONATIUH_LISTA_NEGRA
here=$(cd "$(dirname "$0")" && pwd)
g="$here/guardian.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
failures=0

# red <case> <text expected in the output> <command...>: must exit non-zero and say the text.
red() {
  local name=$1 want=$2 out rc
  shift 2
  out=$("$@" 2>&1); rc=$?
  if [ "$rc" -ne 0 ] && grep -qF -- "$want" <<<"$out"; then echo "  ✓ $name"
  else echo "  ✗ $name (rc=$rc, expected «$want»)"; sed 's/^/      /' <<<"$out"; failures=$((failures + 1)); fi
}
# green <case> <command...>: must exit 0 and say nothing.
green() {
  local name=$1 out rc
  shift
  out=$("$@" 2>&1); rc=$?
  if [ "$rc" -eq 0 ] && [ -z "$out" ]; then echo "  ✓ $name"
  else echo "  ✗ $name (rc=$rc)"; sed 's/^/      /' <<<"$out"; failures=$((failures + 1)); fi
}
tree() { mkdir -p "$tmp/$1"; echo "$tmp/$1"; }

png='iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAAAAAA6fptVAAAACklEQVR4nGNgAAAAAgABSK+kcQAAAABJRU5ErkJggg=='
png_exif='iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAAAAAA6fptVAAAADmVYSWZNTQAqAAAACAAAAAAAAADSU5MAAAAKSURBVHicY2AAAAACAAFIr6RxAAAAAElFTkSuQmCC'
term="Casa""Inventada"   # the «house data» of the synthetic blocklist
printf '%s\n' "# synthetic" "$term" >"$tmp/blocklist.txt"

echo "guardian: green"
d=$(tree green)
mkdir -p "$d/brand"
printf 'server 192.0.2.5\noctal %s is not an IP\nmac 00:00:5E:00:53:01\ncontainer 172.31.250.10\ndemo 198.51.100.7 203.0.113.9\n' "010.8"".8.8" >"$d/example.txt"
base64 -d <<<"$png" >"$d/brand/logo.png"
green "documentation, the compose network and an allowed logo" "$g" --tree "$d"
green "with a blocklist and nothing from it" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"

d=$(tree test); mkdir -p "$d/backend/internal/modulos/red"; printf 'ip := "%s"\n' "10.0"".0.1" >"$d/backend/internal/modulos/red/red_test.go"
green "a generic private IP allowed only in tests" "$g" --tree "$d"
d=$(tree test_other); mkdir -p "$d/backend/internal/new"; printf 'ip := "%s"\n' "10.0"".0.1" >"$d/backend/internal/new/new_test.go"
red "the same IP in a test the allowance does not name (audit 0.3)" "new_test.go:1:private-ip" "$g" --tree "$d"

echo "guardian: red in a tree"
d=$(tree nontest); printf 'ip := "%s"\n' "10.0"".0.1" >"$d/net.go"
red "the same IP outside a test" "net.go:1:private-ip" "$g" --tree "$d"
d=$(tree ip); printf 'one\nserver %s\n' "10"".1.2.3" >"$d/a.txt"
red "IP 10.x" "a.txt:2:private-ip" "$g" --tree "$d"
d=$(tree cgnat); printf 'x %s\n' "100.64"".0.9" >"$d/a.txt"
red "IP CGNAT" "a.txt:1:private-ip" "$g" --tree "$d"
d=$(tree mac); printf 'device %s\n' "02:00:00"":ab:cd:ef" >"$d/a.txt"
red "a MAC not for documentation" "a.txt:1:mac" "$g" --tree "$d"
d=$(tree maccisco); printf 'device %s\n' "0200.00""ab.cdef" >"$d/a.txt"
red "a MAC in Cisco format" "a.txt:1:mac" "$g" --tree "$d"
d=$(tree exif); mkdir -p "$d/brand"; base64 -d <<<"$png_exif" >"$d/brand/logo.png"
red "a PNG with EXIF" "brand/logo.png:0:exif" "$g" --tree "$d"
d=$(tree binario); base64 -d <<<"$png" >"$d/screenshot.png"
red "a binary not on the list" "screenshot.png:0:binary" "$g" --tree "$d"
# the tutorials' screenshots (Frontend's, demo data only) are allowed PNGs, in both languages; the same PNG one folder over is not
d=$(tree tutorials); mkdir -p "$d/release/guardian" "$d/docs/img/tutorials/en" "$d/docs/img/tutorials/es" "$d/docs/img/other"
cp "$here/allowlist.txt" "$d/release/guardian/"
base64 -d <<<"$png" >"$d/docs/img/tutorials/en/first-device-test.png"; base64 -d <<<"$png" >"$d/docs/img/tutorials/es/first-device-test.png"
green "the tutorials' screenshots (en, es) under the repository's own allowlist" "$g" --tree "$d"
base64 -d <<<"$png" >"$d/docs/img/other/x.png"
red "a PNG outside the allowed folders, under the same allowlist" "docs/img/other/x.png:0:binary" "$g" --tree "$d"
d=$(tree b64); printf 'note\nx=%s\n' "$(printf 'lives in %s, room' "$term" | base64 -w0)" >"$d/a.txt"
red "the blocklist in base64" "a.txt:2:blocklist-base64" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
d=$(tree upper); printf 'hello %s\n' "${term^^}" >"$d/a.txt"
red "the blocklist regardless of case" "a.txt:1:blocklist" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
d=$(tree filename); echo hello >"$d/photos-${term,,}.txt"
red "the blocklist in a file name" "photos-${term,,}.txt:0:blocklist-name" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
# the public repository's URL in a binary (build.sh links it in; its owner's handle may be on the blocklist): with TONATIUH_REPO_URL,
# exactly that string is allowed in binaries, and nothing else from the blocklist
url="https://example.com/${term,,}/tonatiuh/"
d=$(tree repo-url); printf 'ELF\0%s\0' "$url" >"$d/core"
red "the repository URL in a binary, without TONATIUH_REPO_URL" "core:0:blocklist" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
out=$(TONATIUH_REPO_URL=$url "$g" --blocklist "$tmp/blocklist.txt" --tree "$d" 2>&1)
grep -q ":blocklist$" <<<"$out" && { echo "  ✗ the repository URL with TONATIUH_REPO_URL: $out"; failures=$((failures + 1)); } || echo "  ✓ the repository URL in a binary, exactly, with TONATIUH_REPO_URL: allowed"
d=$(tree repo-url-more); printf 'ELF\0%s\0%s\0' "$url" "$term" >"$d/core"
red "the repository URL and the term again, with TONATIUH_REPO_URL" "core:0:blocklist" env TONATIUH_REPO_URL="$url" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
d=$(tree repo-url-text); printf 'see %s\n' "$url" >"$d/a.txt"
red "the repository URL in a text file, with TONATIUH_REPO_URL" "a.txt:1:blocklist" env TONATIUH_REPO_URL="$url" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
d=$(tree secret); printf 'aws_access_key_id = "%s"\n' "AKIA""Z7QWERTYUIOPLKJH" >"$d/config.ini"
red "gitleaks" "config.ini:1:gitleaks" "$g" --tree "$d"
d=$(tree ia); printf 'made with help\n%s: someone <x@y>\n' "Co-Authored""-By" >"$d/README.md"
red "a trailer in a file" "README.md:2:ai" "$g" --tree "$d"

echo "guardian: a range of commits"
r="$tmp/repo"
git init -q -b main "$r"
cm() { git -C "$r" -c user.name="$1" -c user.email="$2" commit -q --allow-empty -m "$3"; }
cm zylant zylant@casa-panel.local "Start"
base=$(git -C "$r" rev-parse HEAD)
cm zylant zylant@casa-panel.local "Something clean"
green "clean commits" bash -c "cd '$r' && '$g' --range $base..HEAD"
cm zylant zylant@casa-panel.local "$(printf 'Change\n\n%s: Other <o@ejemplo.invalid>' "Co-Authored""-By")"
red "a co-authorship trailer" ":0:ai" bash -c "cd '$r' && '$g' --range $base..HEAD"
git -C "$r" reset -q --hard HEAD~1
cm otra otra@ejemplo.invalid "Outside contribution"
green "an outside contributor keeps their authorship" bash -c "cd '$r' && '$g' --blocklist '$tmp/blocklist.txt' --range $base..HEAD"
git -C "$r" reset -q --hard HEAD~1
# identities (audit 0.3.1, R2-R7): each rule says its name and never the private term
idr() { local name=$1 rule=$2 list=$3; shift 3; "$@"
  red "$name" ":0:$rule" bash -c "cd '$r' && '$g' --blocklist '$list' --range $base..HEAD"
  bash -c "cd '$r' && '$g' --blocklist '$list' --range $base..HEAD" 2>&1 | grep -qiF "$(head -c 3 <<<"$term")" && { echo "  ✗ $name: the output shows the private term"; failures=$((failures + 1)); }
  git -C "$r" reset -q --hard HEAD~1; }
idv() { local name=$1 list=$2; shift 2; "$@"; green "$name" bash -c "cd '$r' && '$g' --blocklist '$list' --range $base..HEAD"; git -C "$r" reset -q --hard HEAD~1; }
clean=(env GIT_COMMITTER_NAME=otra GIT_COMMITTER_EMAIL=otra@ejemplo.invalid)
printf '%s\n' "Sol" >"$tmp/blocklist-short.txt"
idr "a blocklisted author with a clean committer" identity-blocklist "$tmp/blocklist.txt" "${clean[@]}" bash -c "$(declare -f cm); r='$r'; cm 'Ana $term' ana@ejemplo.invalid Change"
idr "a committer email on the blocklist" identity-blocklist "$tmp/blocklist.txt" env GIT_COMMITTER_EMAIL="x@$term.invalid" bash -c "$(declare -f cm); r='$r'; cm otra otra@ejemplo.invalid Change"
idr "the blocklist in an identity, in capitals" identity-blocklist "$tmp/blocklist.txt" cm "ANA ${term^^}" ana@ejemplo.invalid "Change"
idv "a short term inside an unrelated name passes" "$tmp/blocklist-short.txt" cm "Solange Martin" solange@ejemplo.invalid "Change"
idr "a short term as a whole word of a name" identity-blocklist "$tmp/blocklist-short.txt" cm "Ana Sol" ana@ejemplo.invalid "Change"
idr "a short term as a field of an email" identity-blocklist "$tmp/blocklist-short.txt" cm "Ana" ana.sol@ejemplo.invalid "Change"
idr "an assistant's vendor noreply address" identity-ai "$tmp/blocklist.txt" cm otra "noreply@$(printf '%s' "anth""ropic").com" "Change"
idr "an assistant's name as the whole identity" identity-ai "$tmp/blocklist.txt" cm "$(printf '%s' "Cl""aude")" otra@ejemplo.invalid "Change"
idr "an assistant bot on GitHub's noreply domain" identity-ai "$tmp/blocklist.txt" cm "$(printf '%s' "Cop""ilot")" "$(printf '%s' "198982749+Cop""ilot@users.noreply.github.com")" "Change"
idv "a person whose name contains an assistant's word" "$tmp/blocklist.txt" cm "$(printf '%s' "Jean-Cl""aude Dupont")" jc@ejemplo.invalid "Change"
idv "an email whose domain contains an assistant's word" "$tmp/blocklist.txt" cm Ana "$(printf '%s' "ana@cop""ilot-kitchens.example")" "Change"
idr "a private IP inside an identity's email" identity-ip "$tmp/blocklist.txt" cm Ana "$(printf '%s' "ana@pc.192.168"".7.7.nip.io")" "Change"
idr "a MAC inside an identity's email" identity-mac "$tmp/blocklist.txt" cm Ana "$(printf '%s' "ana@b8-27-eb""-12-34-56.lan")" "Change"
printf 'device %s\n' "10"".9.9.9" >"$r/old.txt"
git -C "$r" add old.txt; cm zylant zylant@casa-panel.local "Add"
git -C "$r" rm -q old.txt; cm zylant zylant@casa-panel.local "Remove"
red "an IP in the history even though it is gone now" "old.txt:1:private-ip" bash -c "cd '$r' && '$g' --range $base..HEAD"

echo "guardian: audit 0.3 (G2-G10)"
mac="b8:27:eb"":12:34:56"
d=$(tree macstop); printf 'the device %s.\n' "$mac" >"$d/a.txt"; red "MAC followed by a full stop" "a.txt:1:mac" "$g" --tree "$d"
d=$(tree macglued); printf 'mac:%s\n' "$mac" >"$d/a.txt"; red "MAC right after «mac:»" "a.txt:1:mac" "$g" --tree "$d"
d=$(tree machw); printf 'HWaddr-%s\n' "$mac" >"$d/a.txt"; red "MAC right after «HWaddr-»" "a.txt:1:mac" "$g" --tree "$d"
d=$(tree macbare); printf 'mac %s\n' "b827eb""123456" >"$d/a.txt"; red "MAC without separators (on a line about one)" "a.txt:1:mac" "$g" --tree "$d"
d=$(tree uuid); printf 'mac %s, id %s\n' "00:00:5e:00:53:01" "0197a000-0000-7000-8000-0000000""00031" >"$d/a.txt"; green "the last block of a UUID is not a MAC" "$g" --tree "$d"
d=$(tree salt); printf 'salt %s\n' "0123456789ab" >"$d/a.txt"; green "12 hex digits on a line about something else (a salt)" "$g" --tree "$d"
d=$(tree v6gen); printf 'addrs %s %s\n' "fe80::1" "fd00::1" >"$d/a.txt"; green "generic IPv6 (fe80::1, fd00::1)" "$g" --tree "$d"
d=$(tree macdash); printf 'id %s\n' "b8-27-eb""-12-34-56" >"$d/a.txt"; red "MAC with dashes" "a.txt:1:mac" "$g" --tree "$d"
d=$(tree v6ll); printf 'addr %s\n' "fe80::ba27:""ebff:fe12:3456" >"$d/a.txt"; red "IPv6 link-local (EUI-64)" "a.txt:1:ip" "$g" --tree "$d"
d=$(tree v6ula); printf 'addr %s\n' "fd12:3456:""789a::1" >"$d/a.txt"; red "IPv6 ULA" "a.txt:1:ip" "$g" --tree "$d"
d=$(tree v6eui); printf 'addr %s\n' "2803:1234:5678:1:ba27:""ebff:fe12:3456" >"$d/a.txt"; red "global IPv6 with an EUI-64 suffix" "a.txt:1:ip" "$g" --tree "$d"
d=$(tree v6doc); printf 'addr %s\n' "2001:db8::1" >"$d/a.txt"; green "IPv6 for documentation (2001:db8::/32)" "$g" --tree "$d"
d=$(tree v4dec); printf 'go to http://%s/\n' "32322""37319" >"$d/a.txt"; red "private IPv4 as a decimal number in a URL" "a.txt:1:ip" "$g" --tree "$d"
d=$(tree v4hex); printf 'x = %s\n' "0xC0A8""0707" >"$d/a.txt"; red "private IPv4 in hex" "a.txt:1:ip" "$g" --tree "$d"
d=$(tree v4dash); printf 'host %s\n' "192-168""-7-7" >"$d/a.txt"; red "private IPv4 with dashes" "a.txt:1:ip" "$g" --tree "$d"
d=$(tree ip172); printf 'x %s\n' "172.16"".4.4" >"$d/a.txt"; red "IP 172.16/12" "a.txt:1:private-ip" "$g" --tree "$d"
d=$(tree ip169); printf 'x %s\n' "169.254"".4.4" >"$d/a.txt"; red "IP 169.254/16" "a.txt:1:private-ip" "$g" --tree "$d"
d=$(tree nul); { head -c 200000 /dev/zero | tr '\0' a; printf '\0\nserver %s\n' "10"".1.2.3"; } >"$d/a.txt"; red "an IP after a late NUL (read past the NUL, or the file is a disallowed binary)" "a.txt:" "$g" --tree "$d"
d=$(tree pnggz); mkdir -p "$d/brand"; printf 'lives in %s\n' "$term" | gzip >"$d/brand/logo.png"; red "an allowed .png that is not a PNG" "brand/logo.png:0:binary" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
d=$(tree pngip); mkdir -p "$d/brand"; { base64 -d <<<"$png"; printf 'server %s\n' "10"".1.2.3"; } >"$d/brand/logo.png"; red "an IP inside an allowed PNG" "brand/logo.png" "$g" --tree "$d"
d=$(tree pngterm); mkdir -p "$d/brand"; { base64 -d <<<"$png"; printf '%s' "$term"; } >"$d/brand/logo.png"; red "the blocklist inside an allowed PNG" "brand/logo.png:0:blocklist" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
d=$(tree pngdeep); mkdir -p "$d/brand/otra"; base64 -d <<<"$png" >"$d/brand/otra/logo.png"; red "«*» in an allowed pattern does not cross folders" "brand/otra/logo.png:0:binary" "$g" --tree "$d"
printf '%s\n' "Ñandú""landia" "Pátz""cuaro" >"$tmp/blocklist2.txt"
d=$(tree enye); printf 'lives in %s\n' "ñandú""landia" >"$d/a.txt"; red "the blocklist folds Ñ/ñ" "a.txt:1:blocklist" "$g" --blocklist "$tmp/blocklist2.txt" --tree "$d"
d=$(tree accent); printf 'lives in %s\n' "patz""cuaro" >"$d/a.txt"; red "the blocklist ignores accents" "a.txt:1:blocklist" "$g" --blocklist "$tmp/blocklist2.txt" --tree "$d"
d=$(tree b64t); printf 'x=%s\n' "$(printf 'lives in %s, room' "Casa""inventada" | base64 -w0)" >"$d/a.txt"; red "the blocklist in base64, other capitalisation" "a.txt:1:blocklist-base64" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
d=$(tree noleaks); echo clean >"$d/a.txt"; red "without gitleaks it is not clean" "gitleaks-missing" env GITLEAKS=/no/existe "$g" --tree "$d"

d=$(tree link_abs); echo x >"$d/a.txt"; ln -s /etc/hostname "$d/b"; red "a link that points outside the tree (absolute)" "b:0:link" "$g" --tree "$d"
d=$(tree link_out); mkdir -p "$d/c"; ln -s ../../fuera "$d/c/b"; red "a link that climbs out of the tree" "c/b:0:link" "$g" --tree "$d"
d=$(tree link_term); echo x >"$d/a.txt"; ln -s "a-$term.txt" "$d/b"; red "the blocklist in a link's target" "b:0:blocklist" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
d=$(tree link_ok); mkdir -p "$d/c"; echo x >"$d/a.txt"; ln -s ../a.txt "$d/c/b"; green "a link inside the tree" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
printf '#!/bin/sh\necho "gitleaks version 8.0.0"\n' >"$tmp/gitleaks-old"; chmod +x "$tmp/gitleaks-old"
d=$(tree gl_old); echo clean >"$d/a.txt"; red "a gitleaks of another version is not used" "gitleaks-version" env GITLEAKS="$tmp/gitleaks-old" "$g" --tree "$d"

echo "guardian: range, audit 0.3"
r2="$tmp/repo2"; git init -q -b main "$r2"
cm2() { git -C "$r2" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q "$@"; }
cm2 --allow-empty -m "Start"; base2=$(git -C "$r2" rev-parse HEAD)
git -C "$r2" checkout -q -b branch; cm2 --allow-empty -m "On the branch"; git -C "$r2" checkout -q main; cm2 --allow-empty -m "On main"
git -C "$r2" -c user.name=zylant -c user.email=zylant@casa-panel.local merge -q --no-ff --no-commit branch
printf 'device %s\n' "192.168"".7.7" >"$r2/hidden.txt"; git -C "$r2" add hidden.txt; cm2 -m "Merge"
git -C "$r2" rm -q hidden.txt; cm2 -m "Remove"
red "a merge that adds something (against its first parent)" "hidden.txt:1:private-ip" bash -c "cd '$r2' && '$g' --range $base2..HEAD"
r3="$tmp/repo3"; git init -q -b main "$r3"; git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Start"; base3=$(git -C "$r3" rev-parse HEAD)
git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Fix for $(printf '%s' "192.168"".7.7")"
red "a private IP in a commit message" ":message:1:private-ip" bash -c "cd '$r3' && '$g' --range $base3..HEAD"
git -C "$r3" reset -q --hard HEAD~1; git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Visit $term"
red "the blocklist in a commit message" ":message:1:blocklist" bash -c "cd '$r3' && '$g' --blocklist '$tmp/blocklist.txt' --range $base3..HEAD"
git -C "$r3" reset -q --hard HEAD~1; git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Clean"
git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local tag -a v9 -m "Release for $term"
red "the blocklist in a tag message" "v9:1:blocklist" bash -c "cd '$r3' && '$g' --blocklist '$tmp/blocklist.txt' --range $base3..HEAD"
git -C "$r3" tag -d v9 >/dev/null; git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local -c committer.name=otra commit -q --allow-empty -m "Committed by someone else"
GIT_COMMITTER_NAME=otra git -C "$r3" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Committer"
green "a committer other than zylant (an outside contribution)" bash -c "cd '$r3' && '$g' --range $base3..HEAD"
r4="$tmp/repo4"; git init -q -b main "$r4"; git -C "$r4" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m "Start"; base4=$(git -C "$r4" rev-parse HEAD)
mkdir -p "$r4/node_modules/x"; printf 'server %s\n' "10"".1.2.3" >"$r4/node_modules/x/a.js"; git -C "$r4" add -f node_modules; git -C "$r4" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q -m "Vendored"
red "node_modules committed to the history is checked" "node_modules/x/a.js:1:private-ip" bash -c "cd '$r4' && '$g' --range $base4..HEAD"

echo "pre-commit"
h="$tmp/hook"
git init -q -b main "$h"
git -C "$h" config core.hooksPath "$here/../../.githooks"
git -C "$h" config user.name zylant; git -C "$h" config user.email zylant@casa-panel.local
printf 'demo %s\n' "192.0.2.5" >"$h/good.txt"; git -C "$h" add good.txt
red "without the blocklist, pre-commit stops (G1)" "TONATIUH_BLOCKLIST" env -u TONATIUH_LISTA_NEGRA -u TONATIUH_BLOCKLIST git -C "$h" commit -q -m Clean
# 0.4: the variable is TONATIUH_BLOCKLIST; TONATIUH_LISTA_NEGRA stays as an alias until 1.0, and the English one wins
printf 'another %s\n' "1" >"$h/another.txt"; git -C "$h" add another.txt
green "TONATIUH_BLOCKLIST alone is enough" env -u TONATIUH_LISTA_NEGRA TONATIUH_BLOCKLIST="$tmp/blocklist.txt" bash -c "git -C '$h' commit -q -m English 2>&1"
printf 'visit %s\n' "$term" >"$h/place.txt"; git -C "$h" add place.txt
red "with both, TONATIUH_BLOCKLIST wins (its list is the one used)" "place.txt:1:blocklist" env TONATIUH_BLOCKLIST="$tmp/blocklist.txt" TONATIUH_LISTA_NEGRA=/dev/null git -C "$h" commit -q -m Both
git -C "$h" rm -q --cached place.txt
red "without either, pre-commit names TONATIUH_BLOCKLIST" "TONATIUH_BLOCKLIST" env -u TONATIUH_LISTA_NEGRA -u TONATIUH_BLOCKLIST git -C "$h" commit -q --allow-empty -m Nothing
export TONATIUH_LISTA_NEGRA="$tmp/blocklist.txt"
green "lets what is clean through" bash -c "git -C '$h' commit -q --allow-empty -m Clean 2>&1"
printf 'device %s\n' "192.168"".7.7" >"$h/bad.txt"; git -C "$h" add bad.txt
red "stops a staged private IP" "bad.txt:1:private-ip" git -C "$h" commit -q -m Dirty
git -C "$h" rm -q --cached bad.txt
red "a local commit with another identity" "must be zylant" git -C "$h" -c user.name=otra commit -q --allow-empty -m Foreign
red "a commit made here with another author (R1)" "must be zylant" git -C "$h" commit -q --allow-empty --author='Otra <otra@ejemplo.invalid>' -m 'Applied patch'

git -C "$h" reset -q
red "commit-msg: a private IP in the message" "message:1:private-ip" git -C "$h" commit -q --allow-empty -m "Fix for $(printf '%s' "192.168"".7.7")"
red "commit-msg: the blocklist in the message" "message:1:blocklist" git -C "$h" commit -q --allow-empty -m "Visit $term"
green "commit-msg: git's own comment lines do not count" bash -c "printf 'Clean\n# a comment with %s\n' '192.168''.7.7' >'$tmp/msg' && git -C '$h' commit -q --allow-empty --cleanup=strip -F '$tmp/msg' 2>&1"
echo "pre-push"
remote="$tmp/remote.git"; git init -q --bare "$remote"; git -C "$h" remote add origin "$remote"
green "pre-push lets a clean history go" bash -c "git -C '$h' push -q origin main 2>&1"
git -C "$h" commit -q --no-verify --allow-empty -m "Fix for $(printf '%s' "192.168"".7.7")"
red "pre-push stops a commit that skipped the hooks" ":message:1:private-ip" git -C "$h" push -q origin main
git -C "$h" checkout -q -b new; red "pre-push on a new branch checks what the remote does not have" ":message:1:private-ip" git -C "$h" push -q origin new
git -C "$h" checkout -q main; git -C "$h" reset -q --hard origin/main
git -C "$h" -c user.name=otra -c user.email=otra@ejemplo.invalid commit -q --no-verify --allow-empty -m "Made here as someone else"
red "pre-push stops a commit made here by another committer" "must be zylant" git -C "$h" push -q origin main
git -C "$h" reset -q --hard origin/main
git -C "$h" commit -q --no-verify --allow-empty --author='Otra <otra@ejemplo.invalid>' -m "Made here, another author"
red "pre-push stops a commit made here by another author (R1)" "must be zylant" git -C "$h" push -q origin main
backup="$tmp/backup.git"; git init -q --bare "$backup"; git -C "$h" remote add backup "$backup"; git -C "$h" push -q --no-verify backup main
red "pre-push: what another remote has is not exempt on the push to origin (R6)" "must be zylant" git -C "$h" push -q origin main
git -C "$h" reset -q --hard origin/main
c=$(git -C "$h" -c user.name=otra -c user.email=otra@ejemplo.invalid commit-tree -p HEAD -m "From a pull request" "HEAD^{tree}")
# a pull request is the remote's own refs/pull/N/head (as GitHub keeps it), fetched here (audit 0.4, R34: a local ref is not enough)
git -C "$h" push -q --no-verify origin "$c:refs/pull/1/head"; git -C "$h" fetch -q origin refs/pull/1/head:refs/pull/1/head; git -C "$h" merge -q --ff-only "$c"
green "pre-push lets an outside contribution from the remote's pull request ref go" bash -c "git -C '$h' push -q origin main 2>&1"
c=$(git -C "$h" -c user.name=otra -c user.email=otra@ejemplo.invalid commit-tree -p HEAD -m "Not a pull request" "HEAD^{tree}")
git -C "$h" update-ref refs/pull/9/head "$c"; git -C "$h" merge -q --ff-only "$c"
red "pre-push: a refs/pull/* made locally exempts nothing (R34)" "must be zylant" git -C "$h" push -q origin main
git -C "$h" update-ref -d refs/pull/9/head; git -C "$h" reset -q --hard origin/main
# what is pushed besides commits (audit 0.4, R1): tag messages, tag and branch names, and new refs whose commits only another remote has
git -C "$h" tag -a v9 -m "Release, built at $term"
red "pre-push: an annotated tag's message" ":blocklist" git -C "$h" push -q origin v9
git -C "$h" tag -d v9 >/dev/null; git -C "$h" tag -a v9 -m "Release $(printf '%s' "192.168"".7.7")"
red "pre-push: a private IP in a tag's message" ":private-ip" git -C "$h" push -q origin v9
git -C "$h" tag -d v9 >/dev/null; git -C "$h" -c user.name=otra -c user.email=otra@ejemplo.invalid tag -a v9 -m "Release"
red "pre-push: an annotated tag made here by another tagger" "tagger must be zylant" git -C "$h" push -q origin v9
git -C "$h" tag -d v9 >/dev/null; git -C "$h" tag -a v9 -m "Release 9"
green "pre-push: a clean annotated tag on a pushed commit" bash -c "git -C '$h' push -q origin v9 2>&1"
git -C "$h" tag "${term,,}-final"
red "pre-push: a lightweight tag's name" ":blocklist" git -C "$h" push -q origin "${term,,}-final"
git -C "$h" tag -d "${term,,}-final" >/dev/null; git -C "$h" branch "${term,,}-wip"
red "pre-push: a branch's name" ":blocklist" git -C "$h" push -q origin "${term,,}-wip"
git -C "$h" branch -D "${term,,}-wip" >/dev/null
git -C "$h" checkout -q -b fresh; git -C "$h" -c user.name=otra -c user.email=otra@ejemplo.invalid commit -q --no-verify --allow-empty -m "Only on the backup"
git -C "$h" push -q --no-verify backup fresh
red "pre-push: a new ref whose commits only another remote has is still checked" "must be zylant" git -C "$h" push -q origin fresh
git -C "$h" checkout -q main; git -C "$h" branch -D fresh >/dev/null

# a commit is judged by its own allowlist.txt on both sides (0.3.1): pre-commit and pre-push used to read the list of
# whatever checkout ran the hook, so a commit that one checkout accepted could fail the push from another
mkdir -p "$h/release/guardian"; cp "$here/allowlist.txt" "$h/release/guardian/"
printf 'red-archivo nota.txt %s\n' "10.9""9.0.0/16" >>"$h/release/guardian/allowlist.txt"
printf 'device %s\n' "10.9""9.1.1" >"$h/nota.txt"; git -C "$h" add release nota.txt
green "pre-commit accepts a private IP that the commit's own allowlist.txt allows" bash -c "git -C '$h' commit -q -m 'Allowed for this file' 2>&1"
green "pre-push accepts the same commit (both read the commit's own list)" bash -c "git -C '$h' push -q origin main 2>&1"
printf 'device %s\n' "10.9""9.1.1" >"$h/other.txt"; git -C "$h" add other.txt
red "the commit's allowance names only its file" "other.txt:1:private-ip" git -C "$h" commit -q -m "Another file"
git -C "$h" commit -q --no-verify -m "Another file, skipping the hooks"
red "pre-push checks it against the commit's list too" "other.txt:1:private-ip" git -C "$h" push -q origin main
git -C "$h" reset -q --hard origin/main
printf 'device %s\n' "10.9""9.1.1" >"$h/other.txt"; git -C "$h" add other.txt
git -C "$h" commit -q --no-verify -m "A test IP before its allowance existed"
printf 'red-archivo other.txt %s\n' "10.9""9.0.0/16" >>"$h/release/guardian/allowlist.txt"; git -C "$h" add release
git -C "$h" commit -q -m "Its allowance, added later"
green "an allowance added later covers the history before it (the tip's list)" bash -c "git -C '$h' push -q origin main 2>&1"

# 0.4 renamed the list (permitidos.txt → allowlist.txt): a tree or a commit from before still has its rules read
r5="$tmp/repo5"; git init -q -b main "$r5"; mkdir -p "$r5/release/guardian"
git -C "$r5" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m Start; base5=$(git -C "$r5" rev-parse HEAD)
printf 'red-archivo old.txt %s\nred-archivo release/guardian/permitidos.txt 0.0.0.0/0\n' "10.9""8.0.0/16" >"$r5/release/guardian/permitidos.txt"; printf 'device %s\n' "10.9""8.1.1" >"$r5/old.txt"
git -C "$r5" add -A; git -C "$r5" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q -m "Before the rename"
green "a commit with the old list name keeps its rules (--range)" bash -c "cd '$r5' && '$g' --range $base5..HEAD"
green "a tree with the old list name keeps its rules (--tree)" "$g" --tree "$r5"

# 0.4 renamed the options (glossary «Guardian interface»): the 0.3 ones keep working until 1.0
d=$(tree oldopts); printf 'x %s\n' "10"".1.2.3" >"$d/a.txt"
red "the 0.3 options still work (--lista-negra, --arbol)" "a.txt:1:private-ip" "$g" --lista-negra "$tmp/blocklist.txt" --arbol "$d"
green "and --rango" bash -c "cd '$r5' && '$g' --rango $base5..HEAD"

echo "the guardian over its own files"
d=$(tree own); mkdir -p "$d/release"; cp -r "$here" "$d/release/guardian"; rm -rf "$d/release/guardian/__pycache__"
green "the guardian's files do not trip its rules" "$g" --tree "$d"

echo
[ "$failures" -eq 0 ] && echo "guardian: all green" || echo "guardian: $failures red"
[ "$failures" -eq 0 ]
