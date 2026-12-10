#!/usr/bin/env python3
"""Política de contenedores (diseño §7 y §10). Revisa la salida de «docker compose config» y, con cada regla, prueba que sí se pone roja.
Uso: policy.py            (compose solo, con TFTP, y los casos malos)
Para relajar algo se cambia AQUÍ, a la vista, en un PR."""
import copy, ipaddress, json, pathlib, re, subprocess, sys

R = pathlib.Path(__file__).resolve().parents[2]
C = R / "release/compose"
UID = {"edge": 2004, "core": 2001, "collector": 2002, "executor": 2003, "go2rtc": 2005, "mosquitto": 2006, "discovery": 2007}
# la única excepción de red (diseño §7): el descubridor ve la LAN desde el host, sin puertos ni redes propias; sin capacidades, como todos
EXCEPCION = {"discovery": {"network_mode": "host"}}
PUERTOS = {"edge": {(8443, "tcp"), (8081, "tcp")}, "collector": {(5514, "udp")}, "go2rtc": {(8555, "tcp"), (8555, "udp")}, "mosquitto": {(1883, "tcp"), (8883, "tcp")}}
REDES = {"discovery": set(), "edge": {"in", "internal"}, "core": {"internal"}, "collector": {"reading", "mqtt"}, "executor": {"write"}, "go2rtc": {"video"}, "mosquitto": {"mqtt", "mqtt-lan"}}
INTERNAS = {"internal", "mqtt"}
# where each port is published: 1883 is MQTT in the clear, for this host only (audit 0.3, I10); the rest, the LAN
EN_HOST = {(1883, "tcp")}
# Go services: GOMEMLIMIT near 80 % of mem_limit, so the garbage collector holds back before the kernel kills the container
GO = {"edge", "core", "collector", "executor", "discovery", "go2rtc"}
RAIZ = "/opt/tonatiuh"
# quién escribe en cada cosa; lo demás se monta de solo lectura
ESCRIBE = {"edge": {RAIZ + "/edge"}, "core": {RAIZ + "/data", RAIZ + "/anchor", RAIZ + "/agents", RAIZ + "/mqtt", RAIZ + "/settings", RAIZ + "/archives", "core-socket"}, "collector": {RAIZ + "/store", RAIZ + "/syslog", RAIZ + "/wsd", "collector-socket"},
           "executor": {RAIZ + "/executor", RAIZ + "/pin", "executor-socket"}, "go2rtc": {"video-socket"}, "mosquitto": {RAIZ + "/mosquitto", RAIZ + "/agents"},
           "discovery": {RAIZ + "/wsd", "discovery-socket"}}
# la configuración de cada servicio la escribe el instalador; la puerta trae su Caddyfile en la imagen
CONFIG = {n: f"{RAIZ}/config/{n}.json" for n in ("core", "collector", "executor", "discovery")}
LEE = {"edge": {"video-socket"}, "core": {"collector-socket", "executor-socket", RAIZ + "/syslog"}, "collector": {"core-socket", "video-socket", "discovery-socket", RAIZ + "/settings"},
       "mosquitto": {RAIZ + "/mqtt"}}
# redes de la LAN de ejemplo: ninguna red de compose puede chocar con ellas
CASA = [ipaddress.ip_network(x) for x in ("192.0.2.0/24", "198.51.100.0/24")]
ETIQUETA = "tonatiuh-product"
# lo que cada servicio necesita montado (destino dentro del contenedor): el contrato con Backend 0.1
REQUIERE = {"core": {"/mqtt", "/settings", "/archives", "/agents"}, "collector": {"/settings", "/wsd", "/run/discovery"},
            "discovery": {"/wsd", "/run/discovery"}, "executor": {"/pin"}, "mosquitto": {"/agents", "/mqtt"}}
TOPE_MB = 750
# carpetas que comparten dos servicios: la ruta que dice la configuración de cada uno (release/site) tiene que ser donde está montada
# esa carpeta del host. (servicio, llave, carpeta del host, la llave nombra un archivo dentro de ella)
COMPARTIDAS = [("core", "settings", RAIZ + "/settings", False), ("collector", "settings", RAIZ + "/settings", True)]
SITIO = {n: json.loads((R / f"release/site/{n}.json").read_text()) for n in ("core", "collector", "executor", "discovery")}
PROHIBIDO = ("privileged", "cap_add", "devices", "device_cgroup_rules", "pid", "ipc", "userns_mode", "uts", "cgroup", "cgroup_parent", "volumes_from", "env_file", "extra_hosts", "build", "gpus", "credential_spec", "oom_kill_disable", "runtime", "use_api_socket", "network_mode")


