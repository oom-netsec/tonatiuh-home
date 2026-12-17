#!/bin/bash
# Guardian test with synthetic data. The values that must turn it red are built from pieces at run time,
# so this file does not flag itself when the guardian checks the repo.
set -u
# the maintainer's own blocklist and repository URL (all.sh exports both) would win over the test's: the test uses only its own
unset TONATIUH_BLOCKLIST TONATIUH_LISTA_NEGRA TONATIUH_REPO_URL
export TZ=UTC   # the maintainer commits in UTC (audit 0.4): the test's own commits carry +0000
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
mkdir -p "$d/brand" "$d/release/compose"
printf 'server 192.0.2.5\noctal %s is not an IP\nmac 00:00:5E:00:53:01\ndemo 198.51.100.7 203.0.113.9\n' "010.8"".8.8" >"$d/example.txt"
printf 'container %s\n' "172.31.250"".10" >"$d/release/compose/compose.yml"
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
idr "a short term inside a longer name, too (audit 0.4, R5)" identity-blocklist "$tmp/blocklist-short.txt" cm "Solange Martin" solange@ejemplo.invalid "Change"
idr "a short term as a whole word of a name" identity-blocklist "$tmp/blocklist-short.txt" cm "Ana Sol" ana@ejemplo.invalid "Change"
idr "a short term as a field of an email" identity-blocklist "$tmp/blocklist-short.txt" cm "Ana" ana.sol@ejemplo.invalid "Change"
idr "an assistant's vendor noreply address" identity-ai "$tmp/blocklist.txt" cm otra "noreply@$(printf '%s' "anth""ropic").com" "Change"
idr "an assistant's name as the whole identity" identity-ai "$tmp/blocklist.txt" cm "$(printf '%s' "Cl""aude Code")" otra@ejemplo.invalid "Change"
idr "an assistant bot on GitHub's noreply domain" identity-ai "$tmp/blocklist.txt" cm "$(printf '%s' "Cop""ilot")" "$(printf '%s' "198982749+Cop""ilot@users.noreply.github.com")" "Change"
idv "a person whose name contains an assistant's word" "$tmp/blocklist.txt" cm "$(printf '%s' "Jean-Cl""aude Dupont")" jc@ejemplo.invalid "Change"
idv "an email whose domain contains an assistant's word inside another" "$tmp/blocklist.txt" cm Ana "$(printf '%s' "ana@cop""ilotkitchens.example")" "Change"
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
# audit 0.5, G5: an allowed PNG carries no text chunks (Author, Software, Creation Time) and nothing after IEND; a CGNAT address in
# it is found as the text rule finds it; docs-site/ allows only a version folder
pngchunk() { python3 -I -c 'import base64, struct, sys, zlib; p = base64.b64decode(sys.argv[1]); t = sys.argv[2].encode(); d = sys.argv[3].encode().replace(b"|", b"\0")
sys.stdout.buffer.write(p[:-12] + struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d)) + p[-12:])' "$png" "$@"; }
d=$(tree pngtext); mkdir -p "$d/brand"; pngchunk tEXt 'Software|x' >"$d/brand/logo.png"; red "a tEXt chunk in an allowed PNG" "brand/logo.png:0:png-text" "$g" --tree "$d"
d=$(tree pngztxt); mkdir -p "$d/brand"; pngchunk zTXt 'Author||x' >"$d/brand/logo.png"; red "a zTXt chunk in an allowed PNG" "brand/logo.png:0:png-text" "$g" --tree "$d"
d=$(tree pngtail); mkdir -p "$d/brand"; { base64 -d <<<"$png"; printf x; } >"$d/brand/logo.png"; red "bytes after IEND in an allowed PNG" "brand/logo.png:0:png-trailing" "$g" --tree "$d"
d=$(tree pngitxt); mkdir -p "$d/brand"; pngchunk iTXt 'Author|||||x' >"$d/brand/logo.png"; red "an iTXt chunk in an allowed PNG" "brand/logo.png:0:png-text" "$g" --tree "$d"
# verification 0.5, VG1: only the image's own chunks (no private, profile or animation chunk, wherever it sits), an empty IEND, and the
# walk ends exactly at the file's end (no IEND, or a last chunk longer than the file, is «bytes after the image» too)
for c in prVt iCCP sPLT fdAT; do d=$(tree "png$c"); mkdir -p "$d/brand"; pngchunk "$c" 'at home x' >"$d/brand/logo.png"; red "a $c chunk in an allowed PNG" "brand/logo.png:0:png-chunk" "$g" --tree "$d"; done
d=$(tree pngfirst); mkdir -p "$d/brand"; python3 -I -c 'import base64, struct, sys, zlib; p = base64.b64decode(sys.argv[1]); c = b"prVtat home"
sys.stdout.buffer.write(p[:8] + struct.pack(">I", len(c) - 4) + c + struct.pack(">I", zlib.crc32(c)) + p[8:])' "$png" >"$d/brand/logo.png"
red "a private chunk before IHDR in an allowed PNG" "brand/logo.png:0:png-chunk" "$g" --tree "$d"
d=$(tree pngnoend); mkdir -p "$d/brand"; { base64 -d <<<"$png" | head -c -12; printf '\0\0\0\0IDAT\0\0\0\0'; } >"$d/brand/logo.png"; red "an allowed PNG without IEND (its last chunk empty)" "brand/logo.png:0:png-trailing" "$g" --tree "$d"
d=$(tree pngiend); mkdir -p "$d/brand"; { base64 -d <<<"$png" | head -c -12; printf '\0\0\0\11IENDat home x\0\0\0\0'; } >"$d/brand/logo.png"; red "an IEND with a payload" "brand/logo.png:0:png-trailing" "$g" --tree "$d"
d=$(tree pnglong); mkdir -p "$d/brand"; { base64 -d <<<"$png" | head -c -12; printf '\0\0\3\350IDATat home x'; } >"$d/brand/logo.png"; red "a last chunk longer than the file" "brand/logo.png:0:png-trailing" "$g" --tree "$d"
d=$(tree pngsrgb); mkdir -p "$d/brand"; pngchunk sRGB '|' >"$d/brand/logo.png"; green "a colour chunk (sRGB) in an allowed PNG" "$g" --tree "$d"
# verification 0.5b, XG1/XG2: a finding names its chunk; the colour chunks keep their fixed sizes and hold numbers, not text; the
# palette and its alpha no more than 256 entries; pHYs (screenshot tools add it) is allowed at its size; tIME, a date, is not
for c in prVt iCCP sPLT fdAT tIME gAMA cHRM sRGB pHYs; do d=$(tree "pngn$c"); mkdir -p "$d/brand"; pngchunk "$c" "$(printf '|%.0s' {1..33})at home x, fd00::1 .lan" >"$d/brand/logo.png"
  red "a $c chunk carrying text past its size: the finding names it" "brand/logo.png:0:png-chunk:$c" "$g" --tree "$d"; done
for c in gAMA:'at h' cHRM:"$(printf 'at home %.0s' 1 2 3 4)" pHYs:'at home x' sRGB:'x'; do d=$(tree "pngv${c%%:*}"); mkdir -p "$d/brand"; pngchunk "${c%%:*}" "${c#*:}" >"$d/brand/logo.png"
  red "a ${c%%:*} chunk of its size with text for numbers" "brand/logo.png:0:png-chunk:${c%%:*}" "$g" --tree "$d"; done
