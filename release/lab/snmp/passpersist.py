"""snmpd pass_persist responder for the lab: serves the seeded OIDs of a file («<oid> <type> <value>» per line) read-only.
Lets one real net-snmp snmpd answer a managed switch's tables (IF-MIB, BRIDGE/Q-BRIDGE FDB, LLDP, PoE, sensors) with fixed data.
Usage: passpersist.py <seed file> [prefix]   (snmpd.conf: pass_persist -p 10 <oid> /usr/bin/python3 -I passpersist.py <seed> <oid>)
With a prefix, only the OIDs under it are served: snmpd itself moves on to the next registered subtree."""
import bisect, sys


def clave(oid):
    return tuple(int(p) for p in oid.strip(".").split("."))


prefijo = clave(sys.argv[2]) if len(sys.argv) > 2 else ()
datos = {}
for linea in open(sys.argv[1], encoding="utf-8"):
    linea = linea.strip()
    if linea and not linea.startswith("#"):
        oid, tipo, valor = (linea.split(" ", 2) + [""])[:3]
        if clave(oid)[:len(prefijo)] == prefijo:
            datos[clave(oid)] = (oid, tipo, valor)
orden = sorted(datos)


def responder(d):
    print(d[0], d[1], d[2], sep="\n") if d else print("NONE")


entrada = iter(sys.stdin.readline, "")
for orden_ in entrada:
    orden_ = orden_.strip()
    if orden_ == "PING":
        print("PONG")
    elif orden_ in ("get", "getnext"):
        k = clave(next(entrada).strip())
        if orden_ == "get":
            responder(datos.get(k))
        else:
            i = bisect.bisect_right(orden, k)
            responder(datos[orden[i]] if i < len(orden) else None)
    elif orden_ == "set":
        next(entrada), next(entrada)
        print("not-writable")
    sys.stdout.flush()
