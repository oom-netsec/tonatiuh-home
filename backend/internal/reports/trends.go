package reports

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/texts"
)

const (
	daysNow     = 7
	beforeDays  = series.RawDays - daysNow
	minBefore   = 14 // días hacia atrás que hacen falta
	minWithData = 10 // y en cuántos, con datos
	minNow      = 4
	enrollDays  = 21
	dayWithData = 3600 // s medidos en el día
	minErrors   = 10.  // por día: menos es ruido
	minDiscards = 100.
	minDB       = 6.
	tMaxChanges = 10
)

// Medida de un lapso.
type Measure struct {
	Since   time.Time `json:"desde"`
	Until   time.Time `json:"hasta"`
	Value   *float64  `json:"valor"`
	Samples int       `json:"muestras"`
	Days    int       `json:"dias"`
}

// CambioVisto en la velocidad o el cable.
type SeenChange struct {
	When time.Time `json:"cuando"`
	De   *string   `json:"de"`
	A    *string   `json:"a"`
}

// SerieT: dónde verlo.
type TSerial struct {
	Key   string `json:"clave"`
	Hours int    `json:"horas"`
}

// Objeto de una tendencia.
type Object struct {
	Object string  `json:"objeto"`
	Port   *string `json:"puerto"`
	MAC    *string `json:"mac"`
	Device *string `json:"equipo"`
	Name   *string `json:"nombre"`
	What   string  `json:"que"`
}

// Tendencia de algo, con su evidencia. Nunca dice que algo va a fallar.
type Trend struct {
	Object
	ID      string       `json:"id"`
	Rule    string       `json:"regla"`
	Unit    string       `json:"unidad"`
	Verdict string       `json:"veredicto"`
	Trust   string       `json:"confianza"`
	Before  Measure      `json:"antes"`
	Now     Measure      `json:"ahora"`
	Since   *time.Time   `json:"desde"`
	Samples int          `json:"muestras"`
	Changes []SeenChange `json:"cambios"`
	Serial  *TSerial     `json:"serie"`
	Reason  string       `json:"motivo"`
	CanBe   []string     `json:"puedeSer"`
	Review  *string      `json:"revisar"`
	Texts   texts.Texts  `json:"textos,omitempty"`
}

// SinHistoria: de qué no se opina todavía.
type NoHistory struct {
	Object
	Days    int         `json:"dias"`
	Missing int         `json:"faltan"`
	Reason  string      `json:"motivo"`
	Texts   texts.Texts `json:"textos,omitempty"`
}

// Prueba de cable: su texto, como lo dejó la acción.
type Test struct {
	Port, Text string
	When       time.Time
}

// HechaEn un puerto.
type DoneIn struct {
	Port string
	TS   int64
}

// porDia: un valor por día de 24 h hacia atrás; nulo: ese día no se midió.
type byDay struct {
	v       [series.RawDays]*float64
	samples [series.RawDays]int
}

func (d byDay) segment(a, z int) (l []float64, samples int) {
	for i := a; i < z; i++ {
		if d.v[i] != nil {
			l = append(l, *d.v[i])
			samples += d.samples[i]
		}
	}
	return
}

// historia: cuántos días hacia atrás hay, con cuántos con datos, y cuántos faltan para opinar.
func (d byDay) history() (toward, withData, now, lacking int) {
	for i := range d.v {
		if d.v[i] == nil {
			continue
		}
		if i < daysNow {
			now++
		} else {
			withData++
			toward = i - daysNow + 1
		}
	}
	return toward, withData, now, max(0, minBefore-toward, minWithData-withData, minNow-now)
}

func (b Base) span(a, z int) (time.Time, time.Time) {
	h := b.Today.UTC()
	return h.AddDate(0, 0, -z), h.AddDate(0, 0, -a)
}

func (b Base) measurements(d byDay, f func([]float64) float64) (before, now Measure) {
	one := func(a, z int) (m Measure) {
		m.Since, m.Until = b.span(a, z)
		l, n := d.segment(a, z)
		m.Days, m.Samples = len(l), n
		if len(l) > 0 {
			v := round(f(l), 10)
			m.Value = &v
		}
		return m
	}
	return one(daysNow, series.RawDays), one(0, daysNow)
}

func average(l []float64) (s float64) {
	for _, x := range l {
		s += x
	}
	return s / float64(len(l))
}