d=$(tree pngphys); mkdir -p "$d/brand"; pngchunk pHYs $'||\x0b\x13||\x0b\x13\x01' >"$d/brand/logo.png"; green "a pHYs chunk (XG2)" "$g" --tree "$d"
d=$(tree pngphysu); mkdir -p "$d/brand"; pngchunk pHYs $'||\x0b\x13||\x0b\x13x' >"$d/brand/logo.png"; red "a pHYs whose unit is text" "brand/logo.png:0:png-chunk:pHYs" "$g" --tree "$d"
d=$(tree pnggama2); mkdir -p "$d/brand"; png=$(pngchunk gAMA '||||' | base64 -w0) pngchunk gAMA '||||' >"$d/brand/logo.png"; red "a second gAMA" "brand/logo.png:0:png-chunk:gAMA" "$g" --tree "$d"
d=$(tree pngplte); mkdir -p "$d/brand"; pngchunk PLTE "$(printf 'x%.0s' {1..771})" >"$d/brand/logo.png"; red "a PLTE of more than 256 entries" "brand/logo.png:0:png-chunk:PLTE" "$g" --tree "$d"
d=$(tree pngplte3); mkdir -p "$d/brand"; pngchunk PLTE 'at home xy' >"$d/brand/logo.png"; red "a PLTE that is not whole entries" "brand/logo.png:0:png-chunk:PLTE" "$g" --tree "$d"
d=$(tree pngtrns); mkdir -p "$d/brand"; pngchunk tRNS "$(printf 'x%.0s' {1..257})" >"$d/brand/logo.png"; red "a tRNS of more than 256 entries" "brand/logo.png:0:png-chunk:tRNS" "$g" --tree "$d"
d=$(tree pngihdr2); mkdir -p "$d/brand"; pngchunk IHDR 'at home x1234' >"$d/brand/logo.png"; red "a second IHDR" "brand/logo.png:0:png-chunk:IHDR" "$g" --tree "$d"
d=$(tree pngnoihdr); mkdir -p "$d/brand"; base64 -d <<<"$png" | python3 -I -c 'import sys; p = sys.stdin.buffer.read(); sys.stdout.buffer.write(p[:8] + p[33:])' >"$d/brand/logo.png"
red "no IHDR" "brand/logo.png:0:png-chunk:IDAT" "$g" --tree "$d"
d=$(tree pngcrc); mkdir -p "$d/brand"; base64 -d <<<"$png" | python3 -I -c 'import sys; p = bytearray(sys.stdin.buffer.read()); p[32] ^= 1; sys.stdout.buffer.write(p)' >"$d/brand/logo.png"
red "a chunk whose CRC does not match" "brand/logo.png:0:png-crc:IHDR" "$g" --tree "$d"
# the image data is exactly what IHDR says: one zlib stream that ends with the last IDAT, in IDATs one after another, no byte more
pngidat() { python3 -I -c '
import base64, struct, sys, zlib
p, m = base64.b64decode(sys.argv[1]), sys.argv[2]
def chunk(t, d): return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d))
z = p[41:41 + struct.unpack(">I", p[33:37])[0]]
c = {"tail": chunk(b"IDAT", z + b"at home x"), "stored": chunk(b"IDAT", zlib.compress(zlib.decompress(z) + b"at home x", 0)),
     "second": chunk(b"IDAT", z) + chunk(b"IDAT", b"at home x"), "split": chunk(b"IDAT", z[:5]) + chunk(b"gAMA", b"\0\0\xb1\x8f") + chunk(b"IDAT", z[5:]),
     "short": chunk(b"IDAT", z[:-6]), "noend": chunk(b"IDAT", z[:-4]), "fewer": chunk(b"IDAT", zlib.compress(zlib.decompress(z)[:-1]))}[m]
sys.stdout.buffer.write(p[:33] + c + p[-12:])' "$png" "$1"; }
for m in tail stored second split short noend fewer; do d=$(tree "pngidat$m"); mkdir -p "$d/brand"; pngidat "$m" >"$d/brand/logo.png"
  red "image data that is not exactly the image ($m)" "brand/logo.png:0:png-chunk:IDAT" "$g" --tree "$d"; done
d=$(tree pngidatok); mkdir -p "$d/brand"; pngidat split | python3 -I -c 'import sys, struct, zlib; p = sys.stdin.buffer.read()
i = p.index(b"gAMA") - 4; sys.stdout.buffer.write(p[:i] + p[i + 16:])' >"$d/brand/logo.png"
d2=$(tree pngkinds); mkdir -p "$d2/brand"   # palette, 16-bit grey and alpha, interlaced RGB, 1-bit and 16-bit RGBA (made by an image tool)
for k in pal:'iVBORw0KGgoAAAANSUhEUgAAAAUAAAADCAMAAABs6DXKAAAABlBMVEX/AAB3AIjzfmfEAAAAD0lEQVQI12NggABGBhgAAAAcAAIYvAIMAAAAAElFTkSuQmCC' \
  ga16:'iVBORw0KGgoAAAANSUhEUgAAAAMAAAAJEAQAAAANKoIRAAAAIklEQVQI12P8////fwYoYHnAgAB4OA8ZiVKGzGFkYEDYAwBr4gw7lvBkiQAAAABJRU5ErkJggg==' \
  ilace:'iVBORw0KGgoAAAANSUhEUgAAAAcAAAAFCAIAAAFx/1EZAAAAKUlEQVQI123LsQ0AIBDDwMvvv3PoEALS2C6iKCk2xll3jNdSohXfz7kF3F4KBdnXjAAAAAAASUVORK5CYII=' \
  il1:'iVBORw0KGgoAAAANSUhEUgAAAAsAAAAHAQAAAAGBErpmAAAAGklEQVQI12M4wNDA8AAM/zD8YfgBhf8fQBAA1NgPVu2U+GsAAAAASUVORK5CYII=' \
  rgba:'iVBORw0KGgoAAAANSUhEUgAAAA0AAAALEAYAAAGDJeu0AAAAd0lEQVQ4y82Q0QmAMAwFL+ASzpHOlDlcw84U13CN+qWCGiQIxfsr5OX6Iq0BTOwMpYD78UbeJ+YZzM6JK7cVx6pawewhoQru94S4g2rsighVbwhAa3lj2Dr84rKAaqLT/wLpa8lqMNb8ebOkq3wSlR4i79moh2gDR0cxKBFEU/QAAAAASUVORK5CYII='; do
  base64 -d <<<"${k#*:}" >"$d2/brand/${k%%:*}.png"; done
green "image data in IDATs split in two, and every colour type, depth and interlace" bash -c "'$g' --tree '$d' && '$g' --tree '$d2'"
d=$(tree pngcgnat); mkdir -p "$d/brand"; pngchunk IDAT "at $(printf '%s' "100.6""4.1.2") now" >"$d/brand/logo.png"
red "a CGNAT address inside an allowed PNG" "brand/logo.png:0:private-ip-in-binary" "$g" --tree "$d"
d=$(tree docsite); mkdir -p "$d/release/guardian" "$d/docs-site/vendor/img" "$d/docs-site/v0.5.0/img"; cp "$here/allowlist.txt" "$d/release/guardian/"
base64 -d <<<"$png" >"$d/docs-site/v0.5.0/img/x.png"
green "a PNG in the docs site's version folder, under the repository's own allowlist" "$g" --tree "$d"
base64 -d <<<"$png" >"$d/docs-site/vendor/img/x.png"
red "a PNG in a docs-site folder that is not a version" "docs-site/vendor/img/x.png:0:binary" "$g" --tree "$d"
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
# under sudo (HOME=/root) the invoking user's cached copy, only if it is safe: it and its folder belong to that user or root, nobody
# else can write them, and the binary matches the sum fetch.sh wrote. id and getent are faked, as in clean_test.sh
glv=$(sed -n 's/^ *gitleaks) *v=\([0-9.]*\);.*/\1/p' "$here/../tools/fetch.sh")
mkdir -p "$tmp/sudo" "$tmp/roothome" "$tmp/user/.cache/tonatiuh-producto/tools"; me=$(id -u)
printf '#!/bin/sh\n[ "$1" = -u ] && echo 0 || exec /usr/bin/id "$@"\n' >"$tmp/sudo/id"
printf '#!/bin/sh\necho "fulano:x:%s:%s::%s:/bin/bash"\n' "$me" "$me" "$tmp/user" >"$tmp/sudo/getent"; chmod +x "$tmp/sudo/id" "$tmp/sudo/getent"
glc="$tmp/user/.cache/tonatiuh-producto/tools"; gl="$glc/gitleaks-$glv"
printf '#!/bin/sh\n[ "$1" = version ] && echo %s; exit 0\n' "$glv" >"$gl"; chmod 755 "$gl" "$glc"; (cd "$glc" && sha256sum "${gl##*/}" >"${gl##*/}.sha256")
as_sudo() { env -u GITLEAKS HOME="$tmp/roothome" SUDO_USER=fulano PATH="$tmp/sudo:/usr/bin:/bin" "$g" --tree "$1"; }
d=$(tree gl_sudo); echo clean >"$d/a.txt"; green "under sudo, the invoking user's safe cached gitleaks" as_sudo "$d"
red "without sudo, the other user's copy is not looked for" "gitleaks-missing" env -u GITLEAKS HOME="$tmp/roothome" PATH=/usr/bin:/bin "$g" --tree "$d"
chmod g+w "$gl"; red "under sudo, a group-writable gitleaks is not used" "gitleaks-missing" as_sudo "$d"; chmod 755 "$gl"
chmod o+w "$glc"; red "under sudo, a gitleaks in a world-writable folder is not used" "gitleaks-missing" as_sudo "$d"; chmod 755 "$glc"
echo "#" >>"$gl"; red "under sudo, a gitleaks that no longer matches its sum is not used" "gitleaks-missing" as_sudo "$d"
(cd "$glc" && sha256sum "${gl##*/}" >"${gl##*/}.sha256")
printf '#!/bin/sh\necho "fulano:x:4242:4242::%s:/bin/bash"\n' "$tmp/user" >"$tmp/sudo/getent"
red "under sudo, a gitleaks owned by neither that user nor root is not used" "gitleaks-missing" as_sudo "$d"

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
red "a commit made here with an offset other than +0000 (the machine's zone leaks)" "offset must be +0000" env TZ=Etc/GMT+3 git -C "$h" commit -q --allow-empty -m Zoned
red "a commit dated by hand with an offset" "offset must be +0000" env GIT_AUTHOR_DATE="2026-01-01T00:00:00+0300" git -C "$h" commit -q --allow-empty -m Dated