def cargar(*extra):
    orden = ["docker", "compose"]
    for f in ("compose.yml",) + extra:
        orden += ["-f", str(C / f)]
    import os
    r = subprocess.run(orden + ["config", "--format", "json"], capture_output=True, text=True, env={**os.environ, "TONATIUH_VERSION": "0", "IP_LAN": "192.0.2.10", "SELINUX_TMPFS": ",context=prueba"})
    if r.returncode:
        sys.exit(f"compose no se pudo leer ({extra}): {r.stderr}")
    return json.loads(r.stdout)


def revisar(c, tftp=False, sitio=SITIO):
    mal = []
    def no(x): mal.append(x)
    for n, llave, host, archivo in COMPARTIDAS:
        donde = {v["target"] for v in c["services"][n].get("volumes", []) if v.get("source") == host}
        dice = sitio[n].get(llave)
        if dice and archivo: dice = dice.rsplit("/", 1)[0]
        if dice not in donde: no(f"{n}: su configuración dice «{llave}» en {dice}, pero {host} está montada en {sorted(donde)}")
    if c.get("name") != ETIQUETA: no(f"proyecto de compose {c.get('name')}")
    if set(c["services"]) != set(UID): no(f"servicios: {sorted(c['services'])}")
    for n, s in c["services"].items():
        def falta(x): no(f"{n}: {x}")
        uid = re.fullmatch(r"(\d+):(\d+)", str(s.get("user", "")))
        if not uid or int(uid[1]) != UID.get(n) or int(uid[2]) < 2000: falta(f"usuario {s.get('user')}")
        for g in s.get("group_add", []):
            if not (str(g).isdigit() and int(g) >= 2100): falta(f"grupo {g}")
        if s.get("read_only") is not True: falta("su sistema de archivos se puede escribir")
        if s.get("cap_drop") != ["ALL"]: falta("no suelta todas las capacidades")
        if s.get("security_opt") != ["no-new-privileges=true"]: falta(f"security_opt {s.get('security_opt')}")
        for k in PROHIBIDO:
            if s.get(k) and EXCEPCION.get(n, {}).get(k) != s[k]: falta(f"usa {k}={s[k]}")
        for k, v in EXCEPCION.get(n, {}).items():
            if s.get(k) != v: falta(f"{k} debía ser {v}")
        if s.get("image") != f"{ETIQUETA}/{n}:0" or s.get("pull_policy") != "never": falta("imagen que no es nuestra o que se bajaría sola")
        if (s.get("labels") or {}).get("project") != ETIQUETA: falta(f"sin etiqueta project={ETIQUETA}")
        if (s.get("sysctls") or {}) != ({"net.ipv4.ping_group_range": "2002 2002"} if n == "collector" else {}): falta(f"sysctls {s.get('sysctls')}")
        if not int(s.get("mem_limit") or 0): falta("sin límite de memoria")
        if n in GO:
            g = re.fullmatch(r"(\d+)MiB", str((s.get("environment") or {}).get("GOMEMLIMIT", "")))
            if not g or not 0.7 <= int(g[1]) * 2**20 / max(int(s.get("mem_limit") or 1), 1) <= 0.9: falta(f"GOMEMLIMIT {(s.get('environment') or {}).get('GOMEMLIMIT')} no es ~80 % de mem_limit")
        if not 0 < (s.get("pids_limit") or 0) <= 128: falta("sin límite de procesos")
        if not s.get("cpus"): falta("sin límite de CPU")
        if s.get("restart") != "unless-stopped": falta("restart")
        if not (s.get("healthcheck") or {}).get("test") or s["healthcheck"].get("disable"): falta("sin prueba de vida")
        if "start_interval" in (s.get("healthcheck") or {}): falta("start_interval: no todos los motores lo entienden")
        l = s.get("logging") or {}
        if l.get("driver") != "json-file" or not l.get("options", {}).get("max-size") or int(l["options"].get("max-file", 0)) not in (1, 2, 3): falta("registros sin rotación")
        for t in s.get("tmpfs", []):
            if not t.startswith("/tmp:size=") or not all(x in t for x in ("noexec", "nosuid", "nodev")): falta(f"tmpfs {t}")
        redes = set(s.get("networks") or {})
        if redes != REDES.get(n) and not (n == "discovery" and redes == {"host"}): falta(f"redes {sorted(redes)}")
        permitidos = set(PUERTOS.get(n, set())) | ({(6969, "udp")} if tftp and n == "executor" else set())
        for p in s.get("ports", []):
            if (p["target"], p["protocol"]) not in permitidos: falta(f"publica {p['target']}/{p['protocol']}")
            quiere = "127.0.0.1" if (p["target"], p["protocol"]) in EN_HOST else "0.0.0.0"
            if p.get("host_ip") != quiere: falta(f"publica {p['target']} en {p.get('host_ip') or 'todas, con IPv6'}")
        for v in s.get("volumes", []):
            f = v["source"]
            if v["type"] == "bind":
                if not f.startswith(RAIZ + "/") or ".." in f: falta(f"monta {f}"); continue
                if (v.get("bind") or {}).get("create_host_path") is not False: falta(f"{f}: Docker la crearía como root")
                if (v.get("bind") or {}).get("selinux") != "z": falta(f"{f}: sin selinux: z, con SELinux (Fedora, Alma, Rocky) no se puede leer")
                secreto = f.startswith(RAIZ + "/secrets/")
                if secreto and f != f"{RAIZ}/secrets/{n}": falta(f"ve secretos ajenos: {f}")
                config = f == CONFIG.get(n) and bool(v.get("read_only"))
                if not secreto and not config and f not in ESCRIBE.get(n, set()) | LEE.get(n, set()): falta(f"monta {f}")
            elif v["type"] == "volume":
                if f not in ESCRIBE.get(n, set()) | LEE.get(n, set()): falta(f"monta {f}")
            else: falta(f"monta un {v['type']}")
            if not v.get("read_only") and f not in ESCRIBE.get(n, ()): falta(f"puede escribir en {f}")
        for k, v in (s.get("environment") or {}).items():
            if re.search(r"(?i)clave|contras|pass|secret|token|(^|_)pin($|_)|(^|_)key|llave", k): falta(f"¿secreto en variable? {k}")
        if n == "executor" and ((s.get("environment") or {}).get("TFTP_PUBLISHED") == "yes") != any(p.get("target") == 6969 for p in s.get("ports") or []): falta("TFTP_PUBLICADO va con su puerto y solo con él")
        if s.get("secrets") or s.get("configs"): falta("secrets/configs de compose")
        faltan = REQUIERE.get(n, set()) - {v["target"] for v in s.get("volumes", [])}
        if faltan: falta(f"no monta {sorted(faltan)}")
    total = sum(int(s.get("mem_limit") or 0) for s in c["services"].values()) / 2**20
    if total > TOPE_MB: no(f"memoria: {total:.0f} MB > {TOPE_MB}")
    vistas = []
    for n, r in (c.get("networks") or {}).items():
        if (r.get("labels") or {}).get("project") != ETIQUETA: no(f"red {n}: sin etiqueta")
        if n in INTERNAS and not r.get("internal"): no(f"red {n}: debía no tener salida")
        if r.get("external") or r.get("driver") in ("host", "macvlan", "ipvlan") or r.get("enable_ipv6"): no(f"red {n}: {r}")
        conf = (r.get("ipam") or {}).get("config") or []
        if len(conf) != 1: no(f"red {n}: sin rango fijo"); continue
        red = ipaddress.ip_network(conf[0]["subnet"])
        if any(red.overlaps(x) for x in CASA + vistas): no(f"red {n}: {red} choca")
        vistas.append(red)
    for n, v in (c.get("volumes") or {}).items():
        if (v.get("labels") or {}).get("project") != ETIQUETA: no(f"volumen {n}: sin etiqueta")
        if v.get("external") or (v.get("driver_opts") or {}).get("type") != "tmpfs" or "mode=2750" not in v["driver_opts"].get("o", ""): no(f"volumen {n}: no es un tmpfs 2750")
        if not v.get("driver_opts", {}).get("o", "").endswith("context=prueba"): no(f"volumen {n}: sin la etiqueta SELinux (SELINUX_TMPFS)")
    return mal


