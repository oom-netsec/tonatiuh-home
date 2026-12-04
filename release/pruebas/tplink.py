"""El TP-Link del estudio (Archer AXE75, firmware 1.x) de mentira, para el ensayo (contrato 1.17). Solo biblioteca estándar y la orden openssl;
la RSA es de prueba, generada al arrancar; nada del JavaScript de TP-Link. Protocolo (lo que el recolector debe hablar):
  POST /cgi-bin/luci/;stok=/login?form=keys   operation=read → {"success":true,"data":{"password":[n,e]}}            (RSA de la contraseña)
  POST /cgi-bin/luci/;stok=/login?form=auth   operation=read → {"success":true,"data":{"key":[n,e],"seq":S}}          (RSA de la firma)
  POST /cgi-bin/luci/;stok=/login?form=login  sign=…&data=…  → {"data": AES({"success":true,"data":{"stok":…}})} + cookie sysauth
       data = AES-128-CBC(PKCS7, clave e IV: 16 dígitos ASCII del cliente) de «password=<hex RSA-PKCS1v1.5(contraseña)>&operation=login»
       sign = RSA-PKCS1v1.5 de cada trozo de 53 caracteres de «k=<clave>&i=<iv>&h=<md5(usuario+contraseña)>&s=<S + len(data)>», en hex seguido
       después del login: sign = HMAC-SHA256 (llave «k=<clave>&i=<iv>») de cada trozo de 53 caracteres de «h=<md5>&s=<S + len(data)>», en hex seguido
       errores: «user conflict» (hay otra sesión: solo «&confirm=true» la expulsa), «login failed» y, a los 10, «exceeded max attempts» por 2 h
  POST /cgi-bin/luci/;stok=<stok>/admin/smart_network?form=game_accelerator   operation=loadDevice → la lista de equipos (cifrada)
  POST /cgi-bin/luci/;stok=<stok>/admin/system?form=logout                    operation=write
  POST /cgi-bin/luci/;stok=<stok>/admin/wireless?form=wireless_2g|wireless_5g operation=read → ssid, enable y una psk_key y wpa_key DE MENTIRA (1.19);
       sin 6 GHz ni segundo 5 GHz: success false. En loadDevice: txrate y rxrate en kbps, onlineTime en segundos, download/uploadSpeed en bytes/s (número o cadena)
Certificación (1.18; POST /cgi-bin/luci/;stok=/device_config?form=config, operation=read, sin cifrar: data.certification): con «IMDA TS RG-SEC»,
«SG CLS L1 STAGE2» o «EU CE RED», h es SHA256 en vez de MD5; solo con «SG CLS L1 STAGE2», la firma del login va con RSA-OAEP (SHA-1, MGF1-SHA1, sin etiqueta)
y, tras el login, h = SHA256(data en base64). Si la firma no cuadra, HTTP 403, como el aparato de la casa.
Una sola sesión de administrador a la vez, como el de verdad: quien no sale deja ocupado al siguiente.
Una sesión sin uso caduca a los 30 min (como la página), y un logout puede fallar: entonces la sesión sigue abierta hasta que caduque.
Control del ensayo (otro puerto): GET /estado (cuentas), POST /otra-sesion?abierta=1|0, /bloquear, /desbloquear, /logout-falla?activo=1|0, /caducidad?s=N,
/lento?s=N (la lectura tarda N s, con la sesión abierta), /cerrar (la sesión de quien murió dentro se va), /certificacion?c=A,B (las del aparato), /login-403?activo=1|0 (todo login da 403),
/multiple-login?activo=1|0 (todo login da «multiple login»: el aparato vio entradas simultáneas) y /device-config?falla=1|0&tarda=N (500, o tarda N s)
y /wireless?banda=2g|5g&enable=0|1. GET /estado da también la psk de mentira, para buscarla en lo que produce el recolector.
Uso: tplink.py [puerto] [puerto de control] [contraseña] [certificaciones, separadas por comas]   (usuario admin)"""
import base64, hashlib, hmac, http.server, json, os, re, secrets, subprocess, sys, threading, time, urllib.parse

