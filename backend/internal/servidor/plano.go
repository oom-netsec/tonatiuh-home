package servidor

import (
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"regexp"
	"strings"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/inventario"
)

// Plano de un piso para imprimir, con los colores, notas, escalera, entrada y conos de cámara del plano de siempre. 1 unidad = 1 cm.
const estiloPlano = `.cuarto{stroke:#334155;stroke-width:5}.muro{fill:none;stroke:#0f172a;stroke-width:14}
text{font-family:Inter,Helvetica,Arial,sans-serif;paint-order:stroke;stroke:#fff;stroke-width:6px;stroke-linejoin:round}
.t{font-size:44px;font-weight:700;text-anchor:middle;fill:#0f172a}.n{font-size:30px;font-weight:650;text-anchor:middle;fill:#0f172a}
.nc{font-size:22px;font-weight:600;text-anchor:middle;fill:#0f172a;dominant-baseline:middle}.a{font-size:24px;text-anchor:middle;fill:#334155}
.o{font-size:20px;font-style:italic;text-anchor:middle;fill:#475569}.c{font-size:30px;font-weight:700;text-anchor:middle;fill:#0f172a;letter-spacing:4px}
.l{font-size:22px;text-anchor:middle;fill:#64748b}.eq{fill:#2563eb;stroke:#fff;stroke-width:4}.e{font-size:20px;font-weight:600;fill:#1d4ed8}
.cono{fill:#2563eb;fill-opacity:.13;stroke:#2563eb;stroke-opacity:.5;stroke-width:3}.cam{fill:#1d4ed8;stroke:#fff;stroke-width:4}`

const patronesPlano = `<defs><pattern id="rayas" width="16" height="16" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="16" height="16" fill="#fecaca" fill-opacity="0.55"/><line x1="0" y1="0" x2="0" y2="16" stroke="#ef4444" stroke-width="3"/></pattern>
<pattern id="pergola" width="40" height="40" patternUnits="userSpaceOnUse"><rect width="40" height="40" fill="#fef9c3"/><line x1="0" y1="0" x2="40" y2="0" stroke="#a16207" stroke-width="5"/></pattern></defs>`

// rotulos del plano. Los nombres de pisos, cuartos y equipos son del dueño y no cambian.
type rotulos struct{ calle, fondo, entrada, escalera, muro, medidas, pie, pieEquipos, pieEscalera string }

var rotulosDe = map[string]rotulos{
	"es": {"CALLE ↓", "fondo", "entrada", "Escalera %s", "muro con la casa vecina", "frente %.2f m · fondo %.2f m", "Cuartos aproximados (calibrados con las puertas del plano ARA).",
		" Cuadros azules = cámaras con su campo de visión; puntos azules = otros equipos. Las 4 cámaras del DVR son exteriores.", "Rayado rojo = escalera al 2º piso (deja espacio libre abajo en cada cuarto)."},
	"en": {"STREET ↓", "back", "entrance", "Stairs %s", "wall shared with the house next door", "width %.2f m · depth %.2f m", "Approximate rooms (calibrated with the doors on the ARA plan).",
		" Blue squares = cameras with their field of view; blue dots = other devices. The 4 DVR cameras are outdoors.", "Red hatching = stairs to the 2nd floor (they leave free space below in each room)."},
}

var formaColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func xmlTexto(t string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(t))
	return b.String()
}

func puntosSVG(p [][]float64) string {
	r := make([]string, 0, len(p))
	for _, x := range p {
		if len(x) == 2 {
			r = append(r, fmt.Sprintf("%g,%g", x[0], x[1]))
		}
	}
	return strings.Join(r, " ")
}

func contorno(c inventario.Cuarto) [][]float64 {
	if len(c.Puntos) > 2 {
		return c.Puntos
	}
	return [][]float64{{c.X, c.Y}, {c.X + c.Ancho, c.Y}, {c.X + c.Ancho, c.Y + c.Fondo}, {c.X, c.Y + c.Fondo}}
}

func areaM2(p [][]float64) float64 {
	var s float64
	for i, a := range p {
		b := p[(i+1)%len(p)]
		if len(a) == 2 && len(b) == 2 {
			s += a[0]*b[1] - b[0]*a[1]
		}
	}
	return math.Abs(s) / 2e4
}

