"""The get: cells' fake Release on the simulated LAN (inside the test VM): serves a folder laid out like GitHub Releases
(latest/download/… and download/v<version>/…) over plain http on port 80. Usage: python3 release-server.py <folder>"""
import functools, http.server, sys

http.server.ThreadingHTTPServer(("", 80), functools.partial(http.server.SimpleHTTPRequestHandler, directory=sys.argv[1])).serve_forever()