PUERTO, CONTROL = int(sys.argv[1]) if len(sys.argv) > 1 else 80, int(sys.argv[2]) if len(sys.argv) > 2 else 8081
USUARIO, CLAVE = "admin", sys.argv[3] if len(sys.argv) > 3 else "clave-de-ensayo"
MAXIMO, BLOQUEO = 10, 2 * 3600
CLIENTES = [   # lo que da loadDevice; el recolector quita los desconectados y los sin IP
    {"mac": "00-00-5E-00-53-01", "ip": "198.51.100.101", "deviceName": "laptop-estudio", "deviceType": "pc", "deviceTag": "5G", "isGuest": False, "online": True, "uploadSpeed": 1200, "downloadSpeed": 54000, "trafficUsage": 734003200, "onlineTime": 5400, "txrate": 866700, "rxrate": 650000},
    {"mac": "00-00-5E-00-53-02", "ip": "198.51.100.102", "deviceName": "telefono", "deviceType": "phone", "deviceTag": "2.4G", "isGuest": False, "online": True, "uploadSpeed": 300, "downloadSpeed": 2100, "trafficUsage": 10485760, "onlineTime": "900", "txrate": "144400", "rxrate": "72200"},
    {"mac": "00-00-5E-00-53-03", "ip": "198.51.100.103", "deviceName": "impresora-estudio", "deviceType": "other", "deviceTag": "wired", "isGuest": False, "online": True, "uploadSpeed": 0, "downloadSpeed": 0, "trafficUsage": 2048, "onlineTime": 86400, "txrate": "", "rxrate": -1},
    {"mac": "00-00-5E-00-53-04", "ip": "198.51.100.200", "deviceName": "visita", "deviceType": "phone", "deviceTag": "5G", "isGuest": True, "online": True, "uploadSpeed": 10, "downloadSpeed": 90, "trafficUsage": 4096, "onlineTime": 60},
    {"mac": "00-00-5E-00-53-05", "ip": "198.51.100.105", "deviceName": "apagado", "deviceType": "pc", "deviceTag": "5G", "isGuest": False, "online": False, "uploadSpeed": 0, "downloadSpeed": 0, "trafficUsage": 0, "onlineTime": 0},
    {"mac": "00-00-5E-00-53-07", "ip": "198.51.100.107", "deviceName": "dormido", "deviceType": "phone", "deviceTag": "offline", "isGuest": False, "online": True, "uploadSpeed": 0, "downloadSpeed": 0, "trafficUsage": 0, "onlineTime": 0},
    {"mac": "00-00-5E-00-53-06", "ip": "0.0.0.0", "deviceName": "sin-ip", "deviceType": "other", "deviceTag": "2.4G", "isGuest": False, "online": True, "uploadSpeed": 0, "downloadSpeed": 0, "trafficUsage": 0, "onlineTime": 5},
]


def rsa():   # n, e, d de una RSA de 1024 bits recién generada
    pem = subprocess.run(["openssl", "genrsa", "1024"], capture_output=True, check=True).stdout
    t = subprocess.run(["openssl", "rsa", "-noout", "-text"], input=pem, capture_output=True, check=True).stdout.decode()
    num = lambda n: int(re.sub(r"[\s:]", "", re.search(n + r":\s*\n((?:\s+[0-9a-f:]+\n)+)", t)[1]), 16)
    return num("modulus"), int(re.search(r"publicExponent: (\d+)", t)[1]), num("privateExponent")


def descifrar_rsa(llave, c):   # PKCS#1 v1.5
    n, _, d = llave; k = (n.bit_length() + 7) // 8
    m = pow(int.from_bytes(c, "big"), d, n).to_bytes(k, "big")
    if m[:2] != b"\x00\x02" or b"\x00" not in m[2:]:
        raise ValueError("relleno RSA malo")
    return m[m.index(b"\x00", 2) + 1:]


