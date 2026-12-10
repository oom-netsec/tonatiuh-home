"""Test of read-discovery.py with fake responses (documentation addresses): the modem's SSDP and the printer's mDNS."""
import importlib.util, os, struct, sys
spec = importlib.util.spec_from_file_location("rd", os.path.join(os.path.dirname(os.path.abspath(__file__)), "read-discovery.py"))
rd = importlib.util.module_from_spec(spec); spec.loader.exec_module(rd)
failed = 0
def check(cond, text):
    global failed
    print(("  ✓ " if cond else "  ✗ ") + text); failed += 0 if cond else 1

ssdp = b"HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=120\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\nLocation: http://192.0.2.1:5000/rootDesc.xml\r\n\r\n"
check(rd.from_ssdp(ssdp) == "http://192.0.2.1:5000/rootDesc.xml", "SSDP: the modem's description (header in any case)")
check(rd.from_ssdp(b"HTTP/1.1 200 OK\r\nST: upnp:rootdevice\r\n\r\n") is None, "SSDP without Location: nothing")

def name(n):
    return b"".join(bytes([len(p)]) + p.encode() for p in n.split(".")) + b"\0"
def rr(n, rtype, data):
    return name(n) + struct.pack(">HHIH", rtype, 0x8001, 120, len(data)) + data
srv = struct.pack(">HHH", 0, 0, 631) + name("printer.local")
txt = bytes([7]) + b"rp=ipp/" + bytes([5]) + b"ty=xx"
resp = struct.pack(">HHHHHH", 0, 0x8400, 0, 1, 0, 3) + rr("_ipp._tcp.local", 12, name("My printer._ipp._tcp.local")) + \
    rr("My printer._ipp._tcp.local", 33, srv) + rr("My printer._ipp._tcp.local", 16, txt) + rr("printer.local", 1, bytes([192, 0, 2, 50]))
check(rd.from_mdns(resp) == [("192.0.2.50", 631, "ipp/")], f"mDNS: the printer's IP, port and path ({rd.from_mdns(resp)})")
# with name compression (a 0xC0 pointer to the instance name)
inst = 12 + len(name("_ipp._tcp.local")) + 10
comp = struct.pack(">HHHHHH", 0, 0x8400, 0, 1, 0, 2) + rr("_ipp._tcp.local", 12, name("Other._ipp._tcp.local")) + \
    b"\xc0" + bytes([inst]) + struct.pack(">HHIH", 33, 1, 120, 6 + len(name("other.local"))) + struct.pack(">HHH", 0, 0, 631) + name("other.local")
check(rd.from_mdns(comp) == [], "mDNS without the printer's address: nothing (nothing made up)")
check(rd.from_mdns(b"\0\0") == [], "broken mDNS: nothing, without crashing")

# 0.2: the blocks are set through the API (PUT /connectors/{id}/block) after testing them (POST …/test); the output carries only counts
check(rd.blocks("192.0.2.1", "http://192.0.2.1:5000/rootDesc.xml", ("192.0.2.50", 631, "ipp/print")) ==
    {"upnp": {"modem": "192.0.2.1", "upnp.description": "http://192.0.2.1:5000/rootDesc.xml"},
     "ipp": {"printer.ip": "192.0.2.50", "printer.url": "http://192.0.2.50:631/ipp/print"}}, "the upnp and ipp blocks with the contract's fields")
check(rd.blocks("192.0.2.1", None, None) == {}, "no UPnP modem and no printer: no block")
requests = []
def api(method, path, body):
    requests.append((method, path, body))
    if path.endswith("/test"):
        return 200, {"ok": "upnp" in path, "durationMs": 5, "read": [{"source": "usage", "count": None, "version": None}], "error": None if "upnp" in path else "192.0.2.50 does not answer"}
    return 200, {}
r = rd.set_blocks(api, rd.blocks("192.0.2.1", "http://192.0.2.1:5000/rootDesc.xml", ("192.0.2.50", 631, "ipp/print")))
check([(m, x) for m, x, _ in requests] == [("POST", "/connectors/upnp/test"), ("PUT", "/connectors/upnp/block"), ("POST", "/connectors/ipp/test"), ("PUT", "/connectors/ipp/block")],
    "tests and then sets each block")
check(all(c == {"fields": requests[0][2]["fields"]} or c == {"fields": requests[2][2]["fields"]} for _, _, c in requests) and all("secrets" not in c for _, _, c in requests), "no secrets: only fields")
check(r == "upnp=1 ipp=1 test-upnp=ok test-ipp=fail" and "192.0.2" not in r, f"says only counts and ok/fail, never addresses or the error ({r})")
# a sleeping device (the printer) may not answer the first time: it is asked again, up to n times
calls = []
check(rd.retry(lambda: (calls.append(1), None if len(calls) < 3 else "x")[1], 5, 0) == "x" and len(calls) == 3, "retries until it answers")
calls.clear()
check(rd.retry(lambda: (calls.append(1), None)[1], 4, 0) is None and len(calls) == 4, "and gives up after n attempts")
print("read-discovery: " + ("all green" if not failed else f"{failed} failed")); sys.exit(1 if failed else 0)
