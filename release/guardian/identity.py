"""Commit identities (author, committer) for the guardian (audit 0.3.1, R2, R3, R7). An outside contributor's own name and email
are fine; an identity fails when it carries
- a blocklist term as a whole word or field (accents and case folded): "Ana Sol" or "ana.sol@…" for the term "Sol", not "Solange";
- an assistant's signature as a whole identity: its name, a vendor noreply address, or its bot on GitHub's noreply domain (a person
  named Jean-C[l]aude, or a domain that merely contains such a word, is fine);
- a private IPv4 (dots or dashes, also inside a host name) outside the allowed networks, or a MAC outside 00:00:5E:00:53.
Prints «<commit>:0:identidad-<rule>», never the matched term.
Usage: python3 -I identity.py <terms file or -> <allowed cidr,…> <allowed mac,…>  < lines «<commit><TAB><name> <<email>>»"""
import ipaddress, re, sys, unicodedata


def plain(s):
    return "".join(c for c in unicodedata.normalize("NFD", s) if unicodedata.category(c) != "Mn").casefold()


terms = [] if sys.argv[1] == "-" else [plain(t) for t in open(sys.argv[1], encoding="utf-8").read().splitlines() if t.strip()]
blocklist = [re.compile(r"(?<![^\W_])" + re.escape(t) + r"(?![^\W_])") for t in terms]
nets = [ipaddress.ip_network(n) for n in sys.argv[2].split(",") if n]
macs = {re.sub(r"[:.-]", "", m.lower()) for m in sys.argv[3].split(",") if m}
# RFC1918, CGNAT and link-local, built from their parts so this file does not trip the guardian's own IP rule
PRIVATE = [ipaddress.ip_network(f"{a}.{b}.0.0/{n}") for a, b, n in ((10, 0, 8), (172, 16, 12), (192, 168, 16), (100, 64, 10), (169, 254, 16))]

# the brackets keep this file from flagging itself
ASSISTANTS = (r"cl[a]ude( code)?|(github )?c[o]pilot|c[o]pilot-swe-agent|ch[a]tgpt|(op[e]nai )?c[o]dex|ch[a]tgpt-c[o]dex-connector|"
              r"d[e]vin( ai)?|d[e]vin-ai-integration|g[e]mini( code assist)?|google-labs-j[u]les|j[u]les|curs[o]r ?agent|"
              r"amazon q|c[o]dewhisperer|a[i]der")
AI_NAME = re.compile(r"(%s)(\[bot\])?" % ASSISTANTS)
AI_EMAIL = re.compile(r"(no-?reply|.*\[bot\])@(anthr[o]pic\.com|op[e]nai\.com|curs[o]r\.(com|sh)|d[e]vin\.ai|c[o]gnition\.ai)|"
                       r"(\d+\+)?(%s)(\[bot\])?@users\.noreply\.github\.com" % ASSISTANTS)
IP = re.compile(r"(?<!\d)(\d{1,3})[.-](\d{1,3})[.-](\d{1,3})[.-](\d{1,3})(?!\d)")
MAC = re.compile(r"(?<![0-9a-f])(?:[0-9a-f]{2}([:-])(?:[0-9a-f]{2}\1){4}[0-9a-f]{2}|[0-9a-f]{4}\.[0-9a-f]{4}\.[0-9a-f]{4})(?![0-9a-f])")


def rules(identity):
    m = re.fullmatch(r"(.*?) ?<(.*)>", identity)
    name, email = (m.group(1), m.group(2)) if m else (identity, "")
    p = plain(identity)
    if any(r.search(p) for r in blocklist):
        yield "lista-negra"
    if AI_NAME.fullmatch(plain(name).strip()) or AI_EMAIL.fullmatch(plain(email).strip()):
        yield "ia"
    for g in IP.findall(identity):
        if all(int(o) <= 255 for o in g):
            ip = ipaddress.ip_address(".".join(str(int(o)) for o in g))
            if any(ip in r for r in PRIVATE) and not any(ip in r for r in nets):
                yield "ip"
                break
    for mm in MAC.finditer(identity.lower()):
        h = re.sub(r"[:.-]", "", mm.group(0))
        if not h.startswith("00005e0053") and h not in macs:
            yield "mac"
            break


for line in sys.stdin.read().splitlines():
    commit, _, identity = line.partition("\t")
    for r in sorted(set(rules(identity))):
        print(f"{commit}:0:identidad-{r}")
