package server

import (
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"regexp"
	"strings"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
)

// floorPlanStyle: a floor plan to print, with the usual plan's colors, notes, stairs, entrance and camera cones. 1 unit = 1 cm.
const floorPlanStyle = `.cuarto{stroke:#334155;stroke-width:5}.muro{fill:none;stroke:#0f172a;stroke-width:14}
text{font-family:Inter,Helvetica,Arial,sans-serif;paint-order:stroke;stroke:#fff;stroke-width:6px;stroke-linejoin:round}
.t{font-size:44px;font-weight:700;text-anchor:middle;fill:#0f172a}.n{font-size:30px;font-weight:650;text-anchor:middle;fill:#0f172a}
.nc{font-size:22px;font-weight:600;text-anchor:middle;fill:#0f172a;dominant-baseline:middle}.a{font-size:24px;text-anchor:middle;fill:#334155}
.o{font-size:20px;font-style:italic;text-anchor:middle;fill:#475569}.c{font-size:30px;font-weight:700;text-anchor:middle;fill:#0f172a;letter-spacing:4px}
.l{font-size:22px;text-anchor:middle;fill:#64748b}.eq{fill:#2563eb;stroke:#fff;stroke-width:4}.e{font-size:20px;font-weight:600;fill:#1d4ed8}
.cono{fill:#2563eb;fill-opacity:.13;stroke:#2563eb;stroke-opacity:.5;stroke-width:3}.cam{fill:#1d4ed8;stroke:#fff;stroke-width:4}`

const floorPlanPatterns = `<defs><pattern id="rayas" width="16" height="16" patternUnits="userSpaceOnUse" patternTransform="rotate(45)"><rect width="16" height="16" fill="#fecaca" fill-opacity="0.55"/><line x1="0" y1="0" x2="0" y2="16" stroke="#ef4444" stroke-width="3"/></pattern>
<pattern id="pergola" width="40" height="40" patternUnits="userSpaceOnUse"><rect width="40" height="40" fill="#fef9c3"/><line x1="0" y1="0" x2="40" y2="0" stroke="#a16207" stroke-width="5"/></pattern></defs>`

// labels of the plan. The names of floors, rooms and devices are the owner's and don't change.
type labels struct{ street, background, entrance, stairs, wallSegment, measurements, footer, devicesFooter, stairsFooter string }

var labelsOf = map[string]labels{
	"es": {"CALLE ↓", "fondo", "entrada", "Escalera %s", "muro con la casa vecina", "frente %.2f m · fondo %.2f m", "Cuartos aproximados (calibrados con las puertas del plano ARA).",
		" Cuadros azules = cámaras con su campo de visión; puntos azules = otros equipos. Las 4 cámaras del DVR son exteriores.", "Rayado rojo = escalera al 2º piso (deja espacio libre abajo en cada cuarto)."},
	"en": {"STREET ↓", "back", "entrance", "Stairs %s", "wall shared with the house next door", "width %.2f m · depth %.2f m", "Approximate rooms (calibrated with the doors on the ARA plan).",
		" Blue squares = cameras with their field of view; blue dots = other devices. The 4 DVR cameras are outdoors.", "Red hatching = stairs to the 2nd floor (they leave free space below in each room)."},
}

var colorShape = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func textXml(t string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(t))
	return b.String()
}

func svgPoints(p [][]float64) string {
	r := make([]string, 0, len(p))
	for _, x := range p {
		if len(x) == 2 {
			r = append(r, fmt.Sprintf("%g,%g", x[0], x[1]))
		}
	}
	return strings.Join(r, " ")
}

