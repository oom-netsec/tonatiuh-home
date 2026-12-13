#!/usr/bin/env python3
"""The edge's Caddyfile (audit 0.3): error responses carry the same security headers as the normal ones (one snippet, imported in
both places), there is no HSTS (each installation has its own local CA: after reinstalling, a browser would refuse to enter even
accepting the warning), and the private networks include 100.64.0.0/10 (Tailscale and other VPNs on CGNAT addresses).
release.sh also runs «caddy adapt» on it with the Caddy we build."""
import pathlib, re, sys

c = (pathlib.Path(__file__).resolve().parents[2] / "release/images/edge/Caddyfile").read_text()
bad = []


def block(start):  # the text of the block that opens at the first line starting with «start», up to its closing brace
    i = c.find(start)
    if i < 0: return ""
    n, j = 0, c.index("{", i)
    for k in range(j, len(c)):
        n += {"{": 1, "}": -1}.get(c[k], 0)
        if n == 0: return c[j:k + 1]
    return ""


hdr = block("(security_headers)")
for h in ("Content-Security-Policy", "X-Content-Type-Options nosniff", "X-Frame-Options DENY", "Referrer-Policy no-referrer", "Permissions-Policy", "Cross-Origin-Opener-Policy", "-Server"):
    if h not in hdr: bad.append(f"(security_headers) without {h}")
# a failed request's log never carries the video key: 0.4's parameter is «key» (audit 0.4, M24), and 0.3's «clave» for old links
q = block("request>uri query")
for k in ("key", "clave"):
    if f"replace {k} REDACTED" not in q: bad.append(f"the log does not redact the query parameter «{k}»")
if "import security_headers" not in block("handle_errors"): bad.append("handle_errors does not import security_headers")
if "import security_headers" not in block("\troute {"): bad.append("the site's route does not import security_headers")
if "Content-Security-Policy" in c.replace(hdr, "", 1).split("http://:8081")[0]: bad.append("security headers written twice: only in (security_headers)")
if re.search(r"(?i)strict-transport-security", c): bad.append("HSTS: with a local CA per installation, a reinstall would lock the browser out")
outside = re.findall(r"@outside not remote_ip (.*)", c)
if len(outside) != 2 or any(a.split() != ["private_ranges", "100.64.0.0/10"] for a in outside): bad.append(f"@outside: {outside}")
# audit 0.5 S7, verification 0.5 VS2: an offline Pi's clock is the image's build time or its last shutdown (fake-hwclock): long
# lifetimes keep the leaf valid for a browser with the right time; the intermediate renewed with 400 days left, so no 397-day leaf is cut
ca = block("\t\tca local")
if not re.search(r"\bintermediate_lifetime 800d\b", ca): bad.append("the local CA's intermediate is not 800 days (intermediate_lifetime 800d)")
if not re.search(r"\brenewal_window_ratio 0\.5\b", ca): bad.append("the local CA's intermediate is not renewed at half its life (renewal_window_ratio 0.5)")
if not re.search(r"\blifetime 397d\b", block("\t\tissuer internal")): bad.append("the leaf is not 397 days (issuer internal lifetime 397d)")
# by Caddy's own rules (release/tools/ca_lifetimes.py): this Caddyfile passes; 1825 days, or 0.4's 400 days with Caddy's ratio, do not
sys.path.insert(0, str(pathlib.Path(__file__).resolve().parents[1] / "tools")); import ca_lifetimes
bad += ca_lifetimes.problems(c)
if not ca_lifetimes.problems(c.replace("intermediate_lifetime 800d", "intermediate_lifetime 1825d")): bad.append("ca_lifetimes.py passes a 1825-day intermediate")
if not ca_lifetimes.problems(re.sub(r"\n\s*renewal_window_ratio 0\.5", "", c.replace("intermediate_lifetime 800d", "intermediate_lifetime 400d"))):
    bad.append("ca_lifetimes.py passes a 400-day intermediate with Caddy's own renewal ratio")
print("\n".join(f"  ✗ {m}" for m in bad) or "  ✓ edge: same headers on errors, no HSTS, private networks with 100.64.0.0/10")
sys.exit(bool(bad))
