#!/usr/bin/env python3
"""Container policy (design §7 and §10). Checks the output of «docker compose config» and, for each rule, proves that it does turn red.
Usage: policy.py            (compose alone, with TFTP, and the bad cases)
To relax something, change it HERE, in plain sight, in a PR."""
import copy, ipaddress, json, pathlib, re, subprocess, sys

R = pathlib.Path(__file__).resolve().parents[2]
C = R / "release/compose"
UID = {"edge": 2004, "core": 2001, "collector": 2002, "executor": 2003, "go2rtc": 2005, "mosquitto": 2006, "discovery": 2007}
# the only network exception (design §7): discovery sees the LAN from the host, with no ports or networks of its own; no capabilities, like all of them
EXCEPTION = {"discovery": {"network_mode": "host"}}
PORTS = {"edge": {(8443, "tcp"), (8081, "tcp")}, "collector": {(5514, "udp")}, "go2rtc": {(8555, "tcp"), (8555, "udp")}, "mosquitto": {(1883, "tcp"), (8883, "tcp")}}
NETWORKS = {"discovery": set(), "edge": {"in", "internal"}, "core": {"internal"}, "collector": {"reading", "mqtt"}, "executor": {"write"}, "go2rtc": {"video"}, "mosquitto": {"mqtt", "mqtt-lan"}}
INTERNAL = {"internal", "mqtt"}
# where each port is published: 1883 is MQTT in the clear, for this host only (audit 0.3, I10); the rest, the LAN
ON_HOST = {(1883, "tcp")}
# Go services: GOMEMLIMIT near 80 % of mem_limit, so the garbage collector holds back before the kernel kills the container
GO = {"edge", "core", "collector", "executor", "discovery", "go2rtc"}
ROOT = "/opt/tonatiuh"
# who writes to each thing; everything else is mounted read-only
WRITES = {"edge": {ROOT + "/edge"}, "core": {ROOT + "/data", ROOT + "/anchor", ROOT + "/agents", ROOT + "/mqtt", ROOT + "/settings", ROOT + "/archives", "core-socket"}, "collector": {ROOT + "/store", ROOT + "/syslog", ROOT + "/wsd", "collector-socket"},
          "executor": {ROOT + "/executor", ROOT + "/pin", "executor-socket"}, "go2rtc": {"video-socket"}, "mosquitto": {ROOT + "/mosquitto", ROOT + "/agents"},
          "discovery": {ROOT + "/wsd", "discovery-socket"}}
# each service's configuration is written by the installer; the edge carries its Caddyfile in the image
CONFIG = {n: f"{ROOT}/config/{n}.json" for n in ("core", "collector", "executor", "discovery")}
READS = {"edge": {"video-socket"}, "core": {"collector-socket", "executor-socket", ROOT + "/syslog"}, "collector": {"core-socket", "video-socket", "discovery-socket", ROOT + "/settings"},
         "mosquitto": {ROOT + "/mqtt"}}
# the example LAN's networks: no compose network may overlap them
HOME_NETS = [ipaddress.ip_network(x) for x in ("192.0.2.0/24", "198.51.100.0/24")]
LABEL = "tonatiuh-product"
# what each service needs mounted (target inside the container): the contract with Backend 0.1
REQUIRES = {"core": {"/mqtt", "/settings", "/archives", "/agents"}, "collector": {"/settings", "/wsd", "/run/discovery"},
            "discovery": {"/wsd", "/run/discovery"}, "executor": {"/pin"}, "mosquitto": {"/agents", "/mqtt"}}
LIMIT_MB = 750
# folders two services share: the path each one's configuration gives (release/site) must be where that host folder is mounted.
# (service, key, host folder, whether the key names a file inside it)
SHARED = [("core", "settings", ROOT + "/settings", False), ("collector", "settings", ROOT + "/settings", True)]
SITE = {n: json.loads((R / f"release/site/{n}.json").read_text()) for n in ("core", "collector", "executor", "discovery")}
FORBIDDEN = ("privileged", "cap_add", "devices", "device_cgroup_rules", "pid", "ipc", "userns_mode", "uts", "cgroup", "cgroup_parent", "volumes_from", "env_file", "extra_hosts", "build", "gpus", "credential_spec", "oom_kill_disable", "runtime", "use_api_socket", "network_mode")