git -C "$h" reset -q
red "commit-msg: a private IP in the message" "message:1:private-ip" git -C "$h" commit -q --allow-empty -m "Fix for $(printf '%s' "192.168"".7.7")"
red "commit-msg: the blocklist in the message" "message:1:blocklist" git -C "$h" commit -q --allow-empty -m "Visit $term"
red "commit-msg: a «#» line is checked, --cleanup=verbatim keeps it (audit 0.4, R38)" "message:2:private-ip" bash -c "printf 'Clean\n# a comment with %s\n' '192.168''.7.7' >'$tmp/msg' && git -C '$h' commit -q --allow-empty --cleanup=verbatim -F '$tmp/msg'"
printf 'Clean\n# ------------------------ >8 ------------------------\n# Do not modify or remove the line above.\nx %s\n' "192.168"".7.7" >"$tmp/msg"
green "commit-msg: what «commit -v» adds below its scissors line is not the message" env GIT_EDITOR="cp '$tmp/msg'" git -C "$h" commit -q -v --allow-empty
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
git -C "$h" reset -q --hard origin/main
GIT_AUTHOR_DATE="2026-01-01T00:00:00+0300" GIT_COMMITTER_DATE="2026-01-01T00:00:00+0300" git -C "$h" commit -q --no-verify --allow-empty -m "Dated elsewhere"
red "pre-push stops a commit made here with an offset other than +0000" "offset must be +0000" git -C "$h" push -q origin main
git -C "$h" reset -q --hard origin/main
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
# whatever checkout ran the hook, so a commit that one checkout accepted could fail the push from another. A list never
# authorises itself (audit 0.4, R4): a commit gets only the rules its parent had, and a change to the list says why
printf 'The list\n\nAllowlist-change: %s\n' "the rules for a test" >"$tmp/why"
mkdir -p "$h/release/guardian"; cp "$here/allowlist.txt" "$h/release/guardian/"; git -C "$h" add release
red "commit-msg: a change to the allowlist without «Allowlist-change:» (R4)" "Allowlist-change" git -C "$h" commit -q -m "The list"
green "the allowlist with its reason" bash -c "git -C '$h' commit -q -F '$tmp/why' 2>&1"
printf 'red-archivo nota.txt %s\n' "10.9""9.0.0/16" >>"$h/release/guardian/allowlist.txt"
printf 'device %s\n' "10.9""9.1.1" >"$h/nota.txt"; git -C "$h" add release nota.txt
red "pre-commit: a rule does not cover the commit that adds it (R4)" "nota.txt:1:private-ip" git -C "$h" commit -q -F "$tmp/why"
git -C "$h" reset -q nota.txt
green "the rule first" bash -c "git -C '$h' commit -q -F '$tmp/why' 2>&1"
git -C "$h" add nota.txt
green "pre-commit accepts a private IP that the commit's own allowlist.txt allows" bash -c "git -C '$h' commit -q -m 'Allowed for this file' 2>&1"
green "pre-push accepts the same commits (both read the commit's own list)" bash -c "git -C '$h' push -q origin main 2>&1"
# what HEAD already has is judged with the staged list; only what the commit adds or changes with HEAD's rules (as --range does),
# so a rule can be added for content already committed (e.g. a MAC a stricter regex now sees) without a deadlock
printf 'wifi.%s.rssi\n' "02:00:5e:00"":99:01" >"$h/mac.txt"; git -C "$h" add mac.txt; git -C "$h" commit -q --no-verify -m "Seen only now"
printf 'mac %s\n' "02:00:5e:00"":99:01" >>"$h/release/guardian/allowlist.txt"; git -C "$h" add release
green "pre-commit: a rule alone, with its reason, for content already committed" bash -c "git -C '$h' commit -q -F '$tmp/why' 2>&1"
printf 'mac %s\n' "02:00:5e:00"":99:02" >>"$h/release/guardian/allowlist.txt"; printf 'wifi.%s.rssi\n' "02:00:5e:00"":99:02" >"$h/mac2.txt"; git -C "$h" add release mac2.txt
red "pre-commit: a rule plus a new file it would cover" "mac2.txt:1:mac" git -C "$h" commit -q -F "$tmp/why"
git -C "$h" reset -q --hard origin/main
echo "# baseline" >"$h/release/guardian/allowlist-baseline"; git -C "$h" add release
red "commit-msg: the baseline without «Allowlist-change:»" "Allowlist-change" git -C "$h" commit -q -m "Baseline"
git -C "$h" reset -q --hard origin/main
printf 'device %s\n' "10.9""9.1.1" >"$h/other.txt"; git -C "$h" add other.txt
red "the commit's allowance names only its file" "other.txt:1:private-ip" git -C "$h" commit -q -m "Another file"
git -C "$h" commit -q --no-verify -m "Another file, skipping the hooks"
red "pre-push checks it against the commit's list too" "other.txt:1:private-ip" git -C "$h" push -q origin main
git -C "$h" reset -q --hard origin/main
printf 'device %s\n' "10.9""9.1.1" >"$h/other.txt"; git -C "$h" add other.txt
git -C "$h" commit -q --no-verify -m "A test IP before its allowance existed"
printf 'red-archivo other.txt %s\n' "10.9""9.0.0/16" >>"$h/release/guardian/allowlist.txt"; git -C "$h" add release
git -C "$h" commit -q -F "$tmp/why"
red "an allowance added later does not cover the history before it (R4)" "other.txt:1:private-ip" git -C "$h" push -q origin main
# audit 0.5, G6: a list does not authorise itself under another name either. One commit that deletes allowlist.txt and adds the list
# as permitidos.txt (the name the guardian still reads) with a new rule, plus the file that rule allows, is red in pre-commit
h6="$tmp/hook6"; git init -q -b main "$h6"; git -C "$h6" config core.hooksPath "$here/../../.githooks"
git -C "$h6" config user.name zylant; git -C "$h6" config user.email zylant@casa-panel.local
mkdir -p "$h6/release/guardian"; cp "$here/allowlist.txt" "$h6/release/guardian/"; git -C "$h6" add -A; git -C "$h6" commit -q --no-verify -F "$tmp/why"; h6base=$(git -C "$h6" rev-parse HEAD)
git -C "$h6" mv release/guardian/allowlist.txt release/guardian/permitidos.txt
printf 'red-archivo ren.txt %s\n' "10.9""7.0.0/16" >>"$h6/release/guardian/permitidos.txt"; printf 'device %s\n' "10.9""7.1.1" >"$h6/ren.txt"
git -C "$h6" add -A
red "pre-commit: a renamed list's new rule does not cover the commit that adds it (G6)" "ren.txt:1:private-ip" git -C "$h6" commit -q -F "$tmp/why"
git -C "$h6" reset -q --hard "$h6base"; git -C "$h6" clean -qfd
cp "$here/allowlist.txt" "$h6/release/guardian/permitidos.txt"; git -C "$h6" add -A
red "commit-msg: a new list under its old name without «Allowlist-change:» (G6)" "Allowlist-change" git -C "$h6" commit -q -m "Another list"
# verification 0.5, VG2: the list's own new lines are content judged by HEAD's rules too: a rule that exempts the list from the
# assistant check does not cover the mark that arrives with it
git -C "$h6" reset -q --hard "$h6base"; git -C "$h6" clean -qfd
printf 'ai-file %s\n# %s\n' release/guardian/allowlist.txt "Co-Authored""-By: someone" >>"$h6/release/guardian/allowlist.txt"; git -C "$h6" add -A
red "pre-commit: the list's added lines are judged by HEAD's rules (VG2)" ":ai" git -C "$h6" commit -q -F "$tmp/why"
# verification 0.5b, XG3: the finding names allowlist.txt and its own line, also with the old name staged beside it
n6=$(grep -c '' "$h6/release/guardian/allowlist.txt")
red "pre-commit: a finding in the staged list names allowlist.txt and its line (XG3)" "release/guardian/allowlist.txt:$n6:ai" git -C "$h6" commit -q -F "$tmp/why"
printf '# the old name\n#' >"$h6/release/guardian/permitidos.txt"; git -C "$h6" add -A
red "pre-commit: and with permitidos.txt staged beside it (XG3)" "release/guardian/allowlist.txt:$n6:ai" git -C "$h6" commit -q -F "$tmp/why"

