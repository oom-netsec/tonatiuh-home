"""Generates the Tonatiuh logo (SVG, no external fonts).  Usage: python3 brand/generate.py

Idea: the Mexica sun as a network. 8 sun rays (4 major, 4 minor) · 20 nodes on the ring (the 20 days of the tonalpohualli)
joined as links · at the centre, a T that is also the tecpatl (flint knife) of the god's tongue.
"""
import math
import pathlib

HERE = pathlib.Path(__file__).resolve().parent
# Luxury: metallic gold on black (main) and ivory on black (second). No oranges or bright colours in the brand.
BLACK, IVORY, GOLD = "#08080A", "#F4EFE4", "#D4AF37"
PALETTES = {   # light → shadow of each face; `shine` = the brightest point; `id` = prefix of the gradient ids (kept so the SVGs don't change)
    "gold": {"id": "oro", "light": ("#FFF4CF", "#E8C766", "#B88A2B"), "shadow": ("#A97C22", "#7A5716", "#4A340C"), "line": "#C9A24A", "node": "#E8C766", "shine": "#FFF4CF"},
    "ivory": {"id": "marfil", "light": ("#FFFFFF", "#EFEBE2", "#C9C5BC"), "shadow": ("#A8A49C", "#7C7973", "#4C4A46"), "line": "#B9B5AC", "node": "#EDE9E0", "shine": "#FFFFFF"},
}


def P(r, g, c=256):
    a = math.radians(g - 90)
    return c + r * math.cos(a), c + r * math.sin(a)


def pts(*ps):
    return " ".join(f"{x:.2f},{y:.2f}" for x, y in ps)


def ray(g, tip, base, middle, light, dark, gap):
    """Faceted ray: two faces (light and shadow), like carved obsidian, and an inner notch."""
    p, b1, b2, c = P(tip, g), P(base, g - middle), P(base, g + middle), P(base + gap, g)
    return f'<polygon points="{pts(p, b1, c)}" fill="{light}"/><polygon points="{pts(p, c, b2)}" fill="{dark}"/>'


