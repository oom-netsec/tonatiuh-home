"""IP forms the guardian's IPv4 regex does not see: home IPv6 (a ULA fc00::/7 with a global ID, and any address with an EUI-64
suffix, which carries a MAC; generic ones like fe80::1 or fd00::1 are fine, an IPv4-mapped one is its IPv4) and private IPv4
written as a.b-c-d with dashes, as 0xHHHHHHHH, as a decimal number in a URL or after ip=/addr=/host=…, or dotted in a form the
guardian's own regex skips: with octal or hex octets (as inet_aton reads them), with an «x» for the last octet, right after a
host label (x1.<ip>) or reversed (<ip reversed>.in-addr.arpa) (audit 0.4, R14).
2001:db8::/32 (documentation) and the allowed networks are fine. Reads «file» paths on stdin (NUL-separated, relative to the
current folder) and prints «file:line:ip-<form>:<value>».
Usage: python3 -I ips.py <allowed cidr>... < files"""
import ipaddress, os, re, sys

PRIVATE = [ipaddress.ip_network(n) for n in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16")]
# a network without /prefix is an error, never a /32 (audit 0.4, R3)
for n in sys.argv[1:]:
    if "/" not in n:
        sys.exit(f"ips.py: the allowed network {n} has no /prefix")
ALLOWED = [ipaddress.ip_network(n) for n in sys.argv[1:]]
DOC6 = ipaddress.ip_network("2001:db8::/32")
V6 = re.compile(r"(?<![0-9A-Za-z:.])((?:[0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f]{0,4})(?:%[0-9A-Za-z]+)?(?![0-9A-Za-z:])")
DASHED = re.compile(r"(?<![0-9-])(\d{1,3})-(\d{1,3})-(\d{1,3})-(\d{1,3})(?![0-9-])")
HEX = re.compile(r"\b0[xX]([0-9A-Fa-f]{8})\b")
URL = re.compile(r"(?:\b[a-zA-Z][a-zA-Z0-9+.-]*://|\b(?i:ip|ipv4|addr|address|host|server)\w*\s*[=:]\s*[\"']?)(\d{8,10})(?![\d.])")
OCTET = r"(0[xX][0-9A-Fa-f]{1,2}|\d{1,4}|x)"
# a home network named by three octets (192.168.7) or with «*» for the host part (192.168.*.*, 192.168.7.*) (verification 0.4,
# VR8). 192.168 and 172.16/12 (the allowed networks, compose's own base among them, pass as for any IPv4); never a piece the tests
# glue to another ("192.168.7"".7"), whose whole form the other rules read
NET = re.compile(r"(?<![\w.*])(192\.168|172\.(?:1[6-9]|2\d|3[01]))\.(\d{1,3}|\*)(\.\*)?(?![\w*]|\.[\dxX*]|\"\"|'')")
# a commit from before these forms came in (guardian.sh sets it in a range): only the 192.168 forms it was reviewed under
OLD_FORMS = os.environ.get("TONATIUH_NET_FORMS") == "old"
# 10/8 only where it cannot be a version (10.6.109, macOS 10.15.7): with «*» for the host part or a /prefix (10.66.0.*, 10.66.0/24)
NET10 = re.compile(r"(?<![\w.*])10\.(\d{1,3}|\*)\.(\d{1,3}|\*)(?:\.\*|/\d{1,2})(?![\w*]|\.[\dxX*]|\"\"|'')")
# «x» only as the last octet: a.b.c.x names one network, a.b.x.x (as in 169.254.x.x) a generic range
DOTTED = re.compile(r"(?<![\w.])((?:[A-Za-z][\w-]*\.)*)%s\.%s\.%s\.%s(?!\w|\.\d)(\.in-addr\.arpa)?" % ((OCTET[:-3] + ")",) * 3 + (OCTET,)))


def octet(o):
    """an octet as inet_aton reads it (0x.. hex, 0.. octal), or None"""
    try:
        v = 0 if o == "x" else int(o, 16) if o[:2] in ("0x", "0X") else int(o, 8) if o[0] == "0" and len(o) > 1 else int(o)
    except ValueError:
        return None
    return v if v <= 255 else None


def dotted(m):
    """the IPv4 of a DOTTED match the guardian's own regex does not report, or None"""
    label, arpa, os = m.group(1), m.group(6), m.groups()[1:5]
    plain = all(o.isdigit() and len(o) <= 3 and (o == "0" or o[0] != "0") for o in os)
    if plain and not label and not arpa:
        return None   # the guardian's regex has it, with the network-file allowances
    v = [octet(o) for o in os]
    if None in v:
        return None
    return ".".join(map(str, v[::-1] if arpa else v))


def private4(n):
    try:
        ip = ipaddress.IPv4Address(n)
    except ValueError:
        return False
    return any(ip in r for r in PRIVATE) and not any(ip in r for r in ALLOWED)


def home6(text):
    try:
        ip = ipaddress.IPv6Address(text)
    except ValueError:
        return False
    if ip in DOC6 or ip.is_loopback or ip.is_unspecified or ip.is_multicast:
        return False
    if ip.ipv4_mapped:
        return private4(ip.ipv4_mapped)
    b = ip.packed
    eui64 = b[11] == 0xFF and b[12] == 0xFE   # the interface ID carries a MAC
    if ip in ipaddress.ip_network("fc00::/7"):
        return any(b[1:6])   # a ULA with a (random) global ID names one network; fd00::1 names none
    return eui64             # link-local or global: only with a MAC inside (fe80::1 is generic)


for f in filter(None, sys.stdin.read().split("\0")):
    try:
        lines = open(f, encoding="utf-8", errors="replace").read().splitlines()
    except OSError:
        continue
    for i, l in enumerate(lines, 1):
        for m in V6.finditer(l):
            if m.group(1).count(":") >= 2 and home6(m.group(1)):
                print(f"{f}:{i}:ip-v6:{m.group(1)}")
        for m in DASHED.finditer(l):
            if all(int(x) <= 255 for x in m.groups()) and private4(".".join(m.groups())):
                print(f"{f}:{i}:ip-dashes:{m.group(0)}")
        for m in HEX.finditer(l):
            if private4(int(m.group(1), 16)):
                print(f"{f}:{i}:ip-hex:{m.group(0)}")
        for m in DOTTED.finditer(l):
            ip = dotted(m)
            if ip and private4(ip):
                print(f"{f}:{i}:ip-dotted:{m.group(0)}")
        for m in NET.finditer(l):
            if OLD_FORMS and m.group(1) != "192.168":
                continue
            o = m.group(2)
            ip = f"{m.group(1)}.{0 if o == '*' else o}.0"   # the network's first address: the guardian checks it against network-file
            if (o == "*" or int(o) <= 255) and private4(ip):
                print(f"{f}:{i}:ip-network:{ip}")
        for m in [] if OLD_FORMS else NET10.finditer(l):
            a, b = (0 if o == "*" else int(o) for o in m.groups())
            if a <= 255 and b <= 255 and private4(f"10.{a}.{b}.0"):
                print(f"{f}:{i}:ip-network:10.{a}.{b}.0")
        for m in URL.finditer(l):
            if int(m.group(1)) < 2**32 and private4(int(m.group(1))):
                print(f"{f}:{i}:ip-decimal:{m.group(1)}")
