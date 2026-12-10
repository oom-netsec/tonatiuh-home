"""Fake Bambu cloud for the rehearsal: MQTT with TLS on 8883 and HTTPS on 443. Logs what happened, never the token.
Usage: cloud.py <cert.pem> <key.pem> <file with the token>   (account u_1234, serial SERIEDEPRUEBA01)"""
import http.server, json, socketserver, ssl, struct, sys, threading, zlib

TOKEN, SERIAL = open(sys.argv[3]).read().strip(), "SERIEDEPRUEBA01"
CTX = ssl.create_default_context(ssl.Purpose.CLIENT_AUTH); CTX.load_cert_chain(sys.argv[1], sys.argv[2])
light, subscribers = {"mode": "on"}, set()     # a report reaches every subscriber, as in the real cloud


def log(x): print(x, flush=True)


def report():
    return {"print": {"gcode_state": "RUNNING", "mc_percent": 42, "mc_remaining_time": 60, "layer_num": 50, "total_layer_num": 120, "nozzle_temper": 219.5, "nozzle_target_temper": 220, "bed_temper": 60, "bed_target_temper": 60,
                      "subtask_name": "pieza", "task_id": "777", "print_error": 0, "hms": [], "lights_report": [{"node": "chamber_light", "mode": light["mode"]}],
                      "ams": {"tray_now": "0", "ams": [{"id": "0", "humidity": "3", "tray": [{"id": "0", "tray_type": "PLA", "tray_color": "FF0000FF"}]}]}}}


class Mqtt(socketserver.StreamRequestHandler):
    def read_packet(self):
        t = self.rfile.read(1)
        if not t:
            return None, b""
        n = i = 0
        while True:
            x = self.rfile.read(1)[0]; n |= (x & 127) << (7 * i); i += 1
            if not x & 128:
                return t[0], self.rfile.read(n)

    def publish(self, d):
        b = json.dumps(d).encode(); t = f"device/{SERIAL}/report".encode(); c = struct.pack(">H", len(t)) + t + b; n, l = len(c), b""
        while True:
            x = n % 128; n //= 128; l += bytes([x | 128 if n else x])
            if not n:
                break
        for o in list(subscribers):
            try:
                o.wfile.write(b"\x30" + l + c)
            except OSError:
                subscribers.discard(o)

    def handle(self):
        try:
            self.request = CTX.wrap_socket(self.request, server_side=True); self.rfile = self.request.makefile("rb"); self.wfile = self.request.makefile("wb", 0)
            while True:
                t, d = self.read_packet()
                if t is None:
                    return
                if t >> 4 == 1:
                    p, c = 10, []
                    while p < len(d):
                        n = struct.unpack(">H", d[p:p + 2])[0]; c.append(d[p + 2:p + 2 + n].decode()); p += 2 + n
                    ok = c[1:] == ["u_1234", TOKEN]; log(f"mqtt connect {c[0][:9]} {'accepted' if ok else 'REJECTED'}"); self.wfile.write(b"\x20\x02\x00" + (b"\x00" if ok else b"\x05"))
                elif t >> 4 == 8:
                    topic = d[4:4 + struct.unpack(">H", d[2:4])[0]].decode(); log(f"mqtt topic {'report' if topic == f'device/{SERIAL}/report' else 'FOREIGN'}"); self.wfile.write(b"\x90\x03" + d[:2] + b"\x00"); subscribers.add(self)
                elif t >> 4 == 3:
                    n = struct.unpack(">H", d[:2])[0]; m = json.loads(d[2 + n + (2 if t & 6 else 0):])
                    if "pushing" in m:
                        log("mqtt asks for everything"); self.publish(report())
                    elif m.get("system", {}).get("command") == "ledctrl":
                        light["mode"] = m["system"]["led_mode"]; log(f"mqtt light {light['mode']}"); self.publish({"system": m["system"] | {"result": "success"}}); self.publish({"print": {"lights_report": [{"node": "chamber_light", "mode": light["mode"]}]}})
                    else:
                        log(f"mqtt UNEXPECTED COMMAND {list(m)}")
                elif t >> 4 == 12:
                    self.wfile.write(b"\xd0\x00")
        except (OSError, IndexError):
            pass
        finally:
            subscribers.discard(self)


def png():
    def t(n, d): return struct.pack(">I", len(d)) + n + d + struct.pack(">I", zlib.crc32(n + d))
    return b"\x89PNG\r\n\x1a\n" + t(b"IHDR", struct.pack(">IIBBBBB", 1, 1, 8, 2, 0, 0, 0)) + t(b"IDAT", zlib.compress(b"\0\xff\0\0")) + t(b"IEND", b"")


class Web(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        h, a = self.headers["Host"], self.headers.get("Authorization")
        if h == "api.bambulab.com" and self.path.startswith("/v1/user-service/my/tasks"):
            ok = a == f"Bearer {TOKEN}"; log(f"api list {'accepted' if ok else 'REJECTED'}")
            d = json.dumps({"hits": [{"id": 777, "deviceId": SERIAL, "cover": "https://public-cdn.bblmw.com/x.png?firma=1"}]}).encode() if ok else b""; st, k = (200 if ok else 401), "application/json"
        else:
            log(f"image from {h} {'WITH TOKEN' if a else 'no token'}"); d, st, k = png(), 200, "image/png"
        self.send_response(st); self.send_header("Content-Type", k); self.send_header("Content-Length", str(len(d))); self.end_headers(); self.wfile.write(d)

    def log_message(self, *a): pass


class Threads(socketserver.ThreadingTCPServer):
    allow_reuse_address = daemon_threads = True


w = http.server.ThreadingHTTPServer(("", 443), Web); w.socket = CTX.wrap_socket(w.socket, server_side=True)
threading.Thread(target=w.serve_forever, daemon=True).start()
Threads(("", 8883), Mqtt).serve_forever()
