"""Prueba de lectura-descubre.py con respuestas de mentira (direcciones de documentación): SSDP del módem y mDNS de la impresora."""
import importlib.util, os, struct, sys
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

# 0.2: los bloques se ponen por la API (PUT /conectores/{id}/bloque) después de probarlos (POST …/probar); a la salida, solo conteos
ver(ld.bloques("192.0.2.1", "http://192.0.2.1:5000/rootDesc.xml", ("192.0.2.50", 631, "ipp/print")) ==
    {"upnp": {"modem": "192.0.2.1", "upnp.descripcion": "http://192.0.2.1:5000/rootDesc.xml"},
     "ipp": {"impresora.ip": "192.0.2.50", "impresora.url": "http://192.0.2.50:631/ipp/print"}}, "los bloques de upnp e ipp con los campos del contrato")
ver(ld.bloques("192.0.2.1", None, None) == {}, "sin módem UPnP ni impresora: ningún bloque")
pedidos = []
def api(metodo, ruta, cuerpo):
    pedidos.append((metodo, ruta, cuerpo))
    if ruta.endswith("/probar"):
        return 200, {"ok": "upnp" in ruta, "duracionMs": 5, "leido": [{"fuente": "consumo", "conteo": None, "version": None}], "error": None if "upnp" in ruta else "no contesta 192.0.2.50"}
    return 200, {}
r = ld.poner(api, ld.bloques("192.0.2.1", "http://192.0.2.1:5000/rootDesc.xml", ("192.0.2.50", 631, "ipp/print")))
ver([(m, x) for m, x, _ in pedidos] == [("POST", "/conectores/upnp/probar"), ("PUT", "/conectores/upnp/bloque"), ("POST", "/conectores/ipp/probar"), ("PUT", "/conectores/ipp/bloque")],
    "prueba y luego pone cada bloque")
ver(all(c == {"campos": pedidos[0][2]["campos"]} or c == {"campos": pedidos[2][2]["campos"]} for _, _, c in pedidos) and all("secretos" not in c for _, _, c in pedidos), "sin secretos: solo campos")
ver(r == "upnp=1 ipp=1 probar-upnp=ok probar-ipp=falla" and "192.0.2" not in r, f"dice solo conteos y ok/falla, nunca direcciones ni el error ({r})")
# un aparato dormido (la impresora) puede no contestar la primera vez: se pregunta otra vez, hasta n
veces = []
ver(ld.reintentar(lambda: (veces.append(1), None if len(veces) < 3 else "x")[1], 5, 0) == "x" and len(veces) == 3, "reintenta hasta que contesta")
veces.clear()
ver(ld.reintentar(lambda: (veces.append(1), None)[1], 4, 0) is None and len(veces) == 4, "y se rinde tras n intentos")
print("lectura-descubre: " + ("todo verde" if not mal else f"{mal} rojos")); sys.exit(1 if mal else 0)
