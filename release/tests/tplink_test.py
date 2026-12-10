"""The fake TP-Link (tplink.py) with a client that speaks its protocol: it logs in, reads and logs out; with another session open it says «user conflict»
and only «confirm=true» kicks it out (and counts it); whoever does not log out keeps the next one locked out; after 10 failures, «exceeded max attempts» even with the right password."""
import hashlib, hmac, http.client, json, os, pathlib, random, re, secrets, socket, subprocess, sys, time, unittest, urllib.parse

SIM = pathlib.Path(__file__).resolve().parent / "tplink.py"


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0)); return s.getsockname()[1]


def aes(key, iv, data, decrypt=False):
    o = ["openssl", "enc", "-aes-128-cbc", "-K", key.encode().hex(), "-iv", iv.encode().hex(), "-base64", "-A"] + (["-d"] if decrypt else [])
    return subprocess.run(o, input=data, capture_output=True, check=True).stdout


def mgf1(seed, length):
    return b"".join(hashlib.sha1(seed + i.to_bytes(4, "big")).digest() for i in range((length + 19) // 20))[:length]


def oaep(n, e, m):   # RSA-OAEP with SHA-1 and MGF1-SHA1, empty label (the «SG CLS L1 STAGE2» mode)
    k = (n.bit_length() + 7) // 8; db = hashlib.sha1(b"").digest() + bytes(k - len(m) - 42) + b"\x01" + m; seed = os.urandom(20)
    mdb = bytes(a ^ b for a, b in zip(db, mgf1(seed, k - 21))); ms = bytes(a ^ b for a, b in zip(seed, mgf1(mdb, 20)))
    return pow(int.from_bytes(b"\x00" + ms + mdb, "big"), e, n).to_bytes(k, "big")


def rsa(n, e, m):   # PKCS#1 v1.5, encrypt
    k = (n.bit_length() + 7) // 8; padding = bytes(random.randint(1, 255) for _ in range(k - 3 - len(m)))
    return pow(int.from_bytes(b"\x00\x02" + padding + b"\x00" + m, "big"), e, n).to_bytes(k, "big")


class Client:
    def __init__(self, port, password="clave-de-ensayo", sg=False):   # sg: the «SG CLS L1 STAGE2» mode (SHA256, OAEP and the hash of the data)
        self.p, self.c, self.sg = port, password, sg; self.cookie = self.stok = None

    def post(self, path, body):
        h = http.client.HTTPConnection("127.0.0.1", self.p, timeout=10)
        h.request("POST", path, urllib.parse.urlencode(body), {"Content-Type": "application/x-www-form-urlencoded"} | ({"Cookie": f"sysauth={self.cookie}"} if self.cookie else {}))
        r = h.getresponse(); d = r.read(); g = re.search(r"sysauth=([0-9a-f]+)", r.headers.get("Set-Cookie") or "")
        self.cookie = g[1] if g else self.cookie
        return r.status, json.loads(d) if r.status == 200 else d

    def signed(self, path, text, first=False):
        data = aes(self.k, self.i, text.encode()).decode()
        h = hashlib.sha256(data.encode()).hexdigest() if self.sg and not first else (hashlib.sha256 if self.sg else hashlib.md5)(("admin" + self.c).encode()).hexdigest()
        f = (f"k={self.k}&i={self.i}&" if first else "") + f"h={h}&s={self.seq + len(data)}"
        chunks = [f[x:x + 53] for x in range(0, len(f), 53)]   # the web page's: 53 characters
        if first:   # the login, with RSA; the rest, HMAC-SHA256 keyed with «k=…&i=…» (what the device's web page does)
            sign = "".join((oaep if self.sg else rsa)(*self.signature, t.encode()).hex() for t in chunks)
        else:
            sign = "".join(hmac.new(f"k={self.k}&i={self.i}".encode(), t.encode(), hashlib.sha256).hexdigest() for t in chunks)
        st, r = self.post(path, {"sign": sign, "data": data})
        if st == 403:
            return {"http": 403}
        return json.loads(aes(self.k, self.i, r["data"].encode(), True)) if st == 200 and "data" in r and isinstance(r["data"], str) else r

    def login(self, confirm=False):
        _, r = self.post("/cgi-bin/luci/;stok=/login?form=keys", {"operation": "read"}); pn, pe = (int(x, 16) for x in r["data"]["password"])
        _, r = self.post("/cgi-bin/luci/;stok=/login?form=auth", {"operation": "read"}); self.signature = tuple(int(x, 16) for x in r["data"]["key"]); self.seq = r["data"]["seq"]
        self.k, self.i = (str(secrets.randbelow(10 ** 16)).zfill(16) for _ in range(2))
        r = self.signed("/cgi-bin/luci/;stok=/login?form=login", f"password={rsa(pn, pe, self.c.encode()).hex()}&operation=login&confirm=" + ("true" if confirm else "false"), True)
        if r.get("success"):
            self.stok = r["data"]["stok"]
        return r

    def clients(self): return self.signed(f"/cgi-bin/luci/;stok={self.stok}/admin/smart_network?form=game_accelerator", "operation=loadDevice")
    def logout(self): return self.signed(f"/cgi-bin/luci/;stok={self.stok}/admin/system?form=logout", "operation=write")


class T(unittest.TestCase):
    def setUp(self):
        self.p, self.cp = free_port(), free_port()
        self.sim = subprocess.Popen([sys.executable, "-I", SIM, str(self.p), str(self.cp)], stdout=subprocess.PIPE, text=True); self.sim.stdout.readline()
        self.addCleanup(self.sim.stdout.close); self.addCleanup(self.sim.wait); self.addCleanup(self.sim.kill)

    def test_sg_certification(self):   # device_config gives the certification; with SG: SHA256, OAEP and the hash of the data; if the signature does not match, 403
        h = http.client.HTTPConnection("127.0.0.1", self.p, timeout=5); h.request("POST", "/cgi-bin/luci/;stok=/device_config?form=config", "operation=read", {"Content-Type": "application/x-www-form-urlencoded"})
        self.assertNotIn("SG CLS L1 STAGE2", json.loads(h.getresponse().read())["data"]["certification"])
        self.assertEqual(Client(self.p, sg=True).login().get("http"), 403)   # the new mode against an old device
        self.control("/certificacion?c=US+FCC,SG+CLS+L1+STAGE2", "POST")
        h = http.client.HTTPConnection("127.0.0.1", self.p, timeout=5); h.request("POST", "/cgi-bin/luci/;stok=/device_config?form=config", "operation=read", {"Content-Type": "application/x-www-form-urlencoded"})
        self.assertEqual(json.loads(h.getresponse().read())["data"]["certification"], ["US FCC", "SG CLS L1 STAGE2"])
        self.assertEqual(Client(self.p).login().get("http"), 403); self.assertEqual(self.control()["logins"], 0)   # the old reader: 403, like the real device
        c = Client(self.p, sg=True); self.assertTrue(c.login()["success"]); d = c.clients(); self.assertTrue(d["success"]); self.assertEqual(len(d["data"]), 7)
        self.assertTrue(c.logout()["success"]); e = self.control(); self.assertEqual((e["logins"], e["logouts"], e["lecturas"]), (1, 1, 1))
        c = Client(self.p, sg=True); c.login(); c.sg = False; self.assertEqual(c.clients().get("http"), 403)   # after login, without the hash of the data: 403

    def test_login_403(self):   # the device rejects the login with a 403 (like the real one with the old reader): every attempt is counted
        self.control("/login-403?activo=1", "POST"); self.assertEqual(Client(self.p).login().get("http"), 403)
        e = self.control(); self.assertEqual((e["intentos"], e["logins"]), (1, 0)); self.assertEqual(e["certificacion"], ["US FCC"])
        self.control("/login-403?activo=0", "POST"); self.assertTrue(Client(self.p).login()["success"]); self.assertEqual(self.control()["intentos"], 2)

    def test_multiple_login(self):   # the device saw simultaneous logins: «multiple login» (a lockout for whoever reads it)
        self.control("/multiple-login?activo=1", "POST"); self.assertEqual(Client(self.p).login()["errorcode"], "multiple login"); self.assertEqual(self.control()["logins"], 0)
        self.control("/multiple-login?activo=0", "POST"); self.assertTrue(Client(self.p).login()["success"])

    def test_device_config_transient(self):   # device_config that is slow or gives 500; every request is counted
        fetch = lambda: (lambda h: (h.request("POST", "/cgi-bin/luci/;stok=/device_config?form=config", "operation=read", {"Content-Type": "application/x-www-form-urlencoded"}), h.getresponse().status)[1])(http.client.HTTPConnection("127.0.0.1", self.p, timeout=10))
        self.control("/device-config?falla=1", "POST"); self.assertEqual(fetch(), 500)
        self.control("/device-config?falla=0&tarda=1", "POST"); t = time.monotonic(); self.assertEqual(fetch(), 200); self.assertGreaterEqual(time.monotonic() - t, 1)
        self.assertEqual(self.control()["device_config"], 2)

    def test_wireless_and_rates(self):   # 1.19: the Wi-Fi configuration per band (with a fake password) and each client's rates
        c = Client(self.p); c.login(); psk = self.control()["psk"]; self.assertTrue(psk.startswith("psk-de-mentira-"))
        w = c.signed(f"/cgi-bin/luci/;stok={c.stok}/admin/wireless?form=wireless_2g", "operation=read"); self.assertEqual((w["data"]["ssid"], w["data"]["enable"], w["data"]["psk_key"]), ("MiRed-2G", "on", psk))
        w = c.signed(f"/cgi-bin/luci/;stok={c.stok}/admin/wireless?form=wireless_5g", "operation=read"); self.assertEqual(w["data"]["ssid"], "MiRed-5G"); self.assertIn("wpa_key", w["data"])
        self.assertFalse(c.signed(f"/cgi-bin/luci/;stok={c.stok}/admin/wireless?form=wireless_6g", "operation=read")["success"])   # this one has no 6 GHz
        self.control("/wireless?banda=5g&enable=0", "POST"); self.assertEqual(c.signed(f"/cgi-bin/luci/;stok={c.stok}/admin/wireless?form=wireless_5g", "operation=read")["data"]["enable"], "off")
        d = {x["mac"]: x for x in c.clients()["data"]}; one = d["00-00-5E-00-53-01"]
        self.assertEqual((one["txrate"], one["rxrate"], one["onlineTime"], one["downloadSpeed"]), (866700, 650000, 5400, 54000))
        self.assertIsInstance(d["00-00-5E-00-53-02"]["txrate"], str); self.assertIsInstance(d["00-00-5E-00-53-02"]["onlineTime"], str)   # its web page sometimes gives them as strings
        self.assertEqual(self.control()["wireless"], 4); c.logout()

    def control(self, path="/estado", m="GET"):
        h = http.client.HTTPConnection("127.0.0.1", self.cp, timeout=5); h.request(m, path); return json.loads(h.getresponse().read())

    def test_login_read_and_logout(self):
        c = Client(self.p); self.assertTrue(c.login()["success"])
        d = c.clients(); self.assertTrue(d["success"]); self.assertEqual(len(d["data"]), 7); self.assertIn("00-00-5E-00-53-01", [x["mac"] for x in d["data"]])
        self.assertTrue(c.logout()["success"]); e = self.control()
        self.assertEqual((e["logins"], e["lecturas"], e["logouts"], e["abierta"], e["expulsiones"]), (1, 1, 1, False, 0))
        self.assertTrue(Client(self.p).login()["success"])   # it logged out: the next one gets in

    def test_no_logout_keeps_next_out(self):
        c = Client(self.p); c.login(); c.clients()
        self.assertEqual(Client(self.p).login()["errorcode"], "user conflict")

    def test_other_session_not_kicked_out(self):
        self.control("/otra-sesion?abierta=1", "POST")
        self.assertEqual(Client(self.p).login()["errorcode"], "user conflict"); e = self.control(); self.assertEqual((e["conflictos"], e["expulsiones"], e["otra"]), (1, 0, True))
        self.assertTrue(Client(self.p).login(confirm=True)["success"]); e = self.control(); self.assertEqual((e["expulsiones"], e["otra"]), (1, False))   # what it must never do

    def test_lockout(self):
        for n in range(1, 10):
            r = Client(self.p, "mala").login(); self.assertEqual((r["errorcode"], r["data"]["attemptsAllowed"]), ("login failed", 10 - n))
        self.assertEqual(Client(self.p, "mala").login()["errorcode"], "exceeded max attempts")
        self.assertEqual(Client(self.p).login()["errorcode"], "exceeded max attempts"); self.assertEqual(self.control()["rechazados_bloqueado"], 1)
        self.control("/desbloquear", "POST"); self.assertTrue(Client(self.p).login()["success"])
        self.control("/bloquear", "POST"); self.assertTrue(self.control()["bloqueado"])

    def test_failing_logout(self):   # the session stays open until it expires: meanwhile, the next one runs into it
        self.control("/logout-falla?activo=1", "POST"); self.control("/caducidad?s=2", "POST")
        c = Client(self.p); c.login(); self.assertNotEqual(c.logout().get("success"), True); e = self.control(); self.assertEqual((e["abierta"], e["logouts"], e["logouts_fallidos"]), (True, 0, 1))
        self.assertEqual(Client(self.p).login()["errorcode"], "user conflict")
        time.sleep(2.5); self.assertFalse(self.control()["abierta"]); self.control("/logout-falla?activo=0", "POST")
        c = Client(self.p); self.assertTrue(c.login()["success"]); self.assertTrue(c.logout()["success"])

    def test_slow_and_close(self):   # for the rehearsal: a read that takes a while (the session stays open meanwhile) and closing a dead client's session
        self.control("/lento?s=1", "POST"); c = Client(self.p); c.login(); t = time.monotonic(); c.clients(); self.assertGreaterEqual(time.monotonic() - t, 1)
        self.control("/cerrar", "POST"); e = self.control(); self.assertFalse(e["abierta"]); self.assertTrue(Client(self.p).login()["success"])

    def test_wrong_password_counts(self):
        r = Client(self.p, "mala").login(); self.assertEqual(r["errorcode"], "login failed"); self.assertEqual(self.control()["fallidos"], 1)

    def test_no_session_or_bad_signature(self):
        c = Client(self.p); c.login(); s = c.stok; c.logout(); c.stok = s
        self.assertEqual(c.clients().get("errorcode"), "timeout")   # after logging out, its stok no longer works
        c = Client(self.p); c.login(); c.c = "otra"; r = c.clients(); self.assertFalse(isinstance(r, dict) and r.get("success"), r)   # signed with another password: 400


unittest.main()