# 0.4 renamed the list (permitidos.txt → allowlist.txt): a tree or a commit from before still has its rules read
r5="$tmp/repo5"; git init -q -b main "$r5"; mkdir -p "$r5/release/guardian"
git -C "$r5" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m Start; base5=$(git -C "$r5" rev-parse HEAD)
printf 'red-archivo old.txt %s\nred-archivo release/guardian/permitidos.txt 0.0.0.0/0\n' "10.9""8.0.0/16" >"$r5/release/guardian/permitidos.txt"
git -C "$r5" add -A; git -C "$r5" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q -F "$tmp/why"
printf 'device %s\n' "10.9""8.1.1" >"$r5/old.txt"
git -C "$r5" add -A; git -C "$r5" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q -m "Before the rename"
green "a commit with the old list name keeps its rules (--range)" bash -c "cd '$r5' && '$g' --range $base5..HEAD"
green "a tree with the old list name keeps its rules (--tree)" "$g" --tree "$r5"

# 0.4 renamed the options (glossary «Guardian interface»): the 0.3 ones keep working until 1.0
d=$(tree oldopts); printf 'x %s\n' "10"".1.2.3" >"$d/a.txt"
red "the 0.3 options still work (--lista-negra, --arbol)" "a.txt:1:private-ip" "$g" --lista-negra "$tmp/blocklist.txt" --arbol "$d"
green "and --rango" bash -c "cd '$r5' && '$g' --rango $base5..HEAD"

echo "guardian: audit 0.4 (R2-R5, R11-R16, R35-R37)"
# txt <case> <line>: a tree with a.txt holding that line
txt() { local d; d=$(tree "$1"); printf '%s\n' "$2" >"$d/a.txt"; echo "$d"; }
# R2: MACs in the forms and places they are really written
for c in "host b8-27-eb""-12-34-56.example.lan" "dev b8:27:eb"":12:34:56.example" "tapo-b8-27-eb""-12-34-56-cam" "b8:27:eb"":12:34:56-eth0" \
  "cafe-b8-27-eb""-12-34-56" "arp a4:5e:60"":c:1d:2" "b8 27 eb"" 12 34 56" "serial b827eb""123456" "mac_address=b827eb""123456"; do
  red "MAC: $c" "a.txt:1:mac" "$g" --tree "$(txt "mac-$RANDOM" "$c")"
done
for c in "dev 00:00:5E"":00:53:01 up" "png 89 50 4e 47"" 0d 0a 1a 0a" "addr 2001:db8:1:2"":3:4:5:6" "at 12:34"":56 today"; do
  green "not a MAC: $c" "$g" --tree "$(txt "notmac-$RANDOM" "$c")"
done
# R3: a network entry without /prefix is an error that names its line (it used to allow every private IP)
d=$(tree noprefix); mkdir -p "$d/release/guardian"; printf '# x\nnetwork %s\n' "10.0"".0.5" >"$d/release/guardian/allowlist.txt"; printf 'x %s\n' "192.168"".7.7" >"$d/a.txt"
red "a network entry without /prefix stops the guardian" "allowlist.txt:2: network without /prefix" "$g" --tree "$d"
printf 'network-file a.txt %s\n' "10.0"".0.5" >"$d/release/guardian/allowlist.txt"
red "a network-file entry without /prefix stops the guardian" "allowlist.txt:1: network-file without /prefix" "$g" --tree "$d"
red "ips.py: a network without /prefix is an error" "prefix" bash -c 'python3 -I "$0" "$1" </dev/null' "$here/ips.py" "10.0"".0.5"
red "identity.py: a network without /prefix is an error" "prefix" bash -c 'python3 -I "$0" - "$1" "" </dev/null' "$here/identity.py" "10.0"".0.5"
# R5: a term is found inside words and across . _ - and space, or with them removed
printf '%s\n' "Ana Sol" >"$tmp/blocklist-two.txt"
for c in "ana.sol" "ana_sol" "AnaSol" "ana-sol" "mi anasol2"; do
  red "the blocklist across separators: $c" "a.txt:1:blocklist" "$g" --blocklist "$tmp/blocklist-two.txt" --tree "$(txt "sep-$RANDOM" "x $c y")"
done
d=$(tree sepname); echo x >"$d/ana_sol.txt"; red "the blocklist across separators in a file name" "ana_sol.txt:0:blocklist-name" "$g" --blocklist "$tmp/blocklist-two.txt" --tree "$d"
# R14: IPv4 written in other notations
for c in "192.168.007"".001" "x1.192.168"".7.7" "7.7.168"".192.in-addr.arpa" "192.16""8.7.x" "0300.0250"".07.07" "0xC0.0xA8"".0x07.0x07" "::ffff:c0a8"":707" "ip=32322""37319"; do
  red "IPv4 as $c" "a.txt:1:" "$g" --tree "$(txt "v4-$RANDOM" "x $c y")"
done
green "an octal-looking public IP and an SNMP OID are not private IPs" "$g" --tree "$(txt v4ok "$(printf 'dns %s oid %s' "010.8"".8.8" "1.3.6.1.4.1.2021"".10.1.3.1")")"
# R15: the blocklist in other encodings in text
rev=$(rev <<<"$term")
for c in "$(printf '%s' "${term:0:4}")"$'\n'"$(printf '%s' "${term:4}")" "$(printf '%s' "$term" | od -An -tx1 | tr -d ' \n')" \
  "$(printf '%s' "$term" | od -An -tx1 | tr -d '\n' | sed 's/ /%/g')" "$rev" "$(printf 'lives in %s, room' "$term" | iconv -t UTF-16LE | base64 -w0)"; do
  red "the blocklist encoded: ${c:0:12}…" "a.txt:" "$g" --blocklist "$tmp/blocklist.txt" --tree "$(txt "enc-$RANDOM" "$c")"
done
# R16: TONATIUH_REPO_URL exempts nothing unless it is a repository's https URL ending in «/»
d=$(tree repo-url-bad); printf 'ELF\0%s\0' "$term" >"$d/core"
red "TONATIUH_REPO_URL that is not a repository URL is an error" "TONATIUH_REPO_URL" env TONATIUH_REPO_URL="$term" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
# audit 0.5 S13: an owner's URL with no repository would exempt every repository of that owner
red "TONATIUH_REPO_URL with an owner and no repository is an error" "TONATIUH_REPO_URL" env TONATIUH_REPO_URL="https://example.com/someone/" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
# R35: the compose networks only in the files that describe them
d=$(tree compose-net); mkdir -p "$d/release/compose"; printf 'subnet %s\n' "172.31.250"".0/28" >"$d/release/compose/compose.yml"
green "the compose network in compose.yml" "$g" --tree "$d"
printf 'home %s\n' "172.31.250"".9" >"$d/notes.txt"
red "the compose network in any other file" "notes.txt:1:private-ip" "$g" --tree "$d"
# R37: an assistant's mention inside a binary
d=$(tree ia-bin); mkdir -p "$d/brand"; { base64 -d <<<"$png"; printf '%s' "Co-Authored""-By: x"; } >"$d/brand/logo.png"
red "an assistant mention inside an allowed PNG" "brand/logo.png:0:ai" "$g" --tree "$d"
d=$(tree ia-text); printf 'This file was %s.\n' "written by an A""I assistant" >"$d/README.md"
red "«written by» an assistant, in a file" "README.md:1:ai" "$g" --tree "$d"

