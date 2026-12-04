import contextlib, io, json, pathlib, sqlite3, sys, tempfile, unittest

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1] / "pi"))
import ajustar

BUENOS = "BAMBU_UID=1234\nBAMBU_SERIE=SERIEDEPRUEBA01\nBAMBU_TOKEN=ficha-muy-secreta\n"
TAPO, OTRA, DVR = ("01900000-0000-7000-8000-00000000000%d" % n for n in (1, 2, 3))


class T(unittest.TestCase):
    def setUp(self):
        t = tempfile.TemporaryDirectory(); self.addCleanup(t.cleanup); self.r = pathlib.Path(t.name); self.o = self.r / "origen"; self.o.mkdir()
        for s in ("recolector", "ejecutor"):
            (self.o / f"{s}.json").write_text('{"socket": "x", "bambu": {"servidor": "us.mqtt.bambulab.com:8883"}}'); (self.r / "secretos" / s).mkdir(parents=True)
        (self.r / "datos").mkdir()
        with contextlib.closing(sqlite3.connect(self.r / "datos/operacion.db")) as b:
            b.execute("CREATE TABLE equipos (id, nombre, flujos, etapa)")
            b.executemany("INSERT INTO equipos VALUES (?,?,?,?)", [(TAPO, "Tapo Sala", '[{"tipo":"tapo"}]', "en_uso"), (OTRA, "Tapo vieja", '[{"tipo":"tapo"}]', "retirado"), (DVR, "DVR", '[{"tipo":"dahua"}]', "en_uso")]); b.commit()

    def poner(self, s, texto): (self.r / "secretos" / s / f"{s}.env").write_text(texto)

    def correr(self):
        with contextlib.redirect_stdout(io.StringIO()) as f:
            ajustar.aplicar(self.o, self.r)
        return f.getvalue(), *(json.loads((self.r / "config" / f"{s}.json").read_text()) for s in ("recolector", "ejecutor"))

    def test_bambu(self):
        _, a, b = self.correr(); self.assertTrue("bambu" not in a and "bambu" not in b and a["socket"] == "x")
        self.poner("recolector", "SW=1\n" + BUENOS); t, a, b = self.correr(); self.assertTrue("bambu" in a and "bambu" not in b)
        self.poner("ejecutor", BUENOS.replace("=1234", "='1234'")); t, a, b = self.correr(); self.assertTrue("bambu" in a and "bambu" in b)
        for malo in (BUENOS.replace("1234", "u_1234"), BUENOS.replace("SERIEDE", "SERIE/+/"), BUENOS.replace("ficha-muy", "ficha muy"), BUENOS.replace("BAMBU_TOKEN", "#BAMBU_TOKEN"), "BAMBU_UID=1234\n"):
            self.poner("recolector", malo); t, a, b = self.correr(); self.assertNotIn("bambu", a); self.assertIn("bambu", b); self.assertNotIn("secreta", t); self.assertNotIn("SERIEDE", t)

    def test_tplink(self):   # contrato 1.17: sin TPLINK_CONTRASENA el conector queda apagado (no falla); el usuario es opcional (admin)
        (self.o / "recolector.json").write_text('{"socket": "x", "tplink": {"url": "http://192.0.2.7"}}')
        t, a, _ = self.correr(); self.assertNotIn("tplink", a); self.assertIn("TP-Link apagado: falta TPLINK_CONTRASENA", t)
        self.poner("recolector", "TPLINK_USUARIO=admin\n"); t, a, _ = self.correr(); self.assertNotIn("tplink", a)
        self.poner("recolector", "TPLINK_CONTRASENA=muy-secreta\n"); t, a, _ = self.correr(); self.assertEqual(a["tplink"], {"url": "http://192.0.2.7"}); self.assertIn("TP-Link encendido", t); self.assertNotIn("secreta", t)
        self.poner("recolector", "TPLINK_USUARIO=otro\nTPLINK_CONTRASENA='muy secreta'\n"); t, a, _ = self.correr(); self.assertIn("tplink", a); self.assertNotIn("secreta", t)
        for malo in ("TPLINK_CONTRASENA=\n", "#TPLINK_CONTRASENA=x\n", "TPLINK_USUARIO=\nTPLINK_CONTRASENA=x\n", "TPLINK_USUARIO=a b\nTPLINK_CONTRASENA=x\n"):
            self.poner("recolector", malo); t, a, _ = self.correr(); self.assertNotIn("tplink", a, malo)

    def test_ewc(self):
        (self.o / "ejecutor.json").write_text('{"socket": "x", "ewc": {"direccion": "192.0.2.3:22"}}'); s = self.r / "secretos/ejecutor"
        t, _, b = self.correr(); self.assertNotIn("ewc", b); self.assertIn("EWC apagado: falta llave, usuario, huella, intocables", t)
        for n in ("ewc_ed25519", "ewc_usuario", "ewc_host"): (s / n).write_text("algo secreto\n")
        t, _, b = self.correr(); self.assertNotIn("ewc", b); self.assertIn("falta intocables", t); self.assertNotIn("secreto", t)
        (s / "ewc_intocables.json").write_text(""); t, _, b = self.correr(); self.assertNotIn("ewc", b)
        (s / "ewc_intocables.json").write_text('[{"mac": "00:00:5e:00:53:01", "porque": "x"}]\n'); t, _, b = self.correr(); self.assertEqual(b["ewc"], {"direccion": "192.0.2.3:22"}); self.assertIn("EWC: listo", t)
        (s / "ewc_ed25519").unlink(); (s / "ewc_ed25519.apagada-1").write_text("x"); t, _, b = self.correr(); self.assertNotIn("ewc", b); self.assertIn("falta llave", t)
        (self.o / "ejecutor.json").write_text('{"socket": "x"}'); t, _, b = self.correr(); self.assertNotIn("ewc", b); self.assertNotIn("EWC", t)

    def test_switches(self):   # un switch adicional va solo con sus tres secretos; en el ejecutor, con los suyos de escritura
        (self.o / "recolector.json").write_text('{"socket": "x", "switches": [{"clave": "sotano", "host": "192.0.2.4"}, {"clave": "cochera-2", "host": "192.0.2.5"}]}')
        (self.o / "ejecutor.json").write_text('{"socket": "x", "switches": [{"clave": "sotano", "switch": "192.0.2.4", "protegidos": "/run/secretos/protegidos-sotano.json"}]}')
        t, a, b = self.correr(); self.assertNotIn("switches", a); self.assertNotIn("switches", b)
        self.assertIn("switch sotano apagado en el recolector: falta SW_SOTANO_USUARIO, SW_SOTANO_AUTH, SW_SOTANO_PRIV", t); self.assertIn("SW_COCHERA_2_USUARIO", t)
        self.poner("recolector", "SW_SOTANO_USUARIO=lee\nSW_SOTANO_AUTH=muy-secreta\nSW_SOTANO_PRIV=muy-secreta\nSW_COCHERA_2_USUARIO=lee\n")
        t, a, b = self.correr(); self.assertEqual([x["clave"] for x in a["switches"]], ["sotano"]); self.assertNotIn("switches", b); self.assertNotIn("muy-secreta", t)
        self.assertIn("switch sotano: solo se lee (falta SW_SOTANO_RW_USUARIO, SW_SOTANO_RW_AUTH, SW_SOTANO_RW_PRIV)", t)
        self.poner("ejecutor", "SW_SOTANO_RW_USUARIO=escribe\nSW_SOTANO_RW_AUTH=muy-secreta\nSW_SOTANO_RW_PRIV=muy-secreta\n")
        t, a, b = self.correr(); self.assertEqual(b["switches"][0]["clave"], "sotano"); self.assertIn("switch sotano: sin puertos protegidos no se escribe en él (operar.sh protegidos sotano)", t)
        (self.r / "secretos/ejecutor/protegidos-sotano.json").write_text('{"Gi1/0/1": {"bloquea": ["bounce"]}}'); t, _, _ = self.correr(); self.assertIn("switch sotano: se lee y se escribe", t)

    def test_protegidos(self):   # operar.sh protegidos <clave> <archivo>: valida la forma y lo deja 600, como protegidos.json
        d = self.r / "secretos/ejecutor"; (self.o / "ejecutor.json").write_text('{"switches": [{"clave": "sotano", "switch": "192.0.2.4", "protegidos": "/run/secretos/protegidos-sotano.json"}]}')
        def p(clave, texto):
            f = self.r / "propuesta.json"; f.write_text(texto)
            with contextlib.redirect_stdout(io.StringIO()):
                ajustar.protegidos(self.o, self.r, clave, f, dueno=None)
        for clave, malo in (("sotano", "{"), ("sotano", "{}"), ("sotano", "[]"), ("sotano", '{"Gi 1": {}}'), ("sotano", '{"Gi1": []}'), ("otro", '{"Gi1": {}}'), ("switch", '{"Gi1": {}}')):
            with self.assertRaises(SystemExit, msg=(clave, malo)): p(clave, malo)
        self.assertFalse((d / "protegidos-sotano.json").exists())
        p("sotano", '{"Gi1/0/1": {"bloquea": ["bounce"]}, "Te1/1/1": {}}'); f = d / "protegidos-sotano.json"
        self.assertEqual(json.loads(f.read_text()), {"Gi1/0/1": {"bloquea": ["bounce"]}, "Te1/1/1": {}}); self.assertEqual(f.stat().st_mode & 0o777, 0o600)

    def test_rsyslog(self):
        (self.o / "recolector.json").write_text('{"socket": "x", "syslog": {"escucha": "x"}}'); self.assertIn("syslog", self.correr()[1])
        (self.r / "capas").write_text("rsyslog\n"); self.assertNotIn("syslog", self.correr()[1]); (self.r / "capas").write_text(""); self.assertIn("syslog", self.correr()[1])

    def test_fuentes(self):
        def f(*x):
            with contextlib.redirect_stdout(io.StringIO()) as s:
                r = ajustar.fuentes(self.r, list(x))
            return r, s.getvalue()
        r, t = f(); self.assertFalse(r); self.assertIn(TAPO, t); self.assertNotIn(OTRA, t); self.assertNotIn(DVR, t)
        for malo in (f"{DVR}=x", f"{OTRA}=x", "nada=x", f"{TAPO}=", f"{TAPO}=a/b", f"{TAPO}=u:p@h", f"{TAPO}"):
            with self.assertRaises(SystemExit): f(malo)
        self.assertFalse((self.r / "fuentes-camaras.json").exists())
        self.assertTrue(f(f"{TAPO}=tapo_sala")[0]); t, a, _ = self.correr(); self.assertNotIn("fuentesCamaras", a); self.assertIn("no se usan", t)
        (self.r / "capas").write_text("# x\nconvivencia\n"); _, a, _ = self.correr(); self.assertEqual(a["fuentesCamaras"], {TAPO: "rtsp://127.0.0.1:8554/tapo_sala"})
        f("ninguna"); t, a, _ = self.correr(); self.assertNotIn("fuentesCamaras", a); self.assertIn("sin fuentes", t)


unittest.main()
