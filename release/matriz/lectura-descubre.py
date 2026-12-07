"""Corre EN la Pi de la celda pi-real-lectura (python3, solo biblioteca estándar): busca el módem (SSDP, su descripción UPnP) y
la impresora (mDNS, _ipp._tcp) de la LAN real y escribe sus bloques en el recolector.json que se le da. Las direcciones no salen
de la Pi: a la salida van solo conteos («upnp=1 ipp=1»). Solo pregunta por multidifusión; no escribe en ningún equipo.
Uso: python3 -I lectura-descubre.py <recolector.json>"""
import json, os, socket, struct, sys, time

IGD = "urn:schemas-upnp-org:device:InternetGatewayDevice:1"


def puerta():
    """La puerta de enlace (el módem), de /proc/net/route."""
    for l in open("/proc/net/route").read().splitlines()[1:]:
        c = l.split()
        if len(c) > 2 and c[1] == "00000000":
            return socket.inet_ntoa(struct.pack("<L", int(c[2], 16)))
    return None


def de_ssdp(m):
    """La cabecera Location de una respuesta SSDP, o None."""
    for l in m.decode("latin-1").split("\r\n"):
        k, _, v = l.partition(":")
        if k.strip().lower() == "location" and v.strip():
            return v.strip()
    return None


def nombre(m, i):
    """(nombre, siguiente índice) de un nombre DNS con compresión."""
    partes, fin, saltos = [], None, 0
    while True:
        n = m[i]
        if n & 0xC0 == 0xC0:
            fin = fin or i + 2; i = ((n & 0x3F) << 8) | m[i + 1]; saltos += 1
            if saltos > 20:
                raise ValueError("bucle")
            continue
        if n == 0:
            return ".".join(partes), (fin or i + 1)
        partes.append(m[i + 1:i + 1 + n].decode("utf-8", "replace")); i += 1 + n


def de_mdns(m):
    """[(ip, puerto, ruta)] de las impresoras IPP de una respuesta mDNS; lo que no trae su dirección se deja."""
    try:
        _, _, qd, an, ns, ar = struct.unpack(">HHHHHH", m[:12]); i = 12
        for _ in range(qd):
            _, i = nombre(m, i); i += 4
        srv, txt, a = {}, {}, {}
        for _ in range(an + ns + ar):
            n, i = nombre(m, i)
            tipo, _, _, largo = struct.unpack(">HHIH", m[i:i + 10]); i += 10; d = m[i:i + largo]
            if tipo == 33:
                srv[n] = (struct.unpack(">H", d[4:6])[0], nombre(m, i + 6)[0])
            elif tipo == 16:
                j = 0
                while j < len(d):
                    s = d[j + 1:j + 1 + d[j]].decode("utf-8", "replace"); j += 1 + d[j]
                    if s.startswith("rp="):
                        txt[n] = s[3:]
            elif tipo == 1 and largo == 4:
                a[n] = socket.inet_ntoa(d)
            i += largo
        return [(a[h], p, txt.get(n, "ipp/print")) for n, (p, h) in srv.items() if n.endswith("._ipp._tcp.local") and h in a]
    except (IndexError, struct.error, ValueError):
        return []


def preguntar(destino, pedido, segundos=3):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM); s.setsockopt(socket.IPPROTO_IP, socket.IP_MULTICAST_TTL, 2)
    s.settimeout(0.5); s.sendto(pedido, destino); hasta, r = time.time() + segundos, []
    while time.time() < hasta:
        try:
            r.append(s.recvfrom(9000))
        except socket.timeout:
            pass
    s.close(); return r


def escribir(ruta, modem, descripcion, impresora):
    c = json.load(open(ruta))
    if modem:
        c["modem"] = modem
    if descripcion:
        c["upnp"] = {"descripcion": descripcion}
    if impresora:
        ip, puerto, rp = impresora
        c["impresora"] = {"ip": ip, "url": f"http://{ip}:{puerto}/{rp.lstrip('/')}"}
    t = ruta + ".nuevo"; json.dump(c, open(t, "w"), indent=2); os.chmod(t, os.stat(ruta).st_mode & 0o777); os.replace(t, ruta)
    return f"upnp={int(bool(descripcion))} ipp={int(bool(impresora))}"


if __name__ == "__main__":
    modem = puerta()
    m = f"M-SEARCH * HTTP/1.1\r\nHOST: 239.255.255.250:1900\r\nMAN: \"ssdp:discover\"\r\nMX: 2\r\nST: {IGD}\r\n\r\n".encode()
    # solo el módem: la descripción de cualquier otro aparato no sirve (el conector ignora lo ajeno al módem)
    desc = next((d for b, (ip, _) in preguntar(("239.255.255.250", 1900), m) if ip == modem and (d := de_ssdp(b))), None)
    q = struct.pack(">HHHHHH", 0, 0, 1, 0, 0, 0) + b"".join(bytes([len(p)]) + p.encode() for p in "_ipp._tcp.local".split(".")) + b"\0" + struct.pack(">HH", 12, 0x8001)
    imp = next((x for b, _ in preguntar(("224.0.0.251", 5353), q) for x in de_mdns(b)), None)
    print(escribir(sys.argv[1], modem, desc, imp))
