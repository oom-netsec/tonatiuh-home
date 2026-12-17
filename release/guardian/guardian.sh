#!/bin/bash
# Guardian: looks in a tree or in a range of commits for what must not leave the house.
# Usage: guardian.sh [--blocklist <file>] (--tree <dir> | --range <a>..<b>)   (0.3 names --lista-negra, --arbol, --rango until 1.0)
# Exits 0 when clean; otherwise prints file:line:rule per finding (line 0 = the whole file or commit).
set -uo pipefail
export LC_ALL=C
here=$(cd "$(dirname "$0")" && pwd)
# the allow list is the one of what is being checked, so a commit gets the same answer from pre-commit and pre-push whichever
# checkout runs them: the tree's in --tree; in --range, each commit's own list (what pre-commit saw) plus the list at the tip
# of the range; outside this repo's layout, the guardian's own list. A list never authorises itself (audit 0.4, R4): in --range
# a commit gets only the rules its parent already had, the tip only those the range's start had, and a commit that changes
# the list is a finding unless its message says why («Allowlist-change: <reason>»). History reviewed before R4 keeps the 0.3.1
# rules: the commits the baseline reaches (pinned by hash in allowlist-baseline, protected like the list; see below)
own=release/guardian/allowlist.txt
baseline_file=release/guardian/allowlist-baseline
old=release/guardian/permitidos.txt   # its name before 0.4: a tree or a commit from before still has its rules read
allowlist="$here/allowlist.txt"
# gitleaks: the version pinned in release/tools/fetch.sh (its cached copy first); any other version is a finding
gitleaks_version=$(sed -n 's/^ *gitleaks) *v=\([0-9.]*\);.*/\1/p' "$here/../tools/fetch.sh")
cache_dir=$HOME/.cache/tonatiuh-producto; gitleaks_bin=$cache_dir/tools/gitleaks-$gitleaks_version
[ -x "$gitleaks_bin" ] || [ ! -x "$cache_dir/herramientas/gitleaks-$gitleaks_version" ] || gitleaks_bin=$cache_dir/herramientas/gitleaks-$gitleaks_version   # the folder's name until 0.4
# under sudo (check.sh's documented run, HOME=/root) the invoking user's cached copy, only if it is safe to run as root: it, its folder
# and its sum belong to that user or root and nobody else can write them, and the binary still matches the sum fetch.sh wrote
if [ -z "${GITLEAKS:-}" ] && [ ! -x "$gitleaks_bin" ] && [ "$(id -u)" = 0 ] && [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != root ]; then
  IFS=: read -r _ _ sudo_uid _ _ sudo_home _ < <(getent passwd "$SUDO_USER") || true
  safe() { local o m; read -r o m < <(stat -c '%u %a' -- "$1" 2>/dev/null) || return 1
    [ ! -L "$1" ] && { [ "$o" = 0 ] || [ "$o" = "${sudo_uid:-x}" ]; } && (( (8#$m & 8#022) == 0 )); }
  c=${sudo_home:+$sudo_home/.cache/tonatiuh-producto/tools/gitleaks-$gitleaks_version}
  if [ -n "$c" ] && [ -f "$c" ] && [ -x "$c" ] && safe "$c" && safe "${c%/*}" && safe "$c.sha256" &&
     [ "$(sha256sum <"$c" | cut -d' ' -f1)" = "$(cut -d' ' -f1 "$c.sha256")" ]; then gitleaks_bin=$c; fi
fi
gitleaks_bin=${GITLEAKS:-$gitleaks_bin}
[ -n "${GITLEAKS:-}" ] || [ -x "$gitleaks_bin" ] || gitleaks_bin=$(command -v gitleaks || echo "$gitleaks_bin")
maintainer_name=zylant
maintainer_email=zylant@casa-panel.local
# Mentions of AI assistants; the brackets keep this file from flagging itself.
# Also a trailer that names one (Assisted-by, Co-developed-by, Generated-by) and «writt[e]n by an A[I]» (audit 0.4, R12).
ia_re='co-author[e]d-by|gener[a]ted with|\bcl[a]ude\b|anthr[o]pic|\bch[a]tgpt\b|\bop[e]nai\b|\bc[o]pilot\b'
ia_re+='|(assist[e]d|co-devel[o]ped|gener[a]ted)-by:.*(cl[a]ude|anthr[o]pic|gpt|op[e]nai|c[o]pilot|curs[o]r|g[e]mini|c[o]dex|a[i]der|op[e]nhands|d[e]vin|j[u]les|\ba[i]\b|llm)'
ia_re+='|(writt[e]n|gener[a]ted|cr[e]ated|pr[o]duced) (by|with) (an? )?(a[i]|llm)\b'

usage() { echo "usage: $0 [--blocklist <file>] (--tree <dir> | --range <a>..<b>)" >&2; exit 2; }
blocklist='' tree='' range='' kind=''   # kind: «» the blocklist forms of today, «-old» those before 0.4 (history before the baseline)
while [ $# -gt 0 ]; do
  case $1 in
    --blocklist | --lista-negra) blocklist=${2:-}; shift 2 || usage ;;
    --tree | --arbol) tree=${2:-}; shift 2 || usage ;;
    --range | --rango) range=${2:-}; shift 2 || usage ;;
    *) usage ;;
  esac
done
{ [ -n "$tree" ] && [ -z "$range" ]; } || { [ -z "$tree" ] && [ -n "$range" ]; } || usage
[ -z "$blocklist" ] || [ -r "$blocklist" ] || { echo "cannot read the blocklist: $blocklist" >&2; exit 2; }
# the URL exempts a string in binaries, so it has to be one (audit 0.4, R16): the rule of release/build.sh; never printed
[ -z "${TONATIUH_REPO_URL:-}" ] || [[ $TONATIUH_REPO_URL =~ ^https://[A-Za-z0-9.-]+(/[A-Za-z0-9._~-]+){2,}/$ ]] ||
  { echo "TONATIUH_REPO_URL is not an https URL of a repository ending in «/» (letters, digits and . _ ~ - only)" >&2; exit 2; }

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
findings="$tmp/findings"
: >"$findings"
# the list names private networks and MACs in order to allow them: always, so a list that is new (in a commit, or in pre-commit) is not
# flagged for its own rules, which it may not use on itself (R4)
printf 'network-file %s 0.0.0.0/0\nmac-file %s\nip-file %s\n' "$own" "$own" "$own" "$old" "$old" "$old" >"$tmp/self"

# a rule type and its 0.3 name (a tree or a commit from before 0.4 still writes it that way)
type_03() { case $1 in network) echo red ;; network-file) echo red-archivo ;; mac-file) echo mac-archivo ;; ip-file) echo ip-archivo ;; binary) echo binario ;; ai-file) echo ia-archivo ;; *) echo "$1" ;; esac; }
# lint_list <file> <name>: a network without /prefix would be a /0 here and a /32 in python (audit 0.4, R3), and one python cannot
# read (host bits, a bad prefix) would switch ips.py off (verification 0.4, VR2): an error, with its line. Only an IPv4 network, the
# one form awk and python both read the same way (network-file is read by awk alone, which masks host bits: the compose /22 keeps its spelling)
lint_list() {
  python3 -I -c '
import ipaddress, re, sys
bad = 0
for i, l in enumerate(open(sys.argv[1], encoding="utf-8", errors="replace"), 1):
    w = l.split()
    k = {"network": 1, "red": 1, "network-file": 2, "red-archivo": 2}.get(w[0] if w else "")
    if k is None:
        continue
    n = w[k] if len(w) > k else ""
    if not re.search(r"/[0-9]+$", n):
        why = "without /prefix"
    else:
        try:   # host bits only where python never reads the entry (network-file: awk alone, which masks them)
            ipaddress.IPv4Network(n, strict=k == 1)
            continue
        except ValueError as e:
            why = f"is not an IPv4 network ({e})"
    print(f"{sys.argv[2]}:{i}: {w[0]} {why}", file=sys.stderr)
    bad = 1
sys.exit(bad)' "$1" "$2" || exit 2
}
allowed() { awk -v t="$1" -v o="$(type_03 "$1")" '$1 == t || $1 == o { print $2 }' "$allowlist" "$tmp/self"; }
# pattern_re <pattern>: the pattern as a regex; «*» does not cross folders, «**» does; «<version>» is one folder named as publish.sh
# names a release's (v0.5.0, v0.5.0-rc.1), so docs-site/v… is not any folder starting with «v» (audit 0.5, G5)
pattern_re() { printf '%s' "$1" | sed -e 's/[.[\^$+?(){}|]/\\&/g' -e 's/\*\*/\x01/g' -e 's/\*/[^\/]*/g' -e 's/\x01/.*/g' \
  -e 's/<version>/v[0-9]+\\.[0-9]+\\.[0-9]+(-rc\\.[0-9]+)?/g'; }
