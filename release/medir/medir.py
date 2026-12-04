#!/usr/bin/env python3
"""Mide el presupuesto del §10 donde corre Tonatiuh y sale con 1 si se pasa. Root; solo lee (/proc, docker inspect y GET). Solo biblioteca estándar.
Uso: medir.py [--segundos 300] [--pantallas 3] [--cookie archivo] [--ruta /api/v1/… …] [--json archivo]
Memoria: suma de PSS de cada proceso de cada contenedor (no depende del control de memoria del kernel, que en la Pi hoy está apagado).
CPU: porcentaje de UN núcleo, sin go2rtc. SD: lo que escribió el disco entero y lo que escribió Tonatiuh, extrapolado a un día. API: percentil 95 por HTTPS."""
import argparse, http.client, json, os, pathlib, re, ssl, subprocess, sys, threading, time

TOPES = {"memoria_mb": 750, "cpu_pct": 15, "api_p95_ms": 150, "sd_gb_dia": 1}
SIN_CPU = {"go2rtc"}      # el video no cuenta en el tope de CPU


def percentil(xs, p):
    if not xs:
        raise ValueError("sin muestras")
    xs = sorted(xs); return xs[max(0, -(-len(xs) * p // 100) - 1)]      # rango más cercano


def contenedores():
    o = subprocess.run(["docker", "ps", "--filter", "label=proyecto=tonatiuh-producto", "--format", "{{.ID}}"], capture_output=True, text=True, check=True).stdout.split()
    if not o:
        sys.exit("no hay ningún contenedor con proyecto=tonatiuh-producto")
    return {d["Config"]["Labels"].get("com.docker.compose.service", d["Name"].lstrip("/")): d["State"]["Pid"] for d in json.loads(subprocess.run(["docker", "inspect"] + o, capture_output=True, text=True, check=True).stdout)}


def familia(pid):
    """El proceso y sus descendientes."""
    r, cola = [], [pid]
    while cola:
        p = cola.pop(); r.append(p)
        for t in pathlib.Path(f"/proc/{p}/task").glob("*/children"):
            try:
                cola += map(int, t.read_text().split())
            except OSError:
                pass
    return r


def leer(pid):
    """(PSS en kB, tics de CPU, bytes escritos a disco)"""
    pss = tics = escritos = 0
    for p in familia(pid):
        try:
            pss += int(re.search(r"^Pss:\s+(\d+)", pathlib.Path(f"/proc/{p}/smaps_rollup").read_text(), re.M)[1])
            f = pathlib.Path(f"/proc/{p}/stat").read_text().rpartition(")")[2].split(); tics += int(f[11]) + int(f[12])
            io = pathlib.Path(f"/proc/{p}/io").read_text(); escritos += int(re.search(r"^write_bytes: (\d+)", io, re.M)[1]) - int(re.search(r"cancelled_write_bytes: (\d+)", io)[1])
        except (OSError, TypeError):
            pass
    return pss, tics, escritos


def sectores(texto, disco):
    for l in texto.splitlines():
        c = l.split()
        if len(c) > 9 and c[2] == disco:
            return int(c[9])
    return None


def disco_de(ruta):
    """El disco entero (mmcblk0, sda…) donde vive ruta; None si no es un dispositivo (pruebas en contenedor)."""
    d = os.stat(ruta).st_dev; p = pathlib.Path(f"/sys/dev/block/{os.major(d)}:{os.minor(d)}")
    if not p.exists():
        return None
    p = p.resolve(); return p.parent.name if (p / "partition").exists() else p.name


def fallos_de_mas(fallidas, hechas):
    """Más de una de cada veinte peticiones sin respuesta buena."""
    return fallidas * 20 > hechas


class Api:
    def __init__(self, raiz, cookie):
        sitio = dict(l.strip().split("=", 1) for l in open(raiz / "actual/sitio.conf") if "=" in l and l[0] != "#")
        self.ip, self.puerto = sitio["IP_LAN"], int(sitio["PUERTO_HTTPS"])
        self.ctx = ssl.create_default_context(cafile=str(raiz / "puerta/raiz.crt")); self.cab = {"Host": self.ip if self.puerto == 443 else f"{self.ip}:{self.puerto}"} | ({"Cookie": f"__Host-tonatiuh={cookie}"} if cookie else {})

    def conexion(self, espera=10):
        import socket
        c = http.client.HTTPSConnection(self.ip, self.puerto, context=self.ctx, timeout=espera)
        c._create_connection = lambda dir, *a, **k: socket.create_connection(("127.0.0.1", self.puerto), *a, **k)   # por la propia Pi, con el certificado de su IP
        return c

    def medir(self, ruta, c):
        t = time.perf_counter(); c.request("GET", ruta, headers=self.cab); r = c.getresponse(); r.read()
        return (time.perf_counter() - t) * 1000, r.status

    def pantalla(self, alto):
        """Una pantalla abierta: el SSE de verdad, si hay sesión; si no, se dice y no se cuenta."""
        c = self.conexion(30); c.request("GET", "/api/v1/eventos", headers=self.cab); r = c.getresponse()
        if r.status != 200:
            return
        self.abiertas += 1
        while not alto.is_set():
            try:
                if not r.read1(65536):
                    return
            except OSError:
                pass
    abiertas = 0


def main():
    p = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    p.add_argument("--segundos", type=int, default=300); p.add_argument("--pantallas", type=int, default=3); p.add_argument("--cookie", type=pathlib.Path)
    p.add_argument("--ruta", action="append"); p.add_argument("--json", type=pathlib.Path); p.add_argument("--raiz", type=pathlib.Path, default=pathlib.Path("/opt/tonatiuh"))
    for k, v in TOPES.items():
        p.add_argument("--tope-" + k.replace("_", "-"), type=float, default=v)
    a = p.parse_args()
    api = Api(a.raiz, a.cookie.read_text().strip() if a.cookie else None); alto = threading.Event()
    for _ in range(a.pantallas):
        threading.Thread(target=api.pantalla, args=(alto,), daemon=True).start()
    time.sleep(2)
    cs = contenedores(); hz = os.sysconf("SC_CLK_TCK"); disco = disco_de(a.raiz); antes = {n: leer(x) for n, x in cs.items()}
    s0 = sectores(open("/proc/diskstats").read(), disco) if disco else None; t0 = time.monotonic(); pico = {n: 0 for n in cs}; tiempos, estados, fallidas, lenta = [], {}, 0, (0, ""); con = api.conexion()
    while time.monotonic() - t0 < a.segundos:
        for n, x in cs.items():
            pico[n] = max(pico[n], leer(x)[0])
        for r in a.ruta or ["/api/v1/viva"]:
            t = time.perf_counter()     # una petición colgada o cortada también cuenta, con lo que tardó
            try:
                st = api.medir(r, con)[1]; mala = st >= 500
            except (OSError, http.client.HTTPException) as e:
                st, mala, con = type(e).__name__, True, api.conexion()
            estados[st] = estados.get(st, 0) + 1; fallidas += mala; ms = (time.perf_counter() - t) * 1000; tiempos.append(ms)
            if ms > lenta[0]:
                lenta = (ms, r)
        time.sleep(1)
    dt = time.monotonic() - t0; alto.set(); despues = {n: leer(x) for n, x in cs.items()}; ahora = contenedores()
    tabla = {n: {"memoria_mb": round(pico[n] / 1024, 1), "cpu_pct": round((despues[n][1] - antes[n][1]) / hz / dt * 100, 2), "sd_mb_dia": round((despues[n][2] - antes[n][2]) / dt * 86400 / 1e6, 1)} for n in cs}
    r = {"memoria_mb": round(sum(x["memoria_mb"] for x in tabla.values()), 1), "cpu_pct": round(sum(x["cpu_pct"] for n, x in tabla.items() if n not in SIN_CPU), 2),
         "api_p95_ms": round(percentil(tiempos, 95), 1) if tiempos else None, "sd_gb_dia": round(sum(x["sd_mb_dia"] for x in tabla.values()) / 1000, 3)}
    total = round((sectores(open("/proc/diskstats").read(), disco) - s0) * 512 / dt * 86400 / 1e9, 3) if s0 is not None else None
    print(f"{'':12}{'memoria MB':>12}{'CPU %':>8}{'SD MB/día':>11}")
    for n, x in sorted(tabla.items()):
        print(f"{n:12}{x['memoria_mb']:>12}{x['cpu_pct']:>8}{x['sd_mb_dia']:>11}")
    mal = []
    for k, v in r.items():
        tope = getattr(a, "tope_" + k); bien = v is not None and v <= tope; mal += [] if bien else [k]
        print(f"{'✓' if bien else '✗'} {k}: {v} (tope {tope:g})")
    print(f"  {dt:.0f} s, {api.abiertas} pantallas abiertas de {a.pantallas}, {len(tiempos)} peticiones {estados}, disco {disco} en total {total} GB/día (lo de toda la máquina)")
    print(f"  la más lenta: {lenta[0]:.0f} ms ({lenta[1]}); sin respuesta buena: {fallidas}")
    if fallos_de_mas(fallidas, len(tiempos)):
        mal.append("fallos"); print("✗ demasiadas peticiones sin respuesta buena")
    if ahora != cs:
        mal.append("reinicios"); print("✗ algún contenedor se reinició durante la medición")
    if a.pantallas and api.abiertas < a.pantallas:
        print("  aviso: sin sesión válida (--cookie) las pantallas no abren; la CPU medida es menor que la real")
    if a.json:
        a.json.write_text(json.dumps({"segundos": round(dt), "pantallas": api.abiertas, "total": r, "servicios": tabla, "disco_gb_dia": total}, indent=1) + "\n")
    sys.exit(bool(mal))


if __name__ == "__main__":
    main()
