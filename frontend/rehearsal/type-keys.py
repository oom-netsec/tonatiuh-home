"""Runs a command in a terminal and answers N prompts (ending in ":") with the line from a file, which is never printed.
Usage: rehearsal/type-keys.py <file> <N> command…"""
import os, pty, re, sys, time

secreto, n = open(sys.argv[1]).read().strip(), int(sys.argv[2])
pid, fd = pty.fork()
if pid == 0:
    os.execvp(sys.argv[3], sys.argv[3:])
b, fin = b"", time.time() + 90
while time.time() < fin:
    try:
        d = os.read(fd, 4000)
    except OSError:
        break
    if not d:
        break
    sys.stdout.write(d.decode(errors="replace").replace(secreto, "***")); b += d
    if n and re.search(rb":\s*$", b):
        time.sleep(0.4); os.write(fd, secreto.encode() + b"\n"); b = b""; n -= 1
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]) or bool(n))
