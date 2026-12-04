import json, os, pathlib, subprocess, sys, tempfile, unittest

R = pathlib.Path(__file__).resolve().parents[1]


def correr(sitio, plantilla):
    with tempfile.NamedTemporaryFile("w", suffix=".conf", delete=False) as f:
        f.write(sitio)
    r = subprocess.run([sys.executable, "-I", R / "rellenar.py", f.name], input=plantilla, capture_output=True, text=True); os.unlink(f.name)
    return r


class T(unittest.TestCase):
    def test_casos(self):
        p = '{"a": "${X}:1", "b": {"c": ["${X}", "${Y}"]}, "n": 3}'
        self.assertEqual(json.loads(correr("X=1\nY=2\n", p).stdout), {"a": "1:1", "b": {"c": ["1", "2"]}, "n": 3})
        r = correr("X=1\nY=\n", p); self.assertEqual(json.loads(r.stdout), {"a": "1:1", "n": 3}); self.assertIn("apagado", r.stderr)
        for sitio in ("X=\nY=2\n", "X=1\n", ""):
            self.assertNotEqual(correr(sitio, p).returncode, 0, sitio)
        self.assertNotEqual(correr("X=1\nY=2\n", '{"a": ').returncode, 0)

    def test_switches(self):   # contrato 1.12: «switches» es un molde que se repite por cada switch de SWITCHES; sin otro switch no aparece
        p = '{"a": 1, "switches": {"clave": "{clave}", "switch": "{host}", "protegidos": "/run/secretos/protegidos-{clave}.json"}}'
        self.assertEqual(json.loads(correr("SWITCHES=\n", p).stdout), {"a": 1})
        self.assertEqual(json.loads(correr("X=1\n", p).stdout), {"a": 1})
        r = json.loads(correr("SWITCHES=sotano@192.0.2.4 cochera-2@192.0.2.5\n", p).stdout)
        self.assertEqual(r["switches"], [{"clave": "sotano", "switch": "192.0.2.4", "protegidos": "/run/secretos/protegidos-sotano.json"},
                                         {"clave": "cochera-2", "switch": "192.0.2.5", "protegidos": "/run/secretos/protegidos-cochera-2.json"}])
        nueve = " ".join(f"s{i}@192.0.2.{i}" for i in range(9))
        for malo in ("switch@192.0.2.4", "ewc@192.0.2.4", "Sotano@192.0.2.4", "9a@192.0.2.4", "a@192.0.2.4 a@192.0.2.5", "a@192.0.2.999", "a@h.local", "a", "a@", "a" * 25 + "@192.0.2.4", "a@192.0.2.4/x", nueve):
            self.assertNotEqual(correr(f"SWITCHES={malo}\n", p).returncode, 0, malo)
        for clave in ("tplink", "modem", "dvr", "otro"):   # los equipos de los respaldos
            r = correr(f"SWITCHES={clave}@192.0.2.4\n", p); self.assertNotEqual(r.returncode, 0, clave); self.assertIn("respaldos", r.stderr)
        r = correr("IP_SWITCH=192.0.2.1\nSWITCHES=sotano@192.0.2.1\n", p); self.assertNotEqual(r.returncode, 0); self.assertIn("IP_SWITCH", r.stderr)
        r = correr("SWITCHES=sotano@192.0.2.4 cochera@192.0.2.4\n", p); self.assertNotEqual(r.returncode, 0); self.assertIn("repetida", r.stderr)
        r = correr("SWITCHES=sotano\uff20192.0.2.4\n", p); self.assertNotEqual(r.returncode, 0); self.assertIn("clave@IP", r.stderr)   # una arroba que no es la ASCII

    def test_el_sitio_de_verdad_y_el_de_ensayo_tienen_lo_mismo(self):
        n = lambda f: {l.split("=")[0] for l in open(f) if "=" in l and l[0] != "#"}
        self.assertEqual(n(R / "sitio/sitio.conf"), n(R / "pruebas/pi/sitio.conf"))

    def test_sin_secretos(self):
        for f in (R / "sitio").rglob("*"):
            if f.is_file():
                self.assertNotRegex(f.read_text(), r"(?i)(auth|priv|contrasena|token|hash)\w*[`\"]?\s*[=:]\s*[\"']?[A-Za-z0-9$]{6,}", f)


unittest.main()
