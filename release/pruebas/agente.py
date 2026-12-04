"""El agente de un equipo por la API (contrato 1.14), desde un cliente en la red de la Pi de ensayo.
Uso: agente.py <https://…> <ca> <clave del jefe> <pin> equipo|alta|ver|baja [<equipo>]
  equipo  imprime el id de la primera computadora o servidor del inventario
  alta    imprime el AgenteNuevo (la contraseña, la única vez); ver: el Agente; baja: nada. Sale 1 si no es 200/201/202 (revocar desde la revisión de 1.14)/204"""
import http.client, json, pathlib, runpy, ssl, sys, urllib.parse

base, ca, clave, pin, modo = sys.argv[1:6]
U = urllib.parse.urlsplit(base); CTX = ssl.create_default_context(cafile=ca)


def pedir(m, ruta, cookie=None, mas=None, cuerpo=None):
    c = http.client.HTTPSConnection(U.hostname, U.port, context=CTX, timeout=30)
    c.request(m, "/api/v1" + ruta, json.dumps(cuerpo) if cuerpo is not None else None, {"Origin": base, "Sec-Fetch-Site": "same-origin", "Content-Type": "application/json"}
              | ({"Cookie": f"__Host-tonatiuh={cookie}"} if cookie else {}) | (mas or {}))
    r = c.getresponse(); return r.status, r.read(), r.headers


galleta, olvidar = (lambda g: (g["galleta"], g["olvidar"]))(runpy.run_path(str(pathlib.Path(__file__).with_name("galleta.py"))))   # una sesión por cuenta: el tope de entradas (1.16)


def entrar():
    st, _, h = pedir("POST", "/sesion", cuerpo={"usuario": "jefe", "contrasena": open(clave).read().strip()})
    if st != 200:
        sys.exit(f"no entró el jefe: {st}")
    return h["Set-Cookie"].split("=", 1)[1].split(";")[0]


yo = galleta("jefe", entrar, lambda c: pedir("GET", "/sesion", c)[0] == 200); P = {"X-Pin": open(pin).read().strip()}
if modo == "equipo":
    st, d, _ = pedir("GET", "/equipos?limite=200", yo)
    pc = [e for e in json.loads(d)["datos"] if e.get("tipo") in ("computadora", "servidor")]
    if st != 200 or not pc:
        sys.exit(f"no hay computadora en el inventario: {st}")
    print(pc[0]["id"]); sys.exit()
ruta = f"/equipos/{urllib.parse.quote(sys.argv[6], safe='')}/agente"
st, d, _ = {"alta": lambda: pedir("POST", ruta, yo, P), "ver": lambda: pedir("GET", ruta, yo), "baja": lambda: pedir("DELETE", ruta, yo, P)}[modo]()
print(d.decode()); sys.exit(0 if st in (200, 201, 202, 204) else 1)
