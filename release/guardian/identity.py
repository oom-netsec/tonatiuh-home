"""Commit identities (author, committer) for the guardian (audit 0.3.1, R2, R3, R7; 0.4, R5, R12, R13). An outside contributor's
own name and email are fine; an identity fails when it carries
- a blocklist term anywhere (accents and case folded; the guardian adds its forms across . _ - and space): "anasol@…" for "Ana Sol";
- an assistant: a tool's or vendor's name as a word anywhere in the name or email (c[o]pilot, ch[a]tgpt, gpt-4o, a[i]der…), or a
  name that is also a person's (Cl[a]ude, D[e]vin, J[u]les) together with a tool word (Code, Bot, AI, Opus…): a person named
  Cl[a]ude or Jean-Cl[a]ude is fine;
- a private IPv4 (dots, dashes or 0xHHHHHHHH, also inside a host name) outside the allowed networks, a home IPv6 (a ULA with a
  global ID, or an EUI-64 suffix), or a MAC outside 00:00:5E:00:53 (also 12 bare hex digits with a letter among them).
Prints «<commit>:0:identity-<rule>», never the matched term.
Usage: python3 -I identity.py <terms file or -> <allowed cidr,…> <allowed mac,…> [words]  < lines «<commit><TAB><name> <<email>>»"""
import ipaddress, re, sys, unicodedata


def plain(s):
    return "".join(c for c in unicodedata.normalize("NFD", s) if unicodedata.category(c) != "Mn").casefold()


terms = [] if sys.argv[1] == "-" else [plain(t) for t in open(sys.argv[1], encoding="utf-8").read().splitlines() if t.strip()]
# a network without /prefix is an error, never a /32 (audit 0.4, R3)
for n in sys.argv[2].split(","):
    if n and "/" not in n:
        sys.exit(f"identity.py: the allowed network {n} has no /prefix")
nets = [ipaddress.ip_network(n) for n in sys.argv[2].split(",") if n]
# «words» (history before the allowlist baseline): a term only as a whole word or field, as before 0.4
whole_words = sys.argv[4:] == ["words"]
macs = {re.sub(r"[:.-]", "", m.lower()) for m in sys.argv[3].split(",") if m}
# RFC1918, CGNAT and link-local, built from their parts so this file does not trip the guardian's own IP rule
PRIVATE = [ipaddress.ip_network(f"{a}.{b}.0.0/{n}") for a, b, n in ((10, 0, 8), (172, 16, 12), (192, 168, 16), (100, 64, 10), (169, 254, 16))]

# words of an identity (fullmatch); the brackets keep this file from flagging itself
TOOL = re.compile(r"anthr[o]pic|op[e]nai|ch[a]tgpt|gpt\d*[a-z]?|c[o]pilot|c[o]dex|a[i]der|op[e]nhands|curs[o]r(agent)?|g[e]mini|"
                  r"c[o]dewhisperer|c[o]gnition")
PERSON = re.compile(r"cl[a]ude|d[e]vin|j[u]les")   # also people's first names: only with a tool word
TOOL_WORD = re.compile(r"code|bot|ai|opus|sonnet|haiku|assistant|agent|integration|labs")
IP = re.compile(r"(?<!\d)(\d{1,3})[.-](\d{1,3})[.-](\d{1,3})[.-](\d{1,3})(?!\d)")
HEX4 = re.compile(r"\b0x([0-9a-f]{8})\b")
V6 = re.compile(r"[0-9a-f]{0,4}(?::[0-9a-f]{0,4}){2,7}")
MAC = re.compile(r"(?<![0-9a-f])(?:[0-9a-f]{2}([:-])(?:[0-9a-f]{2}\1){4}[0-9a-f]{2}|[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4}|"
                 r"(?=[0-9]*[a-f])[0-9a-f]{12})(?![0-9a-f])")


def private(ip):
    return any(ip in r for r in PRIVATE) and not any(ip in r for r in nets)


def home6(text):   # as in ips.py: a ULA with a global ID, an EUI-64 suffix, or a private IPv4 inside
    try:
        ip = ipaddress.IPv6Address(text)
    except ValueError:
        return False
    b = ip.packed
    if ip.ipv4_mapped:
        return private(ip.ipv4_mapped)
    return (ip in ipaddress.ip_network("fc00::/7") and any(b[1:6])) or (b[11] == 0xFF and b[12] == 0xFE)


def rules(identity):
    m = re.fullmatch(r"(.*?) ?<(.*)>", identity)
    name, email = (m.group(1), m.group(2)) if m else (identity, "")
    p = plain(identity)
    if any(re.search(r"(?<![^\W_])" + re.escape(t) + r"(?![^\W_])", p) if whole_words else t in p for t in terms):
        yield "blocklist"
    words = re.findall(r"[a-z0-9]+", p)
    if any(TOOL.fullmatch(w) for w in words) or "amazon q" in " ".join(words) or \
            (any(PERSON.fullmatch(w) for w in words) and any(TOOL_WORD.fullmatch(w) for w in words)):
        yield "ai"
    low = identity.lower()
    ips = [ipaddress.ip_address(".".join(str(int(o)) for o in g)) for g in IP.findall(identity) if all(int(o) <= 255 for o in g)]
    ips += [ipaddress.ip_address(int(h, 16)) for h in HEX4.findall(low)]
    if any(private(ip) for ip in ips) or any(home6(m.group(0)) for m in V6.finditer(low)):
        yield "ip"
    for mm in MAC.finditer(identity.lower()):
        h = re.sub(r"[:.-]", "", mm.group(0))
        if not h.startswith("00005e0053") and h not in macs:
            yield "mac"
            break


for line in sys.stdin.read().splitlines():
    commit, _, identity = line.partition("\t")
    for r in sorted(set(rules(identity))):
        print(f"{commit}:0:identity-{r}")