func dibujarCuartos(b *strings.Builder, l []inventario.Cuarto) {
	for _, c := range l {
		relleno, raya := "#f8fafc", ""
		if formaColor.MatchString(c.Color) {
			relleno = c.Color
		}
		switch c.Estilo {
		case "pergola":
			relleno = "url(#pergola)"
		case "punteado":
			raya = ` stroke-dasharray="14 10"`
		}
		fmt.Fprintf(b, `<polygon points="%s" fill="%s" class="cuarto"%s/>`, puntosSVG(contorno(c)), relleno, raya)
	}
	for _, c := range l {
		x, y := c.X+c.Ancho/2, c.Y+c.Fondo/2
		if len(c.Etiqueta) == 2 {
			x, y = c.Etiqueta[0], c.Etiqueta[1]
		}
		chico := c.Vertical || c.Ancho < 120 || c.Fondo < 120
		clase, giro := "n", ""
		if chico {
			clase = "nc"
		}
		if c.Vertical || c.Ancho < 120 && c.Fondo > 200 {
			giro = fmt.Sprintf(` transform="rotate(-90 %g %g)"`, x, y)
		}
		fmt.Fprintf(b, `<text x="%g" y="%g" class="%s"%s>%s</text>`, x, y, clase, giro, xmlTexto(c.Nombre))
		if chico {
			continue
		}
		fmt.Fprintf(b, `<text x="%g" y="%g" class="a">≈ %.1f m²</text>`, x, y+34, areaM2(contorno(c)))
		if c.Nota != "" {
			fmt.Fprintf(b, `<text x="%g" y="%g" class="o">%s</text>`, x, y+64, xmlTexto(c.Nota))
		}
	}
}

func dibujarExtras(b *strings.Builder, d inventario.Dibujo, r rotulos) {
	if len(d.Escalera) > 2 {
		x0, x1, y1 := math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, p := range d.Escalera {
			if len(p) == 2 {
				x0, x1, y1 = min(x0, p[0]), max(x1, p[0]), max(y1, p[1])
			}
		}
		fmt.Fprintf(b, `<polygon points="%s" fill="url(#rayas)" stroke="#dc2626" stroke-width="5" stroke-dasharray="12 8"/>`, puntosSVG(d.Escalera))
		fmt.Fprintf(b, `<text x="%g" y="%g" class="nc" fill="#b91c1c">%s</text>`, (x0+x1)/2+20, y1-40, xmlTexto(fmt.Sprintf(r.escalera, d.EscaleraNombre)))
	}
	if e := d.Entrada; len(e) == 2 && len(e[0]) == 2 && len(e[1]) == 2 {
		fmt.Fprintf(b, `<line x1="%g" y1="%g" x2="%g" y2="%g" stroke="#f59e0b" stroke-width="12"/><text x="%g" y="%g" class="e" text-anchor="middle" fill="#b45309">%s</text>`,
			e[0][0], e[0][1], e[1][0], e[1][1], (e[0][0]+e[1][0])/2, e[0][1]+35, r.entrada)
	}
}

func dibujarEquipo(b *strings.Builder, e *inventario.Equipo) {
	l := e.Lugar
	dx, dy, ancla := 22.0, 8.0, ""
	if l.Angulo != nil { // cámara: cono de visión de 90°
		r, a1, a2 := 300.0, (*l.Angulo-45)*math.Pi/180, (*l.Angulo+45)*math.Pi/180
		fmt.Fprintf(b, `<path d="M%g,%g L%.0f,%.0f A%g,%g 0 0 1 %.0f,%.0f Z" class="cono"/><rect x="%g" y="%g" width="28" height="28" rx="6" class="cam"/>`,
			l.X, l.Y, l.X+r*math.Cos(a1), l.Y+r*math.Sin(a1), r, r, l.X+r*math.Cos(a2), l.Y+r*math.Sin(a2), l.X-14, l.Y-14)
		if dx, dy = 24, -22; *l.Angulo > 20 {
			dy = 46
		}
	} else {
		fmt.Fprintf(b, `<circle cx="%g" cy="%g" r="14" class="eq"/>`, l.X, l.Y)
	}
	if len(l.Etiqueta) == 2 {
		dx, dy, ancla = l.Etiqueta[0], l.Etiqueta[1], ` text-anchor="middle"`
	}
	fmt.Fprintf(b, `<text x="%g" y="%g" class="e"%s>%s</text>`, l.X+dx, l.Y+dy, ancla, xmlTexto(e.Nombre))
}

// medidas del terreno: hasta dónde llegan muros y cuartos.
func medidas(pisos ...inventario.Piso) (w, h float64) {
	for _, p := range pisos {
		for _, m := range p.Muros {
			for i, v := range m {
				if i%2 == 0 {
					w = max(w, v)
				} else {
					h = max(h, v)
				}
			}
		}
		for _, c := range p.Cuartos {
			w, h = max(w, c.X+c.Ancho), max(h, c.Y+c.Fondo)
		}
	}
	return w, h
}

