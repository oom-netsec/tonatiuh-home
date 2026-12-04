"""agentes.py con un docker de mentira (contrato 1.14): de agentes.json (lo escribe el núcleo) a agentes.passwd y agentes.acl de mosquitto (8883).
El tema lo pone el host; solo altas → SIGHUP; una baja o una rotación → reinicio; algo raro → no se toca nada y se dice."""
import fcntl, json, os, pathlib, stat, subprocess, tempfile, unittest

G = pathlib.Path(__file__).resolve().parents[1] / "pi/agentes.py"; U = G.parents[1] / "pruebas/unidad.sh"; UNIDAD = G.parent / "tonatiuh-agentes.service"
FUERA_DE_TMP = pathlib.Path.home() / ".cache/tonatiuh-producto/tmp"   # la unidad tiene PrivateTmp: lo de /tmp no lo vería
H = "$7$10000$" + "A" * 16 + "$" + "B" * 86 + "=="


def ag(*us, h=H):
    return {"cambiado": "2026-12-02T10:00:00Z", "agentes": [{"usuario": u, "hash": h} for u in us]}


class T(unittest.TestCase):
    def setUp(self):
        FUERA_DE_TMP.mkdir(parents=True, exist_ok=True); self.d = tempfile.TemporaryDirectory(dir=FUERA_DE_TMP); r = self.r = pathlib.Path(self.d.name)
        for x in ("agentes", "secretos/mosquitto", "estado-mosquitto", "bin"): (r / x).mkdir(parents=True)
        for x in ("agentes.passwd", "agentes.acl"): (r / "secretos/mosquitto" / x).write_text("")
        (r / "bin/docker").write_text(f"""#!/bin/sh
if [ "$1" = inspect ]; then cat {r}/inspect 2>/dev/null || echo "true 2000-01-01T00:00:00.123456789Z"; exit 0; fi
echo "$*" >>{r}/llamadas; [ ! -e {r}/falla ] || exit 1
if [ -e {r}/cambia ]; then mv {r}/cambia {r}/agentes/agentes.json; fi
"""); (r / "bin/docker").chmod(0o755)

    def tearDown(self): self.d.cleanup()

    def corre(self, datos):
        if datos is not None: (self.r / "agentes/agentes.json").write_text(datos if isinstance(datos, str) else json.dumps(datos))
        (self.r / "llamadas").write_text("")
        p = subprocess.run(["python3", "-I", G, self.r], env={**os.environ, "PATH": f"{self.r}/bin:{os.environ['PATH']}", "MQTT_DUENO": str(os.getuid()), "NUCLEO_DUENO": str(os.getuid()), "AGENTES_ESPERA": "1"}, capture_output=True, text=True)
        return p.returncode, (self.r / "llamadas").read_text(), p.stderr

    def lee(self, x): return (self.r / "secretos/mosquitto" / x).read_text()

    def test_altas_bajas_y_rotacion(self):
        a, b = "agente-0123456789abcdef0123456789abcdef", "agente-ba9876543210fedcba9876543210fedc"
        c, l, _ = self.corre(ag(a)); self.assertEqual(c, 0); self.assertEqual(l, "kill -s HUP tonatiuh-mosquitto-1\n")
        self.assertEqual(self.lee("agentes.passwd"), f"{a}:{H}\n")
        self.assertEqual(self.lee("agentes.acl"), f"user {a}\ntopic write tonatiuh/agente/{a}/estado\n")
        for x in ("agentes.passwd", "agentes.acl"): self.assertEqual(stat.S_IMODE((self.r / "secretos/mosquitto" / x).stat().st_mode), 0o600)
        self.assertEqual(self.corre(ag(a))[:2], (0, ""))   # sin cambios: nada
        c, l, _ = self.corre(ag(b, a)); self.assertEqual((c, l), (0, "kill -s HUP tonatiuh-mosquitto-1\n")); self.assertIn(b, self.lee("agentes.acl"))
        c, l, _ = self.corre(ag(a, b, h=H.replace("A" * 16, "C" * 16))); self.assertEqual((c, l), (0, "restart tonatiuh-mosquitto-1\n"))   # rotación
        c, l, _ = self.corre(ag(a)); self.assertEqual((c, l), (0, "restart tonatiuh-mosquitto-1\n")); self.assertNotIn(b, self.lee("agentes.passwd"))   # baja
        c, l, _ = self.corre(ag()); self.assertEqual((c, l), (0, "restart tonatiuh-mosquitto-1\n")); self.assertEqual(self.lee("agentes.passwd"), "")
        self.assertEqual(sorted(x.name for x in (self.r / "secretos/mosquitto").iterdir()), ["agentes.acl", "agentes.passwd"]); self.assertEqual(sorted(x.name for x in (self.r / "agentes").iterdir()), ["agentes.json", "aplicado.json"])

    def test_raros_no_tocan_nada(self):
        a = "agente-0123456789abcdef0123456789abcdef"; self.corre(ag(a)); antes = (self.lee("agentes.passwd"), self.lee("agentes.acl"))
        malos = ["", "{", "[]", json.dumps(ag("Agente-0123456789abcdef0123456789abcdef")), json.dumps(ag("agente-0123456789ab")), json.dumps(ag("agente-0123")), json.dumps(ag("laptop-1")), json.dumps(ag("recolector")),
                 json.dumps(ag(a, a)), json.dumps(ag(a, h="$6$x$y")), json.dumps(ag(a, h=H + "\nuser recolector")), json.dumps(ag(a + "\ntopic readwrite #")),
                 json.dumps(ag(*[f"agente-{i:032x}" for i in range(33)])), json.dumps({"agentes": [{"usuario": a, "hash": H, "tema": "#"}], "cambiado": "x"}),
                 json.dumps({"cambiado": "x"}), json.dumps({"cambiado": "x", "agentes": [{"usuario": a}]})]
        for m in malos:
            c, l, e = self.corre(m); self.assertNotEqual(c, 0, m); self.assertEqual(l, "", m); self.assertTrue(e.strip(), m)
            self.assertEqual((self.lee("agentes.passwd"), self.lee("agentes.acl")), antes, m)

    def acuse(self):
        f = self.r / "agentes/aplicado.json"
        return json.loads(f.read_text())["cambiado"] if f.exists() else None

    def test_acuse_solo_si_mosquitto_aplico(self):   # el núcleo dice «pendiente en el broker» mientras el acuse no sea el de su agentes.json
        b = "agente-0123456789abcdef0123456789abcdef"
        d = ag(b); d["cambiado"] = "2026-12-02T10:00:00Z"; self.assertEqual(self.corre(d)[0], 0); self.assertEqual(self.acuse(), "2026-12-02T10:00:00Z")
        (self.r / "falla").touch(); d = ag(); d["cambiado"] = "2026-12-02T11:00:00Z"   # la baja: el reinicio falla
        c, l, _ = self.corre(d); self.assertNotEqual(c, 0); self.assertEqual(l, "restart tonatiuh-mosquitto-1\n"); self.assertEqual(self.acuse(), "2026-12-02T10:00:00Z")
        c, l, _ = self.corre(None); self.assertNotEqual(c, 0); self.assertEqual(l, "restart tonatiuh-mosquitto-1\n")   # no es «sin cambios»: lo reintenta, y sigue siendo reinicio
        (self.r / "falla").unlink(); c, l, _ = self.corre(None); self.assertEqual((c, l), (0, "restart tonatiuh-mosquitto-1\n")); self.assertEqual(self.acuse(), "2026-12-02T11:00:00Z")
        self.assertEqual(self.corre(None)[:2], (0, ""))
        (self.r / "agentes/aplicado.json").write_text("{roto"); c, l, _ = self.corre(None); self.assertEqual((c, l), (0, "")); self.assertEqual(self.acuse(), "2026-12-02T11:00:00Z")   # un acuse dañado se rehace, sin señal

    def test_mosquitto_recien_arrancado_ya_los_leyo(self):   # al instalar: se escriben antes de levantar, y mosquitto los lee al arrancar
        (self.r / "falla").touch(); self.assertNotEqual(self.corre(ag("agente-0123456789abcdef0123456789abcdef"))[0], 0); self.assertIsNone(self.acuse())
        (self.r / "inspect").write_text("true 2999-01-01T00:00:00.5Z\n")
        c, l, _ = self.corre(None); self.assertEqual((c, l), (0, "")); self.assertEqual(self.acuse(), "2026-12-02T10:00:00Z")

    def test_cambio_mientras_corre(self):   # el núcleo reescribe agentes.json mientras se aplicaba el anterior: no se pierde
        a, b = "agente-0123456789abcdef0123456789abcdef", "agente-ba9876543210fedcba9876543210fedc"; d = ag(a, b); d["cambiado"] = "2026-12-02T12:00:00Z"
        (self.r / "cambia").write_text(json.dumps(d)); c, l, _ = self.corre(ag(a))
        self.assertEqual(c, 0); self.assertIn(b, self.lee("agentes.passwd")); self.assertEqual(l.count("kill -s HUP"), 2); self.assertEqual(self.acuse(), "2026-12-02T12:00:00Z")

    def test_espera_a_mqtt_cert(self):   # mqtt-cert.sh tiene a mosquitto (cambia el par): no se reinicia a la mitad
        with open(self.r / "estado-mosquitto/candado", "w") as f:
            fcntl.flock(f, fcntl.LOCK_EX); c, l, _ = self.corre(ag("agente-0123456789abcdef0123456789abcdef"))
        self.assertNotEqual(c, 0); self.assertEqual(l, ""); self.assertEqual(self.lee("agentes.passwd"), "")
        self.assertEqual(self.corre(None)[:2], (0, "kill -s HUP tonatiuh-mosquitto-1\n"))

    def test_por_la_unidad(self):   # con ProtectSystem=strict y sus ReadWritePaths, como la arranca tonatiuh-agentes.path (no la orden suelta)
        a = "agente-0123456789abcdef0123456789abcdef"; (self.r / "agentes/agentes.json").write_text(json.dumps(ag(a))); (self.r / "agentes.py").write_bytes(G.read_bytes())
        p = subprocess.run([U, UNIDAD, self.r], env={**os.environ, "PATH": f"{self.r}/bin:{os.environ['PATH']}", "TONATIUH_RAIZ": str(self.r), "MQTT_DUENO": "0", "NUCLEO_DUENO": "0", "AGENTES_ESPERA": "1"}, capture_output=True, text=True)
        self.assertEqual(p.returncode, 0, p.stderr); self.assertIn(a, self.lee("agentes.passwd")); self.assertEqual(self.acuse(), "2026-12-02T10:00:00Z")
        self.assertEqual(self.corre(None)[:2], (0, ""))   # y lo que dejó (lo aplicado) lo entiende la siguiente corrida: sin cambios, nada

    def test_sin_archivo_no_hay_agentes(self):
        self.assertEqual(self.corre(None)[:2], (0, "")); self.assertEqual(self.lee("agentes.passwd"), "")


unittest.main()