def mark(mono=None, background=False, small=False, palette="gold"):
    c = PALETTES[palette]
    u = f"{c['id']}{int(background)}{int(small)}"
    if mono:
        gold = amber = jade = mono
        centre = "none"
    else:
        gold, amber, jade, centre = c["node"], c["line"], c["shine"], BLACK
    ray_light, ray_dark = (mono, mono) if mono else (f"url(#l{u})", f"url(#s{u})")
    f1, f2 = (mono, mono) if mono else (f"url(#f{u})", f"url(#g{u})")
    o = []
    if not mono:
        stops = lambda s: "".join(f'<stop offset="{k / 2}" stop-color="{x}"/>' for k, x in enumerate(s))
        o.append(f"""<defs>
<radialGradient id="l{u}" cx="256" cy="256" r="250" gradientUnits="userSpaceOnUse"><stop offset=".56" stop-color="{c['light'][2]}"/><stop offset=".72" stop-color="{c['light'][1]}"/><stop offset="1" stop-color="{c['light'][0]}"/></radialGradient>
<radialGradient id="s{u}" cx="256" cy="256" r="250" gradientUnits="userSpaceOnUse"><stop offset=".56" stop-color="{c['shadow'][2]}"/><stop offset=".78" stop-color="{c['shadow'][1]}"/><stop offset="1" stop-color="{c['shadow'][0]}"/></radialGradient>
<linearGradient id="f{u}" x1="226" y1="190" x2="256" y2="356" gradientUnits="userSpaceOnUse">{stops(c['light'])}</linearGradient>
<linearGradient id="g{u}" x1="286" y1="190" x2="256" y2="356" gradientUnits="userSpaceOnUse">{stops((c['light'][2], c['shadow'][0], c['shadow'][1]))}</linearGradient>
</defs>""")
    if background:
        o.append(f'<rect width="512" height="512" rx="112" fill="{BLACK}"/>')
    scale = (lambda s: f'<g transform="translate(256 256) scale(.84) translate(-256 -256)">{s}</g>') if background else (lambda s: s)
    # crown: 8 minor rays behind and 8 major ones in front (the four directions, longer)
    g = [] if small else [ray(k * 45 + 22.5, 198, 166, 8, ray_dark, ray_light, 7) for k in range(8)]
    g += [ray(k * 45, 250 if k % 2 == 0 else 224, 166 if not small else 140, 17 if not small else 20, ray_light, ray_dark, 9) for k in range(8)]
    # ring of 20 nodes: short links between neighbours (the network) and four jade nodes at the directions
    R = 146
    for k in range(0 if small else 20):
        a0, a1 = k * 18 + 4.4, (k + 1) * 18 - 4.4
        (x0, y0), (x1, y1) = P(R, a0), P(R, a1)
        g.append(f'<path d="M{x0:.2f} {y0:.2f}A{R} {R} 0 0 1 {x1:.2f} {y1:.2f}" fill="none" stroke="{gold}" stroke-width="2" stroke-linecap="round" opacity=".5"/>')
    for k in range(0 if small else 20):
        x, y = P(R, k * 18)
        direction = k % 5 == 0
        g.append(f'<circle cx="{x:.2f}" cy="{y:.2f}" r="{7.5 if direction else 4.4}" fill="{jade if direction else gold}"/>')
    # inner disc
    g.append(f'<circle cx="256" cy="256" r="{118 if not small else 128}" fill="{centre}" stroke="{gold}" stroke-width="{3.4 if not small else 14}"/>')
    if small:   # at 16–48 px only the rays and the T remain, thicker
        g.append(f'<g transform="translate(256 262) scale(1.12) translate(-256 -262)">')
    if not small:
        g.append(f'<circle cx="256" cy="256" r="104" fill="none" stroke="{amber}" stroke-width="1.6" opacity=".7"/>')
    # T: winged crossbar (the god's brows) and a faceted tecpatl as the stem
    g.append(f'<polygon points="{pts((178, 196), (249, 196), (249, 222), (214, 222), (196, 240), (178, 222))}" fill="{f1}"/>')
    g.append(f'<polygon points="{pts((334, 196), (263, 196), (263, 222), (298, 222), (316, 240), (334, 222))}" fill="{f2}"/>')
    g.append(f'<polygon points="{pts((249, 236), (249, 352), (226, 296))}" fill="{f1}"/>')
    g.append(f'<polygon points="{pts((263, 236), (263, 352), (286, 296))}" fill="{f2}"/>')
    if small:
        g.append('</g>')
    else:
        g.append(f'<circle cx="256" cy="172" r="8" fill="{jade}"/>')
    for x in () if small else (206, 306):   # eyes: two nodes
        g.append(f'<circle cx="{x}" cy="268" r="8" fill="{jade}"/>')
    o.append(scale("".join(g)))
    return "".join(o)


# ── word: custom letters, wide and stencilled. A cut at the same height (y 20–27) crosses them all: the horizon.
# The A is a pyramid; the dot of the I and the offering of the A are in jade.
def _poly(w, *pieces):
    return w, pieces


LETTERS = {
    "T": _poly(112, "0,0 112,0 92,20 20,20", "46,27 66,27 66,100 46,100"),
    "O": _poly(118, "16,0 102,0 118,16 118,20 0,20 0,16", "0,27 20,27 20,80 98,80 98,27 118,27 118,84 102,100 16,100 0,84"),
    "N": _poly(114, "0,0 25,0 94,69 94,27 114,27 114,100 95,100 0,5", "94,0 114,0 114,20 94,20", "0,19 20,39 20,100 0,100"),
    "A": _poly(124, "49,0 75,0 84.6,20 39.4,20", "36,27 58.6,27 23,100 1,100", "88,27 65.4,27 101,100 123,100", "*62,74 74,100 50,100"),
    "I": _poly(20, "*0,0 20,0 20,20 0,20", "0,27 20,27 20,100 0,100"),
    "U": _poly(114, "0,0 20,0 20,20 0,20", "94,0 114,0 114,20 94,20", "0,27 20,27 20,80 94,80 94,27 114,27 114,84 98,100 16,100 0,84"),
    "H": _poly(114, "0,0 20,0 20,20 0,20", "94,0 114,0 114,20 94,20", "0,27 20,27 20,46 94,46 94,27 114,27 114,100 94,100 94,66 20,66 20,100 0,100"),
}