func dibujarPiso(b *strings.Builder, p inventario.Piso, equipos []*inventario.Equipo, r rotulos) {
	dibujarCuartos(b, p.Cuartos)
	dibujarExtras(b, p.Dibujo, r)
	for _, e := range equipos {
		if e.Lugar != nil && e.Lugar.Piso == p.ID {
			dibujarEquipo(b, e)
		}
	}
}

func plano(p inventario.Piso, equipos []*inventario.Equipo, r rotulos) string {
	w, h := medidas(p)
	const ox, oy = 90, 100
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="%d %d %g %g"><style>%s</style>%s<rect x="%d" y="%d" width="%g" height="%g" fill="#ffffff"/>`,
		-ox, -oy, w+2*ox, h+2*oy, estiloPlano, patronesPlano, -ox, -oy, w+2*ox, h+2*oy)
	fmt.Fprintf(&b, `<text x="%g" y="-40" class="t">%s</text>`, w/2, xmlTexto(p.Titulo))
	dibujarPiso(&b, p, equipos, r)
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%g" height="%g" class="muro"/><text x="%g" y="%g" class="c">%s</text></svg>`, w, h, w/2, h+60, r.calle)
	return b.String()
}

// hoja con todos los pisos lado a lado, calle abajo, y las medidas del terreno (como la de legado/casa-panel/tools/red/plano_svg.py).
func hoja(pisos []inventario.Piso, equipos []*inventario.Equipo, r rotulos) string {
	w, h := medidas(pisos...)
	const ox, oy = 90.0, 120.0
	paso := w + 175
	ancho, alto := 2*ox+paso*float64(max(len(pisos), 1)-1)+w+40, oy+h+280
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g"><style>%s</style>%s<rect width="%g" height="%g" fill="#ffffff"/>`, ancho, alto, estiloPlano, patronesPlano, ancho, alto)
	for i, p := range pisos {
		fmt.Fprintf(&b, `<g transform="translate(%g %g)"><text x="%g" y="-40" class="t">%s</text><text x="%g" y="-8" class="l">%s</text>`, ox+float64(i)*paso, oy, w/2, xmlTexto(p.Titulo), w/2, r.fondo)
		dibujarPiso(&b, p, equipos, r)
		fmt.Fprintf(&b, `<rect x="0" y="0" width="%g" height="%g" class="muro"/><text x="%g" y="%g" class="l" transform="rotate(90 %g %g)">%s</text>`, w, h, w+28, h/2, w+28, h/2, r.muro)
		fmt.Fprintf(&b, `<text x="%g" y="%g" class="c">%s</text><text x="%g" y="%g" class="l">%s</text></g>`, w/2, h+60, r.calle, w/2, h+100, fmt.Sprintf(r.medidas, w/100, h/100))
	}
	pie := r.pie
	if len(equipos) > 0 {
		pie += r.pieEquipos
	}
	fmt.Fprintf(&b, `<text x="%g" y="%g" class="l">%s</text><text x="%g" y="%g" class="l">%s</text></svg>`, ancho/2, oy+h+210, pie, ancho/2, oy+h+242, r.pieEscalera)
	return b.String()
}

// equiposDePlano: todos, salvo que se pida la casa sola.
func (s *Servidor) equiposDePlano(pedidos *bool) []*inventario.Equipo {
	if !o(pedidos, true) {
		return nil
	}
	return s.Inventario.Foto().Vigentes()
}

// ExportarPlano de un piso.
func (s *Servidor) ExportarPlano(_ context.Context, q api.ExportarPlanoRequestObject) (api.ExportarPlanoResponseObject, error) {
	for _, p := range s.Inventario.Foto().Pisos {
		if p.ID == q.Piso {
			t := plano(p, s.equiposDePlano(q.Params.Equipos), rotulosDe[string(o(q.Params.Idioma, "en"))])
			return api.ExportarPlano200ImagesvgXmlResponse{Body: strings.NewReader(t), ContentLength: int64(len(t))}, nil
		}
	}
	return nil, fallo.NoExiste("Ese piso no existe").T("error.plano.piso")
}

// ExportarPlanos en una hoja.
func (s *Servidor) ExportarPlanos(_ context.Context, q api.ExportarPlanosRequestObject) (api.ExportarPlanosResponseObject, error) {
	t := hoja(s.Inventario.Foto().Pisos, s.equiposDePlano(q.Params.Equipos), rotulosDe[string(o(q.Params.Idioma, "en"))])
	return api.ExportarPlanos200ImagesvgXmlResponse{Body: strings.NewReader(t), ContentLength: int64(len(t))}, nil
}
