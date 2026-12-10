"""HTTP proxy for the matrix's VMs: their only way out (QEMU with restrict=on and guestfwd). It only lets through to public addresses:
nothing of the laptop's LAN, private networks, CGNAT, link-local or loopback. CONNECT for HTTPS and GET/HEAD with an absolute URL for HTTP.
Usage: proxy.py <port>   (listens on 127.0.0.1). Standard library only."""
import ipaddress, select, socket, socketserver, sys, urllib.parse


def public_addresses(host, port):
    """The addresses (IPv4 first) it would connect to, or [] if any of the ones it resolves to is not public."""
    try:
        infos = socket.getaddrinfo(host, port, type=socket.SOCK_STREAM)
    except OSError:
        return []
    if not infos or not all(ipaddress.ip_address(i[4][0].split("%")[0]).is_global for i in infos):
        return []
    return sorted({i[4][:2] for i in infos}, key=lambda d: ":" in d[0])


def connect(addresses):
    """The first one that answers: the laptop may have no IPv6 way out even if the name has one."""
    for d in addresses:
        try:
            return socket.create_connection(d, timeout=30)
        except OSError:
            continue
    return None


def pipe(a, b):
    while True:
        ready, _, _ = select.select([a, b], [], [], 300)
        if not ready:
            return
        for s in ready:
            d = s.recv(65536)
            if not d:
                return
            (b if s is a else a).sendall(d)


class Request(socketserver.StreamRequestHandler):
    def handle(self):
        first = self.rfile.readline(8192).decode("latin-1")
        parts = first.split()
        if len(parts) != 3:
            return
        method, target, version = parts
        headers = []
        while (l := self.rfile.readline(8192)) not in (b"\r\n", b"\n", b""):
            headers.append(l)
        if method == "CONNECT":
            host, _, port = target.rpartition(":")
            port = int(port or 443)
        else:
            u = urllib.parse.urlsplit(target)
            if u.scheme != "http" or not u.hostname:
                return self.deny(400)
            host, port = u.hostname, u.port or 80
        a = public_addresses(host.strip("[]"), port)
        if not a:
            print(f"denied {method} {target}", file=sys.stderr, flush=True)
            return self.deny(403)
        s = connect(a)
        if s is None:
            print(f"no connection {method} {target}", file=sys.stderr, flush=True)
            return self.deny(502)
        with s:
            if method == "CONNECT":
                self.wfile.write(b"HTTP/1.1 200 Connected\r\n\r\n")
            else:
                path = urllib.parse.urlsplit(target)._replace(scheme="", netloc="").geturl() or "/"
                s.sendall(f"{method} {path} {version}\r\n".encode() + b"".join(c for c in headers if not c.lower().startswith(b"proxy-")) + b"\r\n")
            pipe(self.connection, s)

    def deny(self, code):
        self.wfile.write(f"HTTP/1.1 {code} No\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".encode())


class Server(socketserver.ThreadingTCPServer):
    daemon_threads = allow_reuse_address = True


if __name__ == "__main__":
    Server(("127.0.0.1", int(sys.argv[1])), Request).serve_forever()