def load(*extra):
    cmd = ["docker", "compose"]
    for f in ("compose.yml",) + extra:
        cmd += ["-f", str(C / f)]
    import os
    r = subprocess.run(cmd + ["config", "--format", "json"], capture_output=True, text=True, env={**os.environ, "TONATIUH_VERSION": "0", "IP_LAN": "192.0.2.10", "SELINUX_TMPFS": ",context=prueba"})
    if r.returncode:
        sys.exit(f"compose could not be read ({extra}): {r.stderr}")
    return json.loads(r.stdout)


def check(c, tftp=False, site=SITE):
    bad = []
    def no(x): bad.append(x)
    for n, key, host, is_file in SHARED:
        where = {v["target"] for v in c["services"][n].get("volumes", []) if v.get("source") == host}
        says = site[n].get(key)
        if says and is_file: says = says.rsplit("/", 1)[0]
        if says not in where: no(f"{n}: its configuration says «{key}» at {says}, but {host} is mounted at {sorted(where)}")
    if c.get("name") != LABEL: no(f"compose project {c.get('name')}")
    if set(c["services"]) != set(UID): no(f"services: {sorted(c['services'])}")
    for n, s in c["services"].items():
        def fail(x): no(f"{n}: {x}")
        uid = re.fullmatch(r"(\d+):(\d+)", str(s.get("user", "")))
        if not uid or int(uid[1]) != UID.get(n) or int(uid[2]) < 2000: fail(f"user {s.get('user')}")
        for g in s.get("group_add", []):
            if not (str(g).isdigit() and int(g) >= 2100): fail(f"group {g}")
        if s.get("read_only") is not True: fail("its file system is writable")
        if s.get("cap_drop") != ["ALL"]: fail("does not drop all capabilities")
        if s.get("security_opt") != ["no-new-privileges=true"]: fail(f"security_opt {s.get('security_opt')}")
        for k in FORBIDDEN:
            if s.get(k) and EXCEPTION.get(n, {}).get(k) != s[k]: fail(f"uses {k}={s[k]}")
        for k, v in EXCEPTION.get(n, {}).items():
            if s.get(k) != v: fail(f"{k} should be {v}")
        if s.get("image") != f"{LABEL}/{n}:0" or s.get("pull_policy") != "never": fail("an image that is not ours or that would be pulled")
        if (s.get("labels") or {}).get("project") != LABEL: fail(f"no project={LABEL} label")
        if (s.get("sysctls") or {}) != ({"net.ipv4.ping_group_range": "2002 2002"} if n == "collector" else {}): fail(f"sysctls {s.get('sysctls')}")
        if not int(s.get("mem_limit") or 0): fail("no memory limit")
        if n in GO:
            g = re.fullmatch(r"(\d+)MiB", str((s.get("environment") or {}).get("GOMEMLIMIT", "")))
            if not g or not 0.7 <= int(g[1]) * 2**20 / max(int(s.get("mem_limit") or 1), 1) <= 0.9: fail(f"GOMEMLIMIT {(s.get('environment') or {}).get('GOMEMLIMIT')} is not ~80 % of mem_limit")
        if not 0 < (s.get("pids_limit") or 0) <= 128: fail("no process limit")
        if not s.get("cpus"): fail("no CPU limit")
        if s.get("restart") != "unless-stopped": fail("restart")
        if not (s.get("healthcheck") or {}).get("test") or s["healthcheck"].get("disable"): fail("no health check")
        if "start_interval" in (s.get("healthcheck") or {}): fail("start_interval: not every engine understands it")
        l = s.get("logging") or {}
        if l.get("driver") != "json-file" or not l.get("options", {}).get("max-size") or int(l["options"].get("max-file", 0)) not in (1, 2, 3): fail("logs without rotation")
        for t in s.get("tmpfs", []):
            if not t.startswith("/tmp:size=") or not all(x in t for x in ("noexec", "nosuid", "nodev")): fail(f"tmpfs {t}")
        nets = set(s.get("networks") or {})
        if nets != NETWORKS.get(n) and not (n == "discovery" and nets == {"host"}): fail(f"networks {sorted(nets)}")
        allowed = set(PORTS.get(n, set())) | ({(6969, "udp")} if tftp and n == "executor" else set())
        for p in s.get("ports", []):
            if (p["target"], p["protocol"]) not in allowed: fail(f"publishes {p['target']}/{p['protocol']}")
            wanted = "127.0.0.1" if (p["target"], p["protocol"]) in ON_HOST else "0.0.0.0"
            if p.get("host_ip") != wanted: fail(f"publishes {p['target']} on {p.get('host_ip') or 'all, with IPv6'}")
        for v in s.get("volumes", []):
            f = v["source"]
            if v["type"] == "bind":
                if not f.startswith(ROOT + "/") or ".." in f: fail(f"mounts {f}"); continue
                if (v.get("bind") or {}).get("create_host_path") is not False: fail(f"{f}: Docker would create it as root")
                if (v.get("bind") or {}).get("selinux") != "z": fail(f"{f}: without selinux: z, it cannot be read with SELinux (Fedora, Alma, Rocky)")
                secret = f.startswith(ROOT + "/secrets/")
                if secret and f != f"{ROOT}/secrets/{n}": fail(f"sees another service's secrets: {f}")
                config = f == CONFIG.get(n) and bool(v.get("read_only"))
                if not secret and not config and f not in WRITES.get(n, set()) | READS.get(n, set()): fail(f"mounts {f}")
            elif v["type"] == "volume":
                if f not in WRITES.get(n, set()) | READS.get(n, set()): fail(f"mounts {f}")
            else: fail(f"mounts a {v['type']}")
            if not v.get("read_only") and f not in WRITES.get(n, ()): fail(f"can write to {f}")
        for k, v in (s.get("environment") or {}).items():
            # the Spanish alternatives (clave, contras, llave) catch secrets with Spanish names
            if re.search(r"(?i)clave|contras|pass|secret|token|(^|_)pin($|_)|(^|_)key|llave", k): fail(f"a secret in a variable? {k}")
        if n == "executor" and ((s.get("environment") or {}).get("TFTP_PUBLISHED") == "yes") != any(p.get("target") == 6969 for p in s.get("ports") or []): fail("TFTP_PUBLISHED goes with its port and only with it")
        if s.get("secrets") or s.get("configs"): fail("compose secrets/configs")
        missing = REQUIRES.get(n, set()) - {v["target"] for v in s.get("volumes", [])}
        if missing: fail(f"does not mount {sorted(missing)}")
    total = sum(int(s.get("mem_limit") or 0) for s in c["services"].values()) / 2**20
    if total > LIMIT_MB: no(f"memory: {total:.0f} MB > {LIMIT_MB}")
    seen = []
    for n, r in (c.get("networks") or {}).items():
        if (r.get("labels") or {}).get("project") != LABEL: no(f"network {n}: no label")
        if n in INTERNAL and not r.get("internal"): no(f"network {n}: should have no way out")
        if r.get("external") or r.get("driver") in ("host", "macvlan", "ipvlan") or r.get("enable_ipv6"): no(f"network {n}: {r}")
        conf = (r.get("ipam") or {}).get("config") or []
        if len(conf) != 1: no(f"network {n}: no fixed range"); continue
        net = ipaddress.ip_network(conf[0]["subnet"])
        if any(net.overlaps(x) for x in HOME_NETS + seen): no(f"network {n}: {net} overlaps")
        seen.append(net)
    for n, v in (c.get("volumes") or {}).items():
        if (v.get("labels") or {}).get("project") != LABEL: no(f"volume {n}: no label")
        if v.get("external") or (v.get("driver_opts") or {}).get("type") != "tmpfs" or "mode=2750" not in v["driver_opts"].get("o", ""): no(f"volume {n}: not a 2750 tmpfs")
        if not v.get("driver_opts", {}).get("o", "").endswith("context=prueba"): no(f"volume {n}: no SELinux label (SELINUX_TMPFS)")
    return bad