matches() { # matches <path> <type>: does the path fall under any pattern of that type?
  local p re
  while read -r p; do re=$(pattern_re "$p"); [[ $1 =~ ^${re}$ ]] && return 0; done < <(allowed "$2")
  return 1
}
# by_file: reads «file:line:rule:ip» and prints «file:line:rule» unless a network-file rule allows that IP in that file (tests that need a
# private IP)
by_file() {
  local f l r ip
  while IFS=: read -r f l r ip; do
    awk -v f="$f" '$1 == "network-file" || $1 == "red-archivo" { print $2, $3 }' "$allowlist" "$tmp/self" | {
      while read -r pat cidr; do
        re=$(pattern_re "$pat")
        [[ $f =~ ^${re}$ ]] && awk -v ip="$ip" -v c="$cidr" '
          function num(x,  o) { split(x, o, "."); return ((o[1] * 256 + o[2]) * 256 + o[3]) * 256 + o[4] }
          BEGIN { split(c, p, "/"); m = 2 ^ (32 - p[2]); exit !(int(num(ip) / m) == int(num(p[1]) / m)) }' && exit 0
      done
      exit 1
    } || echo "$f:$l:$r"
  done
}

# The blocklist terms (no comments or blank lines) and the forms they hide in.
if [ -n "$blocklist" ]; then
  { grep -v '^[[:space:]]*\(#\|$\)' "$blocklist" || [ $? = 1 ]; } | sed 's/[[:space:]]*$//' | python3 -I -c '
import base64, re, sys, unicodedata
out = sys.argv[1]
terms, old = set(), set()
for t in sys.stdin.read().splitlines():
    # each term, also without accents (Pátzcuaro → Patzcuaro); case is folded by grep in a UTF-8 locale
    for v in {t, "".join(c for c in unicodedata.normalize("NFD", t) if unicodedata.category(c) != "Mn")}:
        old.add(v)
        # and across the separators . _ - and space, or without them: «Ana Sol» is also ana.sol, ana_sol, AnaSol (audit 0.4, R5)
        w = [x for x in re.split(r"[ ._-]+", v) if x]
        terms |= {v} | ({s.join(w) for s in ("", ".", "_", "-", " ")} if len(w) > 1 else set())
