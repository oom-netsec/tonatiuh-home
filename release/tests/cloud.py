"""Nube de Bambu de mentira para el ensayo: MQTT con TLS en 8883 y HTTPS en 443. Anota qué pasó, nunca el token.
Uso: cloud.py <cert.pem> <key.pem> <archivo con el token>   (cuenta u_1234, serie SERIEDEPRUEBA01)"""
import http.server, json, socketserver, ssl, struct, sys, threading, zlib

TOKEN, SERIE = open(sys.argv[3]).read().strip(), "SERIEDEPRUEBA01"
CTX = ssl.create_default_context(ssl.Purpose.CLIENT_AUTH); CTX.load_cert_chain(sys.argv[1], sys.argv[2])
luz, suscritos = {"modo": "on"}, set()     # un reporte llega a todos los suscritos, como en la nube real


def anota(x): print(x, flush=True)


def reporte():
    return {"print": {"gcode_state": "RUNNING", "mc_percent": 42, "mc_remaining_time": 60, "layer_num": 50, "total_layer_num": 120, "nozzle_temper": 219.5, "nozzle_target_temper": 220, "bed_temper": 60, "bed_target_temper": 60,
                      "subtask_name": "pieza", "task_id": "777", "print_error": 0, "hms": [], "lights_report": [{"node": "chamber_light", "mode": luz["modo"]}],
                      "ams": {"tray_now": "0", "ams": [{"id": "0", "humidity": "3", "tray": [{"id": "0", "tray_type": "PLA", "tray_color": "FF0000FF"}]}]}}}


class Mqtt(socketserver.StreamRequestHandler):
    def leer(self):
        t = self.rfile.read(1)
        if not t:
            return None, b""
        n = i = 0
        while True:
            x = self.rfile.read(1)[0]; n |= (x & 127) << (7 * i); i += 1
            if not x & 128:
                return t[0], self.rfile.read(n)

    def publicar(self, d):
        b = json.dumps(d).encode(); t = f"device/{SERIE}/report".encode(); c = struct.pack(">H", len(t)) + t + b; n, l = len(c), b""
        while True:
            x = n % 128; n //= 128; l += bytes([x | 128 if n else x])
            if not n:
                break
        for o in list(suscritos):
            try:
                o.wfile.write(b"\x30" + l + c)
            except OSError:
                suscritos.discard(o)

    def handle(self):
        try:
            self.request = CTX.wrap_socket(self.request, server_side=True); self.rfile = self.request.makefile("rb"); self.wfile = self.request.makefile("wb", 0)
            while True:
                t, d = self.leer()
                if t is None:
                    return
                if t >> 4 == 1:
                    p, c = 10, []
                    while p < len(d):
                        n = struct.unpack(">H", d[p:p + 2])[0]; c.append(d[p + 2:p + 2 + n].decode()); p += 2 + n
                    bien = c[1:] == ["u_1234", TOKEN]; anota(f"mqtt entra {c[0][:9]} {'aceptado' if bien else 'RECHAZADO'}"); self.wfile.write(b"\x20\x02\x00" + (b"\x00" if bien else b"\x05"))
                elif t >> 4 == 8:
                    tema = d[4:4 + struct.unpack(">H", d[2:4])[0]].decode(); anota(f"mqtt tema {'reporte' if tema == f'device/{SERIE}/report' else 'AJENO'}"); self.wfile.write(b"\x90\x03" + d[:2] + b"\x00"); suscritos.add(self)
                elif t >> 4 == 3:
                    n = struct.unpack(">H", d[:2])[0]; m = json.loads(d[2 + n + (2 if t & 6 else 0):])
                    if "pushing" in m:
                        anota("mqtt pide todo"); self.publicar(reporte())
                    elif m.get("system", {}).get("command") == "ledctrl":
                        luz["modo"] = m["system"]["led_mode"]; anota(f"mqtt luz {luz['modo']}"); self.publicar({"system": m["system"] | {"result": "success"}}); self.publicar({"print": {"lights_report": [{"node": "chamber_light", "mode": luz["modo"]}]}})
                    else:
                        anota(f"mqtt ORDEN INESPERADA {list(m)}")
                elif t >> 4 == 12:
                    self.wfile.write(b"\xd0\x00")
        except (OSError, IndexError):
            pass
        finally:
            suscritos.discard(self)


def png():
    def t(n, d): return struct.pack(">I", len(d)) + n + d + struct.pack(">I", zlib.crc32(n + d))
    return b"\x89PNG\r\n\x1a\n" + t(b"IHDR", struct.pack(">IIBBBBB", 1, 1, 8, 2, 0, 0, 0)) + t(b"IDAT", zlib.compress(b"\0\xff\0\0")) + t(b"IEND", b"")


class Web(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        h, a = self.headers["Host"], self.headers.get("Authorization")
        if h == "api.bambulab.com" and self.path.startswith("/v1/user-service/my/tasks"):
            bien = a == f"Bearer {TOKEN}"; anota(f"api lista {'aceptada' if bien else 'RECHAZADA'}")
            d = json.dumps({"hits": [{"id": 777, "deviceId": SERIE, "cover": "https://public-cdn.bblmw.com/x.png?firma=1"}]}).encode() if bien else b""; st, k = (200 if bien else 401), "application/json"
        else:
            anota(f"imagen de {h} {'CON TOKEN' if a else 'sin token'}"); d, st, k = png(), 200, "image/png"
        self.send_response(st); self.send_header("Content-Type", k); self.send_header("Content-Length", str(len(d))); self.end_headers(); self.wfile.write(d)

    def log_message(self, *a): pass


class Hilos(socketserver.ThreadingTCPServer):
    allow_reuse_address = daemon_threads = True


w = http.server.ThreadingHTTPServer(("", 443), Web); w.socket = CTX.wrap_socket(w.socket, server_side=True)
threading.Thread(target=w.serve_forever, daemon=True).start()
Hilos(("", 8883), Mqtt).serve_forever()
