"""ewc.py sin Pi: llave que nunca se reemplaza, huella que solo se guarda si la escriben igual, intocables nunca vacíos ni pisados en silencio, y cortes en cada paso."""
import base64, contextlib, importlib.util, io, json, os, pathlib, sqlite3, subprocess, tempfile, unittest
from unittest import mock

P = pathlib.Path(__file__).resolve().parents[1] / "pi/ewc.py"
HOST = base64.b64encode(b"\x00\x00\x00\x07ssh-rsa" + bytes(range(256)) * 2).decode()


class T(unittest.TestCase):
    def setUp(self):
        x = importlib.util.spec_from_file_location("ewc", P); self.m = m = importlib.util.module_from_spec(x); x.loader.exec_module(m)
        self.t = tempfile.TemporaryDirectory(); self.r = pathlib.Path(self.t.name); self.s = self.r / "secretos/ejecutor"; self.s.mkdir(parents=True); (self.r / "actual").mkdir(); (self.r / "datos").mkdir()
        (self.r / "actual/sitio.conf").write_text("IP_EWC=192.0.2.3\n")
        m.como = lambda uid, *o, **k: subprocess.run(o, capture_output=True, text=True, timeout=30)
        self.p = [mock.patch.object(m.os, n, lambda *a, **k: None) for n in ("fchown", "chown")] + [mock.patch.object(m, "propias", lambda: [("00:00:5e:00:53:01", "esta Pi (eth0)")])]
        for x in self.p: x.start()

    def tearDown(self):
        for x in self.p: x.stop()
        self.t.cleanup()

    def corre(self, f, *a, escribe=None):
        o = io.StringIO()
        with contextlib.redirect_stdout(o), mock.patch("builtins.input", lambda *_: escribe):
            try: return f(*a), o.getvalue()
            except self.m.Mal as e: return f"mal: {e}", o.getvalue()

    def nombres(self): return sorted(x.name for x in self.s.iterdir())

    def test_llave(self):
        c, o = self.corre(self.m.llave, self.s, self.r); k = self.s / "ewc_ed25519"; self.assertEqual((c, oct(k.stat().st_mode & 0o777), k.stat().st_nlink, self.nombres()), (0, "0o600", 1, ["ewc_ed25519"])); antes = k.read_bytes()
        self.assertIn("ssh-ed25519 AAAA", o); self.assertNotIn("PRIVATE", o); [self.assertNotIn(x, o) for x in k.read_text().splitlines()[1:-1] if len(x) > 30]
        largo = [l for l in o.splitlines() if l.startswith("ssh-ed25519")][0].split()[1]; self.assertEqual("".join(o.split("donde el EWC la pida):")[1].split()), largo); self.assertTrue(all(len(l) <= 64 for l in o.split("donde el EWC la pida):")[1].splitlines()))
        c, o2 = self.corre(self.m.llave, self.s, self.r); self.assertEqual((c, k.read_bytes()), (10, antes)); self.assertIn("ya existía", o2); self.assertIn(largo, o2)
        self.assertEqual([x.name for x in self.r.glob(".ewc*")], [])

    def test_llave_rara_no_se_toca(self):
        k = self.s / "ewc_ed25519"; k.write_text("no soy una llave\n"); k.chmod(0o600); c, o = self.corre(self.m.llave, self.s, self.r); self.assertIn("mal:", str(c)); self.assertEqual((k.read_text(), o), ("no soy una llave\n", ""))

    def test_apagar_y_volver_a_crear(self):
        self.corre(self.m.llave, self.s, self.r); a = (self.s / "ewc_ed25519").read_bytes(); c, _ = self.corre(self.m.apagar, self.s); self.assertEqual(c, 0); n = self.nombres(); self.assertEqual(len(n), 1); self.assertTrue(n[0].startswith("ewc_ed25519.apagada-")); self.assertEqual((self.s / n[0]).read_bytes(), a)
        self.assertEqual(self.corre(self.m.apagar, self.s)[0], 10); self.assertEqual(self.corre(self.m.llave, self.s, self.r)[0], 0); self.assertNotEqual((self.s / "ewc_ed25519").read_bytes(), a)

    def test_usuario(self):
        self.assertEqual(self.corre(self.m.usuario, self.s, "tonatiuh-wifi")[0], 0); self.assertEqual((self.s / "ewc_usuario").read_text(), "tonatiuh-wifi\n")
        for x in ("", "a", "Admin", "x y", "a;reload", "-x", "a" * 40, "a\nb"): self.assertIn("mal", str(self.corre(self.m.usuario, self.s, x)[0]), x)

    def test_huella(self):
        m = self.m; buena = m.huella(HOST); f = self.s / "ewc_host"; m.del_host = lambda ip: self.assertEqual(ip, "192.0.2.3") or HOST
        for x in ("", "sí", "yes", buena.lower(), buena[:-1], "SHA256:" + "A" * 43, buena[7:]):
            c, o = self.corre(m.poner_huella, self.s, self.r, escribe=x); self.assertIn("mal", str(c), x); self.assertFalse(f.exists(), x)
        c, o = self.corre(m.poner_huella, self.s, self.r, escribe=f"  {buena} "); self.assertEqual((c, f.read_text(), oct(f.stat().st_mode & 0o777)), (0, buena + "\n", "0o600"))
        self.assertEqual(self.corre(m.poner_huella, self.s, self.r, escribe="no se pide")[0], 10)
        otra = base64.b64encode(b"\x00\x00\x00\x07ssh-rsa" + b"z" * 400).decode(); m.del_host = lambda ip: otra
        c, o = self.corre(m.poner_huella, self.s, self.r, escribe=""); self.assertIn("CAMBIÓ", o); self.assertEqual(f.read_text(), buena + "\n")
        c, o = self.corre(m.poner_huella, self.s, self.r, escribe=buena); self.assertIn("NO es igual", str(c)); self.assertEqual(f.read_text(), buena + "\n")
        c, o = self.corre(m.poner_huella, self.s, self.r, escribe=m.huella(otra)); self.assertEqual((c, f.read_text(), (self.s / "ewc_host.anterior").read_text()), (0, m.huella(otra) + "\n", buena + "\n"))

    def test_lo_que_contesta_el_host(self):
        for sale in ("", "# x\n", f"h ssh-rsa {HOST}\nh ssh-rsa {HOST}\n", f"h ssh-ed25519 {HOST}\n", "h ssh-rsa " + base64.b64encode(b"\x00\x00\x00\x07ssh-rsa" + b"x" * 100).decode() + "\n", "h ssh-rsa " + base64.b64encode(b"x" * 400).decode() + "\n", "h ssh-rsa\n"):
            with mock.patch.object(self.m.subprocess, "run", lambda *a, **k: subprocess.CompletedProcess(a, 0, sale, "")), self.assertRaises(self.m.Mal, msg=sale): self.m.del_host("192.0.2.3")
        with mock.patch.object(self.m.subprocess, "run", lambda *a, **k: subprocess.CompletedProcess(a, 0, f"# c\nh ssh-rsa {HOST}\n", "")): self.assertEqual(self.m.del_host("192.0.2.3"), HOST)

    def test_proponer_no_guarda(self):
        b = sqlite3.connect(self.r / "datos/operacion.db"); b.executescript("CREATE TABLE equipos(id TEXT, nombre TEXT, tipo TEXT, etapa TEXT); CREATE TABLE interfaces(equipo TEXT, mac TEXT)")
        for i, (n, t, e, mac) in enumerate((("Módem", "modem", "en_uso", "00:00:5E:00:53:10"), ("Tel\n# malo 02", "telefono", "en_uso", "00:00:5e:00:53:11"), ("Viejo", "switch", "retirado", "00:00:5e:00:53:12"), ("Raro", "ap", "en_uso", "no-es-mac"))):
            b.execute("INSERT INTO equipos VALUES(?,?,?,?)", (str(i), n, t, e)); b.execute("INSERT INTO interfaces VALUES(?,?)", (str(i), mac))
        b.commit(); b.close(); c, o = self.corre(self.m.proponer, self.s, self.r); self.assertEqual((c, self.nombres()), (10, [])); f, = self.r.glob("ewc-intocables-*.txt"); x = f.read_text(); self.assertEqual(oct(f.stat().st_mode & 0o777), "0o600")
        self.assertEqual(self.m.leer_lista(f), {"00:00:5e:00:53:01": "esta Pi (eth0)", "00:00:5e:00:53:10": "Módem (modem)"}); self.assertIn("\n#00:00:5e:00:53:11  Tel malo 02 (telefono)", x); self.assertNotIn("00:12", x)

    def test_intocables(self):
        f, a = self.s / "ewc_intocables.json", self.r / "l.txt"
        for x in ("", "# nada\n\n", "00:00:5e:00:53:01\n", "00:00:5e:00:53:01  \n", "ff:ff:ff:ff:ff:ff  todos\n", "01:00:5e:00:00:01  grupo\n", "00:00:00:00:00:00  cero\n", "00:00:5e:00:53:0g  x\n", "00:00:5e:00:53:01  a\n00:00:5E:00:53:01  b\n", "00:00:5e:00:53:01  " + "x" * 101 + "\n", "00-00-5e-00-53-01  x\n"):
            a.write_text(x); self.assertIn("mal", str(self.corre(self.m.guardar, self.s, a, True)[0]), x); self.assertFalse(f.exists(), x)
        a.write_text("# c\n00:00:5E:00:53:01  la  Pi\n00:00:5e:00:53:02 mi teléfono\n"); self.assertEqual(self.corre(self.m.guardar, self.s, a, False)[0], 0)
        self.assertEqual(json.loads(f.read_text()), [{"mac": "00:00:5e:00:53:01", "porque": "la Pi"}, {"mac": "00:00:5e:00:53:02", "porque": "mi teléfono"}]); antes = f.read_text(); self.assertEqual(self.corre(self.m.guardar, self.s, a, False)[0], 10)
        a.write_text("00:00:5e:00:53:01  la Pi\n00:00:5e:00:53:03  otra\n"); c, o = self.corre(self.m.guardar, self.s, a, False); self.assertIn("ya hay una lista", str(c)); self.assertEqual(f.read_text(), antes); self.assertIn("se QUITAN: 00:00:5e:00:53:02", o); self.assertIn("se agregan: 00:00:5e:00:53:03", o)
        self.assertEqual(self.corre(self.m.guardar, self.s, a, True)[0], 0); self.assertEqual((self.s / "ewc_intocables.json.anterior").read_text(), antes); self.assertIn("00:03", f.read_text())
        f.write_text("{roto"); self.assertIn("ya hay una lista", str(self.corre(self.m.guardar, self.s, a, False)[0])); self.assertEqual(f.read_text(), "{roto")

    def test_cortes(self):
        """Cortado en cada llamada al sistema: o está lo de antes entero, o lo nuevo entero. Nunca media llave, media lista, ni sin ella."""
        de = {k: getattr(os, k) for k in ("link", "replace", "rename", "fsync", "open", "unlink")}; a = self.r / "l.txt"; a.write_text("00:00:5e:00:53:03  otra\n")
        for que in ("llave", "lista", "apagar"):
            n = 0
            while True:
                n += 1; self.tearDown(); self.setUp(); a = self.r / "l.txt"; a.write_text("00:00:5e:00:53:03  otra\n"); k, f = self.s / "ewc_ed25519", self.s / "ewc_intocables.json"
                f.write_text('[{"mac": "00:00:5e:00:53:01", "porque": "x"}]\n'); antes = f.read_text()
                if que == "apagar": self.corre(self.m.llave, self.s, self.r); llave0 = k.read_bytes()
                cuenta = [0]
                def cortado(x):
                    def g(*b, **q):
                        cuenta[0] += 1
                        if cuenta[0] == n: raise KeyboardInterrupt
                        return de[x](*b, **q)
                    return g
                try:
                    with mock.patch.multiple(self.m.os, **{x: cortado(x) for x in de}):
                        self.corre(*{"llave": (self.m.llave, self.s, self.r), "lista": (self.m.guardar, self.s, a, True), "apagar": (self.m.apagar, self.s)}[que])
                    fin = True
                except KeyboardInterrupt: fin = False
                if que == "llave" and k.exists(): self.m.publica(k)
                self.assertIn(f.read_text(), (antes, json.dumps([{"mac": "00:00:5e:00:53:03", "porque": "otra"}], ensure_ascii=False, indent=1) + "\n"), (que, n))
                if que == "apagar": self.assertEqual([x.read_bytes() for x in self.s.glob("ewc_ed25519*")], [llave0], n)
                if fin: break
            self.assertGreater(n, 2, que)


unittest.main()