func outline(c inventory.Room) [][]float64 {
	if len(c.Points) > 2 {
		return c.Points
	}
	return [][]float64{{c.X, c.Y}, {c.X + c.Width, c.Y}, {c.X + c.Width, c.Y + c.Depth}, {c.X, c.Y + c.Depth}}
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

func drawRooms(b *strings.Builder, l []inventory.Room) {
	for _, c := range l {
		padding, dash := "#f8fafc", ""
		if colorShape.MatchString(c.Color) {
			padding = c.Color
		}
		switch c.Style {
		case "pergola":
			padding = "url(#pergola)"
		case "punteado":
			dash = ` stroke-dasharray="14 10"`
		}
		fmt.Fprintf(b, `<polygon points="%s" fill="%s" class="cuarto"%s/>`, svgPoints(outline(c)), padding, dash)
	}
	for _, c := range l {
		x, y := c.X+c.Width/2, c.Y+c.Depth/2
		if len(c.Label) == 2 {
			x, y = c.Label[0], c.Label[1]
		}
		small := c.Vertical || c.Width < 120 || c.Depth < 120
		class, turn := "n", ""
		if small {
			class = "nc"
		}
		if c.Vertical || c.Width < 120 && c.Depth > 200 {
			turn = fmt.Sprintf(` transform="rotate(-90 %g %g)"`, x, y)
		}
		fmt.Fprintf(b, `<text x="%g" y="%g" class="%s"%s>%s</text>`, x, y, class, turn, textXml(c.Name))
		if small {
			continue
		}
		fmt.Fprintf(b, `<text x="%g" y="%g" class="a">≈ %.1f m²</text>`, x, y+34, areaM2(outline(c)))
		if c.Note != "" {
			fmt.Fprintf(b, `<text x="%g" y="%g" class="o">%s</text>`, x, y+64, textXml(c.Note))
		}
	}
}

func drawExtras(b *strings.Builder, d inventory.Drawing, r labels) {
	if len(d.Stairs) > 2 {
		x0, x1, y1 := math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, p := range d.Stairs {
			if len(p) == 2 {
				x0, x1, y1 = min(x0, p[0]), max(x1, p[0]), max(y1, p[1])
			}
		}
		fmt.Fprintf(b, `<polygon points="%s" fill="url(#rayas)" stroke="#dc2626" stroke-width="5" stroke-dasharray="12 8"/>`, svgPoints(d.Stairs))
		fmt.Fprintf(b, `<text x="%g" y="%g" class="nc" fill="#b91c1c">%s</text>`, (x0+x1)/2+20, y1-40, textXml(fmt.Sprintf(r.stairs, d.NameStairs)))
	}
	if e := d.Entrance; len(e) == 2 && len(e[0]) == 2 && len(e[1]) == 2 {
		fmt.Fprintf(b, `<line x1="%g" y1="%g" x2="%g" y2="%g" stroke="#f59e0b" stroke-width="12"/><text x="%g" y="%g" class="e" text-anchor="middle" fill="#b45309">%s</text>`,
			e[0][0], e[0][1], e[1][0], e[1][1], (e[0][0]+e[1][0])/2, e[0][1]+35, r.entrance)
	}
}

func drawDevice(b *strings.Builder, e *inventory.Device) {
	l := e.Location
	dx, dy, anchorPath := 22.0, 8.0, ""
	if l.Angle != nil { // camera: 90° field-of-view cone
		r, a1, a2 := 300.0, (*l.Angle-45)*math.Pi/180, (*l.Angle+45)*math.Pi/180
		fmt.Fprintf(b, `<path d="M%g,%g L%.0f,%.0f A%g,%g 0 0 1 %.0f,%.0f Z" class="cono"/><rect x="%g" y="%g" width="28" height="28" rx="6" class="cam"/>`,
			l.X, l.Y, l.X+r*math.Cos(a1), l.Y+r*math.Sin(a1), r, r, l.X+r*math.Cos(a2), l.Y+r*math.Sin(a2), l.X-14, l.Y-14)
		if dx, dy = 24, -22; *l.Angle > 20 {
			dy = 46
		}
	} else {
		fmt.Fprintf(b, `<circle cx="%g" cy="%g" r="14" class="eq"/>`, l.X, l.Y)
	}
	if len(l.Label) == 2 {
		dx, dy, anchorPath = l.Label[0], l.Label[1], ` text-anchor="middle"`
	}
	fmt.Fprintf(b, `<text x="%g" y="%g" class="e"%s>%s</text>`, l.X+dx, l.Y+dy, anchorPath, textXml(e.Name))
}

// measurements of the lot: how far wall segments and rooms reach.
func measurements(floors ...inventory.Floor) (w, h float64) {
	for _, p := range floors {
		for _, m := range p.Walls {
			for i, v := range m {
				if i%2 == 0 {
					w = max(w, v)
				} else {
					h = max(h, v)
				}
			}
		}
		for _, c := range p.Rooms {
			w, h = max(w, c.X+c.Width), max(h, c.Y+c.Depth)
		}
	}
	return w, h
}

func drawFloor(b *strings.Builder, p inventory.Floor, devices []*inventory.Device, r labels) {
	drawRooms(b, p.Rooms)
	drawExtras(b, p.Drawing, r)
	for _, e := range devices {
		if e.Location != nil && e.Location.Floor == p.ID {
			drawDevice(b, e)
		}
	}
}

func floorPlan(p inventory.Floor, devices []*inventory.Device, r labels) string {
	w, h := measurements(p)
	const ox, oy = 90, 100
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="%d %d %g %g"><style>%s</style>%s<rect x="%d" y="%d" width="%g" height="%g" fill="#ffffff"/>`,
		-ox, -oy, w+2*ox, h+2*oy, floorPlanStyle, floorPlanPatterns, -ox, -oy, w+2*ox, h+2*oy)
	fmt.Fprintf(&b, `<text x="%g" y="-40" class="t">%s</text>`, w/2, textXml(p.Title))
	drawFloor(&b, p, devices, r)
	fmt.Fprintf(&b, `<rect x="0" y="0" width="%g" height="%g" class="muro"/><text x="%g" y="%g" class="c">%s</text></svg>`, w, h, w/2, h+60, r.street)
	return b.String()
}

// leaf: a sheet with all floors side by side, street at the bottom, and the lot's measurements (like legado/casa-panel/tools/red/plano_svg.py).
func leaf(floors []inventory.Floor, devices []*inventory.Device, r labels) string {
	w, h := measurements(floors...)
	const ox, oy = 90.0, 120.0
	step := w + 175
	width, height := 2*ox+step*float64(max(len(floors), 1)-1)+w+40, oy+h+280
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %g %g"><style>%s</style>%s<rect width="%g" height="%g" fill="#ffffff"/>`, width, height, floorPlanStyle, floorPlanPatterns, width, height)
	for i, p := range floors {
		fmt.Fprintf(&b, `<g transform="translate(%g %g)"><text x="%g" y="-40" class="t">%s</text><text x="%g" y="-8" class="l">%s</text>`, ox+float64(i)*step, oy, w/2, textXml(p.Title), w/2, r.background)
		drawFloor(&b, p, devices, r)
		fmt.Fprintf(&b, `<rect x="0" y="0" width="%g" height="%g" class="muro"/><text x="%g" y="%g" class="l" transform="rotate(90 %g %g)">%s</text>`, w, h, w+28, h/2, w+28, h/2, r.wallSegment)
		fmt.Fprintf(&b, `<text x="%g" y="%g" class="c">%s</text><text x="%g" y="%g" class="l">%s</text></g>`, w/2, h+60, r.street, w/2, h+100, fmt.Sprintf(r.measurements, w/100, h/100))
	}
	footer := r.footer
	if len(devices) > 0 {
		footer += r.devicesFooter
	}
	fmt.Fprintf(&b, `<text x="%g" y="%g" class="l">%s</text><text x="%g" y="%g" class="l">%s</text></svg>`, width/2, oy+h+210, footer, width/2, oy+h+242, r.stairsFooter)
	return b.String()
}

