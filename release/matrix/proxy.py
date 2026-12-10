"""Proxy HTTP para las VMs de la matriz: su única salida (QEMU con restrict=on y guestfwd). Solo deja pasar a direcciones públicas:
nada de la LAN de la laptop, de redes privadas, CGNAT, link-local ni loopback. CONNECT para HTTPS y GET/HEAD con URL absoluta para HTTP.
Uso: proxy.py <puerto>   (escucha en 127.0.0.1). Solo biblioteca estándar."""
import ipaddress, select, socket, socketserver, sys, urllib.parse


def publicas(host, puerto):
    """Las direcciones (IPv4 primero) a las que se conectaría, o [] si alguna de las que resuelve no es pública."""
    try:
        infos = socket.getaddrinfo(host, puerto, type=socket.SOCK_STREAM)
    except OSError:
        return []
    if not infos or not all(ipaddress.ip_address(i[4][0].split("%")[0]).is_global for i in infos):
        return []
    return sorted({i[4][:2] for i in infos}, key=lambda d: ":" in d[0])


def conectar(direcciones):
    """La primera que conteste: la laptop puede no tener salida IPv6 aunque el nombre la tenga."""
    for d in direcciones:
        try:
            return socket.create_connection(d, timeout=30)
        except OSError:
            continue
    return None


def tubo(a, b):
    while True:
        listos, _, _ = select.select([a, b], [], [], 300)
        if not listos:
            return
        for s in listos:
            d = s.recv(65536)
            if not d:
                return
            (b if s is a else a).sendall(d)


class Pedido(socketserver.StreamRequestHandler):
    def handle(self):
        primera = self.rfile.readline(8192).decode("latin-1")
        partes = primera.split()
        if len(partes) != 3:
            return
        metodo, destino, version = partes
        cabeceras = []
        while (l := self.rfile.readline(8192)) not in (b"\r\n", b"\n", b""):
            cabeceras.append(l)
        if metodo == "CONNECT":
            host, _, puerto = destino.rpartition(":")
            puerto = int(puerto or 443)
        else:
            u = urllib.parse.urlsplit(destino)
            if u.scheme != "http" or not u.hostname:
                return self.no(400)
            host, puerto = u.hostname, u.port or 80
        a = publicas(host.strip("[]"), puerto)
        if not a:
            print(f"negado {metodo} {destino}", file=sys.stderr, flush=True)
            return self.no(403)
        s = conectar(a)
        if s is None:
            print(f"sin conexión {metodo} {destino}", file=sys.stderr, flush=True)
            return self.no(502)
        with s:
            if metodo == "CONNECT":
                self.wfile.write(b"HTTP/1.1 200 Conectado\r\n\r\n")
            else:
                ruta = urllib.parse.urlsplit(destino)._replace(scheme="", netloc="").geturl() or "/"
                s.sendall(f"{metodo} {ruta} {version}\r\n".encode() + b"".join(c for c in cabeceras if not c.lower().startswith(b"proxy-")) + b"\r\n")
            tubo(self.connection, s)

    def no(self, codigo):
        self.wfile.write(f"HTTP/1.1 {codigo} No\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".encode())


class Servidor(socketserver.ThreadingTCPServer):
    daemon_threads = allow_reuse_address = True


if __name__ == "__main__":
    Servidor(("127.0.0.1", int(sys.argv[1])), Pedido).serve_forever()
