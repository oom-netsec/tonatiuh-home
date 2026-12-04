"""El rol lector contra TODO el contrato. Uso: lector.py <https://…> <ca> <clave de jefe> <pin> <operaciones.json> <usuario lector>
Crea al lector como lo hace la interfaz (con PIN), entra con él y comprueba cada operación: lo que el contrato le abre no da 401/403; lo que le cierra da 403."""
import http.client, json, pathlib, runpy, secrets, ssl, sys, urllib.parse

base, ca, clave, pin, ops, usuario = sys.argv[1:7]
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
    st, _, h = pedir("POST", "/sesion", {"usuario": "jefe", "contrasena": open(clave).read().strip()}); exige("entra el administrador", st == 200, st)
    return h["Set-Cookie"].split("=", 1)[1].split(";")[0]


jefe = galleta("jefe", entrar, lambda c: pedir("GET", "/sesion", None, c)[0] == 200)
if usuario == "--alta-tapo":   # para camaras_de_hoy.py: una Tapo a la que le falta la contraseña
    st, d, _ = pedir("POST", "/equipos", {"nombre": "Tapo nueva", "tipo": "camara", "flujos": [{"tipo": "tapo", "canal": None, "secreto": "falta"}], "interfaces": [{"mac": "00:00:5e:00:53:72", "modoIp": "fija", "ipEsperada": "203.0.113.72"}]}, jefe)
    exige("alta de una Tapo", st in (200, 201), f"{st} {d[:300]}"); sys.exit()
pin = open(pin).read().strip(); suya = secrets.token_urlsafe(18)
u = {"usuario": usuario, "nombre": "Lector de ensayo", "rol": "lector", "contrasena": suya, "activo": True}
st, _, _ = pedir("POST", "/ajustes/usuarios", u, jefe); exige("crear al lector sin PIN se rechaza", st in (400, 401, 403, 428), st)
st, d, _ = pedir("POST", "/ajustes/usuarios", u, jefe, {"X-Pin": pin}); exige(f"el administrador crea a {usuario}", st in (200, 201), f"{st} {d[:200]}")
st, _, h = pedir("POST", "/sesion", {"usuario": usuario, "contrasena": suya}); exige(f"{usuario} entra", st == 200, st)
yo = h["Set-Cookie"].split("=", 1)[1].split(";")[0]
st, d, _ = pedir("GET", "/equipos?limite=200", None, yo); equipo = json.loads(d)["datos"][0]["id"]; falso = "01900000-0000-7000-8000-000000000000"
VALOR = {"equipo": equipo, "camara": equipo, "mac": "00:00:5e:00:53:69", "piso": "1", "diagrama": "red", "puerto": "Gi0~1", "clave": "x"}
abiertas, cerradas, raras = 0, [], []
for op in json.load(open(ops)):
    m, ruta, roles = op["m"], op["ruta"], op["roles"]
    if "publico" in roles or (m, ruta) in (("DELETE", "/sesion"), ("GET", "/eventos")):   # salir: al final; eventos: no termina
        continue
    r = "/".join(VALOR.get(x[1:-1], falso) if x.startswith("{") else x for x in ruta.split("/"))
    st, d, _ = pedir(m, r, None if m in ("GET", "DELETE") else {}, yo, {"X-Pin": pin})   # aun con el PIN bueno
    if "lector" in roles:
        abiertas += 1
        if st in (401, 403, 0) or (st >= 500 and st != 503 and not (st == 502 and b'"equipo_no_responde"' in d)):     # sin datos, o el switch (que aquí no existe) no contesta
            raras.append(f"abierta y dio {st}: {m} {r} {d[:120]}")
    else:
        if m == "GET":
            cerradas.append(ruta)
        if st != 403:
            raras.append(f"cerrada y dio {st}: {m} {r} {d[:120]}")
exige(f"lector: {abiertas} operaciones abiertas contestan", not [x for x in raras if x.startswith("abierta")], raras)
exige("lector: todo lo cerrado da 403, aun con el PIN", not raras, raras)
NUEVAS = {"/camaras/descubiertas", "/ajustes/exportar"}   # de admin desde 1.13 y 1.15: cerrada si el contrato de esta versión ya la trae
rutas = {op["ruta"] for op in json.load(open(ops))}
exige("vistas cerradas al lector: exactamente las del contrato (simular programados es de admin; pared/panel, de la pared; descubiertas y exportar, de admin)", sorted(cerradas) == sorted(sorted(NUEVAS & rutas) + ["/operacion/bitacora/exportar", "/respaldos/{equipo}/{respaldo}/archivo", "/ajustes/usuarios", "/ajustes/sesiones", "/ajustes/paredes", "/pared/panel", "/programadas/simular"]), cerradas)
st, _, _ = pedir("DELETE", "/sesion", None, yo); exige("el lector sale", st in (200, 204), st)
st, _, _ = pedir("GET", "/casa", None, yo); exige("y su sesión ya no sirve", st == 401, st)
# tope de entradas buenas (1.16), al final: tras la 21, esa IP recibe 429 un rato (desde 1.18 también con una galleta muerta): 20 por cuenta cada 15 minutos; la 21 da 429 aunque la contraseña sea buena. Con su propia cuenta, que nadie más usa
for n in range(2, 22):   # la 1 fue la de arriba
    st, _, h = pedir("POST", "/sesion", {"usuario": usuario, "contrasena": suya})
    if n <= 20:
        if st != 200:
            exige(f"entrada buena {n} de 20", False, st)
        pedir("DELETE", "/sesion", None, h["Set-Cookie"].split("=", 1)[1].split(";")[0])
exige("la entrada 21 en 15 minutos da 429, aunque la contraseña sea buena", st == 429, st)
