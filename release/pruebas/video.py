"""Punta a punta, desde un cliente en la red de la Pi de ensayo: entrar por la puerta, dar de alta una cámara (falsa), poner su contraseña,
esperar a que el recolector la ponga en go2rtc, pedir permiso y RECIBIR video por la URL que da el núcleo. Solo biblioteca estándar.
Uso: video.py <https://ip:puerto> <ca> <archivo con la contraseña> <ip de la cámara> [--otra-vez]   (con --otra-vez la cámara ya existe)"""
import base64, http.client, json, os, pathlib, runpy, socket, ssl, struct, sys, time, urllib.parse

base, ca, clave, ip = sys.argv[1:5]
U = urllib.parse.urlsplit(base); CTX = ssl.create_default_context(cafile=ca)
CAM = {"usuario": "camara", "contrasena": "falsa-de-ensayo"}


def bien(x): print(f"  ✓ {x}", flush=True)


def mal(x): print(f"  ✗ {x}", flush=True); sys.exit(1)


def pedir(metodo, ruta, cuerpo=None, cookie=None):
    c = http.client.HTTPSConnection(U.hostname, U.port, context=CTX, timeout=15)
    h = {"Origin": base, "Sec-Fetch-Site": "same-origin"} | ({"Content-Type": "application/json"} if cuerpo is not None else {}) | ({"Cookie": f"__Host-tonatiuh={cookie}"} if cookie else {})
    c.request(metodo, ruta, json.dumps(cuerpo) if cuerpo is not None else None, h); r = c.getresponse(); d = r.read()
    try:
        return r.status, json.loads(d or b"null"), r.headers
    except ValueError:
        return r.status, d, r.headers


class Zocalo:
    """WebSocket mínimo."""
    def __init__(self, ruta, cookie=None, origen=base):
        s = CTX.wrap_socket(socket.create_connection((U.hostname, U.port or 443), 10), server_hostname=U.hostname); s.settimeout(20)
        s.sendall("\r\n".join([f"GET {ruta} HTTP/1.1", f"Host: {U.netloc}", "Connection: Upgrade", "Upgrade: websocket", "Sec-WebSocket-Version: 13", f"Origin: {origen}",
                               "Sec-WebSocket-Key: " + base64.b64encode(os.urandom(16)).decode()] + ([f"Cookie: __Host-tonatiuh={cookie}"] if cookie else []) + ["", ""]).encode())
        self.f = s.makefile("rb"); self.s = s; self.codigo = int(self.f.readline().split()[1])
        while self.f.readline().strip():
            pass

    def mandar(self, texto):
        d, m = texto.encode(), os.urandom(4)
        self.s.sendall(b"\x81" + (bytes([0x80 | len(d)]) if len(d) < 126 else b"\xfe" + struct.pack(">H", len(d))) + m + bytes(b ^ m[i % 4] for i, b in enumerate(d)))

    def leer(self):
        a, b = self.f.read(2); n = b & 127
        n = struct.unpack(">H", self.f.read(2))[0] if n == 126 else struct.unpack(">Q", self.f.read(8))[0] if n == 127 else n
        return a & 15, self.f.read(n)


class SinVideo(Exception):
    pass


def recibir(ruta, cookie):
    z = Zocalo(ruta, cookie)
    if z.codigo != 101:
        raise SinVideo(f"contestó {z.codigo}")
    z.mandar(json.dumps({"type": "mse", "value": "avc1.640029,avc1.64002A,avc1.640033,hvc1.1.6.L153.B0,mp4a.40.2"}))
    codec, n, total, primero, fin = None, 0, 0, b"", time.time() + 25
    while n < 20 and time.time() < fin:
        op, d = z.leer()
        if op == 1:
            m = json.loads(d)
            if m["type"] == "error":
                raise SinVideo(f"go2rtc: {m['value']}")
            codec = m["value"]
        elif op == 2:
            primero = primero or d; n += 1; total += len(d)
        elif op == 8:
            break
    if n < 20 or total < 10000 or b"ftyp" not in primero[:16] or "avc1" not in (codec or ""):
        raise SinVideo(f"no llegó video: {n} pedazos, {total} bytes, {codec}")
    return f"{codec}, {n} pedazos, {total // 1000} kB"


galleta, olvidar = (lambda g: (g["galleta"], g["olvidar"]))(runpy.run_path(str(pathlib.Path(__file__).with_name("galleta.py"))))   # una sesión por cuenta: el tope de entradas (1.16)


def entrar():
    st, r, h = pedir("POST", "/api/v1/sesion", {"usuario": "jefe", "contrasena": open(clave).read().strip()})
    if st != 200:
        mal(f"entrar: {st} {r}")
    return h["Set-Cookie"].split("=", 1)[1].split(";")[0]