echo "guardian: range, audit 0.4"
r6="$tmp/repo6"; git init -q -b main "$r6"; mkdir -p "$r6/release/guardian"
cm6() { git -C "$r6" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q "$@"; }
in6() { bash -c "cd '$r6' && '$g' --blocklist '$tmp/blocklist.txt' --range $1"; }
cp "$here/allowlist.txt" "$r6/release/guardian/"; git -C "$r6" add -A; cm6 -m "Start"; base6=$(git -C "$r6" rev-parse HEAD)
# R12: assistants' identities, and a person with one of their first names
ai=$(printf '%s' "Cl""aude")
for who in "$ai Opus 4|$(printf '%s' "cl""aude")@example.com" "$ai Code Bot|x@ejemplo.invalid" "$(printf '%s' "cl""aude")-bot|x@ejemplo.invalid" "$ai (AI)|x@ejemplo.invalid" \
  "Ana ($(printf '%s' "ai""der"))|ana@ejemplo.invalid" "$(printf '%s' "open""hands")|x@ejemplo.invalid" "$(printf '%s' "Chat""GPT Codex")|x@ejemplo.invalid"; do
  git -C "$r6" -c user.name="${who%|*}" -c user.email="${who#*|}" commit -q --allow-empty -m Change
  red "an assistant's identity: ${who%|*}" ":0:identity-ai" in6 "$base6..HEAD"; git -C "$r6" reset -q --hard "$base6"
done
git -C "$r6" -c user.name="$ai" -c user.email="$(printf '%s' "cl""aude").martin@ejemplo.invalid" commit -q --allow-empty -m Change
green "a person called $ai" in6 "$base6..HEAD"; git -C "$r6" reset -q --hard "$base6"
for t in "$(printf '%s' "Assisted""-by: Cursor")" "$(printf '%s' "Co-developed""-by: GPT-4o")"; do
  cm6 --allow-empty -m "$(printf 'Change\n\n%s' "$t")"; red "a trailer naming an assistant: ${t%%:*}" ":0:ai" in6 "$base6..HEAD"; git -C "$r6" reset -q --hard "$base6"
done
# R13: an identity with a bare MAC, an IPv6 or a hex IPv4
for e in "ana@b827eb""123456.lan" "ana@[fd12:3456:""789a::1]" "ana@0xC0A8""0707.lan"; do
  git -C "$r6" -c user.name=Ana -c user.email="$e" commit -q --allow-empty -m Change
  red "an identity with ${e#ana@}" ":0:identity-" in6 "$base6..HEAD"; git -C "$r6" reset -q --hard "$base6"
done
# R5: identities
for e in "anasol@ejemplo.invalid" "x@ana-sol2.lan"; do
  git -C "$r6" -c user.name=Ana -c user.email="$e" commit -q --allow-empty -m Change
  red "the blocklist inside an identity: $e" ":0:identity-blocklist" bash -c "cd '$r6' && '$g' --blocklist '$tmp/blocklist-two.txt' --range $base6..HEAD"; git -C "$r6" reset -q --hard "$base6"
done
# R4: a change to the allowlist is flagged unless the message says why, and what a commit adds never covers that commit or the history before it
printf 'network-file x.txt %s\n' "10.97"".0.0/16" >>"$r6/release/guardian/allowlist.txt"; printf 'device %s\n' "10.97"".1.1" >"$r6/x.txt"
git -C "$r6" add -A; cm6 -m "Rule and file together"
red "an allowlist change without «Allowlist-change:»" "release/guardian/allowlist.txt:0:allowlist-changed" in6 "$base6..HEAD"
red "a rule does not cover the commit that adds it" "x.txt:1:private-ip" in6 "$base6..HEAD"
git -C "$r6" reset -q --soft "$base6"; git -C "$r6" reset -q x.txt; cm6 -m "$(printf 'A test network\n\nAllowlist-change: x.txt needs a private IP')"
git -C "$r6" add x.txt; cm6 -m "The file"
green "the rule first (with its reason), then the file" in6 "$base6..HEAD"
git -C "$r6" reset -q --hard "$base6"; printf 'device %s\n' "10.97"".1.1" >"$r6/x.txt"; git -C "$r6" add x.txt; cm6 -m "The file first"
printf 'network-file x.txt %s\n' "10.97"".0.0/16" >>"$r6/release/guardian/allowlist.txt"; git -C "$r6" add -A; cm6 -m "$(printf 'Rule\n\nAllowlist-change: later')"
red "a rule added later does not cover the history before it" "x.txt:1:private-ip" in6 "$base6..HEAD"
git -C "$r6" reset -q --hard "$base6"; printf 'mac-file %s\n' "**" >>"$r6/release/guardian/allowlist.txt"; printf 'mac %s\n' "b8:27:eb"":12:34:56" >"$r6/y.txt"
git -C "$r6" add -A; cm6 -m "$(printf 'Everything\n\nAllowlist-change: why not')"
red "a rule that hides everything does not hide its own commit" "y.txt:1:mac" in6 "$base6..HEAD"
# the baseline: history before the first commit that adds allowlist-baseline is judged as in 0.3.1, the rest with R4
git -C "$r6" reset -q --hard "$base6"
printf 'network-file z.txt %s\n' "10.96"".0.0/16" >>"$r6/release/guardian/allowlist.txt"; printf 'device %s\n' "10.96"".1.1" >"$r6/z.txt"
git -C "$r6" add -A; cm6 -m "Rule and file together, before the baseline"
echo "# baseline" >"$r6/release/guardian/allowlist-baseline"; git -C "$r6" add -A; cm6 -m "$(printf 'Baseline\n\nAllowlist-change: reviewed')"
green "before the baseline, a rule with its file and no «Allowlist-change:» pass (0.3.1)" in6 "$base6..HEAD"
baseline6=$(git -C "$r6" rev-parse HEAD)
printf 'network-file w.txt %s\n' "10.95"".0.0/16" >>"$r6/release/guardian/allowlist.txt"; printf 'device %s\n' "10.95"".1.1" >"$r6/w.txt"
git -C "$r6" add -A; cm6 -m "Rule and file together, after the baseline"
red "after the baseline, the same is flagged (allowlist-changed)" "allowlist.txt:0:allowlist-changed" in6 "$base6..HEAD"
red "after the baseline, the same is flagged (its own rule)" "w.txt:1:private-ip" in6 "$base6..HEAD"
git -C "$r6" reset -q --hard "$baseline6"; echo "# moved" >>"$r6/release/guardian/allowlist-baseline"; git -C "$r6" add -A; cm6 -m "Baseline changed"
red "changing the baseline without «Allowlist-change:»" "allowlist-baseline:0:allowlist-changed" in6 "$base6..HEAD"
git -C "$r6" commit -q --amend -m "$(printf 'Baseline changed\n\nAllowlist-change: a reason')"
green "changing the baseline with its reason" in6 "$base6..HEAD"
git -C "$r6" reset -q --hard "$baseline6"; git -C "$r6" rm -q release/guardian/allowlist-baseline; cm6 -m "Baseline gone"
red "deleting the baseline without «Allowlist-change:»" "allowlist-baseline:0:allowlist-changed" in6 "$base6..HEAD"
# before the baseline the blocklist matches as it did when that history was reviewed (whole terms, no R5/R15 forms); after it, as now
in6two() { bash -c "cd '$r6' && '$g' --blocklist '$tmp/blocklist-two.txt' --range $1"; }
git -C "$r6" reset -q --hard "$base6"; echo "x ana.sol y" >"$r6/s.txt"; git -C "$r6" add s.txt; cm6 -m "A term with a dot"
git -C "$r6" -c user.name=Ana -c user.email=anasol@ejemplo.invalid commit -q --allow-empty -m "An identity"
echo "# baseline" >"$r6/release/guardian/allowlist-baseline"; git -C "$r6" add -A; cm6 -m "$(printf 'Baseline\n\nAllowlist-change: reviewed')"
green "before the baseline, «ana.sol» and «anasol@» pass for «Ana Sol» (the matching it was reviewed under)" in6two "$base6..HEAD"
baseline6=$(git -C "$r6" rev-parse HEAD)
echo "x ana.sol z" >"$r6/t.txt"; git -C "$r6" add t.txt; cm6 -m "After"
red "after the baseline, «ana.sol» is the term" "t.txt:1:blocklist" in6two "$base6..HEAD"
git -C "$r6" reset -q --hard "$baseline6"; git -C "$r6" -c user.name=Ana -c user.email=anasol@ejemplo.invalid commit -q --allow-empty -m "After"
red "after the baseline, «anasol@» is the term" ":0:identity-blocklist" in6two "$base6..HEAD"
git -C "$r6" reset -q --hard "$base6"; echo "x Ana Sol y" >"$r6/s.txt"; git -C "$r6" add s.txt; cm6 -m "The whole term"
echo "# baseline" >"$r6/release/guardian/allowlist-baseline"; git -C "$r6" add -A; cm6 -m "$(printf 'Baseline\n\nAllowlist-change: reviewed')"
red "before the baseline, the whole term is still the term" "s.txt:1:blocklist" in6two "$base6..HEAD"
# R36: a link in a commit
git -C "$r6" reset -q --hard "$base6"; ln -s /etc/hostname "$r6/l"; git -C "$r6" add l; cm6 -m "A link"
red "a link out of the tree in a commit" ":l:0:link" in6 "$base6..HEAD"
# R11: an annotated tag by someone else
git -C "$r6" reset -q --hard "$base6"; cm6 --allow-empty -m "Tagged"; git -C "$r6" -c user.name=otra -c user.email=otra@ejemplo.invalid tag -a v8 -m "Release"
red "an annotated tag by someone else" "tag:v8:0:author" in6 "$base6..HEAD"
git -C "$r6" tag -d v8 >/dev/null