// floorPlanDevices: all of them, unless the house alone is asked for.
func (s *Server) floorPlanDevices(requests *bool) []*inventory.Device {
	if !o(requests, true) {
		return nil
	}
	return s.Inventory.Snapshot().Current()
}

// ExportFloorPlan of one floor.
func (s *Server) ExportFloorPlan(_ context.Context, q api.ExportFloorPlanRequestObject) (api.ExportFloorPlanResponseObject, error) {
	for _, p := range s.Inventory.Snapshot().Floors {
		if p.ID == q.Floor {
			t := floorPlan(p, s.floorPlanDevices(q.Params.Devices), labelsOf[string(o(q.Params.Language, "en"))])
			return api.ExportFloorPlan200ImagesvgXmlResponse{Body: strings.NewReader(t), ContentLength: int64(len(t))}, nil
		}
	}
	return nil, fault.NotFound("That floor doesn't exist").T("error.floor_plan.floor")
}

// ExportFloorPlans on one sheet.
func (s *Server) ExportFloorPlans(_ context.Context, q api.ExportFloorPlansRequestObject) (api.ExportFloorPlansResponseObject, error) {
	t := leaf(s.Inventory.Snapshot().Floors, s.floorPlanDevices(q.Params.Devices), labelsOf[string(o(q.Params.Language, "en"))])
	return api.ExportFloorPlans200ImagesvgXmlResponse{Body: strings.NewReader(t), ContentLength: int64(len(t))}, nil
}