func median(l []float64) float64 {
	l = slices.Sorted(slices.Values(l))
	if n := len(l); n%2 == 0 {
		return (l[n/2-1] + l[n/2]) / 2
	}
	return l[len(l)/2]
}

func number(v float64) string { return strconv.FormatFloat(round(v, 10), 'f', -1, 64) }

func (t *Trend) say(field string, said string, x texts.Text) string {
	t.Texts = t.Texts.With(field, x)
	return said
}

func (t *Trend) can(said string, x texts.Text) {
	t.Texts = t.Texts.With("puedeSer."+strconv.Itoa(len(t.CanBe)), x)
	t.CanBe = append(t.CanBe, said)
}

// cambio: «pasó de» o «sigue parecido».
func (t *Trend) change(verdict string) {
	t.Verdict = verdict
	a, z := number(*t.Before.Value), number(*t.Now.Value)
	if verdict == "estable" {
		t.Reason = t.say("motivo", fmt.Sprintf("Sigue parecido: %s y %s %s", a, z, t.Unit), texts.T("tendencia.estable", "antes", a, "ahora", z, "unidad", t.Unit))
		return
	}
	t.Reason = t.say("motivo", fmt.Sprintf("Pasó de %s a %s %s", a, z, t.Unit), texts.T("tendencia.cambio", "antes", a, "ahora", z, "unidad", t.Unit))
}

func (t *Trend) reviewCable() {
	if t.Verdict == "se_degrada" {
		s := t.say("revisar", "Revisar el cable y el conector, y probar otro puerto", texts.T("tendencia.revisar.cable"))
		t.Review = &s
	}
}

func newOne(or Object, key string) Trend {
	return Trend{Object: or, ID: or.What + " " + key, Trust: "media", Changes: []SeenChange{}, CanBe: []string{}}
}

func noDays(or Object, n, lacking int) NoHistory {
	s := fmt.Sprintf("Hay %d días con datos; faltan %d", n, lacking)
	if n == 1 {
		s = fmt.Sprintf("Hay 1 día con datos; faltan %d", lacking)
	}
	return NoHistory{Object: or, Days: n, Missing: lacking, Reason: s, Texts: texts.Texts{"motivo": texts.T("tendencia.sin_historia", "n", n, "faltan", lacking)}}
}

// Tendencias de puertos y clientes fijos: los últimos 7 días contra los de antes.
func (b Base) Trends(ctx context.Context, ports []reading.Port, inPort map[string]string, tests []Test, done []DoneIn) (r []Trend, no []NoHistory, err error) {
	r, no = []Trend{}, []NoHistory{}
	days, err := b.S.PortsDays(ctx, series.RawDays, b.now())
	if err != nil {
		return nil, nil, err
	}
	por := map[string][]series.PortDay{}
	for _, d := range days {
		por[d.Port] = append(por[d.Port], d)
	}
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: b.now() - series.RawDays*series.Day, Types: []string{"velocidad", "mac_nueva", "mac_movida"}, Ascending: true})
	if err != nil {
		return nil, nil, err
	}
	names := map[string]string{}
	for _, p := range ports {
		names[p.Port] = p.Description
	}
	object := func(p, what string) Object {
		return Object{Object: "puerto", Port: &p, Device: pointer(inPort[p]), Name: pointer(names[p]), What: what}
	}
	for _, p := range ports {
		if len(por[p.Port]) == 0 { // un puerto sin nadie no tiene de qué opinar
			continue
		}
		can := b.also(p.Port, ev, done)
		for _, c := range []struct {
			what, unit string
			minimum    float64
			v          func(series.PortDay) int64
		}{{"errores", "errores/día", minErrors, func(d series.PortDay) int64 { return d.Errors }}, {"descartes", "paquetes/día", minDiscards, func(d series.PortDay) int64 { return d.Discards }}} {
			var d byDay
			for _, x := range por[p.Port] {
				if x.Seconds < dayWithData {
					continue
				}
				v := float64(c.v(x)) * series.Day / float64(x.Seconds)
				d.v[x.Ago], d.samples[x.Ago] = &v, x.Samples
			}
			or := object(p.Port, c.what)
			toward, n, now, lacking := d.history()
			if lacking > 0 {
				no = append(no, noDays(or, n+now, lacking))
				continue
			}
			t := newOne(or, p.Port)
			t.Unit = c.unit
			t.Before, t.Now = b.measurements(d, average)
			t.Rule = t.say("regla", fmt.Sprintf("Los últimos 7 días contra los %d de antes, por día", toward), texts.T("tendencia.regla.tasa", "n", toward))
			a, z := *t.Before.Value, *t.Now.Value
			switch {
			case z >= max(2*a, a+c.minimum):
				t.change("se_degrada")
				t.Since = b.since(d, func(v float64) bool { return v >= max(2*a, a+c.minimum) })
			case a >= max(2*z, z+c.minimum):
				t.change("mejora")
			default:
				t.change("estable")
			}
			if c.what == "descartes" {
				t.Serial = &TSerial{"sw." + p.Port + ".descartes", series.RawDays * 24}
			}
			t.closes(d, toward)
			if t.Verdict != "estable" {
				can(&t, true)
			}
			t.reviewCable()
			r = append(r, t)
		}
		t, s := b.speed(object(p.Port, "velocidad"), p, por[p.Port], ev)
		if s != nil {
			no = append(no, *s)
		} else if t != nil {
			if t.Verdict != "estable" {
				can(t, false)
			}
			t.reviewCable()
			r = append(r, *t)
		}
	}
	tc, sc := b.cable(object, tests)
	r, no = append(r, tc...), append(no, sc...)
	ts, ss, err := b.signals(ctx)
	if err != nil {
		return nil, nil, err
	}
	r, no = append(r, ts...), append(no, ss...)
	order := map[string]int{"se_degrada": 0, "mejora": 1, "estable": 2}
	slices.SortStableFunc(r, func(a, b Trend) int { return cmp.Compare(order[a.Verdict], order[b.Verdict]) })
	return r, no, nil
}