echo "guardian: verification 0.4 (VR1-VR9)"
# VR2: a network entry python cannot read stops the run with its line (awk and python agree), and a helper crash is never a pass
v6=$(printf '%s' "fd12:3456:""789a::1")
for n in "10.66"".0.1/24" "10.0"".0.0/33" "10.0"".0.0/8/0" "foo/0"; do
  d=$(tree "badnet-$RANDOM"); mkdir -p "$d/release/guardian"; printf '# x\nnetwork %s\n' "$n" >"$d/release/guardian/allowlist.txt"; printf 'x %s\n' "$v6" >"$d/a.txt"
  red "a network entry that is not a network stops the guardian: $n" "allowlist.txt:2: network" "$g" --tree "$d"
done
printf 'network-file a.txt %s\n' "10.66"".0.0/33" >"$d/release/guardian/allowlist.txt"
red "a network-file entry with a bad prefix stops the guardian" "allowlist.txt:1: network-file" "$g" --tree "$d"
mkdir -p "$tmp/pybin"; py=$(command -v python3)
printf '#!/bin/bash\ncase "$*" in *"$FAIL_ON"*) exit 1 ;; esac\nexec %s "$@"\n' "$py" >"$tmp/pybin/python3"; chmod +x "$tmp/pybin/python3"
d=$(txt pycrash "x $v6")
red "an ips.py crash is a finding, not a pass" "helper-error" env PATH="$tmp/pybin:$PATH" FAIL_ON=ips.py "$g" --tree "$d"
red "a crash of the split-term helper is a finding" "helper-error" env PATH="$tmp/pybin:$PATH" FAIL_ON=blocklist-split "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
red "a crash of the blocklist forms' builder stops the guardian" "cannot build the blocklist's forms" env PATH="$tmp/pybin:$PATH" FAIL_ON=b64encode "$g" --blocklist "$tmp/blocklist.txt" --tree "$(txt pycrash-clean "clean")"
d=$(tree pycrash-bin); printf 'ELF\0%s\0' "$term" >"$d/core"
red "a crash of the repository URL helper is a finding" "helper-error" env PATH="$tmp/pybin:$PATH" FAIL_ON=TONATIUH_REPO_URL TONATIUH_REPO_URL="$url" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
# launch 0.5 (the owner's «only the exact URL»): in text too, with TONATIUH_REPO_URL, the exact repository URL and, on github.com,
# its Pages URL (https://<owner, lowercased>.github.io/<repository>/) are cut out, also with a path after them; the handle anywhere
# else stays red
gurl="https://github.com/${term}/tonatiuh/"; pages="https://${term,,}.github.io/tonatiuh/"
for c in "see $url" "see ${url}releases/latest" "curl -fsSLO ${gurl}releases/latest/download/get.sh && sh get.sh" "<a href=\"$gurl\">" \
  "docs: $pages" "docs: ${pages}v0.5.0/user.html" "both ${gurl}issues and ${pages}v0.5.0/"; do
  u=$gurl; [[ $c == *"$url"* ]] && u=$url
  green "the repository's own URL in text, with TONATIUH_REPO_URL: ${c:0:40}…" env TONATIUH_REPO_URL="$u" "$g" --blocklist "$tmp/blocklist.txt" --tree "$(txt "url-ok-$RANDOM" "$c")"
done
for c in "${term}" "mail ${term,,}@example.com" "https://github.com/${term}/other/" "https://github.com/${term}/tonatiuh-x/" \
  "https://github.com/${term}/tonatiuh" "https://github.com/${term,,}/tonatiuh/" "http://github.com/${term}/tonatiuh/" \
  "https://gitlab.com/${term}/tonatiuh/" "https://${term,,}.github.io/other/" "https://${term}.github.io/tonatiuh/" \
  "https://${term,,}.gitlab.io/tonatiuh/" "${gurl} by ${term}" "${pages}${term}/"; do
  red "the handle beyond the exact URL stays red: ${c:0:40}…" "a.txt:1:blocklist" env TONATIUH_REPO_URL="$gurl" "$g" --blocklist "$tmp/blocklist.txt" --tree "$(txt "url-red-$RANDOM" "$c")"