def s(name, **k): return lambda c: c["services"][name].update(k)
def mount(name, **k): return lambda c: c["services"][name]["volumes"].append(k)
def publish(name, ip, t, proto="tcp"): return lambda c: c["services"][name].setdefault("ports", []).append({"target": t, "protocol": proto, "host_ip": ip, "published": str(t)})
BIND = {"create_host_path": False, "selinux": "z"}
BAD_CASES = {
    "root": s("core", user="0:0"), "no user": s("core", user=None), "user by name": s("core", user="root"), "docker group": s("edge", group_add=["999"]),
    "writable rootfs": s("edge", read_only=False), "no cap_drop": s("executor", cap_drop=[]), "cap_add": s("executor", cap_add=["NET_BIND_SERVICE"]),
    "no no-new-privileges": s("go2rtc", security_opt=None), "seccomp off": s("go2rtc", security_opt=["no-new-privileges=true", "seccomp=unconfined"]),
    "privileged": s("collector", privileged=True), "devices": s("collector", devices=["/dev/mem"]), "host pid": s("collector", pid="host"),
    "host network": s("edge", network_mode="host", networks={}), "go2rtc on the host network": s("go2rtc", network_mode="host"), "one network too many": lambda c: c["services"]["core"]["networks"].update(reading=None),
    "foreign image": s("mosquitto", image="eclipse-mosquitto:latest"), "pulls images": s("mosquitto", pull_policy="always"), "builds on install": s("core", build={"context": "."}),
    "no label": s("core", labels={}), "no memory": s("core", mem_limit=None), "too much memory": s("core", mem_limit=str(800 * 2**20)), "no pids": s("core", pids_limit=None),
    "no health": s("core", healthcheck=None), "health off": lambda c: c["services"]["core"]["healthcheck"].update(disable=True), "no rotation": s("core", logging={"driver": "json-file"}), "executable tmpfs": s("core", tmpfs=["/tmp:size=8m"]),
    "one port too many": publish("core", "0.0.0.0", 8080), "go2rtc API": publish("go2rtc", "0.0.0.0", 1984), "port with IPv6": publish("edge", "", 8443), "TFTP without permission": publish("executor", "192.0.2.61", 6969, "udp"),
    "docker.sock": mount("core", type="bind", source="/var/run/docker.sock", target="/s", bind=BIND), "another service's secrets": mount("edge", type="bind", source=ROOT + "/secrets/executor", target="/s", read_only=True, bind=BIND),
    "leaves the root": mount("core", type="bind", source=ROOT + "/../../etc", target="/s", bind=BIND), "the whole root": mount("core", type="bind", source=ROOT + "/secrets", target="/s", read_only=True, bind=BIND),
    "data from the edge": mount("edge", type="bind", source=ROOT + "/data", target="/s", read_only=True, bind=BIND), "collector to the executor": mount("collector", type="volume", source="executor-socket", target="/s", read_only=True),
    "anonymous volume": mount("core", type="volume", source="", target="/s"), "Docker creates the folder": lambda c: c["services"]["core"]["volumes"][0].update(bind={}), "the core to the camera passwords": mount("core", type="bind", source=ROOT + "/store", target="/s", read_only=True, bind=BIND), "the core writes syslog": lambda c: next(v for v in c["services"]["core"]["volumes"] if v["source"].endswith("/syslog")).pop("read_only"), "another service's configuration": mount("edge", type="bind", source=ROOT + "/config/executor.json", target="/s", read_only=True, bind=BIND), "the executor on the reading network": lambda c: c["services"]["executor"]["networks"].update(reading=None), "the executor on the LAN with ports": publish("executor", "0.0.0.0", 8883), "the collector publishes Bambu": publish("collector", "0.0.0.0", 8883), "the host's log to the core": mount("core", type="bind", source="/var/log", target="/syslog", read_only=True, bind=BIND), "adm group to the collector": s("collector", group_add=["4"]), "writable configuration": lambda c: next(v for v in c["services"]["core"]["volumes"] if "/config/" in v["source"]).pop("read_only"), "writable secrets": lambda c: next(v for v in c["services"]["core"]["volumes"] if "/secrets/" in v["source"]).pop("read_only"),
    "the firmware device": s("collector", devices=[{"source": "/dev/vcio", "target": "/dev/vcio", "permissions": "rw"}]),
    "start_interval": lambda c: c["services"]["core"]["healthcheck"].update(start_interval="1s"), "another project": lambda c: c.update(name="tonatiuh"),
    "bind without SELinux label": lambda c: c["services"]["core"]["volumes"][0]["bind"].pop("selinux"),
    "the collector writes the settings": lambda c: next(v for v in c["services"]["collector"]["volumes"] if v["source"].endswith("/settings")).pop("read_only"),
    "mosquitto writes the certificate": lambda c: next(v for v in c["services"]["mosquitto"]["volumes"] if v["source"].endswith("/mqtt")).pop("read_only"),
    "the executor to the settings": mount("executor", type="bind", source=ROOT + "/settings", target="/a", read_only=True, bind=BIND),
    "discovery with NET_RAW": s("discovery", cap_add=["NET_RAW"]), "discovery on a compose network": s("discovery", network_mode=None, networks={"reading": None}),
    "MQTT in the clear to the LAN": lambda c: next(p for p in c["services"]["mosquitto"]["ports"] if p["target"] == 1883).update(host_ip="0.0.0.0"),
    "no GOMEMLIMIT": lambda c: c["services"]["collector"]["environment"].pop("GOMEMLIMIT", None),
    "GOMEMLIMIT equal to the limit": lambda c: c["services"]["core"]["environment"].update(GOMEMLIMIT="192MiB"),
    "discovery publishes": publish("discovery", "0.0.0.0", 5353, "udp"), "writable discovery": s("discovery", read_only=False),
    "the core to the discovery socket": mount("core", type="volume", source="discovery-socket", target="/d", read_only=True),
    "says TFTP without publishing it": lambda c: c["services"]["executor"].setdefault("environment", {}).update(TFTP_PUBLISHED="yes"),
    "secret in a variable": lambda c: c["services"]["core"]["environment"].update(SW_PASSWORD="x"), "one sysctl too many": s("core", sysctls={"net.ipv4.ip_forward": "1"}), "ping for everyone": s("collector", sysctls={"net.ipv4.ping_group_range": "0 2147483647"}), "PIN in a variable": lambda c: c["services"]["executor"]["environment"].update(PIN="x"), "env_file": s("core", env_file=["x.env"]),
    "new service": lambda c: c["services"].update(otro=copy.deepcopy(c["services"]["core"])), "internal network with a way out": lambda c: c["networks"]["internal"].update(internal=False), "network that overlaps the home": lambda c: c["networks"]["video"]["ipam"].update(config=[{"subnet": "192.0.2.0/28"}]),
    "network without a range": lambda c: c["networks"]["video"].update(ipam={}), "volume without label": lambda c: c["volumes"]["video-socket"].update(labels={}), "socket for everyone": lambda c: c["volumes"]["video-socket"]["driver_opts"].update(o="mode=0777"),
}