# optical kerning between pairs: the diagonals leave a gap
PAIRS = {"AT": -26, "NA": -10, "TO": -10, "TI": -8}


def word(text, color, accent, x=0, sep=15):
    o = []
    for n, c in enumerate(text):
        w, pieces = LETTERS[c]
        o += [f'<polygon transform="translate({x} 0)" points="{z.lstrip("*")}" fill="{accent if z[0] == "*" else color}"/>' for z in pieces]
        x += w + sep + PAIRS.get(text[n:n + 2], 0)
    return "".join(o), x - sep


def svg(w, h, body, title="Tonatiuh"):
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h}" role="img" aria-label="{title}"><title>{title}</title>{body}</svg>\n'


def _metal(id_, height, palette):
    a, b, d = PALETTES[palette]["light"]
    return (f'<defs><linearGradient id="{id_}" x1="0" y1="0" x2="0" y2="{height}" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="{a}"/>'
            f'<stop offset=".5" stop-color="{b}"/><stop offset=".56" stop-color="{d}"/><stop offset="1" stop-color="{b}"/></linearGradient></defs>')


def _word(color, accent, palette):
    """color=None → the palette's metal."""
    t, width = word("TONATIUH", color or "url(#metal)", accent or PALETTES[palette]["shine"])
    return ("" if color else _metal("metal", 100, palette)) + t, width


def horizontal(color=None, accent=None, palette="gold"):
    t, width = _word(color, accent, palette)
    e = 1.75
    return svg(560 + int(width * e) + 30, 512, f'<g>{mark(palette=palette)}</g><g transform="translate(560 {256 - 50 * e:.1f}) scale({e})">{t}</g>')


def word_only(color=None, accent=None, palette="gold"):
    t, width = _word(color, accent, palette)
    return svg(int(width), 100, t)


def vertical(color=None, accent=None, palette="gold"):
    t, width = _word(color, accent, palette)
    e = 620 / width
    return svg(700, 640, f'<g transform="translate(94 0)">{mark(palette=palette)}</g><g transform="translate(40 545) scale({e:.4f})">{t}</g>')


OUTPUTS = {
    "tonatiuh.svg": svg(512, 512, mark()), "tonatiuh-icon.svg": svg(512, 512, mark(background=True)), "tonatiuh-small.svg": svg(512, 512, mark(small=True)),
    "tonatiuh-horizontal-gold.svg": horizontal(), "tonatiuh-vertical-gold.svg": vertical(), "tonatiuh-word-gold.svg": word_only(),
    "tonatiuh-ivory.svg": svg(512, 512, mark(palette="ivory")), "tonatiuh-horizontal-ivory.svg": horizontal(palette="ivory"),
    "tonatiuh-vertical-ivory.svg": vertical(palette="ivory"), "tonatiuh-word-ivory.svg": word_only(palette="ivory"),
    "tonatiuh-horizontal-light.svg": horizontal(BLACK, GOLD), "tonatiuh-word-light.svg": word_only(BLACK, GOLD),
    "tonatiuh-mono-light.svg": svg(512, 512, mark(mono=IVORY)), "tonatiuh-mono-dark.svg": svg(512, 512, mark(mono=BLACK)),
}

if __name__ == "__main__":
    for old in HERE.glob("*.svg"):
        old.unlink()
    for name, text in OUTPUTS.items():
        (HERE / name).write_text(text)