func (t *Trend) closes(d byDay, toward int) {
	t.Samples = t.Before.Samples + t.Now.Samples
	if toward >= enrollDays && t.Now.Days == daysNow {
		t.Trust = "alta"
	}
}

// desde qué día de los de ahora se ve.
func (b Base) since(d byDay, se func(float64) bool) *time.Time {
	for i := daysNow - 1; i >= 0; i-- {
		if d.v[i] != nil && se(*d.v[i]) {
			t, _ := b.span(i, i+1)
			return &t
		}
	}
	return nil
}

// tambien: lo que se vio en el puerto en estos 7 días y también lo explicaría.
func (b Base) also(port string, ev []series.SavedEvent, done []DoneIn) func(t *Trend, speed bool) {
	cut := b.now() - daysNow*series.Day
	var device, spd bool
	for _, e := range ev {
		if e.TS < cut {
			continue
		}
		spd = spd || e.Type == "velocidad" && e.Object == port
		device = device || e.Type != "velocidad" && (text(e.De) == port || text(e.A) == port)
	}
	action := slices.ContainsFunc(done, func(h DoneIn) bool { return h.Port == port && h.TS >= cut })
	return func(t *Trend, speed bool) {
		if device {
			t.can("Cambió el equipo conectado", texts.T("tendencia.puede.equipo"))
		}
		if spd && speed {
			t.can("Cambió la velocidad del enlace", texts.T("tendencia.puede.velocidad"))
		}
		if action {
			t.can("Se hizo una acción en ese puerto", texts.T("tendencia.puede.accion"))
		}
	}
}