if __name__ == "__main__":
    base, failures = load(), 0
    for name, c, k in (("compose", base, {}), ("compose + tftp", load("compose.tftp.yml"), {"tftp": True})):
        bad = check(c, **k); failures += len(bad)
        print(f"  {'✗' if bad else '✓'} policy: {name}", *bad, sep="\n      ") if bad else print(f"  ✓ policy: {name}")
    for name, breaker in BAD_CASES.items():
        c = copy.deepcopy(base); breaker(c)
        if not check(c): print(f"  ✗ passed and should not have: {name}"); failures += 1
    if not check(load("compose.tftp.yml")): print("  ✗ passed and should not have: tftp without permission"); failures += 1
    without = copy.deepcopy(SITE); without["core"].pop("settings", None)
    if not check(base, site=without): print("  ✗ passed and should not have: core.json without «settings»"); failures += 1
    other = copy.deepcopy(base); next(v for v in other["services"]["collector"]["volumes"] if v["source"].endswith("/settings")).update(target="/otro")
    if not check(other): print("  ✗ passed and should not have: the collector mounts the settings somewhere else"); failures += 1
    print(f"  ✓ {len(BAD_CASES) + 1} bad cases red; memory {sum(int(x['mem_limit']) for x in base['services'].values()) // 2**20} MB of {LIMIT_MB}") if not failures else None
    sys.exit(bool(failures))
