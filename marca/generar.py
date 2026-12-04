"""Genera el logo de Tonatiuh (SVG, sin fuentes externas).  Uso: python3 marca/generar.py

Idea: el sol mexica como red. 8 rayos solares (4 mayores, 4 menores) · 20 nodos en el anillo (los 20 días del tonalpohualli)
unidos como enlaces · al centro, una T que es a la vez el técpatl (cuchillo de pedernal) de la lengua del dios.
"""
import math
import pathlib

AQUI = pathlib.Path(__file__).resolve().parent
# Lujo: oro metálico sobre negro (principal) y marfil sobre negro (segunda). Sin naranjas ni colores vivos en la marca.
NEGRO, MARFIL, ORO = "#08080A", "#F4EFE4", "#D4AF37"
OBSIDIANA, HUESO = NEGRO, MARFIL
PALETAS = {   # luz → sombra de cada cara; `brillo` = el punto más claro
    "oro": {"luz": ("#FFF4CF", "#E8C766", "#B88A2B"), "sombra": ("#A97C22", "#7A5716", "#4A340C"), "linea": "#C9A24A", "nodo": "#E8C766", "brillo": "#FFF4CF"},
    "marfil": {"luz": ("#FFFFFF", "#EFEBE2", "#C9C5BC"), "sombra": ("#A8A49C", "#7C7973", "#4C4A46"), "linea": "#B9B5AC", "nodo": "#EDE9E0", "brillo": "#FFFFFF"},
}


def P(r, g, c=256):
    a = math.radians(g - 90)
    return c + r * math.cos(a), c + r * math.sin(a)


def pts(*ps):
    return " ".join(f"{x:.2f},{y:.2f}" for x, y in ps)


def rayo(g, punta, base, medio, claro, oscuro, aire):
    """Rayo facetado: dos caras (luz y sombra), como obsidiana tallada, y una muesca interior."""
    p, b1, b2, c = P(punta, g), P(base, g - medio), P(base, g + medio), P(base + aire, g)
    return f'<polygon points="{pts(p, b1, c)}" fill="{claro}"/><polygon points="{pts(p, c, b2)}" fill="{oscuro}"/>'


