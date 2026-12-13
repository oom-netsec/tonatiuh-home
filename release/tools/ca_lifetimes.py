#!/usr/bin/env python3
"""The edge's local CA lifetimes against the clock of a Pi that may never be online (verification 0.5 VS2). Reads the Caddyfile's
intermediate_lifetime and renewal_window_ratio (pki > ca local) and the leaf's lifetime (issuer internal) and asserts, by Caddy's and
certmagic's own rules, that no leaf is ever clamped, that a clock behind by up to 132 days is tolerated, and that the edge still
starts until day 2800 of its root. Rerun it whenever Caddy or certmagic is bumped: the constants below are theirs.
Usage: python3 -I ca_lifetimes.py [Caddyfile]   (exit 1 with one line per problem)"""
import pathlib, re, sys

ROOT = 3600            # days: defaultRootLifetime, caddypki/ca.go:475 in Caddy 2.11.9; the root is never renewed (maintain.go)
INTER_RATIO = 0.2      # defaultRenewalWindowRatio, caddypki/ca.go:478: the intermediate is renewed when this much of it is left
LEAF_RATIO = 1 / 3     # DefaultRenewalWindowRatio, certmagic 0.25.6 maintain.go:1015: a leaf is renewed with a third left
LEAF, TOLERANCE, STARTS_UNTIL = 397, 132, 2800   # what the docs and the note promise


def block(c, start):   # the text of the block that opens at the first line starting with «start»
    i = c.find(start)
    if i < 0:
        return ""
    n, j = 0, c.index("{", i)
    for k in range(j, len(c)):
        n += {"{": 1, "}": -1}.get(c[k], 0)
        if n == 0:
            return c[j:k + 1]
    return ""


def problems(c):
    ca, leaf_block = block(c, "\t\tca local"), block(c, "\t\tissuer internal")
    days = lambda b, k: int(m.group(1)) if (m := re.search(rf"\b{k} (\d+)d\b", b)) else None
    inter, leaf = days(ca, "intermediate_lifetime"), days(leaf_block, "lifetime")
    ratio = float(m.group(1)) if (m := re.search(r"\brenewal_window_ratio ([0-9.]+)\b", ca)) else INTER_RATIO
    if inter is None or leaf is None:
        return ["no intermediate_lifetime in ca local, or no lifetime in issuer internal"]
    out = []
    # Caddy clamps a leaf to its intermediate's end (caddytls/internalissuer.go:124). The last leaf the old intermediate signs comes
    # just before it is renewed, with ratio × its life left: it is whole only if that is at least the leaf's life
    if ratio * inter < leaf:
        out.append(f"a leaf can be clamped to {ratio * inter:.0f} days: the intermediate is renewed with {ratio} of {inter} d left, under the leaf's {leaf} d")
    if leaf < LEAF:
        out.append(f"the leaf lasts {leaf} d, under the {LEAF} d promised")
    # a leaf is renewed with a third of it left: a clock up to that far behind still sees the one in use as valid
    if leaf * LEAF_RATIO < TOLERANCE:
        out.append(f"a clock behind by more than {leaf * LEAF_RATIO:.0f} days sees an expired leaf, under the {TOLERANCE} promised")
    # Caddy refuses to start once the root has no more left than one intermediate lifetime (caddypki/ca.go:171)
    if ROOT - inter < STARTS_UNTIL:
        out.append(f"the edge stops starting on day {ROOT - inter} of its root, before day {STARTS_UNTIL}")
    return out


if __name__ == "__main__":
    f = pathlib.Path(sys.argv[1] if len(sys.argv) > 1 else pathlib.Path(__file__).resolve().parents[1] / "images/edge/Caddyfile")
    p = problems(f.read_text())
    print("\n".join(f"  ✗ {x}" for x in p) or f"  ✓ the edge's CA: no leaf clamped, {TOLERANCE} days of clock lag, starts until day {STARTS_UNTIL}")
    sys.exit(bool(p))
