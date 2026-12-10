"""A fake TP-Link (Archer AXE75, firmware 1.x) for the tests. Standard library and the openssl command only;
the RSA key is a test one, generated at start; nothing from TP-Link's JavaScript. Protocol (what the collector must speak):
  POST /cgi-bin/luci/;stok=/login?form=keys   operation=read → {"success":true,"data":{"password":[n,e]}}            (RSA for the password)
  POST /cgi-bin/luci/;stok=/login?form=auth   operation=read → {"success":true,"data":{"key":[n,e],"seq":S}}          (RSA for the signature)
  POST /cgi-bin/luci/;stok=/login?form=login  sign=…&data=…  → {"data": AES({"success":true,"data":{"stok":…}})} + sysauth cookie
       data = AES-128-CBC(PKCS7, key and IV: 16 ASCII digits from the client) of «password=<hex RSA-PKCS1v1.5(password)>&operation=login»
       sign = RSA-PKCS1v1.5 of each 53-character chunk of «k=<key>&i=<iv>&h=<md5(user+password)>&s=<S + len(data)>», in hex, concatenated
       after login: sign = HMAC-SHA256 (key «k=<key>&i=<iv>») of each 53-character chunk of «h=<md5>&s=<S + len(data)>», in hex, concatenated
       errors: «user conflict» (another session is open: only «&confirm=true» kicks it out), «login failed» and, after 10, «exceeded max attempts» for 2 h
  POST /cgi-bin/luci/;stok=<stok>/admin/smart_network?form=game_accelerator   operation=loadDevice → the device list (encrypted)
  POST /cgi-bin/luci/;stok=<stok>/admin/system?form=logout                    operation=write
  POST /cgi-bin/luci/;stok=<stok>/admin/wireless?form=wireless_2g|wireless_5g operation=read → ssid, enable and a FAKE psk_key and wpa_key;
       no 6 GHz and no second 5 GHz: success false. In loadDevice: txrate and rxrate in kbps, onlineTime in seconds, download/uploadSpeed in bytes/s (number or string)
Certification (1.18; POST /cgi-bin/luci/;stok=/device_config?form=config, operation=read, unencrypted: data.certification): with «IMDA TS RG-SEC»,
«SG CLS L1 STAGE2» or «EU CE RED», h is SHA256 instead of MD5; only with «SG CLS L1 STAGE2», the login signature uses RSA-OAEP (SHA-1, MGF1-SHA1, no label)
and, after login, h = SHA256(data in base64). If the signature does not match, HTTP 403, like the real device.
Only one admin session at a time, like the real one: whoever does not log out keeps the next one locked out.
An unused session expires after 30 min (like the web page), and a logout can fail: then the session stays open until it expires.
Rehearsal control (another port): GET /estado (counters), POST /otra-sesion?abierta=1|0, /bloquear, /desbloquear, /logout-falla?activo=1|0, /caducidad?s=N,
/lento?s=N (the read takes N s, with the session open), /cerrar (the session of a client that died inside goes away), /certificacion?c=A,B (the device's), /login-403?activo=1|0 (every login gets 403),
/multiple-login?activo=1|0 (every login gets «multiple login»: the device saw simultaneous logins) and /device-config?falla=1|0&tarda=N (500, or takes N s)
and /wireless?banda=2g|5g&enable=0|1. GET /estado also gives the fake psk, to look for it in what the collector produces.
Usage: tplink.py [port] [control port] [password] [certifications, comma-separated]   (user admin)"""
import base64, hashlib, hmac, http.server, json, os, re, secrets, subprocess, sys, threading, time, urllib.parse

