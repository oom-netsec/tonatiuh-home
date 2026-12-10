"""The fake modem: only what the usage connector needs (the UPnP description and two counters that keep going up). Logs every request."""
import http.server, time

T0 = time.time()
DESC = b"""<?xml version="1.0"?><root><device><deviceList><device><serviceList><service><serviceType>urn:schemas-upnp-org:service:WANCommonInterfaceConfig:1</serviceType><controlURL>/upnp/control/WANCommonIFC1</controlURL></service></serviceList></device></deviceList></device></root>"""


class M(http.server.BaseHTTPRequestHandler):
    def log_message(self, *a): pass
    def send(self, d):
        self.send_response(200); self.send_header("Content-Type", "text/xml"); self.send_header("Content-Length", str(len(d))); self.end_headers(); self.wfile.write(d); print(self.command, self.path, flush=True)
    def do_GET(self): self.send(DESC) if self.path == "/gatedesc.xml" else self.send_error(404)
    def do_POST(self):
        self.rfile.read(int(self.headers["Content-Length"])); a = self.headers["SOAPAction"].strip('"').split("#")[1]; v = int((time.time() - T0) * (125000 if "Received" in a else 25000))
        self.send(f"<s:Envelope xmlns:s='http://schemas.xmlsoap.org/soap/envelope/'><s:Body><u:{a}Response><New{a[3:]}>{v}</New{a[3:]}></u:{a}Response></s:Body></s:Envelope>".encode())


http.server.ThreadingHTTPServer(("", 52869), M).serve_forever()
