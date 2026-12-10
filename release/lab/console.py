"""Drives a VM's serial console (QEMU's unix socket) through a script, like a tiny expect: for systems configured from
their console on first boot (OPNsense). Every line read is appended to the log.
Script lines: «wait <seconds> <regex>» (until the output matches), «send <text>» (\\n, \\r and \\x.. are escapes),
«sendline <text>» (the text as it is, then Enter), «sleep <seconds>». A wait that times out exits 1 and names the regex.
Usage: console.py <socket> <log> <script>"""
import re, socket, sys, time

sock_path, log_path, script = sys.argv[1:4]
s = socket.socket(socket.AF_UNIX)
s.connect(sock_path)
s.settimeout(1)
log = open(log_path, "ab")
buf = b""


def leer():
    global buf
    try:
        d = s.recv(65536)
    except socket.timeout:
        return
    if d:
        buf += d
        log.write(d)
        log.flush()


for n, linea in enumerate(open(script, encoding="utf-8").read().splitlines(), 1):
    if not linea.strip() or linea.startswith("#"):
        continue
    orden, _, arg = linea.partition(" ")
    if orden == "wait":
        segundos, _, patron = arg.partition(" ")
        r = re.compile(patron.encode())
        hasta = time.time() + float(segundos)
        while not r.search(buf):
            if time.time() > hasta:
                sys.exit(f"console.py: line {n}: no «{patron}» within {segundos}s")
            leer()
        buf = buf[r.search(buf).end():]   # what was matched is consumed
    elif orden in ("send", "sendline"):
        texto = arg + "\r" if orden == "sendline" else arg.encode().decode("unicode_escape")
        for c in texto:   # one byte at a time: a serial console drops a fast burst
            s.sendall(c.encode())
            time.sleep(0.01)
    elif orden == "sleep":
        hasta = time.time() + float(arg)
        while time.time() < hasta:
            leer()
    else:
        sys.exit(f"console.py: line {n}: unknown command {orden}")