def s(nombre, **k): return lambda c: c["services"][nombre].update(k)
def monta(nombre, **k): return lambda c: c["services"][nombre]["volumes"].append(k)
def publica(nombre, ip, t, proto="tcp"): return lambda c: c["services"][nombre].setdefault("ports", []).append({"target": t, "protocol": proto, "host_ip": ip, "published": str(t)})
BIND = {"create_host_path": False, "selinux": "z"}
MALOS = {
    "root": s("core", user="0:0"), "sin usuario": s("core", user=None), "usuario por nombre": s("core", user="root"), "grupo de docker": s("edge", group_add=["999"]),
    "rootfs escribible": s("edge", read_only=False), "sin cap_drop": s("executor", cap_drop=[]), "cap_add": s("executor", cap_add=["NET_BIND_SERVICE"]),
    "sin no-new-privileges": s("go2rtc", security_opt=None), "seccomp apagado": s("go2rtc", security_opt=["no-new-privileges=true", "seccomp=unconfined"]),
    "privilegiado": s("collector", privileged=True), "dispositivos": s("collector", devices=["/dev/mem"]), "pid del host": s("collector", pid="host"),
    "red del host": s("edge", network_mode="host", networks={}), "go2rtc en la red del host": s("go2rtc", network_mode="host"), "red de más": lambda c: c["services"]["core"]["networks"].update(reading=None),
    "imagen ajena": s("mosquitto", image="eclipse-mosquitto:latest"), "baja imágenes": s("mosquitto", pull_policy="always"), "compila al instalar": s("core", build={"context": "."}),
    "sin etiqueta": s("core", labels={}), "sin memoria": s("core", mem_limit=None), "memoria de más": s("core", mem_limit=str(800 * 2**20)), "sin pids": s("core", pids_limit=None),
    "sin salud": s("core", healthcheck=None), "salud apagada": lambda c: c["services"]["core"]["healthcheck"].update(disable=True), "sin rotación": s("core", logging={"driver": "json-file"}), "tmpfs ejecutable": s("core", tmpfs=["/tmp:size=8m"]),
    "puerto de más": publica("core", "0.0.0.0", 8080), "API de go2rtc": publica("go2rtc", "0.0.0.0", 1984), "puerto con IPv6": publica("edge", "", 8443), "TFTP sin permiso": publica("executor", "192.0.2.61", 6969, "udp"),
    "docker.sock": monta("core", type="bind", source="/var/run/docker.sock", target="/s", bind=BIND), "secretos ajenos": monta("edge", type="bind", source=RAIZ + "/secrets/executor", target="/s", read_only=True, bind=BIND),
    "sale de la raíz": monta("core", type="bind", source=RAIZ + "/../../etc", target="/s", bind=BIND), "la raíz entera": monta("core", type="bind", source=RAIZ + "/secrets", target="/s", read_only=True, bind=BIND),
    "datos desde puerta": monta("edge", type="bind", source=RAIZ + "/data", target="/s", read_only=True, bind=BIND), "recolector al ejecutor": monta("collector", type="volume", source="executor-socket", target="/s", read_only=True),
    "volumen anónimo": monta("core", type="volume", source="", target="/s"), "Docker crea la carpeta": lambda c: c["services"]["core"]["volumes"][0].update(bind={}), "el núcleo a las contraseñas de cámaras": monta("core", type="bind", source=RAIZ + "/store", target="/s", read_only=True, bind=BIND), "el núcleo escribe el syslog": lambda c: next(v for v in c["services"]["core"]["volumes"] if v["source"].endswith("/syslog")).pop("read_only"), "configuración ajena": monta("edge", type="bind", source=RAIZ + "/config/executor.json", target="/s", read_only=True, bind=BIND), "el ejecutor a la red de lectura": lambda c: c["services"]["executor"]["networks"].update(reading=None), "el ejecutor a la LAN con puertos": publica("executor", "0.0.0.0", 8883), "el recolector publica Bambu": publica("collector", "0.0.0.0", 8883), "el registro del host al núcleo": monta("core", type="bind", source="/var/log", target="/syslog", read_only=True, bind=BIND), "grupo adm al recolector": s("collector", group_add=["4"]), "configuración escribible": lambda c: next(v for v in c["services"]["core"]["volumes"] if "/config/" in v["source"]).pop("read_only"), "secretos escribibles": lambda c: next(v for v in c["services"]["core"]["volumes"] if "/secrets/" in v["source"]).pop("read_only"),
    "el dispositivo del firmware": s("collector", devices=[{"source": "/dev/vcio", "target": "/dev/vcio", "permissions": "rw"}]),
    "start_interval": lambda c: c["services"]["core"]["healthcheck"].update(start_interval="1s"), "otro proyecto": lambda c: c.update(name="tonatiuh"),
    "bind sin etiqueta SELinux": lambda c: c["services"]["core"]["volumes"][0]["bind"].pop("selinux"),
    "el recolector escribe los ajustes": lambda c: next(v for v in c["services"]["collector"]["volumes"] if v["source"].endswith("/settings")).pop("read_only"),
    "mosquitto escribe el certificado": lambda c: next(v for v in c["services"]["mosquitto"]["volumes"] if v["source"].endswith("/mqtt")).pop("read_only"),
    "el ejecutor a los ajustes": monta("executor", type="bind", source=RAIZ + "/settings", target="/a", read_only=True, bind=BIND),
    "descubridor con NET_RAW": s("discovery", cap_add=["NET_RAW"]), "descubridor en una red de compose": s("discovery", network_mode=None, networks={"reading": None}),
    "MQTT en claro a la LAN": lambda c: next(p for p in c["services"]["mosquitto"]["ports"] if p["target"] == 1883).update(host_ip="0.0.0.0"),
    "sin GOMEMLIMIT": lambda c: c["services"]["collector"]["environment"].pop("GOMEMLIMIT", None),
    "GOMEMLIMIT igual al tope": lambda c: c["services"]["core"]["environment"].update(GOMEMLIMIT="192MiB"),
    "descubridor publica": publica("discovery", "0.0.0.0", 5353, "udp"), "descubridor escribible": s("discovery", read_only=False),
    "el núcleo al socket del descubridor": monta("core", type="volume", source="discovery-socket", target="/d", read_only=True),
    "dice TFTP sin publicarlo": lambda c: c["services"]["executor"].setdefault("environment", {}).update(TFTP_PUBLISHED="yes"),
    "secreto en variable": lambda c: c["services"]["core"]["environment"].update(SW_PASSWORD="x"), "sysctl de más": s("core", sysctls={"net.ipv4.ip_forward": "1"}), "ping para todos": s("collector", sysctls={"net.ipv4.ping_group_range": "0 2147483647"}), "PIN en variable": lambda c: c["services"]["executor"]["environment"].update(PIN="x"), "env_file": s("core", env_file=["x.env"]),
    "servicio nuevo": lambda c: c["services"].update(otro=copy.deepcopy(c["services"]["core"])), "red interna con salida": lambda c: c["networks"]["internal"].update(internal=False), "red que choca con la casa": lambda c: c["networks"]["video"]["ipam"].update(config=[{"subnet": "192.0.2.0/28"}]),
    "red sin rango": lambda c: c["networks"]["video"].update(ipam={}), "volumen sin etiqueta": lambda c: c["volumes"]["video-socket"].update(labels={}), "socket para todos": lambda c: c["volumes"]["video-socket"]["driver_opts"].update(o="mode=0777"),
}