// velocidad que más tiempo tuvo el enlace, antes y ahora.
// shortcut: un cambio que pasó con el enlace caído entre dos lecturas no deja evento, así que cuenta desde el último que sí se vio; guardar la velocidad por día si hace falta.
func (b Base) speed(or Object, p reading.Port, days []series.PortDay, ev []series.SavedEvent) (*Trend, *NoHistory) {
	if p.State != "arriba" || p.Mbps <= 0 {
		return nil, nil
	}
	var d byDay
	for _, x := range days {
		if v := 1.; x.Seconds >= dayWithData {
			d.v[x.Ago], d.samples[x.Ago] = &v, x.Samples
		}
	}
	toward, n, now, lacking := d.history()
	if lacking > 0 {
		s := noDays(or, n+now, lacking)
		return nil, &s
	}
	t := newOne(or, p.Port)
	seg := [2]map[int]int64{{}, {}} // ahora, antes
	cut, end, current := b.now()-daysNow*series.Day, b.now(), p.Mbps
	sum := func(ini int64, v int) {
		if v > 0 { // sin enlace no hay velocidad
			seg[0][v] += max(0, end-max(ini, cut))
			seg[1][v] += max(0, min(end, cut)-ini)
		}
		end = ini
	}
	for _, e := range slices.Backward(ev) {
		if e.Type != "velocidad" || e.Object != p.Port {
			continue
		}
		sum(e.TS, current)
		current, _ = strconv.Atoi(text(e.De))
		if len(t.Changes) < tMaxChanges {
			t.Changes = append(t.Changes, SeenChange{time.Unix(e.TS, 0).UTC(), e.De, e.A})
		}
	}
	sum(b.now()-int64(daysNow+toward)*series.Day, current)
	if len(seg[1]) == 0 {
		seg[1] = seg[0]
	}
	more := func(m map[int]int64) *float64 {
		best, v := int64(-1), 0
		for k, s := range m {
			if s > best || s == best && k > v {
				best, v = s, k
			}
		}
		x := float64(v)
		return &x
	}
	t.Unit = "Mb/s"
	t.Before, t.Now = b.measurements(d, average)
	t.Before.Value, t.Now.Value = more(seg[1]), more(seg[0])
	t.Rule = t.say("regla", "La velocidad que más tiempo tuvo, antes y ahora", texts.T("tendencia.regla.velocidad"))
	a, z := *t.Before.Value, *t.Now.Value
	switch {
	case a == z:
		t.change("estable")
	default:
		t.Verdict = "se_degrada"
		if z > a {
			t.Verdict = "mejora"
		}
		m := fmt.Sprintf("De %s a %s Mb/s; %d cambios", number(a), number(z), len(t.Changes))
		if len(t.Changes) == 1 {
			m = fmt.Sprintf("De %s a %s Mb/s; 1 cambio", number(a), number(z))
		}
		t.Reason = t.say("motivo", m, texts.T("tendencia.velocidad", "de", number(a), "a", number(z), "n", len(t.Changes)))
		t.Since = &t.Changes[0].When
	}
	t.closes(d, toward)
	return &t, nil
}

var cablePair = regexp.MustCompile(`^par (\S+) (.+?)(?: \(\d+ [^)]*\)| a \d+ .*)?$`)

// parejas de una prueba: par → estado.
func pairs(text string) map[string]string {
	r := map[string]string{}
	for _, x := range strings.Split(text, " · ") {
		if m := cablePair.FindStringSubmatch(x); m != nil {
			r[m[1]] = m[2]
		}
	}
	return r
}

// cable: las dos últimas pruebas de cada puerto, par por par.
func (b Base) cable(object func(p, what string) Object, tests []Test) (r []Trend, no []NoHistory) {
	por, order := map[string][]Test{}, []string{}
	for _, p := range tests {
		if len(pairs(p.Text)) == 0 {
			continue
		}
		if por[p.Port] == nil {
			order = append(order, p.Port)
		}
		por[p.Port] = append(por[p.Port], p)
	}
	slices.Sort(order)
	for _, p := range order {
		l, or := por[p], object(p, "cable")
		if len(l) < 2 {
			no = append(no, NoHistory{Object: or, Days: 1, Missing: 1, Reason: "Hay 1 prueba de cable; hacen falta dos", Texts: texts.Texts{"motivo": texts.T("tendencia.sin_pruebas", "n", 1)}})
			continue
		}
		t := newOne(or, p)
		worst, best := false, false
		for i := len(l) - 1; i > 0 && len(t.Changes) < tMaxChanges; i-- {
			if l[i].Text != l[i-1].Text {
				t.Changes = append(t.Changes, SeenChange{l[i].When, &l[i-1].Text, &l[i].Text})
			}
		}
		x, and := l[len(l)-2], l[len(l)-1]
		a, z := pairs(x.Text), pairs(and.Text)
		good := func(m map[string]string) *float64 {
			n := 0.
			for _, e := range m {
				if e == "bien" {
					n++
				}
			}
			return &n
		}
		for k, e := range z {
			worst = worst || a[k] == "bien" && e != "bien" && bad(e)
			best = best || bad(a[k]) && e == "bien"
		}
		t.Unit = "pares"
		t.Before = Measure{x.When, x.When, good(a), 1, 1}
		t.Now = Measure{and.When, and.When, good(z), 1, 1}
		t.Samples = 2
		t.Rule = t.say("regla", "Las dos últimas pruebas de cable, par por par", texts.T("tendencia.regla.cable"))
		switch {
		case worst:
			t.Verdict, t.Since = "se_degrada", &and.When
			t.Reason = t.say("motivo", "Una prueba de cable salió peor que la anterior", texts.T("tendencia.cable"))
		case best:
			t.change("mejora")
		default:
			t.change("estable")
		}
		t.reviewCable()
		r = append(r, t)
	}
	return r, no
}

