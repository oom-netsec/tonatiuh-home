"""Runs ON the Pi of the pi-real-lectura cell (python3, standard library only): finds the modem (SSDP, its UPnP description) and
the printer (mDNS, _ipp._tcp) on the real LAN and sets their read blocks through Tonatiuh's local API (0.2: it tests them
first, then PUT /connectors/{id}/block). The addresses never leave the Pi: only counts and ok/fail go to the output
(«upnp=1 ipp=1 test-upnp=ok test-ipp=ok»). It only asks over multicast; it writes to no device; no secrets.
Usage: python3 -I read-discovery.py <user>   (the password, on standard input)"""
import http.client, json, socket, ssl, struct, sys, time

IGD = "urn:schemas-upnp-org:device:InternetGatewayDevice:1"


def gateway():
    """The default gateway (the modem), from /proc/net/route."""
    for l in open("/proc/net/route").read().splitlines()[1:]:
        c = l.split()
        if len(c) > 2 and c[1] == "00000000":
            return socket.inet_ntoa(struct.pack("<L", int(c[2], 16)))
    return None


def from_ssdp(m):
    """The Location header of an SSDP response, or None."""
    for l in m.decode("latin-1").split("\r\n"):
        k, _, v = l.partition(":")
        if k.strip().lower() == "location" and v.strip():
            return v.strip()
    return None


def dns_name(m, i):
    """(name, next index) of a DNS name with compression."""
    parts, end, jumps = [], None, 0
    while True:
        n = m[i]
        if n & 0xC0 == 0xC0:
            end = end or i + 2; i = ((n & 0x3F) << 8) | m[i + 1]; jumps += 1
            if jumps > 20:
                raise ValueError("loop")
            continue
        if n == 0:
            return ".".join(parts), (end or i + 1)
        parts.append(m[i + 1:i + 1 + n].decode("utf-8", "replace")); i += 1 + n


def from_mdns(m):
    """[(ip, port, path)] of the IPP printers in an mDNS response; whatever does not carry its address is left out."""
    try:
        _, _, qd, an, ns, ar = struct.unpack(">HHHHHH", m[:12]); i = 12
        for _ in range(qd):
            _, i = dns_name(m, i); i += 4
        srv, txt, a = {}, {}, {}
        for _ in range(an + ns + ar):
            n, i = dns_name(m, i)
            rtype, _, _, length = struct.unpack(">HHIH", m[i:i + 10]); i += 10; d = m[i:i + length]
            if rtype == 33:
                srv[n] = (struct.unpack(">H", d[4:6])[0], dns_name(m, i + 6)[0])
            elif rtype == 16:
                j = 0
                while j < len(d):
                    s = d[j + 1:j + 1 + d[j]].decode("utf-8", "replace"); j += 1 + d[j]
                    if s.startswith("rp="):
                        txt[n] = s[3:]
            elif rtype == 1 and length == 4:
                a[n] = socket.inet_ntoa(d)
            i += length
        return [(a[h], p, txt.get(n, "ipp/print")) for n, (p, h) in srv.items() if n.endswith("._ipp._tcp.local") and h in a]
    except (IndexError, struct.error, ValueError):
        return []


def ask(target, request, seconds=3):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_TTL, 2)
    s.settimeout(0.5); s.sendto(request, target); until, r = time.time() + seconds, []
    while time.time() < until:
        try:
            r.append(s.recvfrom(9000))
        except socket.timeout:
            pass
    s.close(); return r


def retry(f, attempts=5, pause=5):
    """f() until it gives something (a sleeping device may not answer the first time), at most «attempts» times."""
    for i in range(attempts):
        if (r := f()) is not None:
            return r
        if i < attempts - 1:
            time.sleep(pause)
    return None


def blocks(modem, description, printer):
    """The read blocks (fields of the connectors contract) of what was found; no secrets."""
    b = {}
    if description:
        b["upnp"] = {"modem": modem, "upnp.description": description}
    if printer:
        ip, port, rp = printer
        b["ipp"] = {"printer.ip": ip, "printer.url": f"http://{ip}:{port}/{rp.lstrip('/')}"}
    return b


def set_blocks(api, b):
    """Tests and sets each block with api(method, path, body) → (code, json). Returns only counts and ok/fail."""
    says = [f"upnp={int('upnp' in b)}", f"ipp={int('ipp' in b)}"]
    for id, fields in b.items():
        _, p = api("POST", f"/connectors/{id}/test", {"fields": fields})
        put, _ = api("PUT", f"/connectors/{id}/block", {"fields": fields})
        says.append(f"test-{id}={'ok' if p.get('ok') else 'fail'}")
        if put != 200:
            says.append(f"set-{id}={put}")   # only the code: the body may carry the fields
    return " ".join(says)


class Local(http.client.HTTPSConnection):
    """This same Pi's edge, with the name tonatiuh.local (SNI and Host) and its own certificate (not verified: it is local)."""
    def connect(self):
        s = socket.create_connection(("127.0.0.1", 443), 15)
        self.sock = self._context.wrap_socket(s, server_hostname="tonatiuh.local")


def local_api(user, password):
    ctx = ssl.create_default_context(); ctx.check_hostname = False; ctx.verify_mode = ssl.CERT_NONE
    cookies = []
    def api(method, path, body):
        c = Local("tonatiuh.local", 443, context=ctx, timeout=60)
        h = {"Content-Type": "application/json"} | ({"Cookie": "; ".join(cookies)} if cookies else {})
        c.request(method, "/api/v1" + path, json.dumps(body), h)
        r = c.getresponse(); d = r.read()
        cookies.extend(v.split(";")[0] for k, v in r.getheaders() if k.lower() == "set-cookie")
        return r.status, (json.loads(d) if d.strip() else {})
    if api("POST", "/session", {"user": user, "password": password})[0] != 200:
        raise SystemExit("could not log in")
    return api


if __name__ == "__main__":
    modem = gateway()
    m = f"M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: {IGD}\r\n\r\n".encode()
    # only the modem: any other device's description is no use (the connector ignores whatever is not the modem)
    desc = retry(lambda: next((d for b, (ip, _) in ask(("239.255.255.250", 1900), m) if ip == modem and (d := from_ssdp(b))), None))
    q = struct.pack(">HHHHHH", 0, 0, 1, 0, 0, 0) + b"".join(bytes([len(p)]) + p.encode() for p in "_ipp._tcp.local".split(".")) + b"\0" + struct.pack(">HH", 12, 0x8001)
    printer = retry(lambda: next((x for b, _ in ask(("224.0.0.251", 5353), q) for x in from_mdns(b)), None))
    print(set_blocks(local_api(sys.argv[1], sys.stdin.readline().strip()), blocks(modem, desc, printer)))
