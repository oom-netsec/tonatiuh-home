"""Prueba de lectura-descubre.py con respuestas de mentira (direcciones de documentación): SSDP del módem y mDNS de la impresora."""
import importlib.util, json, os, struct, sys, tempfile
spec = importlib.util.spec_from_file_location("ld", os.path.join(os.path.dirname(os.path.abspath(__file__)), "lectura-descubre.py"))
ld = importlib.util.module_from_spec(spec); spec.loader.exec_module(ld)
mal = 0
def ver(cond, texto):
    global mal
    print(("  ✓ " if cond else "  ✗ ") + texto); mal += 0 if cond else 1

ssdp = b"HTTP/1.1 200 OK\r\nCACHE-CONTROL: max-age=120\r\nST: urn:schemas-upnp-org:device:InternetGatewayDevice:1\r\nLocation: http://192.0.2.1:5000/rootDesc.xml\r\n\r\n"
ver(ld.de_ssdp(ssdp) == "http://192.0.2.1:5000/rootDesc.xml", "SSDP: la descripción del módem (cabecera sin importar mayúsculas)")
ver(ld.de_ssdp(b"HTTP/1.1 200 OK\r\nST: upnp:rootdevice\r\n\r\n") is None, "SSDP sin Location: nada")

def nombre(n):
    return b"".join(bytes([len(p)]) + p.encode() for p in n.split(".")) + b"\0"
def rr(n, tipo, datos):
    return nombre(n) + struct.pack(">HHIH", tipo, 0x8001, 120, len(datos)) + datos
srv = struct.pack(">HHH", 0, 0, 631) + nombre("impresora.local")
txt = bytes([7]) + b"rp=ipp/" + bytes([5]) + b"ty=xx"
resp = struct.pack(">HHHHHH", 0, 0x8400, 0, 1, 0, 3) + rr("_ipp._tcp.local", 12, nombre("Mi impresora._ipp._tcp.local")) + \
    rr("Mi impresora._ipp._tcp.local", 33, srv) + rr("Mi impresora._ipp._tcp.local", 16, txt) + rr("impresora.local", 1, bytes([192, 0, 2, 50]))
ver(ld.de_mdns(resp) == [("192.0.2.50", 631, "ipp/")], f"mDNS: IP, puerto y ruta de la impresora ({ld.de_mdns(resp)})")
# con compresión de nombres (puntero 0xC0 al nombre de la instancia)
inst = 12 + len(nombre("_ipp._tcp.local")) + 10
comp = struct.pack(">HHHHHH", 0, 0x8400, 0, 1, 0, 2) + rr("_ipp._tcp.local", 12, nombre("Otra._ipp._tcp.local")) + \
    b"\xc0" + bytes([inst]) + struct.pack(">HHIH", 33, 1, 120, 6 + len(nombre("otra.local"))) + struct.pack(">HHH", 0, 0, 631) + nombre("otra.local")
ver(ld.de_mdns(comp) == [], "mDNS sin la dirección de la impresora: nada (no se inventa)")
ver(ld.de_mdns(b"\0\0") == [], "mDNS roto: nada, sin tronar")

with tempfile.TemporaryDirectory() as d:
    p = os.path.join(d, "recolector.json"); json.dump({"socket": "/s"}, open(p, "w"))
    n = ld.escribir(p, "192.0.2.1", "http://192.0.2.1:5000/rootDesc.xml", ("192.0.2.50", 631, "ipp/print"))
    c = json.load(open(p))
    ver(c == {"socket": "/s", "modem": "192.0.2.1", "upnp": {"descripcion": "http://192.0.2.1:5000/rootDesc.xml"},
              "impresora": {"ip": "192.0.2.50", "url": "http://192.0.2.50:631/ipp/print"}} and n == "upnp=1 ipp=1", f"escribe los bloques y dice solo conteos ({n})")
    json.dump({"socket": "/s"}, open(p, "w"))
    ver(ld.escribir(p, "192.0.2.1", None, None) == "upnp=0 ipp=0" and json.load(open(p)) == {"socket": "/s", "modem": "192.0.2.1"}, "sin módem UPnP ni impresora: solo el módem")
print("lectura-descubre: " + ("todo verde" if not mal else f"{mal} rojos")); sys.exit(1 if mal else 0)