// malo: la prueba vio una falla; «no se puede medir» o «sin terminar» no dicen nada del cable.
func bad(state string) bool {
	return slices.Contains([]string{"abierto", "en corto", "impedancia mala", "roto"}, state)
}

// senales de los clientes Wi-Fi fijos.
func (b Base) signals(ctx context.Context) (r []Trend, no []NoHistory, err error) {
	fixed := b.Inv.Fixed()
	macs := []string{}
	for m := range fixed {
		macs = append(macs, m)
	}
	slices.Sort(macs)
	for _, mac := range macs {
		tr, err := b.S.FromClient(ctx, mac, b.now()-series.RawDays*series.Day, b.now())
		if err != nil {
			return nil, nil, err
		}
		type weight struct {
			v   float64
			seg int64
		}
		var l [series.RawDays][]weight
		where := [2]map[string]int64{{}, {}} // ahora, antes: AP
		channel := [2]map[string]int64{{}, {}}
		var d byDay
		for _, t := range tr {
			if !t.WithSignal() {
				continue
			}
			for i := range l {
				end := b.now() - int64(i)*series.Day
				if s := t.Seconds(end-series.Day, end); s > 0 {
					l[i] = append(l[i], weight{float64(t.RSSI), s})
					d.samples[i] += int(max(1, s/series.EveryReading))
					k := 0
					if i >= daysNow {
						k = 1
					}
					where[k][t.AP] += s
					channel[k][t.Band+" "+strconv.Itoa(t.Channel)] += s
				}
			}
		}
		some := false
		for i := range l {
			total := int64(0)
			for _, x := range l[i] {
				total += x.seg
			}
			if total < dayWithData {
				continue
			}
			slices.SortFunc(l[i], func(a, b weight) int { return cmp.Compare(a.v, b.v) })
			half := int64(0)
			for _, x := range l[i] {
				if half += x.seg; 2*half >= total {
					d.v[i], some = &x.v, true
					break
				}
			}
		}
		if !some { // va por cable, o no está
			continue
		}
		e := fixed[mac]
		or := Object{Object: "cliente", MAC: &mac, Device: &e.ID, Name: &e.Name, What: "senal"}
		toward, n, now, lacking := d.history()
		if lacking > 0 {
			no = append(no, noDays(or, n+now, lacking))
			continue
		}
		t := newOne(or, mac)
		t.Unit = "dBm"
		t.Before, t.Now = b.measurements(d, median)
		t.Rule = t.say("regla", "La mediana de la señal de los últimos 7 días contra la de antes", texts.T("tendencia.regla.senal"))
		a, z := *t.Before.Value, *t.Now.Value
		switch {
		case z <= a-minDB:
			t.change("se_degrada")
			t.Since = b.since(d, func(v float64) bool { return v <= a-minDB })
			s := t.say("revisar", "Ver si se movió el aparato o el AP, o cambió el canal", texts.T("tendencia.revisar.senal"))
			t.Review = &s
		case z >= a+minDB:
			t.change("mejora")
		default:
			t.change("estable")
		}
		if t.Verdict != "estable" {
			if x, and := tooMany(where[1]), tooMany(where[0]); x != and {
				t.can(fmt.Sprintf("Cambió de AP: de %s a %s", x, and), texts.T("tendencia.puede.ap", "de", x, "a", and))
			}
			if tooMany(channel[1]) != tooMany(channel[0]) {
				t.can("Cambió el canal o la banda", texts.T("tendencia.puede.canal"))
			}
		}
		t.Serial = &TSerial{"wifi." + mac + ".rssi", series.RawDays * 24}
		t.closes(d, toward)
		r = append(r, t)
	}
	return r, no, nil
}

func tooMany(m map[string]int64) (k string) {
	n := int64(math.MinInt64)
	for x, s := range m {
		if s > n || s == n && x < k {
			k, n = x, s
		}
	}
	return k
}
