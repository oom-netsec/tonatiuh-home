"""El grupo automático «Dispositivos comunes» del diagrama principal (contrato 1.20), desde un cliente de la Pi de ensayo.
Uso: comunes.py <https://…> <ca> <clave de jefe>. Comprueba:
- que trae los equipos personales (o sin clasificar) sin nodo, y que uno nuevo dado de alta entra ahí sin nodo;
- que, al guardar un nodo de uno de ellos en otro grupo, sale del automático;
- que un nodo con el automático como grupo no se guarda; uno NO personal ahí da 400 solo_comunes y no se guarda nada;
- que leer no escribe (la revisión no sube) y que un equipo quitado del diagrama sigue sin nodo (nada lo acomoda solo).
Deja el diagrama con ese nodo nuevo y el inventario con «Teléfono de ensayo» (00:00:5e:00:53:74)."""
import http.client, json, pathlib, runpy, ssl, sys, time, urllib.parse, uuid

base, ca, clave = sys.argv[1:4]
U = urllib.parse.urlsplit(base); CTX = ssl.create_default_context(cafile=ca)
AUTO, PERSONALES = "00000000-0000-4000-8000-00000000c0e5", {"telefono", "tableta", "computadora", "laptop", "otro"}
galleta = runpy.run_path(str(pathlib.Path(__file__).with_name("galleta.py")))["galleta"]


def pedir(m, ruta, cuerpo=None, cookie=None):
    c = http.client.HTTPSConnection(U.hostname, U.port, context=CTX, timeout=30)
    c.request(m, "/api/v1" + ruta, json.dumps(cuerpo) if cuerpo is not None else None, {"Origin": base, "Sec-Fetch-Site": "same-origin", "Content-Type": "application/json"} | ({"Cookie": f"__Host-tonatiuh={cookie}"} if cookie else {}))
    r = c.getresponse(); d = r.read()
    return r.status, (json.loads(d) if d else None), r.headers


def exige(n, bien, que=""):
    print(f"  {'✓' if bien else '✗'} {n} {que if not bien else ''}", flush=True)
    if not bien:
        sys.exit(1)


def entrar():
    st, _, h = pedir("POST", "/sesion", {"usuario": "jefe", "contrasena": open(clave).read().strip()})
    if st != 200:
        sys.exit(f"entrar: {st}")
    return h["Set-Cookie"].split("=", 1)[1].split(";")[0]


C = galleta("jefe", entrar, lambda c: pedir("GET", "/sesion", None, c)[0] == 200)
leer = lambda: pedir("GET", "/red/diagramas/principal", None, C)[1]
auto = lambda d: next((g for g in d["grupos"] if g.get("automatico")), None)
st, nuevo, _ = pedir("POST", "/equipos", {"nombre": "Teléfono de ensayo", "tipo": "telefono", "flujos": [], "interfaces": [{"mac": "00:00:5e:00:53:74", "modoIp": "fija", "ipEsperada": "203.0.113.74"}]}, C)
exige("alta de un teléfono", st in (200, 201), f"{st} {str(nuevo)[:300]}")
d = leer(); a = auto(d)
exige("el teléfono nuevo va al automático, sin nodo", a and nuevo["id"] in a["equipos"] and nuevo["id"] not in {n["equipo"] for n in d["nodos"]})
exige("el diagrama trae el grupo automático «Dispositivos comunes»", a is not None and a["id"] == AUTO and ((a.get("textos") or {}).get("titulo") or {}).get("clave") == "diagrama.grupo.comunes", a and {k: a[k] for k in a if k != "equipos"})
st, eq, _ = pedir("GET", "/equipos?limite=200", None, C); tipo = {e["id"]: e["tipo"] for e in eq["datos"]}; con_nodo = {n["equipo"] for n in d["nodos"]}
exige(f"en él, {len(a['equipos'])} equipos personales o sin clasificar, ninguno con nodo", a["equipos"] and not set(a["equipos"]) & con_nodo and all(tipo.get(e) in PERSONALES for e in a["equipos"]),
      [(e, tipo.get(e)) for e in a["equipos"] if e in con_nodo or tipo.get(e) not in PERSONALES])
manuales = [{k: g[k] for k in ("id", "titulo", "color", "x", "y", "ancho", "alto")} for g in d["grupos"] if not g.get("automatico")]
if not manuales:
    manuales = [{"id": str(uuid.uuid4()), "titulo": "Ensayo", "color": "#5b8def", "x": 0, "y": 0, "ancho": 400, "alto": 300}]
uno, otro = next((e for e in a["equipos"] if e != nuevo["id"]), None), nuevo["id"]   # uno de antes va a otro grupo; el nuevo, al automático
exige("hay otro, además del nuevo, para moverlo", uno is not None)
nodos = d["nodos"] + [{"equipo": uno, "x": 20, "y": 20, "grupo": manuales[0]["id"]}] + [{"equipo": otro, "x": 40, "y": 40, "grupo": AUTO}]
st, r, _ = pedir("PUT", "/red/diagramas/principal", {"revision": d["revision"], "nodos": nodos, "grupos": manuales}, C)
exige("guardar un nodo suyo en otro grupo", st in (200, 204), f"{st} {str(r)[:300]}")
d = leer(); a = auto(d); n = {x["equipo"]: x for x in d["nodos"]}
exige("al guardarlo en otro grupo, sale del automático y queda como nodo de ese grupo", uno not in a["equipos"] and n.get(uno, {}).get("grupo") == manuales[0]["id"])
exige("un nodo con el automático como grupo no se guarda: el equipo sigue en el automático", otro is not None and otro not in n and otro in a["equipos"])
# leer no escribe
r1, r2 = leer()["revision"], leer()["revision"]; exige("leer el diagrama no sube su revisión", r1 == r2, f"{r1} → {r2}")
# uno que no es personal (un switch, el módem…) no se suelta en el automático: 400 solo_comunes y no se guarda nada
d = leer(); ajeno = next((x for x in d["nodos"] if tipo.get(x["equipo"]) not in PERSONALES), None); exige("hay un nodo que no es personal", ajeno is not None)
grupos = [{k: g[k] for k in ("id", "titulo", "color", "x", "y", "ancho", "alto")} for g in d["grupos"] if not g.get("automatico")]
st, r, _ = pedir("PUT", "/red/diagramas/principal", {"revision": d["revision"], "nodos": [dict(x, grupo=AUTO) if x is ajeno else x for x in d["nodos"]], "grupos": grupos}, C)
exige("soltar uno que no es personal en el automático: 400 solo_comunes", st == 400 and "error.diagrama.solo_comunes" in json.dumps(r), f"{st} {str(r)[:300]}")
exige("y no se guardó nada", leer()["revision"] == d["revision"])
# quitado del diagrama, se queda fuera: nada le pone nodo solo
st, r, _ = pedir("PUT", "/red/diagramas/principal", {"revision": d["revision"], "nodos": [x for x in d["nodos"] if x is not ajeno], "grupos": grupos}, C)
exige("quitar un equipo del diagrama", st in (200, 204), f"{st} {str(r)[:300]}")
time.sleep(5); d = leer(); exige("quitado, sigue sin nodo y no va al automático", ajeno["equipo"] not in {x["equipo"] for x in d["nodos"]} and ajeno["equipo"] not in auto(d)["equipos"])
