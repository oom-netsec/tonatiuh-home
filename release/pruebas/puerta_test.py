#!/usr/bin/env python3
"""The gate's Caddyfile (audit 0.3): error responses carry the same security headers as the normal ones (one snippet, imported in
both places), there is no HSTS (each installation has its own local CA: after reinstalling, a browser would refuse to enter even
accepting the warning), and the private networks include 100.64.0.0/10 (Tailscale and other VPNs on CGNAT addresses).
release.sh also runs «caddy adapt» on it with the Caddy we build."""
import pathlib, re, sys

c = (pathlib.Path(__file__).resolve().parents[2] / "release/imagenes/puerta/Caddyfile").read_text()
mal = []


def bloque(inicio):  # the text of the block that opens at the first line starting with «inicio», up to its closing brace
    i = c.find(inicio)
    if i < 0: return ""
    n, j = 0, c.index("{", i)
    for k in range(j, len(c)):
        n += {"{": 1, "}": -1}.get(c[k], 0)
        if n == 0: return c[j:k + 1]
    return ""


cab = bloque("(cabeceras)")
for h in ("Content-Security-Policy", "X-Content-Type-Options nosniff", "X-Frame-Options DENY", "Referrer-Policy no-referrer", "Permissions-Policy", "Cross-Origin-Opener-Policy", "-Server"):
    if h not in cab: mal.append(f"(cabeceras) without {h}")
if "import cabeceras" not in bloque("handle_errors"): mal.append("handle_errors does not import cabeceras")
if "import cabeceras" not in bloque("\troute {"): mal.append("the site's route does not import cabeceras")
if "Content-Security-Policy" in c.replace(cab, "", 1).split("http://:8081")[0]: mal.append("security headers written twice: only in (cabeceras)")
if re.search(r"(?i)strict-transport-security", c): mal.append("HSTS: with a local CA per installation, a reinstall would lock the browser out")
ajenos = re.findall(r"@ajeno not remote_ip (.*)", c)
if len(ajenos) != 2 or any(a.split() != ["private_ranges", "100.64.0.0/10"] for a in ajenos): mal.append(f"@ajeno: {ajenos}")
print("\n".join(f"  ✗ {m}" for m in mal) or "  ✓ puerta: same headers on errors, no HSTS, private networks with 100.64.0.0/10")
sys.exit(bool(mal))