done
d=$(txt url-split "$(printf '%s\n%s' "https://github.com/${term:0:4}" "${term:4}/tonatiuh/")")
red "the handle split across two lines, with TONATIUH_REPO_URL" "a.txt:1:blocklist-split" env TONATIUH_REPO_URL="$gurl" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
# without TONATIUH_REPO_URL the URL is red, and the guardian says how to allow it: never a silent pass
d=$(txt url-missing "see ${gurl}releases")
red "the repository URL in text, without TONATIUH_REPO_URL" "a.txt:1:blocklist" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
red "without TONATIUH_REPO_URL, the guardian names it" "TONATIUH_REPO_URL" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
red "TONATIUH_REPO_URL that names only an owner on github.com is an error" "TONATIUH_REPO_URL" env TONATIUH_REPO_URL="https://github.com/${term}/" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
d=$(txt url-crash "see $gurl")
red "a crash of the text URL helper is a finding" "helper-error" env PATH="$tmp/pybin:$PATH" FAIL_ON=TONATIUH_REPO_URL TONATIUH_REPO_URL="$gurl" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
# VR7: an identity.py crash is a finding (the guard 8fc772b added had no test)
r8="$tmp/repo-gitleaks-parent"; git init -q -b main "$r8"; git -C "$r8" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q --allow-empty -m Start
base8=$(git -C "$r8" rev-parse HEAD); git -C "$r8" -c user.name=otra -c user.email=otra@ejemplo.invalid commit -q --allow-empty -m "Outside contribution"
red "an identity.py crash is a finding, not a pass" "identity:0:identity-error" env PATH="$tmp/pybin:$PATH" FAIL_ON=identity.py bash -c "cd '$r8' && '$g' --range $base8..HEAD"
# VR3: a file name with a newline is read by every rule (NUL-separated lists), and is a finding of its own
d=$(tree nlname); printf 'lives in %s\nserver %s\nmac %s\naddr %s\n' "$term" "10"".1.2.3" "$mac" "$v6" >"$d/notes"$'\n'".txt"
for rule in newline-name :blocklist :private-ip :mac :ip-v6; do
  red "a file named «notes\\n.txt»: $rule" "$rule" "$g" --blocklist "$tmp/blocklist.txt" --tree "$d"
done
d=$(tree nlbin); base64 -d <<<"$png" >"$d/shot"$'\n'".png"
red "a binary with a newline in its name is still a binary" "binary" "$g" --tree "$d"
# VR8: the forms that still passed. MACs with «_» or «.» between bytes, as two halves, and bare next to an interface's name
for c in "id b8_27_eb""_12_34_56" "id B8.27.EB"".12.34.56" "id b827eb""-123456" "wlan0 b827eb""123456" "eth1=b827eb""123456" "wlp3s0 b827eb""123456"; do
  red "MAC: $c" "a.txt:1:mac" "$g" --tree "$(txt "vr8mac-$RANDOM" "$c")"
done
for c in "go 1.27.5 node 22.11.0" "uuid 0197a000-0000-7000-8000-0000000""00031" "snake_case_name a_b_c" "UniFi 10.6.109 macOS 10.15.7"; do
  green "not a MAC nor an IP: $c" "$g" --tree "$(txt "vr8not-$RANDOM" "$c")"
done
# a two-word term with any run of whitespace, «/», «+», «,», «%20» or «&nbsp;» between its words
for c in "ana  sol" "ana"$'\t'"sol" "ana/sol" "ana+sol" "ana,sol" "ana, sol" "ana%20sol" "ana&nbsp;sol" "ANA / SOL"; do
  red "the blocklist across «${c//[a-zA-Z]/}»" "a.txt:1:blocklist" "$g" --blocklist "$tmp/blocklist-two.txt" --tree "$(txt "vr8sep-$RANDOM" "x $c y")"
done
# a two-word term with its words the other way round, as lists and directories write names («Sol, Ana»); either word alone is not it
for c in "sol ana" "Sol, Ana" "SOL/ANA" "sol_ana" "SolAna"; do
  red "the blocklist in reverse order: $c" "a.txt:1:blocklist" "$g" --blocklist "$tmp/blocklist-two.txt" --tree "$(txt "vr8rev-$RANDOM" "x $c y")"
done
for c in "ana" "sol y luna" "Ana Luna"; do
  green "one word of the term is not the term: $c" "$g" --blocklist "$tmp/blocklist-two.txt" --tree "$(txt "vr8one-$RANDOM" "x $c y")"
done
# a term of only numbers and separators (an address in the list is 4 words) is a term only as a token of its own: inside a longer
# run of digits or letters, as minified code is full of, it is not (the close of 0.4: a reversed address glued inside a number in a bundled worker)
printf '%s\n' "12.34"".5.6" >"$tmp/blocklist-num.txt"
red "a reversed numeric term as its own token" "a.txt:1:blocklist" "$g" --blocklist "$tmp/blocklist-num.txt" --tree "$(txt "vr8num-$RANDOM" "ptr 6.5"".34.12.in-addr")"
green "a reversed numeric term inside a longer number" "$g" --blocklist "$tmp/blocklist-num.txt" --tree "$(txt "vr8numin-$RANDOM" "f(7653""412,9)")"
# a term with letters keeps matching inside longer words: names hide that way
for c in "SolAna2" "casaSolAna" "x_SolAna" "consolana"; do
  red "a reversed two-word term inside a longer word: $c" "a.txt:1:blocklist" "$g" --blocklist "$tmp/blocklist-two.txt" --tree "$(txt "vr8wordin-$RANDOM" "x $c y")"
done
# 172.16/12 by three octets or «*», and 10/8 only where it cannot be a version: with «*» or a /prefix
for c in "172.20"".5" "172.16"".*.*" "172.31"".7.*" "10.66"".0.*" "10.*"".*.*" "10.66"".0/24"; do
  red "IPv4 network as $c" "a.txt:1:ip" "$g" --tree "$(txt "vr8net-$RANDOM" "lan $c here")"
done
for c in "UniFi 10.6"".109" "macOS 10.15"".7" "Python 3.10"".12" "chrome 172.0"".1" "v172.20"".5"; do
  green "a version is not a network: $c" "$g" --tree "$(txt "vr8ver-$RANDOM" "$c")"
done
# in a range, the 172.16/12 and 10/8 network forms count from the commit that brought them into ips.py (NET10) on: older commits were
# reviewed without them (the project's own compose bases, «for r in 172.31.250 …», were written before any rule for them)
r9="$tmp/repo-netforms"; git init -q -b main "$r9"; mkdir -p "$r9/release/guardian"; cp "$here/allowlist.txt" "$r9/release/guardian/"
c9() { git -C "$r9" add -A; git -C "$r9" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q -m "$1"; }
echo start >"$r9/a.txt"; c9 Start; b9=$(git -C "$r9" rev-parse HEAD)
echo "base 172.20"".5" >"$r9/old.txt"; c9 "Before the forms"
echo "NET10 = ..." >"$r9/release/guardian/ips.py"; c9 "The forms"
green "a range: a 172.16/12 network by three octets before the forms came in" bash -c "cd '$r9' && '$g' --range $b9..HEAD"
echo "base 172.20"".6" >"$r9/new.txt"; c9 "After the forms"
red "a range: the same after the forms came in" "new.txt:1:ip" bash -c "cd '$r9' && '$g' --range $b9..HEAD"
# a private network written with three octets or with «*» for the host part
for c in "192.168"".7" "192.168"".*.*" "192.168"".7.*" "192.168"".*"; do
  red "IPv4 as $c" "a.txt:1:ip" "$g" --tree "$(txt "vr8ip-$RANDOM" "lan $c here")"
done
# VR1: a commit that descends neither from the reviewed baseline nor from reviewed history is refused, whatever it merges later
r7="$tmp/repo7"; git init -q -b main "$r7"; mkdir -p "$r7/release/guardian"
g7() { git -C "$r7" -c user.name=zylant -c user.email=zylant@casa-panel.local "$@"; }
in7() { bash -c "cd '$r7' && '${2:-$g}' --blocklist '$tmp/blocklist.txt' --range $1"; }
why7=$(printf "Merge main\n\nAllowlist-change: brings in main's baseline")
cp "$here/allowlist.txt" "$r7/release/guardian/"; g7 add -A; g7 commit -q -m Start; r70=$(git -C "$r7" rev-parse HEAD)
echo "# baseline" >"$r7/release/guardian/allowlist-baseline"; g7 add -A; g7 commit -q -m "$(printf 'Baseline\n\nAllowlist-change: reviewed')"
b7=$(git -C "$r7" rev-parse HEAD); g7 commit -q --allow-empty -m "On main"
# house7 <branch> <start>: a rule that hides every MAC and a MAC under it, on a new branch
house7() { g7 checkout -q -b "$1" "$2"; printf 'mac-file %s\n' "**" >>"$r7/release/guardian/allowlist.txt"; printf 'mac %s\n' "$mac" >"$r7/house.txt"; g7 add -A; g7 commit -q -m House; }
house7 s1 "$r70"; g7 merge -q --no-ff -m "$why7" main
red "a branch from before the baseline, merged with main, is refused" "off-baseline" in7 main..s1
red "and its commit is judged as a new one" "house.txt:1:mac" in7 main..s1
g7 checkout -q --orphan s3 main; g7 rm -rqf .; printf 'mac %s\n' "$mac" >"$r7/house.txt"; g7 add -A; g7 commit -q -m Root
g7 merge -q --allow-unrelated-histories -m "$why7" main
red "an orphan root merged with main is refused" "off-baseline" in7 main..s3
# the baseline is pinned by hash in the guardian's allowlist-baseline: a second «first» baseline, dated before the real one, moves nothing
gp="$tmp/gpin/release/guardian"; mkdir -p "$tmp/gpin/release/tools"; cp "$here/../tools/fetch.sh" "$tmp/gpin/release/tools/"; cp -r "$here" "$gp"; printf 'baseline %s\n' "$b7" >"$gp/allowlist-baseline"
house7 s4 "$r70"; echo "# baseline" >"$r7/release/guardian/allowlist-baseline"; g7 add -A
GIT_AUTHOR_DATE=2001-01-01T00:00:00+0000 GIT_COMMITTER_DATE=2001-01-01T00:00:00+0000 g7 commit -q -m "$(printf 'Baseline\n\nAllowlist-change: mine')"
g7 merge -q --no-ff -m "$why7" main
red "a second baseline dated earlier, with the baseline pinned" "off-baseline" in7 main..s4 "$gp/guardian.sh"
# history pinned as reviewed («reviewed <hash>»: what it reaches) keeps the 0.3.1 judgement, even from a branch made before the baseline
g7 checkout -q -b f7 "$r70"; g7 commit -q --allow-empty -m "Reviewed work from before the baseline"
g7 checkout -q main; g7 merge -q --no-ff -m "Merge f7" f7
red "a merged branch from before the baseline, not pinned as reviewed" "off-baseline" in7 "$r70..main" "$gp/guardian.sh"
printf 'reviewed %s\n' "$(git -C "$r7" rev-parse HEAD)" >>"$gp/allowlist-baseline"
green "the same branch, pinned as reviewed" in7 "$r70..main" "$gp/guardian.sh"
# «accepted <hash>»: a team branch from before the baseline, merged since, is let in without the off-baseline refusal, but what it
# reaches is judged with the strict 0.4 rules (never the 0.3.1 ones): its own list never covers it
house7 s5 "$r70"; s5=$(git -C "$r7" rev-parse HEAD); g7 checkout -q main; g7 merge -q --no-ff -m "$why7" s5
printf 'accepted %s\n' "$s5" >>"$gp/allowlist-baseline"
out7=$(in7 "$r70..main" "$gp/guardian.sh" 2>&1)
grep -q off-baseline <<<"$out7" && { echo "  ✗ an accepted branch is still refused as off-baseline"; failures=$((failures + 1)); } || echo "  ✓ an accepted branch is not refused as off-baseline"
red "an accepted branch is judged with the strict rules" "house.txt:1:mac" in7 "$r70..main" "$gp/guardian.sh"
red "with an accepted pin, a branch it does not reach is still refused" "off-baseline" in7 main..s1 "$gp/guardian.sh"

# R4 in a merge: the first parent's list judges it; the refusal says the way out (a fast-forward, or the rule in its own commit first)
h3="$tmp/hook3"; git init -q -b main "$h3"; git -C "$h3" config core.hooksPath "$here/../../.githooks"
git -C "$h3" config user.name zylant; git -C "$h3" config user.email zylant@casa-panel.local; mkdir -p "$h3/release/guardian"
cp "$here/allowlist.txt" "$h3/release/guardian/"; git -C "$h3" add -A; TONATIUH_BLOCKLIST="$tmp/blocklist.txt" TZ=UTC git -C "$h3" commit -q -m "$(printf 'Start\n\nAllowlist-change: the list')"
git -C "$h3" checkout -q -b rules; printf 'mac-file %s\n' note.txt >>"$h3/release/guardian/allowlist.txt"; git -C "$h3" add -A
TONATIUH_BLOCKLIST="$tmp/blocklist.txt" TZ=UTC git -C "$h3" commit -q -m "$(printf 'Rule\n\nAllowlist-change: a note')"
printf 'mac %s\n' "$mac" >"$h3/note.txt"; git -C "$h3" add -A; TONATIUH_BLOCKLIST="$tmp/blocklist.txt" TZ=UTC git -C "$h3" commit -q -m Note
git -C "$h3" checkout -q main; TONATIUH_BLOCKLIST="$tmp/blocklist.txt" TZ=UTC git -C "$h3" commit -q --allow-empty -m "On main"
red "a merge bringing a rule and what it allows says the way out" "fast-forward" env TONATIUH_BLOCKLIST="$tmp/blocklist.txt" TZ=UTC git -C "$h3" merge -q --no-ff -m "$(printf 'Merge rules\n\nAllowlist-change: brings the note rule')" rules
git -C "$h3" merge --abort 2>/dev/null

# VR4, VR5, VR9: pre-push reads what a tag carries and its date, and believes only the remote's own refs
h2="$tmp/hook2"; git init -q -b main "$h2"; git -C "$h2" config core.hooksPath "$here/../../.githooks"
git -C "$h2" config user.name zylant; git -C "$h2" config user.email zylant@casa-panel.local
export TONATIUH_BLOCKLIST="$tmp/blocklist.txt"
git init -q --bare "$tmp/remote2.git"; git -C "$h2" remote add origin "$tmp/remote2.git"
echo demo >"$h2/a.txt"; git -C "$h2" add a.txt; git -C "$h2" commit -q -m Start; git -C "$h2" push -q origin main
TZ=Asia/Kolkata git -C "$h2" tag -a v1 -m Release
red "pre-push: a tag dated with an offset other than +0000" "offset must be +0000" git -C "$h2" push -q origin v1
git -C "$h2" tag -d v1 >/dev/null; git -C "$h2" tag -a inner -m "Built at $term"; git -C "$h2" tag -a outer -m Release inner; git -C "$h2" tag -d inner >/dev/null
red "pre-push: the message of a tag inside a tag" ":blocklist" git -C "$h2" push -q origin outer
blob=$(printf 'device %s\n' "192.168"".7.7" | git -C "$h2" hash-object -w --stdin); git -C "$h2" tag blobtag "$blob"
red "pre-push: a tag on a blob has the blob read" "private-ip" git -C "$h2" push -q origin blobtag
git -C "$h2" tag treetag "$(printf '100644 blob %s\tnote.txt\n' "$blob" | git -C "$h2" mktree)"
red "pre-push: a tag on a tree has the tree read" "note.txt:1:private-ip" git -C "$h2" push -q origin treetag
git -C "$h2" checkout -q -b b7; git -C "$h2" -c user.name=otra -c user.email=otra@ejemplo.invalid commit -q --no-verify --allow-empty -m "Made here as someone else"
git -C "$h2" update-ref refs/remotes/origin/fake HEAD
red "pre-push: a local refs/remotes/origin/* exempts nothing (only the remote's own refs)" "must be zylant" git -C "$h2" push -q origin b7

echo "the guardian over its own files"
d=$(tree own); mkdir -p "$d/release"; cp -r "$here" "$d/release/guardian"; rm -rf "$d/release/guardian/__pycache__"
green "the guardian's files do not trip its rules" "$g" --tree "$d"

echo "guardian: range, each commit's gitleaks exemptions are its parent's (verification 0.4, VN2)"
r8="$tmp/repo-gitleaks-parent"; git init -q -b main "$r8"; mkdir -p "$r8/release/guardian"; cp "$here/allowlist.txt" "$r8/release/guardian/"
cm8() { git -C "$r8" -c user.name=zylant -c user.email=zylant@casa-panel.local add -A; git -C "$r8" -c user.name=zylant -c user.email=zylant@casa-panel.local commit -q -m "$1"; }
key8=$(printf 'aws_access_key_id = "%s"' "AKIA""Z7QWERTYUIOPLKJH")
printf '[extend]\nuseDefault = true\n[[allowlists]]\npaths = ['"'(^|/)gen\.go$'"']
' >"$r8/.gitleaks.toml"; echo start >"$r8/gen.go"; cm8 "Start, with an exemption for gen.go"; base8=$(git -C "$r8" rev-parse HEAD)
printf '%s
' "$key8" >"$r8/gen.go"; cm8 "Generated, inside the exemption"
echo regenerated >"$r8/gen.go"; printf '[extend]
useDefault = true
' >"$r8/.gitleaks.toml"; cm8 "The exemption goes with what it was for"
green "an exemption removed later still covers the commits its parent had it for" bash -c "cd '$r8' && '$g' --range $base8..HEAD"
printf '[extend]
useDefault = true
[[allowlists]]
paths = ['"'(^|/)other\.go$'"']
' >"$r8/.gitleaks.toml"; printf '%s
' "$key8" >"$r8/other.go"; cm8 "A key and its own exemption, together"
red "a commit's own new exemption does not cover it" "other.go:1:gitleaks" bash -c "cd '$r8' && '$g' --range $base8..HEAD"

echo
[ "$failures" -eq 0 ] && echo "guardian: all green" || echo "guardian: $failures red"
[ "$failures" -eq 0 ]