def mgf1(semilla, largo):
    return b"".join(hashlib.sha1(semilla + i.to_bytes(4, "big")).digest() for i in range((largo + 19) // 20))[:largo]


def descifrar_oaep(llave, c):   # RSA-OAEP, SHA-1 y MGF1-SHA1, etiqueta vacía
    n, _, d = llave; k = (n.bit_length() + 7) // 8
    em = pow(int.from_bytes(c, "big"), d, n).to_bytes(k, "big"); ms, mdb = em[1:21], em[21:]
    semilla = bytes(a ^ b for a, b in zip(ms, mgf1(mdb, 20))); db = bytes(a ^ b for a, b in zip(mdb, mgf1(semilla, k - 21)))
    resto = db[20:].lstrip(b"\x00")
    if em[0] != 0 or db[:20] != hashlib.sha1(b"").digest() or not resto.startswith(b"\x01"):
        raise FirmaMala("relleno OAEP malo")
    return resto[1:]


class FirmaMala(ValueError):   # el aparato contesta 403
    pass


def aes(clave, iv, datos, descifrar=False):
    o = ["openssl", "enc", "-aes-128-cbc", "-K", clave.encode().hex(), "-iv", iv.encode().hex(), "-base64", "-A"] + (["-d"] if descifrar else [])
    r = subprocess.run(o, input=datos, capture_output=True)
    if r.returncode:
        raise ValueError("AES malo")
    return r.stdout


PASS, FIRMA = rsa(), rsa()
CUENTAS = {"wireless": 0, "device_config": 0, "intentos": 0, "logins": 0, "logouts": 0, "logouts_fallidos": 0, "lecturas": 0, "conflictos": 0, "expulsiones": 0, "fallidos": 0, "rechazados_bloqueado": 0, "sin_sesion": 0}
CERT = {"sha": ("IMDA TS RG-SEC", "SG CLS L1 STAGE2", "EU CE RED"), "sg": ("SG CLS L1 STAGE2",)}
estado = {"certificacion": (sys.argv[4] if len(sys.argv) > 4 else "US FCC").split(","), "otra": False, "sesion": None, "fallas": 0, "hasta": 0.0, "seq": secrets.randbelow(1 << 30), "caduca": 1800.0, "logout_falla": False, "lento": 0.0, "login_403": False, "multiple": False, "dc_falla": False, "dc_tarda": 0.0,
          "psk": "psk-de-mentira-" + secrets.token_hex(8), "wifi": {"2g": ["Estudio-2G", True], "5g": ["Estudio-5G", True]}}


def caducar():   # una sesión sin uso se cierra sola
    if estado["sesion"] and time.time() - estado["sesion"]["uso"] > estado["caduca"]:
        estado["sesion"] = None
candado = threading.Lock()


def modo(m): return any(c in estado["certificacion"] for c in CERT[m])


def hash_cuenta(): return (hashlib.sha256 if modo("sha") else hashlib.md5)((USUARIO + CLAVE).encode()).hexdigest()


def firma(sign):   # el texto firmado del login, de sus trozos (PKCS#1 v1.5, u OAEP con SG)
    k = (FIRMA[0].bit_length() + 7) // 8
    try:
        b = bytes.fromhex(sign)
        if not b or len(b) % k:
            raise ValueError
        t = b"".join((descifrar_oaep if modo("sg") else descifrar_rsa)(FIRMA, b[i:i + k]) for i in range(0, len(b), k)).decode()
    except ValueError:
        raise FirmaMala("firma que no se descifra") from None
    return dict(urllib.parse.parse_qsl(t, keep_blank_values=True))


class Pagina(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass

    def responder(self, cuerpo, galleta=None):
        d = json.dumps(cuerpo).encode(); self.send_response(200); self.send_header("Content-Type", "application/json")
        if galleta:
            self.send_header("Set-Cookie", f"sysauth={galleta}; path=/cgi-bin/luci/; HttpOnly")
        self.send_header("Content-Length", str(len(d))); self.end_headers(); self.wfile.write(d)

    def do_POST(self):
        u = urllib.parse.urlsplit(self.path); q = dict(urllib.parse.parse_qsl(u.query))
        cuerpo = dict(urllib.parse.parse_qsl(self.rfile.read(int(self.headers.get("Content-Length") or 0)).decode(), keep_blank_values=True))
        stok = (re.match(r"/cgi-bin/luci/;stok=([0-9a-f]*)/", u.path) or [None, None])[1]
        if u.path.endswith("/admin/smart_network"):
            time.sleep(estado["lento"])
        if u.path == "/cgi-bin/luci/;stok=/device_config":   # fuera del candado, como la lectura lenta
            CUENTAS["device_config"] += 1; time.sleep(estado["dc_tarda"])
            if estado["dc_falla"]:
                return self.send_error(500, "device_config falla")   # fuera del candado: mientras, /estado contesta y la sesión sigue abierta
        with candado:
            caducar()
            try:
                if u.path == "/cgi-bin/luci/;stok=/device_config" and q.get("form") == "config" and cuerpo.get("operation") == "read":
                    return self.responder({"success": True, "data": {"model": "Archer AXE75", "certification": estado["certificacion"]}})
                if u.path == "/cgi-bin/luci/;stok=/login" and q.get("form") == "keys":
                    return self.responder({"success": True, "data": {"password": [format(PASS[0], "x"), format(PASS[1], "x")]}})
                if u.path == "/cgi-bin/luci/;stok=/login" and q.get("form") == "auth":
                    return self.responder({"success": True, "data": {"key": [format(FIRMA[0], "x"), format(FIRMA[1], "x")], "seq": estado["seq"]}})
                if u.path == "/cgi-bin/luci/;stok=/login" and q.get("form") == "login":
                    return self.entrar(cuerpo)
                return self.adentro(stok, u, q, cuerpo)
            except FirmaMala as e:
                self.send_error(403, str(e))
            except (ValueError, KeyError) as e:
                self.send_error(400, str(e))

    def entrar(self, cuerpo):
        CUENTAS["intentos"] += 1
        if estado["login_403"]:
            raise FirmaMala("el aparato rechaza el login")
        f = firma(cuerpo["sign"]); clave, iv = f["k"], f["i"]
        if not re.fullmatch(r"[0-9]{16}", clave) or not re.fullmatch(r"[0-9]{16}", iv):
            raise ValueError("clave o IV no son 16 dígitos")
        if not re.fullmatch(r"[0-9a-f]{64}" if modo("sha") else r"[0-9a-f]{32}", f.get("h", "")) or int(f.get("s", -1)) != estado["seq"] + len(cuerpo["data"]):   # h se comprueba ya adentro
            raise FirmaMala("firma que no casa")
        d = dict(urllib.parse.parse_qsl(aes(clave, iv, cuerpo["data"].encode(), True).decode()))
        cifrado = lambda x: self.responder({"data": aes(clave, iv, json.dumps(x).encode()).decode()})
        if time.time() < estado["hasta"]:
            CUENTAS["rechazados_bloqueado"] += 1
            return cifrado({"success": False, "errorcode": "exceeded max attempts", "data": {"failureCount": estado["fallas"], "attemptsAllowed": 0}})
        if descifrar_rsa(PASS, bytes.fromhex(d["password"])).decode() != CLAVE:
            estado["fallas"] += 1; CUENTAS["fallidos"] += 1
            if estado["fallas"] >= MAXIMO:
                estado["hasta"] = time.time() + BLOQUEO
                return cifrado({"success": False, "errorcode": "exceeded max attempts", "data": {"failureCount": estado["fallas"], "attemptsAllowed": 0}})
            return cifrado({"success": False, "errorcode": "login failed", "data": {"failureCount": estado["fallas"], "attemptsAllowed": MAXIMO - estado["fallas"]}})
        if estado["multiple"]:
            return cifrado({"success": False, "errorcode": "multiple login", "data": {}})
        if estado["otra"] or estado["sesion"]:
            if d.get("confirm") != "true":
                CUENTAS["conflictos"] += 1
                return cifrado({"success": False, "errorcode": "user conflict", "data": {}})
            CUENTAS["expulsiones"] += 1; estado["otra"] = False   # lo que el recolector nunca debe hacer
        estado["fallas"] = 0; CUENTAS["logins"] += 1; stok, galleta = secrets.token_hex(16), secrets.token_hex(16)
        estado["sesion"] = {"stok": stok, "galleta": galleta, "k": clave, "i": iv, "uso": time.time()}
        self.responder({"data": aes(clave, iv, json.dumps({"success": True, "data": {"stok": stok}}).encode()).decode()}, galleta)

    def adentro(self, stok, u, q, cuerpo):
        s = estado["sesion"]
        if not s or stok != s["stok"] or f"sysauth={s['galleta']}" not in (self.headers.get("Cookie") or ""):
            CUENTAS["sin_sesion"] += 1; return self.responder({"success": False, "errorcode": "timeout"})
        h = hashlib.sha256(cuerpo["data"].encode()).hexdigest() if modo("sg") else hash_cuenta()   # con SG, el hash de los datos
        t = f"h={h}&s={estado['seq'] + len(cuerpo['data'])}"
        esperada = "".join(hmac.new(f"k={s['k']}&i={s['i']}".encode(), t[x:x + 53].encode(), hashlib.sha256).hexdigest() for x in range(0, len(t), 53))
        if not hmac.compare_digest(cuerpo["sign"], esperada):
            raise FirmaMala("firma que no casa")
        d = dict(urllib.parse.parse_qsl(aes(s["k"], s["i"], cuerpo["data"].encode(), True).decode())); s["uso"] = time.time()
        cifrado = lambda x: self.responder({"data": aes(s["k"], s["i"], json.dumps(x).encode()).decode()})
        if u.path.endswith("/admin/smart_network") and q.get("form") == "game_accelerator" and d.get("operation") == "loadDevice":
            CUENTAS["lecturas"] += 1; return cifrado({"success": True, "data": CLIENTES})
        if u.path.endswith("/admin/wireless") and d.get("operation") == "read":
            CUENTAS["wireless"] += 1; b = (q.get("form") or "").removeprefix("wireless_")
            if b not in estado["wifi"]:
                return cifrado({"success": False, "errorcode": "invalid form"})
            ssid, on = estado["wifi"][b]
            return cifrado({"success": True, "data": {"ssid": ssid, "enable": "on" if on else "off", "encryption": "psk", "psk_key": estado["psk"], "wpa_key": estado["psk"] + "-wpa", "hidden": "off"}})
        if u.path.endswith("/admin/system") and q.get("form") == "logout" and d.get("operation") == "write":
            if estado["logout_falla"]:
                CUENTAS["logouts_fallidos"] += 1; return cifrado({"success": False, "errorcode": "unknown error"})
            CUENTAS["logouts"] += 1; estado["sesion"] = None; return cifrado({"success": True})
        raise ValueError(f"no sé {u.path}?{u.query} {d.get('operation')}")


class Control(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass

    def do_GET(self):
        with candado:
            caducar()
            d = json.dumps(CUENTAS | {"psk": estado["psk"], "certificacion": estado["certificacion"], "abierta": bool(estado["sesion"]), "otra": estado["otra"], "bloqueado": time.time() < estado["hasta"]}).encode()
        self.send_response(200); self.send_header("Content-Length", str(len(d))); self.end_headers(); self.wfile.write(d)

    def do_POST(self):
        u = urllib.parse.urlsplit(self.path); q = dict(urllib.parse.parse_qsl(u.query))
        with candado:
            if u.path == "/otra-sesion":
                estado["otra"] = q.get("abierta") == "1"
            elif u.path == "/bloquear":
                estado["fallas"], estado["hasta"] = MAXIMO, time.time() + BLOQUEO
            elif u.path == "/desbloquear":
                estado["fallas"], estado["hasta"] = 0, 0.0
            elif u.path == "/logout-falla":
                estado["logout_falla"] = q.get("activo") == "1"
            elif u.path == "/caducidad":
                estado["caduca"] = float(q["s"])
            elif u.path == "/lento":
                estado["lento"] = float(q["s"])
            elif u.path == "/cerrar":
                estado["sesion"] = None
            elif u.path == "/multiple-login":
                estado["multiple"] = q.get("activo") == "1"
            elif u.path == "/wireless":
                estado["wifi"][q["banda"]][1] = q.get("enable") == "1"
            elif u.path == "/device-config":
                estado["dc_falla"] = q.get("falla") == "1"; estado["dc_tarda"] = float(q.get("tarda", 0))
            elif u.path == "/login-403":
                estado["login_403"] = q.get("activo") == "1"
            elif u.path == "/certificacion":
                estado["certificacion"] = [c for c in q.get("c", "").split(",") if c]
        self.do_GET()


pagina, control = http.server.ThreadingHTTPServer(("0.0.0.0", PUERTO), Pagina), http.server.ThreadingHTTPServer(("0.0.0.0", CONTROL), Control)
threading.Thread(target=control.serve_forever, daemon=True).start()
print(f"TP-Link de mentira en :{PUERTO} (control :{CONTROL})", flush=True)   # ya escuchan los dos
pagina.serve_forever()
