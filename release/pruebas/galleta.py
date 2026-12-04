"""La sesión de una cuenta, reutilizada por los ayudantes de real.sh (bambu.py, agente.py, video.py, lector.py) en el cliente de ensayo:
el núcleo admite a lo más 20 entradas buenas por cuenta cada 15 minutos (1.16), y el ensayo pregunta muchas veces. Se guarda en el /tmp
del cliente (no en /t, que es de solo lectura) y antes de usarla se pregunta si sigue viva; si no (salió, se restauró la base), se entra otra vez."""
import os


def galleta(usuario, entrar, vale):
    f = f"/tmp/galleta-{usuario}"
    try:
        with open(f) as a:
            c = a.read().strip()
        if c and vale(c):
            return c
    except OSError:
        pass
    c = entrar()
    fd = os.open(f, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
    os.write(fd, c.encode()); os.close(fd)
    return c


def olvidar(usuario):   # tras salir con ella
    try:
        os.unlink(f"/tmp/galleta-{usuario}")
    except FileNotFoundError:
        pass