if __name__ == "__main__":
    base, fallos = cargar(), 0
    for nombre, c, k in (("compose", base, {}), ("compose + tftp", cargar("compose.tftp.yml"), {"tftp": True})):
        mal = revisar(c, **k); fallos += len(mal)
        print(f"  {'✗' if mal else '✓'} política: {nombre}", *mal, sep="\n      ") if mal else print(f"  ✓ política: {nombre}")
    for nombre, romper in MALOS.items():
        c = copy.deepcopy(base); romper(c)
        if not revisar(c): print(f"  ✗ pasó y no debía: {nombre}"); fallos += 1
    if not revisar(cargar("compose.tftp.yml")): print("  ✗ pasó y no debía: tftp sin permiso"); fallos += 1
    sin = copy.deepcopy(SITIO); sin["core"].pop("settings", None)
    if not revisar(base, sitio=sin): print("  ✗ pasó y no debía: core.json sin «settings»"); fallos += 1
    otro = copy.deepcopy(base); next(v for v in otro["services"]["collector"]["volumes"] if v["source"].endswith("/settings")).update(target="/otro")
    if not revisar(otro): print("  ✗ pasó y no debía: el recolector monta los ajustes en otro lado"); fallos += 1
    print(f"  ✓ {len(MALOS) + 1} casos malos en rojo; memoria {sum(int(x['mem_limit']) for x in base['services'].values()) // 2**20} MB de {TOPE_MB}") if not fallos else None
    sys.exit(bool(fallos))