C = galleta("jefe", entrar, lambda c: pedir("GET", "/api/v1/sesion", None, c)[0] == 200)
if "--otra-vez" not in sys.argv:
    bien("entrar por la puerta con el administrador creado en la Pi")
    st, r, _ = pedir("POST", "/api/v1/equipos", {"nombre": "Cámara de ensayo", "tipo": "camara", "flujos": [{"tipo": "tapo", "canal": None, "secreto": "falta"}],
                                                 "interfaces": [{"mac": "00:00:5e:00:53:71", "modoIp": "fija", "ipEsperada": ip}]}, C)
    if st != 201 and st != 200:
        mal(f"alta: {st} {r}")
    eq = r["id"]; bien("alta de la cámara")
    st, r, _ = pedir("PUT", f"/api/v1/equipos/{eq}/secreto", CAM, C)
    if st != 204:
        mal(f"poner la contraseña: {st} {r}")
    st, r, _ = pedir("GET", f"/api/v1/equipos/{eq}", None, C)
    if CAM["contrasena"] in json.dumps(r):
        mal("la contraseña se puede leer de vuelta")
    bien("su contraseña se guarda y no se vuelve a leer")
fin, cam, f, st = time.time() + 290, None, None, 0
while time.time() < fin:
    _, l, _ = pedir("GET", "/api/v1/camaras", None, C)
    cam = next((x for x in l if x["nombre"] == "Cámara de ensayo"), None) if isinstance(l, list) else None
    if cam:
        st, f, _ = pedir("GET", f"/api/v1/camaras/{urllib.parse.quote(cam['id'])}/flujo", None, C)
        if st == 200 and cam["estado"] == "ok":
            break
    time.sleep(5)
else:
    mal(f"la cámara no quedó lista: {cam} {st} {f}")
bien(f"el recolector la puso en go2rtc ({cam['estado']}, {290 - int(fin - time.time())} s)")
for k in ("mse", "webrtc"):
    q = urllib.parse.parse_qs(urllib.parse.urlsplit(f[k]).query)
    if not f[k].startswith("/video/") or not q.get("clave") or not q.get("src"):
        mal(f"URL de {k}: {f[k]}")
bien("permiso: URL relativas con su clave")
t0 = time.time()
while "--otra-vez" in sys.argv:     # tras reiniciar go2rtc, hasta que el recolector pase otra vez
    try:
        _, f, _ = pedir("GET", f"/api/v1/camaras/{urllib.parse.quote(cam['id'])}/flujo", None, C); recibir(f["mse"], C); bien(f"el video volvió a los {time.time() - t0:.0f} s"); break
    except (SinVideo, TypeError, KeyError) as e:
        if time.time() - t0 > 200:
            mal(str(e))
        time.sleep(5)
try:
    bien("VIDEO RECIBIDO por mse: " + recibir(f["mse"], C)); bien("VIDEO RECIBIDO por ws: " + recibir(f["webrtc"], C))
except SinVideo as e:
    mal(str(e))
if "--otra-vez" in sys.argv:
    sys.exit()
sin = f["mse"].split("&clave")[0].split("?clave")[0]; q = urllib.parse.parse_qs(urllib.parse.urlsplit(f["mse"]).query)
alterada = q["clave"][0][:-2] + ("AA" if q["clave"][0][-2:] != "AA" else "BB")
casos = {"sin sesión": (f["mse"], None, 401), "con otra cookie": (f["mse"], "x" * 43, 401), "con la clave alterada": ("/video/mse?" + urllib.parse.urlencode({"src": q["src"][0], "clave": alterada}), C, 403),
         "sin clave": ("/video/mse?src=" + q["src"][0], C, 403), "con la clave de otra cámara": ("/video/mse?" + urllib.parse.urlencode({"src": "otra", "clave": q["clave"][0]}), C, 403),
         "pidiendo otra cosa a go2rtc": ("/video/api/streams?" + urllib.parse.urlencode({"src": q["src"][0], "clave": q["clave"][0]}), C, 404)}
for n, (ruta, c, esperado) in casos.items():
    z = Zocalo(ruta, c)
    if z.codigo != esperado:
        mal(f"{n}: {z.codigo}, se esperaba {esperado}")
    bien(f"{n}: {esperado}")
if Zocalo(f["mse"], C, "https://malo.example").codigo == 101:
    mal("otro sitio abrió el video")
bien("desde otro sitio: se rechaza")
pedir("DELETE", "/api/v1/sesion", None, C); olvidar("jefe")
if Zocalo(f["mse"], C).codigo != 401:
    mal("tras salir, la clave sigue sirviendo")
bien("tras salir, la clave ya no sirve")