PORT, CONTROL = int(sys.argv[1]) if len(sys.argv) > 1 else 80, int(sys.argv[2]) if len(sys.argv) > 2 else 8081
USER, PASSWORD = "admin", sys.argv[3] if len(sys.argv) > 3 else "clave-de-ensayo"
MAX_FAILURES, LOCKOUT = 10, 2 * 3600
CLIENTS = [   # what loadDevice gives; the collector drops the disconnected ones and those without an IP
    {"mac": "00-00-5E-00-53-01", "ip": "198.51.100.101", "deviceName": "laptop-1", "deviceType": "pc", "deviceTag": "5G", "isGuest": False, "online": True, "uploadSpeed": 1200, "downloadSpeed": 54000, "trafficUsage": 734003200, "onlineTime": 5400, "txrate": 866700, "rxrate": 650000},
    {"mac": "00-00-5E-00-53-02", "ip": "198.51.100.102", "deviceName": "telefono", "deviceType": "phone", "deviceTag": "2.4G", "isGuest": False, "online": True, "uploadSpeed": 300, "downloadSpeed": 2100, "trafficUsage": 10485760, "onlineTime": "900", "txrate": "144400", "rxrate": "72200"},
    {"mac": "00-00-5E-00-53-03", "ip": "198.51.100.103", "deviceName": "impresora-1", "deviceType": "other", "deviceTag": "wired", "isGuest": False, "online": True, "uploadSpeed": 0, "downloadSpeed": 0, "trafficUsage": 2048, "onlineTime": 86400, "txrate": "", "rxrate": -1},
    {"mac": "00-00-5E-00-53-04", "ip": "198.51.100.200", "deviceName": "visita", "deviceType": "phone", "deviceTag": "5G", "isGuest": True, "online": True, "uploadSpeed": 10, "downloadSpeed": 90, "trafficUsage": 4096, "onlineTime": 60},
    {"mac": "00-00-5E-00-53-05", "ip": "198.51.100.105", "deviceName": "apagado", "deviceType": "pc", "deviceTag": "5G", "isGuest": False, "online": False, "uploadSpeed": 0, "downloadSpeed": 0, "trafficUsage": 0, "onlineTime": 0},
    {"mac": "00-00-5E-00-53-07", "ip": "198.51.100.107", "deviceName": "dormido", "deviceType": "phone", "deviceTag": "offline", "isGuest": False, "online": True, "uploadSpeed": 0, "downloadSpeed": 0, "trafficUsage": 0, "onlineTime": 0},
    {"mac": "00-00-5E-00-53-06", "ip": "0.0.0.0", "deviceName": "sin-ip", "deviceType": "other", "deviceTag": "2.4G", "isGuest": False, "online": True, "uploadSpeed": 0, "downloadSpeed": 0, "trafficUsage": 0, "onlineTime": 5},
]


def rsa():   # n, e, d of a freshly generated 1024-bit RSA key
    pem = subprocess.run(["openssl", "genrsa", "1024"], capture_output=True, check=True).stdout
    t = subprocess.run(["openssl", "rsa", "-noout", "-text"], input=pem, capture_output=True, check=True).stdout.decode()
    num = lambda n: int(re.sub(r"[\s:]", "", re.search(n + r":\s*\n((?:\s+[0-9a-f:]+\n)+)", t)[1]), 16)
    return num("modulus"), int(re.search(r"publicExponent: (\d+)", t)[1]), num("privateExponent")


def decrypt_rsa(key, c):   # PKCS#1 v1.5
    n, _, d = key; k = (n.bit_length() + 7) // 8
    m = pow(int.from_bytes(c, "big"), d, n).to_bytes(k, "big")
    if m[:2] != b"\x00\x02" or b"\x00" not in m[2:]:
        raise ValueError("bad RSA padding")
    return m[m.index(b"\x00", 2) + 1:]


