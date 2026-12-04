"""La impresora 3D por la API, desde un cliente en la red de la Pi de ensayo. Uso: bambu.py <https://…> <ca> <clave> encendida|apagada|galleta|ver <ruta>|post <ruta> <json> <archivo del PIN>
(post imprime el código y el cuerpo, sea cual sea)"""
import http.client, json, pathlib, runpy, ssl, sys, time, urllib.parse

base, ca, clave, modo = sys.argv[1:5]
U = urllib.parse.urlsplit(base); CTX = ssl.create_default_context(cafile=ca)


def pedir(m, ruta, cuerpo=None, cookie=None, mas=None):
    c = http.client.HTTPSConnection(U.hostname, U.port, context=CTX, timeout=30)
    c.request(m, "/api/v1" + ruta, json.dumps(cuerpo) if cuerpo is not None else None, {"Origin": base, "Sec-Fetch-Site": "same-origin", "Content-Type": "application/json"} | ({"Cookie": f"__Host-tonatiuh={cookie}"} if cookie else {}) | (mas or {}))
    r = c.getresponse(); d = r.read()
    return r.status, d, r.headers


def exige(n, bien, que=""):
    print(f"  {'✓' if bien else '✗'} {n} {que if not bien else ''}", flush=True)
    if not bien:
        sys.exit(1)


galleta, olvidar = (lambda g: (g["galleta"], g["olvidar"]))(runpy.run_path(str(pathlib.Path(__file__).with_name("galleta.py"))))   # una sesión por cuenta: el tope de entradas (1.16)


def entrar():
    st, d, h = pedir("POST", "/sesion", {"usuario": "jefe", "contrasena": open(clave).read().strip()})
    if st != 200:
        sys.exit(f"entrar: {st}")
    return h["Set-Cookie"].split("=", 1)[1].split(";")[0]


C = galleta("jefe", entrar, lambda c: pedir("GET", "/sesion", None, c)[0] == 200)
if modo == "galleta":
    print(C); sys.exit()
if modo == "post":    # un POST con PIN: el código y el cuerpo
    st, d, _ = pedir("POST", sys.argv[5], json.loads(sys.argv[6]), C, {"X-Pin": open(sys.argv[7]).read().strip()}); print(st, d.decode()); sys.exit()
if modo == "ver":     # cualquier GET, tal cual
    st, d, _ = pedir("GET", sys.argv[5], None, C); print(d.decode()); sys.exit(st != 200)
if modo == "apagada":
    for m, r, b in (("GET", "/equipos/bambu", None), ("GET", "/equipos/bambu/portada", None), ("PUT", "/equipos/bambu/luz", {"encendida": True})):
        st, d, _ = pedir(m, r, b, C); exige(f"Bambu ausente: {m} {r} → 503", st == 503, f"{st} {d[:200]}")
    sys.exit()
fin = time.time() + 150
while time.time() < fin:
    st, d, _ = pedir("GET", "/equipos/bambu", None, C)
    if st == 200 and json.loads(d).get("enLinea"):
        break
    time.sleep(3)
e = json.loads(d) if st == 200 else {}
exige("Bambu: estado, avance, tarea, AMS y luz por la nube de mentira", (e.get("estado"), e.get("avance"), e.get("tarea"), e.get("luz"), len(e.get("ams", []))) == ("imprimiendo", 42, "pieza", True, 1), f"{st} {d[:300]}")
st, d, h = pedir("GET", "/equipos/bambu/portada", None, C); exige("portada PNG", st == 200 and d[:8] == b"\x89PNG\r\n\x1a\n", f"{st} {d[:200]}")
st, d, _ = pedir("PUT", "/equipos/bambu/luz", {"encendida": False}, C); exige("luz por el ejecutor, confirmada", st == 204, f"{st} {d[:200]}")
for _ in range(20):
    st, d, _ = pedir("GET", "/equipos/bambu", None, C)
    if json.loads(d).get("luz") is False:
        break
    time.sleep(1)
exige("y se ve apagada", json.loads(d).get("luz") is False, str(d[:200]))
