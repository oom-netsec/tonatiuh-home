"""Cambia ${NOMBRE} por su valor de sitio.conf y exige JSON válido. Un bloque {…} que use una variable vacía se quita y se avisa (módulo apagado);
fuera de un bloque, una vacía o desconocida detiene todo. «switches» es un molde con {clave} y {host} que se repite por cada switch adicional de
SWITCHES («clave@IP» separados por espacios, contrato 1.12); sin ninguno no aparece. Uso: rellenar.py sitio.conf <plantilla >salida"""
import json, re, sys

RESPALDOS = ("switch", "ewc", "tplink", "modem", "dvr", "otro")
sitio = dict(l.strip().split("=", 1) for l in open(sys.argv[1]) if "=" in l and not l.startswith("#"))


def switches():
    r = []
    for x in sitio.get("SWITCHES", "").split():
        clave, arroba, host = x.partition("@")
        if not arroba:
            sys.exit(f"SWITCHES: «{x}» va como clave@IP, con la arroba de siempre (ASCII), y separados por espacios")
        if not re.fullmatch(r"[a-z][a-z0-9-]{0,23}", clave) or clave in [c for c, _ in r]:
            sys.exit(f"SWITCHES: «{clave}» no sirve de clave (minúsculas, números y «-», no repetida)")
        if clave in RESPALDOS:   # sus copias y secretos se llamarían igual que los de ese equipo
            sys.exit(f"SWITCHES: «{clave}» ya es un equipo de los respaldos ({', '.join(RESPALDOS)}); usa otra clave")
        if not re.fullmatch(r"(25[0-5]|2[0-4]\d|1?\d?\d)(\.(25[0-5]|2[0-4]\d|1?\d?\d)){3}", host):
            sys.exit(f"SWITCHES: {clave} va con la IP del switch: {clave}@192.168.x.y")
        if host == sitio.get("IP_SWITCH"):
            sys.exit(f"SWITCHES: {clave} tiene la IP de IP_SWITCH ({host}): el principal no se repite aquí")
        if host in [h for _, h in r]:
            sys.exit(f"SWITCHES: {clave} tiene una IP repetida ({host}): cada switch va una vez")
        r.append((clave, host))
    if len(r) > 8:
        sys.exit("SWITCHES: a lo más 8 además del principal")
    return r


def poner(v):
    if isinstance(v, str):
        for n in re.findall(r"\$\{(\w+)\}", v):
            if not sitio[n]:
                raise LookupError(n)
        return re.sub(r"\$\{(\w+)\}", lambda m: sitio[m[1]], v)
    if isinstance(v, list):
        return [poner(x) for x in v]
    if isinstance(v, dict):
        return {k: poner(x) for k, x in v.items()}
    return v


r = {}
for k, v in json.load(sys.stdin).items():
    if k == "switches":
        if sw := switches():
            r[k] = [{n: x.format(clave=c, host=h) for n, x in v.items()} for c, h in sw]
        continue
    try:
        r[k] = poner(v)
    except KeyError as e:
        sys.exit(f"{k}: {e} no está en {sys.argv[1]}")
    except LookupError as e:
        if not isinstance(v, dict):
            sys.exit(f"{k}: {e} está vacía en {sys.argv[1]}")
        print(f"  aviso: «{k}» queda apagado: falta {e} en {sys.argv[1]}", file=sys.stderr)
json.dump(r, sys.stdout, indent=2, ensure_ascii=False); print()