b64, enc, b64_old = set(), set(), set()
for t in terms:
    for v in {t, t.lower(), t.upper(), t.lower().capitalize()}:   # as is, lower, UPPER and Capitalised
        # in text also reversed, in hex and percent-encoded (audit 0.4, R15); grep -i folds their case
        h = v.encode().hex()
        enc |= {v[::-1], h, "".join("%" + h[i:i + 2] for i in range(0, len(h), 2))}
        # inside base64 a term changes with where it falls: all 3 alignments, only the part that does not depend on its
        # surroundings; in UTF-8 and UTF-16 (R15)
        for data in (v.encode(), v.encode("utf-16-le"), v.encode("utf-16-be")):
            for k in range(3):
                b = base64.b64encode(b"x" * k + data).decode()
                mid = b[0 if k == 0 else k + 1:(k + len(data)) // 3 * 4]
                if len(mid) >= 8:
                    b64.add(mid)
                    if t in old and data == v.encode():
                        b64_old.add(mid)
# a term of several words with any run of whitespace, / + , . _ - %20 or &nbsp; between them (verification 0.4, VR8): one PCRE
words = {tuple(x for x in re.split(r"[ ._-]+", t) if x) for t in old}
# and with its words the other way round («Sol, Ana»), as lists and directories write names (verification 0.4, VR8)
words |= {w[::-1] for w in words}
def form(w):
    f = r"(?:[\s/+,._-]|%20|&nbsp;)*".join(map(re.escape, w))
    # a term of only numbers (an address) only as a token of its own, not glued inside a longer number as minified code is full of;
    # a term with letters keeps matching inside longer words, where names hide
    return rf"(?<![^\W_]){f}(?![^\W_])" if all(x.isdigit() for x in w) else f
alt = "|".join(form(w) for w in sorted(words) if len(w) > 1)
open(f"{out}/terms-re", "w", encoding="utf-8").write(alt + "\n" if alt else "")
# «-old»: the forms the history before the baseline was reviewed under (before 0.4): no R5 or R15 forms
for name, items in (("terms", terms), ("base64", b64), ("encoded", enc), ("terms-old", old), ("base64-old", b64_old), ("encoded-old", set())):
    open(f"{out}/{name}", "w", encoding="utf-8").write("".join(sorted(x + "\n" for x in items)))' "$tmp" ||
    { echo "guardian: cannot build the blocklist's forms (python failed): nothing would be looked for" >&2; exit 2; }
fi

# check <dir> <prefix>: every content rule over a directory.
check() {
  local dir=$1 pre=$2 f
  (
    cd "$dir" || exit 1
    # node_modules is skipped only in a working tree (installed, not versioned); in the history everything is checked
    nm=(-not -path '*/node_modules/*'); excl=(--exclude-dir=.git --exclude-dir=node_modules)
    [ -n "$tree" ] || { nm=(); excl=(--exclude-dir=.git); }
    # the lists of paths are NUL-separated: a name may hold a newline (verification 0.4, VR3)
    find . -type f -not -path './.git/*' "${nm[@]}" -printf '%P\0' | sort -z >"$tmp/all"
    # text: everything that is not binary at the start; content after a late NUL is still read (-a), not skipped
    grep -rIlZ "${excl[@]}" '' . | sed -z 's|^\./||' | sort -z >"$tmp/text"
    # such a name is a finding of its own: the rules' output is one finding per line, so it would print in pieces
    find . -not -path './.git/*' "${nm[@]}" -path $'*\n*' -printf '%P\0' | tr '\n\0' '?\n' | sed 's/$/:0:newline-name/'

    # Links: never out of the tree (absolute or climbing up), and their target through the blocklist (grep -r does not follow them)
    find . -type l -not -path './.git/*' "${nm[@]}" -printf '%P\0%l\0' | while IFS= read -r -d '' f && IFS= read -r -d '' l; do
      case $l in /*) echo "$f:0:link" ;; *) case $(realpath -m --relative-base=. "$(dirname "$f")/$l") in /*) echo "$f:0:link" ;; esac ;; esac
      [ -s "$tmp/terms$kind" ] && printf '%s\n' "$l" | LC_ALL=C.UTF-8 grep -qiF -f "$tmp/terms$kind" && echo "$f:0:blocklist"
    done

    # Private IPs (RFC1918, CGNAT, link-local) outside the allowed networks.
    cat "$tmp/text" | xargs -0 -r grep -HnoaP '(?<![0-9.])(?:[0-9]{1,3}\.){3}[0-9]{1,3}(?!\.?[0-9])' |
      awk -F: -v nets="$(allowed network | tr '\n' ' ')" '
        function num(ip,  o) { split(ip, o, "."); return ((o[1] * 256 + o[2]) * 256 + o[3]) * 256 + o[4] }
        function in_net(ip, cidr,  c, m) { split(cidr, c, "/"); m = 2 ^ (32 - c[2]); return int(num(ip) / m) == int(num(c[1]) / m) }
        BEGIN { n = split(nets, allow, " ") }
        { ip = $NF; if (ip ~ /(^|\.)0[0-9]/) next  # with leading zeros it is not a normal IP
          split(ip, o, "."); if (o[1] > 255 || o[2] > 255 || o[3] > 255 || o[4] > 255) next
          a = o[1] + 0; b = o[2] + 0  # RFC1918, CGNAT and link-local
          if (!(a == 10 || (a == 172 && b >= 16 && b <= 31) || (a == 192 && b == 168) || (a == 100 && b >= 64 && b <= 127) || (a == 169 && b == 254))) next
          for (i = 1; i <= n; i++) if (in_net(ip, allow[i])) next
          sub(/^\.\//, "", $1); print $1 ":" $2 ":private-ip:" ip }' | by_file

    # MACs outside 00:00:5E:00:53: with colons, dashes, «_», «.» or spaces, as two halves (six hex digits, a dash, six more, one a letter), Cisco-style,
    # with short octets (as arp prints them), glued to a word
    # on either side (mac:…, tapo-…-cam, ….lan); never a piece of something longer (IPv6, a hex dump, a fingerprint) (audit 0.4, R2).
    # 12 hex digits without separators count only on a line that talks about a MAC or names an interface (wlan0, eth1, enp3s0…), and
    # not as part of a UUID: salts and hashes look the same, so «id b827eb123456» alone passes (verification 0.4, VR8: kept)
    { cat "$tmp/text" | xargs -0 -r grep -HnoaiP '(?<![0-9a-f])(?<!::)(?<![0-9a-f]{3}:)(?<!(?<![0-9a-z])[0-9a-f][:-])(?<!(?<![0-9a-z])[0-9a-f]{2}[: _.-])(?<!(?<![0-9a-z])[0-9a-f]{4}\.)(?:[0-9a-f]{2}([:_.-])(?:[0-9a-f]{2}\1){4}[0-9a-f]{2}|[0-9a-f]{1,2}(?::[0-9a-f]{1,2}){5}|[0-9a-f]{2}(?: [0-9a-f]{2}){5}|[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}|(?<![0-9a-f]-)(?![0-9]{6}-[0-9]{6})[0-9a-f]{6}-[0-9a-f]{6}(?!-[0-9a-f]))(?![0-9a-f]|[: _.-][0-9a-f]{1,2}(?![0-9a-z])|\.[0-9a-f]{4}(?![0-9a-z]))'
      cat "$tmp/text" | xargs -0 -r grep -HnaiP '(?<![a-z])(mac|hwaddr|bssid|ether|lladdr|chaddr|serial|wlan|wlp|wlo|eth|enp|ens|eno|enx|wifi|iface|nic)(?![a-z])' | grep -oaiP '^[^:]+:[0-9]+:|(?<![0-9a-z-])[0-9a-f]{12}(?![0-9a-z-])' |
        awk '/:$/ { p = $0; next } { print p $0 }'; } |
      while IFS=: read -r f l m; do
        f=${f#./}; IFS=':._- ' read -ra o <<<"${m,,}"; m=$(printf '%2s' "${o[@]}" | tr ' ' 0)   # short octets padded to two digits
        [[ $m == 00005e0053* ]] && continue
        matches "$f" mac-file && continue
        allowed mac | tr -d ':._-' | tr 'A-F' 'a-f' | grep -qx "$m" && continue
        echo "$f:$l:mac"
      done

    # IPv6 of the home and other IPv4 forms (python: ips.py)
    mapfile -t nets < <(allowed network)
    # a helper that fails is a finding, never a pass (verification 0.4, VR2)
    sed -z 's|^|./|' "$tmp/text" | python3 -I "$here/ips.py" "${nets[@]}" >"$tmp/ips" || echo "ips.py:0:helper-error"
    # a network named by three octets or with «*» (ip-network) also falls under the network-file rules, as a plain IPv4 does
    while IFS=: read -r f l r v; do f=${f#./}; matches "$f" ip-file && continue
      if [ "$r" = ip-network ]; then echo "$f:$l:$r:$v" | by_file; else echo "$f:$l:$r"; fi; done <"$tmp/ips"

    # Mentions of AI assistants.
    grep -rnoIiE "${excl[@]}" "$ia_re" . | while IFS=: read -r f l _; do
      f=${f#./}; matches "$f" ai-file || echo "$f:$l:ai"; done

    # Binaries: only the allowed ones, and none with EXIF or XMP.
    comm -z -23 "$tmp/all" "$tmp/text" | while IFS= read -r -d '' f; do
      [ -s "$f" ] || continue
      if ! matches "$f" binary; then echo "$f:0:binary"
      else # an allowed binary has to be what its name says, and its raw bytes are searched for private IPv4, EXIF/XMP, assistant marks
        # and the blocklist (not for MACs, IPv6 or paths); what is compressed in it (a PNG's pixels, a woff2's tables) is not read, and
        # an .ico or a .woff2 is checked for its magic bytes only (verification 0.5, VG1; 0.5b, XG1)
        m=$(od -An -tx1 -N8 "$f" | tr -d ' \n')
        case $f in *.png) [ "$m" = 89504e470d0a1a0a ] ;; *.ico) [ "${m:0:8}" = 00000100 ] ;; *.woff2) [ "${m:0:8}" = 774f4632 ] ;; *) false ;; esac || echo "$f:0:binary"
        grep -aoP '(?<![0-9.])(?:[0-9]{1,3}\.){3}[0-9]{1,3}(?![0-9.])' "$f" | awk -F. '($1 == 10 || ($1 == 172 && $2 >= 16 && $2 <= 31) || ($1 == 192 && $2 == 168) || ($1 == 100 && $2 >= 64 && $2 <= 127) || ($1 == 169 && $2 == 254)) && $1 <= 255 && $2 <= 255 && $3 <= 255 && $4 <= 255 { print; exit }' |
          grep -q . && echo "$f:0:private-ip-in-binary"
        # a PNG's text chunks (Author, Software, Creation Time) and bytes after IEND carry what no screenshot needs (audit 0.5, G5); only the
        # image's own chunks, an empty IEND and nothing past it: a private, profile or animation chunk, or a walk that does not end
        # exactly at the file's end, is a place for text too (verification 0.5, VG1). The finding names the chunk; every CRC matches;
        # IHDR comes first and once; the colour chunks and pHYs (screenshot tools add it) keep their sizes and hold numbers no text
        # fits in (each 4-byte number's top byte 0); PLTE and tRNS at most 256 entries; the IDATs, one after another, hold one zlib
        # stream of exactly the pixels IHDR says, nothing after it (verification 0.5b, XG1, XG2). A palette and the pixels themselves
        # can still hold anything: that is the image
        case $f in *.png) python3 -I -c '
import struct, sys, zlib
f = sys.argv[1]; d = open(f, "rb").read(); i, n, seen, z = 8, 0, [], b""
def bad(r, t): print(f"{f}:0:{r}:" + (t.decode() if t.isalpha() else "?"))
size = {b"IHDR": 13, b"gAMA": 4, b"cHRM": 32, b"sRGB": 1, b"pHYs": 9}; nums = {b"gAMA": 4, b"cHRM": 32, b"pHYs": 8}
while b"IEND" not in seen and i + 12 <= len(d):
    n, t = struct.unpack(">I4s", d[i:i + 8]); c = d[i + 8:i + 8 + n]
    if i + 12 + n > len(d): break
    if d[i + 8 + n:i + 12 + n] != struct.pack(">I", zlib.crc32(t + c)): bad("png-crc", t)
    if t in (b"tEXt", b"zTXt", b"iTXt"): bad("png-text", t)
    elif (t not in size and t not in (b"PLTE", b"tRNS", b"IDAT", b"IEND") or n != size.get(t, n) or (t == b"IHDR") != (i == 8)
          or t != b"IDAT" and t in seen or t == b"IDAT" and b"IDAT" in seen and seen[-1] != b"IDAT"
          or t == b"PLTE" and (n % 3 or n > 768) or t == b"tRNS" and n > 256
          or any(c[k] for k in range(0, nums.get(t, 0), 4)) or t == b"sRGB" and c[0] > 3 or t == b"pHYs" and c[8] > 1):
        bad("png-chunk", t)
    if t == b"IDAT": z += c
    seen.append(t); i += 12 + n
if seen[-1:] != [b"IEND"] or n or i != len(d): print(f + ":0:png-trailing")
if seen[:1] == [b"IHDR"]:
    w, h, depth, kind, _, _, lace = struct.unpack(">IIBBBBB", d[16:29]); bits = depth * {0: 1, 2: 3, 3: 1, 4: 2, 6: 4}.get(kind, 0)
    passes = ((0, 0, 8, 8), (4, 0, 8, 8), (0, 4, 4, 8), (2, 0, 4, 4), (0, 2, 2, 4), (1, 0, 2, 2), (0, 1, 1, 2)) if lace else ((0, 0, 1, 1),)
    want = sum(-(-(h - y) // dy) * (1 + (-(-(w - x) // dx) * bits + 7) // 8) for x, y, dx, dy in passes if w > x and h > y)
    o = zlib.decompressobj()
    try: got = len(o.decompress(z, want + 1))
    except zlib.error: got = -1
    if got != want or not o.eof or o.unused_data: bad("png-chunk", b"IDAT")' "$f" || echo "$f:0:helper-error" ;; esac
      fi
      grep -qaP 'Exif\x00\x00|eXIf|x:xmpmeta' "$f" && echo "$f:0:exif"
      grep -qaiE "$ia_re" "$f" && ! matches "$f" ai-file && echo "$f:0:ai"   # a binary is no place to hide one (audit 0.4, R37)
    done

    # Blocklist: in text regardless of case, in base64, in binaries and in file names.
    if [ -s "$tmp/terms$kind" ]; then
      # the public repository's own URL and, on github.com, its Pages site (https://<owner, lowercased>.github.io/<repository>/) are
      # cut out of a copy of each text file that holds them, exactly, case and all, with whatever path follows; the rules below read
      # that copy. The owner's handle anywhere else is still a finding (launch 0.5: the owner's «only the exact URL»)
      cp "$tmp/text" "$tmp/text-cut"; rm -rf "$tmp/cut"
      [ -z "${TONATIUH_REPO_URL:-}" ] || python3 -I -c 'import os, re, sys
u = os.environb[b"TONATIUH_REPO_URL"]; urls = [u]
m = re.fullmatch(rb"https://github\.com/([^/]+)/([^/]+)/", u)
if m: urls.append(b"https://" + m[1].lower() + b".github.io/" + m[2] + b"/")
out = []
for f in filter(None, open(sys.argv[1], "rb").read().split(b"\0")):
    b = open(f, "rb").read()
    if any(x in b for x in urls):
        for x in urls: b = b.replace(x, b"")
        c = os.path.join(os.fsencode(sys.argv[2]), f); os.makedirs(os.path.dirname(c), exist_ok=True); open(c, "wb").write(b); f = c
    out.append(f)
sys.stdout.buffer.write(b"".join(x + b"\0" for x in out))' "$tmp/text" "$tmp/cut" >"$tmp/text-cut" ||
        { cp "$tmp/text" "$tmp/text-cut"; echo "TONATIUH_REPO_URL:0:helper-error"; }
      { cat "$tmp/text-cut" | LC_ALL=C.UTF-8 xargs -0 -r grep -HnaiF -f "$tmp/terms$kind"
        # the multi-word forms in python: grep -P refuses a pattern this large, and its error would switch the rule off unseen
        [ -n "$kind" ] || ! [ -s "$tmp/terms-re" ] || python3 -I -c '
import re, sys
pat = re.compile(open(sys.argv[1], encoding="utf-8").read().strip(), re.I)
for f in filter(None, open(sys.argv[2], encoding="utf-8", errors="surrogateescape").read().split("\0")):
    for i, l in enumerate(open(f, encoding="utf-8", errors="replace"), 1):
        if pat.search(l):
            print(f"{f}:{i}:")' "$tmp/terms-re" "$tmp/text-cut" || echo "./terms-re:0:helper-error"; } | sed "s|^$tmp/cut/||" |
        awk -F: '{ sub(/^\.\//, "", $1); print $1 ":" $2 ":blocklist" }'
      [ -s "$tmp/base64$kind" ] && grep -rnIF "${excl[@]}" -f "$tmp/base64$kind" . | awk -F: '{ sub(/^\.\//, "", $1); print $1 ":" $2 ":blocklist-base64" }'
      [ -s "$tmp/encoded$kind" ] && LC_ALL=C.UTF-8 grep -rnIiF "${excl[@]}" -f "$tmp/encoded$kind" . | awk -F: '{ sub(/^\.\//, "", $1); print $1 ":" $2 ":blocklist-encoded" }'
      # a term split across two lines (R15): the end of one line and the start of the next, accents and case folded
      [ -n "$kind" ] || python3 -I -c '
import sys, unicodedata
def plain(s): return "".join(c for c in unicodedata.normalize("NFD", s) if unicodedata.category(c) != "Mn").casefold()
terms = [plain(t) for t in open(sys.argv[1], encoding="utf-8").read().splitlines() if t]
for f in filter(None, open(sys.argv[2], encoding="utf-8", errors="surrogateescape").read().split("\0")):
    ls = [plain(l) for l in open(f, encoding="utf-8", errors="replace").read().splitlines()]
    for i in range(len(ls) - 1):
        j = ls[i].rstrip().rstrip("-") + ls[i + 1].lstrip()
        if any(t in j and t not in ls[i] and t not in ls[i + 1] for t in terms):
            print(f"{f}:{i + 1}:blocklist-split")' "$tmp/terms$kind" "$tmp/text-cut" | sed "s|^$tmp/cut/||" || echo "blocklist-split:0:helper-error"
      # in binaries, TONATIUH_REPO_URL (the public repository's URL, which build.sh links in) is cut out first: that exact string, case
      # and all, may carry a term; nothing else may, and in text it is never allowed
      comm -z -23 "$tmp/all" "$tmp/text" | while IFS= read -r -d '' f; do
        if [ -n "${TONATIUH_REPO_URL:-}" ]; then
          python3 -I -c 'import os, sys; sys.stdout.buffer.write(open(sys.argv[1], "rb").read().replace(os.environb[b"TONATIUH_REPO_URL"], b""))' "$f" >"$tmp/bin" ||
            { echo "$f:0:helper-error"; continue; }
        else cp "$f" "$tmp/bin"; fi
        LC_ALL=C.UTF-8 grep -qaiF -f "$tmp/terms$kind" "$tmp/bin" && echo "$f:0:blocklist"
      done
      LC_ALL=C.UTF-8 grep -ziF -f "$tmp/terms$kind" "$tmp/all" | tr '\n\0' '?\n' | sed 's/$/:0:blocklist-name/'
    fi
  ) | sed "s|^|$pre|" >>"$findings"
}

# gitleaks <args...>: secrets with the default rules plus the repo's .gitleaks.toml, if there is one.
gitleaks() {
  local root=$1; shift
  local missing="guardian: it needs gitleaks $gitleaks_version: on Linux x86-64, release/tools/fetch.sh gitleaks; elsewhere, install that exact version on your PATH"
  if ! [ -x "$gitleaks_bin" ]; then echo "gitleaks:0:gitleaks-missing" >>"$findings"; echo "$missing" >&2; return; fi
  "$gitleaks_bin" version 2>/dev/null | grep -qx "v\?$gitleaks_version" || { echo "gitleaks:0:gitleaks-version" >>"$findings"; echo "$missing (found another version at $gitleaks_bin)" >&2; return; }
  local conf=()
  if [ -n "${gitleaks_conf+x}" ]; then [ -z "$gitleaks_conf" ] || conf=(-c "$gitleaks_conf")   # a range: the parent's (below)
  elif [ -f "$root/.gitleaks.toml" ]; then conf=(-c "$root/.gitleaks.toml"); fi
  printf '%s' '{{range .}}{{if .Commit}}{{printf "%.7s" .Commit}}:{{end}}{{.File}}:{{.StartLine}}:gitleaks-{{.RuleID}}
{{end}}' >"$tmp/template"
  "$gitleaks_bin" "$@" "${conf[@]}" --no-banner --log-level error --redact --exit-code 0 --report-format template \
    --report-template "$tmp/template" --report-path "$tmp/gitleaks" >/dev/null 2>"$tmp/gitleaks.err" ||
    { echo "gitleaks:0:gitleaks-error" >>"$findings"; cat "$tmp/gitleaks.err" >&2; }
  [ -f "$tmp/gitleaks" ] && sed "s|^$root/||; s|^\(.......\):$root/|\1:|" "$tmp/gitleaks" | grep -v '^$' >>"$findings"
}

if [ -n "$tree" ]; then
  [ -d "$tree" ] || { echo "no such tree: $tree" >&2; exit 2; }
  tree=$(cd "$tree" && pwd)
  if [ -f "$tree/$own" ]; then allowlist="$tree/$own"; elif [ -f "$tree/$old" ]; then allowlist="$tree/$old"; fi
  lint_list "$allowlist" "${allowlist#"$tree"/}"
  check "$tree" ""
  gitleaks "$tree" dir "$tree"
else
  root=$(git rev-parse --show-toplevel) || exit 2
  commits=$(git rev-list "$range") || exit 2
  mkdir -p "$tmp/p"
  list_at() { git show "$1:$own" 2>/dev/null || git show "$1:$old" 2>/dev/null; }   # the list in a commit (nothing if it has none)
  # identities and tags, and the history: the list at the tip of the range, but only the rules the range's start already had
  if list_at "${range##*..}" >"$tmp/p/tip"; then
    lint_list "$tmp/p/tip" "${range##*..}:$own"
    cp "$tmp/p/tip" "$tmp/p/tip-whole"   # the history before the baseline still gets the whole list at the tip (0.3.1)
    { [[ $range != *..* ]] || list_at "${range%%..*}"; } | grep -Fxf - "$tmp/p/tip" >"$tmp/p/kept"; mv "$tmp/p/kept" "$tmp/p/tip"
    allowlist="$tmp/p/tip"
  else cp "$allowlist" "$tmp/p/tip-whole"; fi
  tip=$allowlist
  # the baseline is pinned by hash in the guardian's own allowlist-baseline («baseline <hash>»), with the history reviewed before it
  # («reviewed <hash>»: what that commit reaches) (verification 0.4, VR1). Where the pinned commit is not in this repository (a test
  # repository, another project) it is the first commit that adds the file, as before, and only its own ancestors are reviewed
  baseline=$(sed -n 's/^baseline \([0-9a-f]\{40\}\)$/\1/p' "$here/allowlist-baseline" 2>/dev/null | head -1)
  if [ -n "$baseline" ] && git cat-file -e "$baseline^{commit}" 2>/dev/null; then
    mapfile -t reviewed < <(sed -n 's/^reviewed \([0-9a-f]\{40\}\)$/\1/p' "$here/allowlist-baseline")
    # «accepted <hash>»: a team branch started before the baseline and merged since; what it reaches is not refused as off-baseline,
    # and is judged with the strict 0.4 rules, never the 0.3.1 ones
    mapfile -t accepted < <(sed -n 's/^accepted \([0-9a-f]\{40\}\)$/\1/p' "$here/allowlist-baseline")
  else baseline=$(git log --diff-filter=A --format=%H "${range##*..}" -- "$baseline_file" | tail -1); reviewed=(); accepted=(); fi
  net_forms=$(git log --format=%H -S'NET10' "${range##*..}" -- release/guardian/ips.py 2>/dev/null | tail -1)
  for c in $commits; do
    short=${c:0:7}
    parents=$(( $(git rev-list --parents -n1 "$c" | wc -w) - 1 ))
    # the commit's own list, only the rules its parent already had (what a commit adds never covers that commit)
    : >"$tmp/p/own"; list_at "$c" >"$tmp/p/own" && lint_list "$tmp/p/own" "$short:$own"
    # before the baseline: what the baseline or reviewed history reaches. A commit neither after the baseline nor reviewed (a branch
    # started before it and merged with main since, a new root) is refused, and judged as a new one
    before=
    if [ -n "$baseline" ] && ! git merge-base --is-ancestor "$baseline" "$c"; then
      for x in "$baseline" "${reviewed[@]}"; do git merge-base --is-ancestor "$c" "$x" 2>/dev/null && { before=1; break; }; done
      ok=$before; for x in "${accepted[@]}"; do [ -n "$ok" ] || ! git merge-base --is-ancestor "$c" "$x" 2>/dev/null || ok=1; done
      [ -n "$ok" ] || { echo "$short:0:off-baseline" >>"$findings"
        echo "guardian: $short does not descend from the reviewed baseline ${baseline:0:7}: rebase the branch onto main (git rebase main)" >&2; }
    fi
    kind=${before:+-old}   # the blocklist forms this commit is judged with
    # the 172.16/12 and 10/8 network forms count from the commit that brought them into ips.py on (verification 0.4, VR8)
    if [ -n "$net_forms" ] && ! git merge-base --is-ancestor "$net_forms" "$c" 2>/dev/null; then export TONATIUH_NET_FORMS=old; else unset TONATIUH_NET_FORMS; fi
    if [ -n "$before" ]; then cat "$tmp/p/own" "$tmp/p/tip-whole" >"$tmp/p/$short"   # before the baseline: as in 0.3.1
    else { [ "$parents" -eq 0 ] || list_at "$c^1"; } | grep -Fxf - "$tmp/p/own" >"$tmp/p/$short"; cat "$tip" >>"$tmp/p/$short"; fi
    allowlist="$tmp/p/$short"
    IFS=$'\t' read -r an ae cn ce < <(git log -1 --format=$'%an\t%ae\t%cn\t%ce' "$c")
    # outside contributors keep their own identity; identity.py checks it (blocklist, assistant signatures, IPs, MACs).
    # Requiring the maintainer's identity is the job of the local hooks, for commits made on that machine.
    for id in "$an <$ae>" "$cn <$ce>"; do
      [ "$id" = "$maintainer_name <$maintainer_email>" ] || printf '%s\t%s\n' "$short" "$id" >>"$tmp/identities$kind"
    done
    git log -1 --format=%B "$c" | grep -qiE "$ia_re" && echo "$short:0:ai" >>"$findings"
    if [ "$parents" -gt 1 ]; then against=("$c^1" "$c"); else against=(--root "$c"); fi
    [ -n "$before" ] || git log -1 --format=%B "$c" | grep -qE '^Allowlist-change: *[^ ]' ||
      git diff-tree --no-commit-id -r --name-only "${against[@]}" -- "$own" "$old" "$baseline_file" | sed "s|^|$short:|; s|$|:0:allowlist-changed|" >>"$findings"
    # the message itself goes through every content rule (as a file named «message», which findings print)
    dm="$tmp/m/$short"; mkdir -p "$dm"; git log -1 --format=%B "$c" >"$dm/message"; check "$dm" "$short:"
    # What the commit adds or changes, as it was in that commit.
    d="$tmp/c/$short"; mkdir -p "$d"
    # a merge is compared with its first parent: what it brings in is what it adds (without -m, diff-tree lists nothing);
    # a link is written as a link, so the link rule sees it (audit 0.4, R36)
    git diff-tree --no-commit-id -r -z --diff-filter=ACMR "${against[@]}" |
      while IFS= read -r -d '' meta && IFS= read -r -d '' f; do
        mkdir -p "$d/$(dirname "$f")"
        if [ "${meta:8:6}" = 120000 ]; then ln -s "$(git show "$c:$f")" "$d/$f"; else git show "$c:$f" >"$d/$f"; fi
      done
    check "$d" "$short:"
  done
  allowlist=$tip
  kind=
  [ ! -s "$tmp/identities" ] || python3 -I "$here/identity.py" "$( [ -s "$tmp/terms" ] && echo "$tmp/terms" || echo -)" \
    "$(allowed network | paste -sd,)" "$(allowed mac | paste -sd,)" <"$tmp/identities" >>"$findings" ||
    echo "identity:0:identity-error" >>"$findings"   # a crash is a finding, never a pass
  # before the baseline, the blocklist as whole words, as those identities were reviewed
  [ ! -s "$tmp/identities-old" ] || python3 -I "$here/identity.py" "$( [ -s "$tmp/terms" ] && echo "$tmp/terms-old" || echo -)" \
    "$(allowed network | paste -sd,)" "$(allowed mac | paste -sd,)" words <"$tmp/identities-old" >>"$findings" ||
    echo "identity:0:identity-error" >>"$findings"   # a crash is a finding, never a pass
  # tags on these commits: author rule for annotated ones, and their name and message through every content rule
  git for-each-ref refs/tags --format='%(refname:short)%09%(objecttype)%09%(*objectname)%(objectname)' |
    while IFS=$'\t' read -r tag otype obj; do
      [ "$otype" = tag ] && obj=${obj:0:40}
      grep -qx "${obj:0:40}" <<<"$commits" || continue
      dt="$tmp/e/$tag"; mkdir -p "$dt"
      if [ "$otype" = tag ]; then
        IFS=$'\t' read -r tn te < <(git for-each-ref "refs/tags/$tag" --format=$'%(taggername)\t%(taggeremail:trim)')
        { [ "$tn" = "$maintainer_name" ] && [ "$te" = "$maintainer_email" ]; } || echo "tag:$tag:0:author" >>"$findings"
        git for-each-ref "refs/tags/$tag" --format='%(contents)' >"$dt/$tag"
      else : >"$dt/$tag"; fi
      check "$dt" "tag:"
    done
  # each commit with its parent's .gitleaks.toml, as with the allowlist: an exemption removed later still covers the commits it was
  # written for, and one a commit adds never covers that commit (verification 0.4, VN2). One gitleaks run per distinct config.
  mkdir -p "$tmp/gl"
  for c in $commits; do echo "$(git rev-parse -q --verify "$c^1:.gitleaks.toml" 2>/dev/null || echo none) $c"; done | sort >"$tmp/gl/by-conf"
  for k in $(cut -d' ' -f1 "$tmp/gl/by-conf" | uniq); do
    gitleaks_conf=; [ "$k" = none ] || { git cat-file blob "$k" >"$tmp/gl/$k.toml"; gitleaks_conf=$tmp/gl/$k.toml; }
    rm -f "$tmp/gitleaks"
    gitleaks "$root" git --log-opts="--no-walk $(awk -v k="$k" '$1 == k { print $2 }' "$tmp/gl/by-conf" | paste -sd' ')" "$root"   # no trailing space: gitleaks would scan nothing
  done
  unset gitleaks_conf
fi

sort -u "$findings" | grep -v '^$'
# never a silent pass: a blocklist finding without TONATIUH_REPO_URL may be the repository's own URL, which only that allows
! grep -q ':blocklist' "$findings" || [ -n "${TONATIUH_REPO_URL:-}" ] ||
  echo "guardian: blocklist findings, and TONATIUH_REPO_URL is not set: if one is the public repository's own URL or its Pages site, set TONATIUH_REPO_URL=https://<host>/<owner>/<repository>/ (exactly that URL is allowed, nothing else)" >&2
! [ -s "$findings" ]