def mgf1(seed, length):
    return b"".join(hashlib.sha1(seed + i.to_bytes(4, "big")).digest() for i in range((length + 19) // 20))[:length]


def decrypt_oaep(key, c):   # RSA-OAEP, SHA-1 and MGF1-SHA1, empty label
    n, _, d = key; k = (n.bit_length() + 7) // 8
    em = pow(int.from_bytes(c, "big"), d, n).to_bytes(k, "big"); ms, mdb = em[1:21], em[21:]
    seed = bytes(a ^ b for a, b in zip(ms, mgf1(mdb, 20))); db = bytes(a ^ b for a, b in zip(mdb, mgf1(seed, k - 21)))
    rest = db[20:].lstrip(b"\x00")
    if em[0] != 0 or db[:20] != hashlib.sha1(b"").digest() or not rest.startswith(b"\x01"):
        raise BadSignature("bad OAEP padding")
    return rest[1:]


class BadSignature(ValueError):   # the device answers 403
    pass


def aes(key, iv, data, decrypt=False):
    o = ["openssl", "enc", "-aes-128-cbc", "-K", key.encode().hex(), "-iv", iv.encode().hex(), "-base64", "-A"] + (["-d"] if decrypt else [])
    r = subprocess.run(o, input=data, capture_output=True)
    if r.returncode:
        raise ValueError("bad AES")
    return r.stdout


PASS, SIGN = rsa(), rsa()
COUNTS = {"wireless": 0, "device_config": 0, "intentos": 0, "logins": 0, "logouts": 0, "logouts_fallidos": 0, "lecturas": 0, "conflictos": 0, "expulsiones": 0, "fallidos": 0, "rechazados_bloqueado": 0, "sin_sesion": 0}
CERT = {"sha": ("IMDA TS RG-SEC", "SG CLS L1 STAGE2", "EU CE RED"), "sg": ("SG CLS L1 STAGE2",)}
state = {"certification": (sys.argv[4] if len(sys.argv) > 4 else "US FCC").split(","), "other": False, "session": None, "failures": 0, "until": 0.0, "seq": secrets.randbelow(1 << 30), "expires": 1800.0, "logout_fails": False, "slow": 0.0, "login_403": False, "multiple": False, "dc_fails": False, "dc_delay": 0.0,
         "psk": "psk-de-mentira-" + secrets.token_hex(8), "wifi": {"2g": ["MiRed-2G", True], "5g": ["MiRed-5G", True]}}


def expire():   # an unused session closes by itself
    if state["session"] and time.time() - state["session"]["used"] > state["expires"]:
        state["session"] = None
lock = threading.Lock()


def mode(m): return any(c in state["certification"] for c in CERT[m])


def account_hash(): return (hashlib.sha256 if mode("sha") else hashlib.md5)((USER + PASSWORD).encode()).hexdigest()


def signature(sign):   # the login's signed text, from its chunks (PKCS#1 v1.5, or OAEP with SG)
    k = (SIGN[0].bit_length() + 7) // 8
    try:
        b = bytes.fromhex(sign)
        if not b or len(b) % k:
            raise ValueError
        t = b"".join((decrypt_oaep if mode("sg") else decrypt_rsa)(SIGN, b[i:i + k]) for i in range(0, len(b), k)).decode()
    except ValueError:
        raise BadSignature("signature that does not decrypt") from None
    return dict(urllib.parse.parse_qsl(t, keep_blank_values=True))


class Page(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass

    def reply(self, body, cookie=None):
        d = json.dumps(body).encode(); self.send_response(200); self.send_header("Content-Type", "application/json")
        if cookie:
            self.send_header("Set-Cookie", f"sysauth={cookie}; path=/cgi-bin/luci/; HttpOnly")
        self.send_header("Content-Length", str(len(d))); self.end_headers(); self.wfile.write(d)

    def do_POST(self):
        u = urllib.parse.urlsplit(self.path); q = dict(urllib.parse.parse_qsl(u.query))
        body = dict(urllib.parse.parse_qsl(self.rfile.read(int(self.headers.get("Content-Length") or 0)).decode(), keep_blank_values=True))
        stok = (re.match(r"/cgi-bin/luci/;stok=([0-9a-f]*)/", u.path) or [None, None])[1]
        if u.path.endswith("/admin/smart_network"):
            time.sleep(state["slow"])
        if u.path == "/cgi-bin/luci/;stok=/device_config":   # outside the lock, like the slow read
            COUNTS["device_config"] += 1; time.sleep(state["dc_delay"])
            if state["dc_fails"]:
                return self.send_error(500, "device_config fails")   # outside the lock: meanwhile, /estado answers and the session stays open
        with lock:
            expire()
            try:
                if u.path == "/cgi-bin/luci/;stok=/device_config" and q.get("form") == "config" and body.get("operation") == "read":
                    return self.reply({"success": True, "data": {"model": "Archer AXE75", "certification": state["certification"]}})
                if u.path == "/cgi-bin/luci/;stok=/login" and q.get("form") == "keys":
                    return self.reply({"success": True, "data": {"password": [format(PASS[0], "x"), format(PASS[1], "x")]}})
                if u.path == "/cgi-bin/luci/;stok=/login" and q.get("form") == "auth":
                    return self.reply({"success": True, "data": {"key": [format(SIGN[0], "x"), format(SIGN[1], "x")], "seq": state["seq"]}})
                if u.path == "/cgi-bin/luci/;stok=/login" and q.get("form") == "login":
                    return self.login(body)
                return self.inside(stok, u, q, body)
            except BadSignature as e:
                self.send_error(403, str(e))
            except (ValueError, KeyError) as e:
                self.send_error(400, str(e))

    def login(self, body):
        COUNTS["intentos"] += 1
        if state["login_403"]:
            raise BadSignature("the device rejects the login")
        f = signature(body["sign"]); key, iv = f["k"], f["i"]
        if not re.fullmatch(r"[0-9]{16}", key) or not re.fullmatch(r"[0-9]{16}", iv):
            raise ValueError("key or IV are not 16 digits")
        if not re.fullmatch(r"[0-9a-f]{64}" if mode("sha") else r"[0-9a-f]{32}", f.get("h", "")) or int(f.get("s", -1)) != state["seq"] + len(body["data"]):   # h is checked once inside
            raise BadSignature("signature that does not match")
        d = dict(urllib.parse.parse_qsl(aes(key, iv, body["data"].encode(), True).decode()))
        encrypted = lambda x: self.reply({"data": aes(key, iv, json.dumps(x).encode()).decode()})
        if time.time() < state["until"]:
            COUNTS["rechazados_bloqueado"] += 1
            return encrypted({"success": False, "errorcode": "exceeded max attempts", "data": {"failureCount": state["failures"], "attemptsAllowed": 0}})
        if decrypt_rsa(PASS, bytes.fromhex(d["password"])).decode() != PASSWORD:
            state["failures"] += 1; COUNTS["fallidos"] += 1
            if state["failures"] >= MAX_FAILURES:
                state["until"] = time.time() + LOCKOUT
                return encrypted({"success": False, "errorcode": "exceeded max attempts", "data": {"failureCount": state["failures"], "attemptsAllowed": 0}})
            return encrypted({"success": False, "errorcode": "login failed", "data": {"failureCount": state["failures"], "attemptsAllowed": MAX_FAILURES - state["failures"]}})
        if state["multiple"]:
            return encrypted({"success": False, "errorcode": "multiple login", "data": {}})
        if state["other"] or state["session"]:
            if d.get("confirm") != "true":
                COUNTS["conflictos"] += 1
                return encrypted({"success": False, "errorcode": "user conflict", "data": {}})
            COUNTS["expulsiones"] += 1; state["other"] = False   # what the collector must never do
        state["failures"] = 0; COUNTS["logins"] += 1; stok, cookie = secrets.token_hex(16), secrets.token_hex(16)
        state["session"] = {"stok": stok, "cookie": cookie, "k": key, "i": iv, "used": time.time()}
        self.reply({"data": aes(key, iv, json.dumps({"success": True, "data": {"stok": stok}}).encode()).decode()}, cookie)

    def inside(self, stok, u, q, body):
        s = state["session"]
        if not s or stok != s["stok"] or f"sysauth={s['cookie']}" not in (self.headers.get("Cookie") or ""):
            COUNTS["sin_sesion"] += 1; return self.reply({"success": False, "errorcode": "timeout"})
        h = hashlib.sha256(body["data"].encode()).hexdigest() if mode("sg") else account_hash()   # with SG, the hash of the data
        t = f"h={h}&s={state['seq'] + len(body['data'])}"
        expected = "".join(hmac.new(f"k={s['k']}&i={s['i']}".encode(), t[x:x + 53].encode(), hashlib.sha256).hexdigest() for x in range(0, len(t), 53))
        if not hmac.compare_digest(body["sign"], expected):
            raise BadSignature("signature that does not match")
        d = dict(urllib.parse.parse_qsl(aes(s["k"], s["i"], body["data"].encode(), True).decode())); s["used"] = time.time()
        encrypted = lambda x: self.reply({"data": aes(s["k"], s["i"], json.dumps(x).encode()).decode()})
        if u.path.endswith("/admin/smart_network") and q.get("form") == "game_accelerator" and d.get("operation") == "loadDevice":
            COUNTS["lecturas"] += 1; return encrypted({"success": True, "data": CLIENTS})
        if u.path.endswith("/admin/wireless") and d.get("operation") == "read":
            COUNTS["wireless"] += 1; b = (q.get("form") or "").removeprefix("wireless_")
            if b not in state["wifi"]:
                return encrypted({"success": False, "errorcode": "invalid form"})
            ssid, on = state["wifi"][b]
            return encrypted({"success": True, "data": {"ssid": ssid, "enable": "on" if on else "off", "encryption": "psk", "psk_key": state["psk"], "wpa_key": state["psk"] + "-wpa", "hidden": "off"}})
        if u.path.endswith("/admin/system") and q.get("form") == "logout" and d.get("operation") == "write":
            if state["logout_fails"]:
                COUNTS["logouts_fallidos"] += 1; return encrypted({"success": False, "errorcode": "unknown error"})
            COUNTS["logouts"] += 1; state["session"] = None; return encrypted({"success": True})
        raise ValueError(f"unknown {u.path}?{u.query} {d.get('operation')}")


class Control(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass

    def do_GET(self):
        with lock:
            expire()
            d = json.dumps(COUNTS | {"psk": state["psk"], "certificacion": state["certification"], "abierta": bool(state["session"]), "otra": state["other"], "bloqueado": time.time() < state["until"]}).encode()
        self.send_response(200); self.send_header("Content-Length", str(len(d))); self.end_headers(); self.wfile.write(d)

    def do_POST(self):
        u = urllib.parse.urlsplit(self.path); q = dict(urllib.parse.parse_qsl(u.query))
        with lock:
            if u.path == "/otra-sesion":
                state["other"] = q.get("abierta") == "1"
            elif u.path == "/bloquear":
                state["failures"], state["until"] = MAX_FAILURES, time.time() + LOCKOUT
            elif u.path == "/desbloquear":
                state["failures"], state["until"] = 0, 0.0
            elif u.path == "/logout-falla":
                state["logout_fails"] = q.get("activo") == "1"
            elif u.path == "/caducidad":
                state["expires"] = float(q["s"])
            elif u.path == "/lento":
                state["slow"] = float(q["s"])
            elif u.path == "/cerrar":
                state["session"] = None
            elif u.path == "/multiple-login":
                state["multiple"] = q.get("activo") == "1"
            elif u.path == "/wireless":
                state["wifi"][q["banda"]][1] = q.get("enable") == "1"
            elif u.path == "/device-config":
                state["dc_fails"] = q.get("falla") == "1"; state["dc_delay"] = float(q.get("tarda", 0))
            elif u.path == "/login-403":
                state["login_403"] = q.get("activo") == "1"
            elif u.path == "/certificacion":
                state["certification"] = [c for c in q.get("c", "").split(",") if c]
        self.do_GET()


page, control = http.server.ThreadingHTTPServer(("0.0.0.0", PORT), Page), http.server.ThreadingHTTPServer(("0.0.0.0", CONTROL), Control)
threading.Thread(target=control.serve_forever, daemon=True).start()
print(f"fake TP-Link on :{PORT} (control :{CONTROL})", flush=True)   # both are listening now
page.serve_forever()