def marca(mono=None, fondo=False, chico=False, paleta="oro"):
    c, u = PALETAS[paleta], f"{paleta}{int(fondo)}{int(chico)}"
    if mono:
        oro = ambar = jade = hueso = mono
        centro = "none"
    else:
        oro, ambar, jade, centro, hueso = c["nodo"], c["linea"], c["brillo"], NEGRO, c["brillo"]
    ray_claro, ray_osc = (mono, mono) if mono else (f"url(#l{u})", f"url(#s{u})")
    f1, f2 = (mono, mono) if mono else (f"url(#f{u})", f"url(#g{u})")
    o = []
    if not mono:
        par = lambda s: "".join(f'<stop offset="{k / 2}" stop-color="{x}"/>' for k, x in enumerate(s))
        o.append(f"""<defs>
<radialGradient id="l{u}" cx="256" cy="256" r="250" gradientUnits="userSpaceOnUse"><stop offset=".56" stop-color="{c['luz'][2]}"/><stop offset=".72" stop-color="{c['luz'][1]}"/><stop offset="1" stop-color="{c['luz'][0]}"/></radialGradient>
<radialGradient id="s{u}" cx="256" cy="256" r="250" gradientUnits="userSpaceOnUse"><stop offset=".56" stop-color="{c['sombra'][2]}"/><stop offset=".78" stop-color="{c['sombra'][1]}"/><stop offset="1" stop-color="{c['sombra'][0]}"/></radialGradient>
<linearGradient id="f{u}" x1="226" y1="190" x2="256" y2="356" gradientUnits="userSpaceOnUse">{par(c['luz'])}</linearGradient>
<linearGradient id="g{u}" x1="286" y1="190" x2="256" y2="356" gradientUnits="userSpaceOnUse">{par((c['luz'][2], c['sombra'][0], c['sombra'][1]))}</linearGradient>
</defs>""")
    if fondo:
        o.append(f'<rect width="512" height="512" rx="112" fill="{NEGRO}"/>')
    esc = (lambda s: f'<g transform="translate(256 256) scale(.84) translate(-256 -256)">{s}</g>') if fondo else (lambda s: s)
    # corona: 8 rayos menores detrás y 8 mayores delante (los cuatro rumbos, más largos)
    g = [] if chico else [rayo(k * 45 + 22.5, 198, 166, 8, ray_osc, ray_claro, 7) for k in range(8)]
    g += [rayo(k * 45, 250 if k % 2 == 0 else 224, 166 if not chico else 140, 17 if not chico else 20, ray_claro, ray_osc, 9) for k in range(8)]
    # anillo de 20 nodos: enlaces cortos entre vecinos (la red) y cuatro nodos de jade en los rumbos
    R = 146
    for k in range(0 if chico else 20):
        a0, a1 = k * 18 + 4.4, (k + 1) * 18 - 4.4
        (x0, y0), (x1, y1) = P(R, a0), P(R, a1)
        g.append(f'<path d="M{x0:.2f} {y0:.2f}A{R} {R} 0 0 1 {x1:.2f} {y1:.2f}" fill="none" stroke="{oro}" stroke-width="2" stroke-linecap="round" opacity=".5"/>')
    for k in range(0 if chico else 20):
        x, y = P(R, k * 18)
        rumbo = k % 5 == 0
        g.append(f'<circle cx="{x:.2f}" cy="{y:.2f}" r="{7.5 if rumbo else 4.4}" fill="{jade if rumbo else oro}"/>')
    # disco interior
    g.append(f'<circle cx="256" cy="256" r="{118 if not chico else 128}" fill="{centro}" stroke="{oro}" stroke-width="{3.4 if not chico else 14}"/>')
    if chico:   # en 16–48 px solo quedan rayos y T, más gruesa
        g.append(f'<g transform="translate(256 262) scale(1.12) translate(-256 -262)">')
    if not chico:
        g.append(f'<circle cx="256" cy="256" r="104" fill="none" stroke="{ambar}" stroke-width="1.6" opacity=".7"/>')
    # T: travesaño en ala (cejas del dios) y técpatl facetado como asta
    g.append(f'<polygon points="{pts((178, 196), (249, 196), (249, 222), (214, 222), (196, 240), (178, 222))}" fill="{f1}"/>')
    g.append(f'<polygon points="{pts((334, 196), (263, 196), (263, 222), (298, 222), (316, 240), (334, 222))}" fill="{f2}"/>')
    g.append(f'<polygon points="{pts((249, 236), (249, 352), (226, 296))}" fill="{f1}"/>')
    g.append(f'<polygon points="{pts((263, 236), (263, 352), (286, 296))}" fill="{f2}"/>')
    if chico:
        g.append('</g>')
    else:
        g.append(f'<circle cx="256" cy="172" r="8" fill="{jade}"/>')
    for x in () if chico else (206, 306):   # ojos: dos nodos
        g.append(f'<circle cx="{x}" cy="268" r="8" fill="{jade}"/>')
    o.append(esc("".join(g)))
    return "".join(o)


# ── palabra: letras propias, anchas y en esténcil. Un corte a la misma altura (y 20–27) cruza todas: el horizonte.
# La A es una pirámide; el punto de la I y la ofrenda de la A van en jade.
def _poli(w, *piezas):
    return w, piezas


LETRAS = {
    "T": _poli(112, "0,0 112,0 92,20 20,20", "46,27 66,27 66,100 46,100"),
    "O": _poli(118, "16,0 102,0 118,16 118,20 0,20 0,16", "0,27 20,27 20,80 98,80 98,27 118,27 118,84 102,100 16,100 0,84"),
    "N": _poli(114, "0,0 25,0 94,69 94,27 114,27 114,100 95,100 0,5", "94,0 114,0 114,20 94,20", "0,19 20,39 20,100 0,100"),
    "A": _poli(124, "49,0 75,0 84.6,20 39.4,20", "36,27 58.6,27 23,100 1,100", "88,27 65.4,27 101,100 123,100", "*62,74 74,100 50,100"),
    "I": _poli(20, "*0,0 20,0 20,20 0,20", "0,27 20,27 20,100 0,100"),
    "U": _poli(114, "0,0 20,0 20,20 0,20", "94,0 114,0 114,20 94,20", "0,27 20,27 20,80 94,80 94,27 114,27 114,84 98,100 16,100 0,84"),
    "H": _poli(114, "0,0 20,0 20,20 0,20", "94,0 114,0 114,20 94,20", "0,27 20,27 20,46 94,46 94,27 114,27 114,100 94,100 94,66 20,66 20,100 0,100"),
}


