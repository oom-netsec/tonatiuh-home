"""The get: cells' fake Release on the simulated LAN (inside the test VM): serves a folder laid out like GitHub Releases
(latest/download/… and download/v<version>/…) over plain http on port 80. Usage: python3 release-server.py <folder>"""
import functools, http.server, socketserver, sys


class Server(http.server.ThreadingHTTPServer):
    def server_bind(self):   # HTTPServer's asks socket.getfqdn() first: ~20 s of DNS in the VM's isolated namespace (verification 0.5c)
        socketserver.TCPServer.server_bind(self)
        self.server_name, self.server_port = "release", self.server_address[1]


Server(("", 80), functools.partial(http.server.SimpleHTTPRequestHandler, directory=sys.argv[1])).serve_forever()
