"""El TP-Link de mentira (tplink.py) con un cliente que habla su protocolo: entra, lee y sale; con otra sesión dice «user conflict» y solo
«confirm=true» la expulsa (y lo cuenta); quien no sale deja ocupado al siguiente; a los 10 fallos, «exceeded max attempts» aunque la contraseña sea buena."""
import hashlib, hmac, http.client, json, os, pathlib, random, re, secrets, socket, subprocess, sys, time, unittest, urllib.parse

SIM = pathlib.Path(__file__).resolve().parent / "tplink.py"


def libre():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0)); return s.getsockname()[1]


def aes(clave, iv, datos, descifrar=False):
    o = ["openssl", "enc", "-aes-128-cbc", "-K", clave.encode().hex(), "-iv", iv.encode().hex(), "-base64", "-A"] + (["-d"] if descifrar else [])
    return subprocess.run(o, input=datos, capture_output=True, check=True).stdout


def mgf1(semilla, largo):
    return b"".join(hashlib.sha1(semilla + i.to_bytes(4, "big")).digest() for i in range((largo + 19) // 20))[:largo]


def oaep(n, e, m):   # RSA-OAEP con SHA-1 y MGF1-SHA1, etiqueta vacía (el modo «SG CLS L1 STAGE2»)
    k = (n.bit_length() + 7) // 8; db = hashlib.sha1(b"").digest() + bytes(k - len(m) - 42) + b"\x01" + m; semilla = os.urandom(20)
    mdb = bytes(a ^ b for a, b in zip(db, mgf1(semilla, k - 21))); ms = bytes(a ^ b for a, b in zip(semilla, mgf1(mdb, 20)))
    return pow(int.from_bytes(b"\x00" + ms + mdb, "big"), e, n).to_bytes(k, "big")


def rsa(n, e, m):   # PKCS#1 v1.5, cifrar
    k = (n.bit_length() + 7) // 8; relleno = bytes(random.randint(1, 255) for _ in range(k - 3 - len(m)))
    return pow(int.from_bytes(b"\x00\x02" + relleno + b"\x00" + m, "big"), e, n).to_bytes(k, "big")


class Cliente:
    def __init__(self, puerto, contrasena="clave-de-ensayo", sg=False):   # sg: el modo «SG CLS L1 STAGE2» (SHA256, OAEP y el hash de los datos)
        self.p, self.c, self.sg = puerto, contrasena, sg; self.galleta = self.stok = None

    def post(self, ruta, cuerpo):
        h = http.client.HTTPConnection("127.0.0.1", self.p, timeout=10)
        h.request("POST", ruta, urllib.parse.urlencode(cuerpo), {"Content-Type": "application/x-www-form-urlencoded"} | ({"Cookie": f"sysauth={self.galleta}"} if self.galleta else {}))
        r = h.getresponse(); d = r.read(); g = re.search(r"sysauth=([0-9a-f]+)", r.headers.get("Set-Cookie") or "")
        self.galleta = g[1] if g else self.galleta
        return r.status, json.loads(d) if r.status == 200 else d

    def firmado(self, ruta, texto, primero=False):
        datos = aes(self.k, self.i, texto.encode()).decode()
        h = hashlib.sha256(datos.encode()).hexdigest() if self.sg and not primero else (hashlib.sha256 if self.sg else hashlib.md5)(("admin" + self.c).encode()).hexdigest()
        f = (f"k={self.k}&i={self.i}&" if primero else "") + f"h={h}&s={self.seq + len(datos)}"
        trozos = [f[x:x + 53] for x in range(0, len(f), 53)]   # los de la página: 53 caracteres
        if primero:   # el login, con RSA; lo demás, HMAC-SHA256 con «k=…&i=…» de llave (lo que hace la página del aparato)
            sign = "".join((oaep if self.sg else rsa)(*self.firma, t.encode()).hex() for t in trozos)
        else:
            sign = "".join(hmac.new(f"k={self.k}&i={self.i}".encode(), t.encode(), hashlib.sha256).hexdigest() for t in trozos)
        st, r = self.post(ruta, {"sign": sign, "data": datos})
        if st == 403:
            return {"http": 403}
        return json.loads(aes(self.k, self.i, r["data"].encode(), True)) if st == 200 and "data" in r and isinstance(r["data"], str) else r

    def entrar(self, confirmar=False):
        _, r = self.post("/cgi-bin/luci/;stok=/login?form=keys", {"operation": "read"}); pn, pe = (int(x, 16) for x in r["data"]["password"])
        _, r = self.post("/cgi-bin/luci/;stok=/login?form=auth", {"operation": "read"}); self.firma = tuple(int(x, 16) for x in r["data"]["key"]); self.seq = r["data"]["seq"]
        self.k, self.i = (str(secrets.randbelow(10 ** 16)).zfill(16) for _ in range(2))
        r = self.firmado("/cgi-bin/luci/;stok=/login?form=login", f"password={rsa(pn, pe, self.c.encode()).hex()}&operation=login&confirm=" + ("true" if confirmar else "false"), True)
        if r.get("success"):
            self.stok = r["data"]["stok"]
        return r

    def clientes(self): return self.firmado(f"/cgi-bin/luci/;stok={self.stok}/admin/smart_network?form=game_accelerator", "operation=loadDevice")
    def salir(self): return self.firmado(f"/cgi-bin/luci/;stok={self.stok}/admin/system?form=logout", "operation=write")


class T(unittest.TestCase):
    def setUp(self):
        self.p, self.cp = libre(), libre()
        self.sim = subprocess.Popen([sys.executable, "-I", SIM, str(self.p), str(self.cp)], stdout=subprocess.PIPE, text=True); self.sim.stdout.readline()
        self.addCleanup(self.sim.stdout.close); self.addCleanup(self.sim.wait); self.addCleanup(self.sim.kill)

    def test_certificado_sg(self):   # device_config dice la certificación; con SG: SHA256, OAEP y el hash de los datos; si la firma no cuadra, 403
        h = http.client.HTTPConnection("127.0.0.1", self.p, timeout=5); h.request("POST", "/cgi-bin/luci/;stok=/device_config?form=config", "operation=read", {"Content-Type": "application/x-www-form-urlencoded"})
        self.assertNotIn("SG CLS L1 STAGE2", json.loads(h.getresponse().read())["data"]["certification"])
        self.assertEqual(Cliente(self.p, sg=True).entrar().get("http"), 403)   # el modo nuevo contra uno viejo
        self.control("/certificacion?c=US+FCC,SG+CLS+L1+STAGE2", "POST")
        h = http.client.HTTPConnection("127.0.0.1", self.p, timeout=5); h.request("POST", "/cgi-bin/luci/;stok=/device_config?form=config", "operation=read", {"Content-Type": "application/x-www-form-urlencoded"})
        self.assertEqual(json.loads(h.getresponse().read())["data"]["certification"], ["US FCC", "SG CLS L1 STAGE2"])
        self.assertEqual(Cliente(self.p).entrar().get("http"), 403); self.assertEqual(self.control()["logins"], 0)   # el lector viejo: 403, como en la casa
        c = Cliente(self.p, sg=True); self.assertTrue(c.entrar()["success"]); d = c.clientes(); self.assertTrue(d["success"]); self.assertEqual(len(d["data"]), 7)
        self.assertTrue(c.salir()["success"]); e = self.control(); self.assertEqual((e["logins"], e["logouts"], e["lecturas"]), (1, 1, 1))
        c = Cliente(self.p, sg=True); c.entrar(); c.sg = False; self.assertEqual(c.clientes().get("http"), 403)   # tras el login, sin el hash de los datos: 403

    def test_login_403(self):   # el aparato rechaza el login con un 403 (como el de la casa con el lector viejo): se cuenta cada intento
        self.control("/login-403?activo=1", "POST"); self.assertEqual(Cliente(self.p).entrar().get("http"), 403)
        e = self.control(); self.assertEqual((e["intentos"], e["logins"]), (1, 0)); self.assertEqual(e["certificacion"], ["US FCC"])
        self.control("/login-403?activo=0", "POST"); self.assertTrue(Cliente(self.p).entrar()["success"]); self.assertEqual(self.control()["intentos"], 2)

    def test_multiple_login(self):   # el aparato vio entradas simultáneas: «multiple login» (un bloqueo para quien lo lee)
        self.control("/multiple-login?activo=1", "POST"); self.assertEqual(Cliente(self.p).entrar()["errorcode"], "multiple login"); self.assertEqual(self.control()["logins"], 0)
        self.control("/multiple-login?activo=0", "POST"); self.assertTrue(Cliente(self.p).entrar()["success"])

    def test_device_config_pasajero(self):   # device_config que tarda o da 500; se cuenta cada vez que se pide
        pedir = lambda: (lambda h: (h.request("POST", "/cgi-bin/luci/;stok=/device_config?form=config", "operation=read", {"Content-Type": "application/x-www-form-urlencoded"}), h.getresponse().status)[1])(http.client.HTTPConnection("127.0.0.1", self.p, timeout=10))
        self.control("/device-config?falla=1", "POST"); self.assertEqual(pedir(), 500)
        self.control("/device-config?falla=0&tarda=1", "POST"); t = time.monotonic(); self.assertEqual(pedir(), 200); self.assertGreaterEqual(time.monotonic() - t, 1)
        self.assertEqual(self.control()["device_config"], 2)

    def test_wireless_y_tasas(self):   # 1.19: la configuración Wi-Fi por banda (con una contraseña de mentira) y las tasas de cada cliente
        c = Cliente(self.p); c.entrar(); psk = self.control()["psk"]; self.assertTrue(psk.startswith("psk-de-mentira-"))
        w = c.firmado(f"/cgi-bin/luci/;stok={c.stok}/admin/wireless?form=wireless_2g", "operation=read"); self.assertEqual((w["data"]["ssid"], w["data"]["enable"], w["data"]["psk_key"]), ("Estudio-2G", "on", psk))
        w = c.firmado(f"/cgi-bin/luci/;stok={c.stok}/admin/wireless?form=wireless_5g", "operation=read"); self.assertEqual(w["data"]["ssid"], "Estudio-5G"); self.assertIn("wpa_key", w["data"])
        self.assertFalse(c.firmado(f"/cgi-bin/luci/;stok={c.stok}/admin/wireless?form=wireless_6g", "operation=read")["success"])   # esta no tiene 6 GHz
        self.control("/wireless?banda=5g&enable=0", "POST"); self.assertEqual(c.firmado(f"/cgi-bin/luci/;stok={c.stok}/admin/wireless?form=wireless_5g", "operation=read")["data"]["enable"], "off")
        d = {x["mac"]: x for x in c.clientes()["data"]}; uno = d["00-00-5E-00-53-01"]
        self.assertEqual((uno["txrate"], uno["rxrate"], uno["onlineTime"], uno["downloadSpeed"]), (866700, 650000, 5400, 54000))
        self.assertIsInstance(d["00-00-5E-00-53-02"]["txrate"], str); self.assertIsInstance(d["00-00-5E-00-53-02"]["onlineTime"], str)   # su página los da como cadena a veces
        self.assertEqual(self.control()["wireless"], 4); c.salir()

    def control(self, ruta="/estado", m="GET"):
        h = http.client.HTTPConnection("127.0.0.1", self.cp, timeout=5); h.request(m, ruta); return json.loads(h.getresponse().read())

    def test_entra_lee_y_sale(self):
        c = Cliente(self.p); self.assertTrue(c.entrar()["success"])
        d = c.clientes(); self.assertTrue(d["success"]); self.assertEqual(len(d["data"]), 7); self.assertIn("00-00-5E-00-53-01", [x["mac"] for x in d["data"]])
        self.assertTrue(c.salir()["success"]); e = self.control()
        self.assertEqual((e["logins"], e["lecturas"], e["logouts"], e["abierta"], e["expulsiones"]), (1, 1, 1, False, 0))
        self.assertTrue(Cliente(self.p).entrar()["success"])   # salió: el siguiente entra

    def test_quien_no_sale_deja_ocupado(self):
        c = Cliente(self.p); c.entrar(); c.clientes()
        self.assertEqual(Cliente(self.p).entrar()["errorcode"], "user conflict")

    def test_otra_sesion_no_se_expulsa(self):
        self.control("/otra-sesion?abierta=1", "POST")
        self.assertEqual(Cliente(self.p).entrar()["errorcode"], "user conflict"); e = self.control(); self.assertEqual((e["conflictos"], e["expulsiones"], e["otra"]), (1, 0, True))
        self.assertTrue(Cliente(self.p).entrar(confirmar=True)["success"]); e = self.control(); self.assertEqual((e["expulsiones"], e["otra"]), (1, False))   # lo que nunca debe hacer

    def test_bloqueo(self):
        for n in range(1, 10):
            r = Cliente(self.p, "mala").entrar(); self.assertEqual((r["errorcode"], r["data"]["attemptsAllowed"]), ("login failed", 10 - n))
        self.assertEqual(Cliente(self.p, "mala").entrar()["errorcode"], "exceeded max attempts")
        self.assertEqual(Cliente(self.p).entrar()["errorcode"], "exceeded max attempts"); self.assertEqual(self.control()["rechazados_bloqueado"], 1)
        self.control("/desbloquear", "POST"); self.assertTrue(Cliente(self.p).entrar()["success"])
        self.control("/bloquear", "POST"); self.assertTrue(self.control()["bloqueado"])

    def test_logout_que_falla(self):   # la sesión queda abierta hasta que caduque: mientras, el siguiente choca con ella
        self.control("/logout-falla?activo=1", "POST"); self.control("/caducidad?s=2", "POST")
        c = Cliente(self.p); c.entrar(); self.assertNotEqual(c.salir().get("success"), True); e = self.control(); self.assertEqual((e["abierta"], e["logouts"], e["logouts_fallidos"]), (True, 0, 1))
        self.assertEqual(Cliente(self.p).entrar()["errorcode"], "user conflict")
        time.sleep(2.5); self.assertFalse(self.control()["abierta"]); self.control("/logout-falla?activo=0", "POST")
        c = Cliente(self.p); self.assertTrue(c.entrar()["success"]); self.assertTrue(c.salir()["success"])

    def test_lento_y_cerrar(self):   # para el ensayo: una lectura que tarda (la sesión sigue abierta mientras) y cerrar la sesión de un muerto
        self.control("/lento?s=1", "POST"); c = Cliente(self.p); c.entrar(); t = time.monotonic(); c.clientes(); self.assertGreaterEqual(time.monotonic() - t, 1)
        self.control("/cerrar", "POST"); e = self.control(); self.assertFalse(e["abierta"]); self.assertTrue(Cliente(self.p).entrar()["success"])

    def test_contrasena_mala_cuenta(self):
        r = Cliente(self.p, "mala").entrar(); self.assertEqual(r["errorcode"], "login failed"); self.assertEqual(self.control()["fallidos"], 1)

    def test_sin_sesion_o_firma_mala(self):
        c = Cliente(self.p); c.entrar(); s = c.stok; c.salir(); c.stok = s
        self.assertEqual(c.clientes().get("errorcode"), "timeout")   # tras salir, su stok ya no sirve
        c = Cliente(self.p); c.entrar(); c.c = "otra"; r = c.clientes(); self.assertFalse(isinstance(r, dict) and r.get("success"), r)   # firma con otra contraseña: 400


unittest.main()