# ajuste óptico entre pares: las diagonales dejan hueco
PARES = {"AT": -26, "NA": -10, "TO": -10, "TI": -8}


def palabra(texto, color, acento, x=0, sep=15):
    o = []
    for n, c in enumerate(texto):
        w, piezas = LETRAS[c]
        o += [f'<polygon transform="translate({x} 0)" points="{z.lstrip("*")}" fill="{acento if z[0] == "*" else color}"/>' for z in piezas]
        x += w + sep + PARES.get(texto[n:n + 2], 0)
    return "".join(o), x - sep


def svg(w, h, cuerpo, titulo="Tonatiuh"):
    return f'<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h}" role="img" aria-label="{titulo}"><title>{titulo}</title>{cuerpo}</svg>\n'


def _metal(id_, alto, paleta):
    a, b, d = PALETAS[paleta]["luz"]
    return (f'<defs><linearGradient id="{id_}" x1="0" y1="0" x2="0" y2="{alto}" gradientUnits="userSpaceOnUse"><stop offset="0" stop-color="{a}"/>'
            f'<stop offset=".5" stop-color="{b}"/><stop offset=".56" stop-color="{d}"/><stop offset="1" stop-color="{b}"/></linearGradient></defs>')


def _palabra(color, acento, paleta):
    """color=None → metal de la paleta."""
    t, ancho = palabra("TONATIUH", color or "url(#metal)", acento or PALETAS[paleta]["brillo"])
    return ("" if color else _metal("metal", 100, paleta)) + t, ancho


def horizontal(color=None, acento=None, paleta="oro"):
    t, ancho = _palabra(color, acento, paleta)
    e = 1.75
    return svg(560 + int(ancho * e) + 30, 512, f'<g>{marca(paleta=paleta)}</g><g transform="translate(560 {256 - 50 * e:.1f}) scale({e})">{t}</g>')


def solo_palabra(color=None, acento=None, paleta="oro"):
    t, ancho = _palabra(color, acento, paleta)
    return svg(int(ancho), 100, t)


def vertical(color=None, acento=None, paleta="oro"):
    t, ancho = _palabra(color, acento, paleta)
    e = 620 / ancho
    return svg(700, 640, f'<g transform="translate(94 0)">{marca(paleta=paleta)}</g><g transform="translate(40 545) scale({e:.4f})">{t}</g>')


SALIDAS = {
    "tonatiuh.svg": svg(512, 512, marca()), "tonatiuh-icono.svg": svg(512, 512, marca(fondo=True)), "tonatiuh-chico.svg": svg(512, 512, marca(chico=True)),
    "tonatiuh-horizontal-oro.svg": horizontal(), "tonatiuh-vertical-oro.svg": vertical(), "tonatiuh-palabra-oro.svg": solo_palabra(),
    "tonatiuh-marfil.svg": svg(512, 512, marca(paleta="marfil")), "tonatiuh-horizontal-marfil.svg": horizontal(paleta="marfil"),
    "tonatiuh-vertical-marfil.svg": vertical(paleta="marfil"), "tonatiuh-palabra-marfil.svg": solo_palabra(paleta="marfil"),
    "tonatiuh-horizontal-claro.svg": horizontal(NEGRO, ORO), "tonatiuh-palabra-claro.svg": solo_palabra(NEGRO, ORO),
    "tonatiuh-mono-claro.svg": svg(512, 512, marca(mono=MARFIL)), "tonatiuh-mono-oscuro.svg": svg(512, 512, marca(mono=NEGRO)),
}

if __name__ == "__main__":
    for viejo in AQUI.glob("*.svg"):
        viejo.unlink()
    for nombre, texto in SALIDAS.items():
        (AQUI / nombre).write_text(texto)
