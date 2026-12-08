"""IP forms the guardian's IPv4 regex does not see: home IPv6 (a ULA fc00::/7 with a global ID, and any address with an EUI-64
suffix, which carries a MAC; generic ones like fe80::1 or fd00::1 are fine) and private IPv4 written as a.b-c-d with dashes, as 0xHHHHHHHH, or as a decimal number in a URL.
2001:db8::/32 (documentation) and the allowed networks are fine. Reads «file» paths on stdin (one per line, relative to the
current folder) and prints «file:line:ip-<form>:<value>».
Usage: python3 -I ips.py <allowed cidr>... < files"""
import ipaddress, re, sys

PRIVADAS = [ipaddress.ip_network(n) for n in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16")]
PERMITIDAS = [ipaddress.ip_network(n) for n in sys.argv[1:]]
DOC6 = ipaddress.ip_network("2001:db8::/32")
V6 = re.compile(r"(?<![0-9A-Za-z:.])((?:[0-9A-Fa-f]{0,4}:){2,7}[0-9A-Fa-f]{0,4})(?:%[0-9A-Za-z]+)?(?![0-9A-Za-z:])")
GUION = re.compile(r"(?<![0-9-])(\d{1,3})-(\d{1,3})-(\d{1,3})-(\d{1,3})(?![0-9-])")
HEX = re.compile(r"\b0[xX]([0-9A-Fa-f]{8})\b")
URL = re.compile(r"\b[a-zA-Z][a-zA-Z0-9+.-]*://(\d{8,10})(?![\d.])")


def privada4(n):
    try:
        ip = ipaddress.IPv4Address(n)
    except ValueError:
        return False
    return any(ip in r for r in PRIVADAS) and not any(ip in r for r in PERMITIDAS)


def de_casa6(texto):
    try:
        ip = ipaddress.IPv6Address(texto)
    except ValueError:
        return False
    if ip in DOC6 or ip.is_loopback or ip.is_unspecified or ip.is_multicast:
        return False
    b = ip.packed
    eui64 = b[11] == 0xFF and b[12] == 0xFE   # the interface ID carries a MAC
    if ip in ipaddress.ip_network("fc00::/7"):
        return any(b[1:6])   # a ULA with a (random) global ID names one network; fd00::1 names none
    return eui64             # link-local or global: only with a MAC inside (fe80::1 is generic)


for f in sys.stdin.read().splitlines():
    try:
        lineas = open(f, encoding="utf-8", errors="replace").read().splitlines()
    except OSError:
        continue
    for i, l in enumerate(lineas, 1):
        for m in V6.finditer(l):
            if m.group(1).count(":") >= 2 and de_casa6(m.group(1)):
                print(f"{f}:{i}:ip-v6:{m.group(1)}")
        for m in GUION.finditer(l):
            if all(int(x) <= 255 for x in m.groups()) and privada4(".".join(m.groups())):
                print(f"{f}:{i}:ip-guiones:{m.group(0)}")
        for m in HEX.finditer(l):
            if privada4(int(m.group(1), 16)):
                print(f"{f}:{i}:ip-hex:{m.group(0)}")
        for m in URL.finditer(l):
            if int(m.group(1)) < 2**32 and privada4(int(m.group(1))):
                print(f"{f}:{i}:ip-decimal:{m.group(1)}")
