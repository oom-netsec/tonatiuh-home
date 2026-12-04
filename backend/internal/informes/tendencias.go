package informes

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

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/textos"
)

const (
	diasAhora    = 7
	diasAntes    = series.DiasCrudo - diasAhora
	minAntes     = 14 // días hacia atrás que hacen falta
	minConDatos  = 10 // y en cuántos, con datos
	minAhora     = 4
	diasAlta     = 21
	diaConDatos  = 3600 // s medidos en el día
	minErrores   = 10.  // por día: menos es ruido
	minDescartes = 100.
	minDB        = 6.
	maxCambiosT  = 10
)

// Medida de un lapso.
type Medida struct {
	Desde    time.Time `json:"desde"`
	Hasta    time.Time `json:"hasta"`
	Valor    *float64  `json:"valor"`
	Muestras int       `json:"muestras"`
	Dias     int       `json:"dias"`
}

// CambioVisto en la velocidad o el cable.
type CambioVisto struct {
	Cuando time.Time `json:"cuando"`
	De     *string   `json:"de"`
	A      *string   `json:"a"`
}

// SerieT: dónde verlo.
type SerieT struct {
	Clave string `json:"clave"`
	Horas int    `json:"horas"`
}

// Objeto de una tendencia.
type Objeto struct {
	Objeto string  `json:"objeto"`
	Puerto *string `json:"puerto"`
	MAC    *string `json:"mac"`
	Equipo *string `json:"equipo"`
	Nombre *string `json:"nombre"`
	Que    string  `json:"que"`
}

// Tendencia de algo, con su evidencia. Nunca dice que algo va a fallar.
type Tendencia struct {
	Objeto
	ID        string        `json:"id"`
	Regla     string        `json:"regla"`
	Unidad    string        `json:"unidad"`
	Veredicto string        `json:"veredicto"`
	Confianza string        `json:"confianza"`
	Antes     Medida        `json:"antes"`
	Ahora     Medida        `json:"ahora"`
	Desde     *time.Time    `json:"desde"`
	Muestras  int           `json:"muestras"`
	Cambios   []CambioVisto `json:"cambios"`
	Serie     *SerieT       `json:"serie"`
	Motivo    string        `json:"motivo"`
	PuedeSer  []string      `json:"puedeSer"`
	Revisar   *string       `json:"revisar"`
	Textos    textos.Textos `json:"textos,omitempty"`
}

// SinHistoria: de qué no se opina todavía.
type SinHistoria struct {
	Objeto
	Dias   int           `json:"dias"`
	Faltan int           `json:"faltan"`
	Motivo string        `json:"motivo"`
	Textos textos.Textos `json:"textos,omitempty"`
}

// Prueba de cable: su texto, como lo dejó la acción.
type Prueba struct {
	Puerto, Texto string
	Cuando        time.Time
}

// HechaEn un puerto.
type HechaEn struct {
	Puerto string
	TS     int64
}

// porDia: un valor por día de 24 h hacia atrás; nulo: ese día no se midió.
type porDia struct {
	v        [series.DiasCrudo]*float64
	muestras [series.DiasCrudo]int
}

func (d porDia) tramo(a, z int) (l []float64, muestras int) {
	for i := a; i < z; i++ {
		if d.v[i] != nil {
			l = append(l, *d.v[i])
			muestras += d.muestras[i]
		}
	}
	return
}

// historia: cuántos días hacia atrás hay, con cuántos con datos, y cuántos faltan para opinar.
func (d porDia) historia() (hacia, conDatos, ahora, faltan int) {
	for i := range d.v {
		if d.v[i] == nil {
			continue
		}
		if i < diasAhora {
			ahora++
		} else {
			conDatos++
			hacia = i - diasAhora + 1
		}
	}
	return hacia, conDatos, ahora, max(0, minAntes-hacia, minConDatos-conDatos, minAhora-ahora)
}

func (b Base) lapso(a, z int) (time.Time, time.Time) {
	h := b.Hoy.UTC()
	return h.AddDate(0, 0, -z), h.AddDate(0, 0, -a)
}

func (b Base) medidas(d porDia, f func([]float64) float64) (antes, ahora Medida) {
	una := func(a, z int) (m Medida) {
		m.Desde, m.Hasta = b.lapso(a, z)
		l, n := d.tramo(a, z)
		m.Dias, m.Muestras = len(l), n
		if len(l) > 0 {
			v := redondo(f(l), 10)
			m.Valor = &v
		}
		return m
	}
	return una(diasAhora, series.DiasCrudo), una(0, diasAhora)
}

func promedio(l []float64) (s float64) {
	for _, x := range l {
		s += x
	}
	return s / float64(len(l))
}

func mediana(l []float64) float64 {
	l = slices.Sorted(slices.Values(l))
	if n := len(l); n%2 == 0 {
		return (l[n/2-1] + l[n/2]) / 2
	}
	return l[len(l)/2]
}

func cifra(v float64) string { return strconv.FormatFloat(redondo(v, 10), 'f', -1, 64) }

func (t *Tendencia) decir(campo string, dicho string, x textos.Texto) string {
	t.Textos = t.Textos.Con(campo, x)
	return dicho
}

func (t *Tendencia) puede(dicho string, x textos.Texto) {
	t.Textos = t.Textos.Con("puedeSer."+strconv.Itoa(len(t.PuedeSer)), x)
	t.PuedeSer = append(t.PuedeSer, dicho)
}

// cambio: «pasó de» o «sigue parecido».
func (t *Tendencia) cambio(veredicto string) {
	t.Veredicto = veredicto
	a, z := cifra(*t.Antes.Valor), cifra(*t.Ahora.Valor)
	if veredicto == "estable" {
		t.Motivo = t.decir("motivo", fmt.Sprintf("Sigue parecido: %s y %s %s", a, z, t.Unidad), textos.T("tendencia.estable", "antes", a, "ahora", z, "unidad", t.Unidad))
		return
	}
	t.Motivo = t.decir("motivo", fmt.Sprintf("Pasó de %s a %s %s", a, z, t.Unidad), textos.T("tendencia.cambio", "antes", a, "ahora", z, "unidad", t.Unidad))
}

func (t *Tendencia) revisarCable() {
	if t.Veredicto == "se_degrada" {
		s := t.decir("revisar", "Revisar el cable y el conector, y probar otro puerto", textos.T("tendencia.revisar.cable"))
		t.Revisar = &s
	}
}

func nueva(o Objeto, llave string) Tendencia {
	return Tendencia{Objeto: o, ID: o.Que + " " + llave, Confianza: "media", Cambios: []CambioVisto{}, PuedeSer: []string{}}
}

func sinDias(o Objeto, n, faltan int) SinHistoria {
	s := fmt.Sprintf("Hay %d días con datos; faltan %d", n, faltan)
	if n == 1 {
		s = fmt.Sprintf("Hay 1 día con datos; faltan %d", faltan)
	}
	return SinHistoria{Objeto: o, Dias: n, Faltan: faltan, Motivo: s, Textos: textos.Textos{"motivo": textos.T("tendencia.sin_historia", "n", n, "faltan", faltan)}}
}

// Tendencias de puertos y clientes fijos: los últimos 7 días contra los de antes.
func (b Base) Tendencias(ctx context.Context, puertos []lectura.Puerto, enPuerto map[string]string, pruebas []Prueba, hechas []HechaEn) (r []Tendencia, sin []SinHistoria, err error) {
	r, sin = []Tendencia{}, []SinHistoria{}
	dias, err := b.S.DiasPuertos(ctx, series.DiasCrudo, b.ahora())
	if err != nil {
		return nil, nil, err
	}
	por := map[string][]series.DiaPuerto{}
	for _, d := range dias {
		por[d.Puerto] = append(por[d.Puerto], d)
	}
	ev, err := b.S.Eventos(ctx, series.FiltroEventos{Desde: b.ahora() - series.DiasCrudo*series.Dia, Tipos: []string{"velocidad", "mac_nueva", "mac_movida"}, Ascendente: true})
	if err != nil {
		return nil, nil, err
	}
	nombres := map[string]string{}
	for _, p := range puertos {
		nombres[p.Puerto] = p.Descripcion
	}
	objeto := func(p, que string) Objeto {
		return Objeto{Objeto: "puerto", Puerto: &p, Equipo: puntero(enPuerto[p]), Nombre: puntero(nombres[p]), Que: que}
	}
	for _, p := range puertos {
		if len(por[p.Puerto]) == 0 { // un puerto sin nadie no tiene de qué opinar
			continue
		}
		puede := b.tambien(p.Puerto, ev, hechas)
		for _, c := range []struct {
			que, unidad string
			minimo      float64
			v           func(series.DiaPuerto) int64
		}{{"errores", "errores/día", minErrores, func(d series.DiaPuerto) int64 { return d.Errores }}, {"descartes", "paquetes/día", minDescartes, func(d series.DiaPuerto) int64 { return d.Descartes }}} {
			var d porDia
			for _, x := range por[p.Puerto] {
				if x.Segundos < diaConDatos {
					continue
				}
				v := float64(c.v(x)) * series.Dia / float64(x.Segundos)
				d.v[x.Hace], d.muestras[x.Hace] = &v, x.Muestras
			}
			o := objeto(p.Puerto, c.que)
			hacia, n, ahora, faltan := d.historia()
			if faltan > 0 {
				sin = append(sin, sinDias(o, n+ahora, faltan))
				continue
			}
			t := nueva(o, p.Puerto)
			t.Unidad = c.unidad
			t.Antes, t.Ahora = b.medidas(d, promedio)
			t.Regla = t.decir("regla", fmt.Sprintf("Los últimos 7 días contra los %d de antes, por día", hacia), textos.T("tendencia.regla.tasa", "n", hacia))
			a, z := *t.Antes.Valor, *t.Ahora.Valor
			switch {
			case z >= max(2*a, a+c.minimo):
				t.cambio("se_degrada")
				t.Desde = b.desde(d, func(v float64) bool { return v >= max(2*a, a+c.minimo) })
			case a >= max(2*z, z+c.minimo):
				t.cambio("mejora")
			default:
				t.cambio("estable")
			}
			if c.que == "descartes" {
				t.Serie = &SerieT{"sw." + p.Puerto + ".descartes", series.DiasCrudo * 24}
			}
			t.cierra(d, hacia)
			if t.Veredicto != "estable" {
				puede(&t, true)
			}
			t.revisarCable()
			r = append(r, t)
		}
		t, s := b.velocidad(objeto(p.Puerto, "velocidad"), p, por[p.Puerto], ev)
		if s != nil {
			sin = append(sin, *s)
		} else if t != nil {
			if t.Veredicto != "estable" {
				puede(t, false)
			}
			t.revisarCable()
			r = append(r, *t)
		}
	}
	tc, sc := b.cable(objeto, pruebas)
	r, sin = append(r, tc...), append(sin, sc...)
	ts, ss, err := b.senales(ctx)
	if err != nil {
		return nil, nil, err
	}
	r, sin = append(r, ts...), append(sin, ss...)
	orden := map[string]int{"se_degrada": 0, "mejora": 1, "estable": 2}
	slices.SortStableFunc(r, func(a, b Tendencia) int { return cmp.Compare(orden[a.Veredicto], orden[b.Veredicto]) })
	return r, sin, nil
}

func (t *Tendencia) cierra(d porDia, hacia int) {
	t.Muestras = t.Antes.Muestras + t.Ahora.Muestras
	if hacia >= diasAlta && t.Ahora.Dias == diasAhora {
		t.Confianza = "alta"
	}
}

// desde qué día de los de ahora se ve.
func (b Base) desde(d porDia, se func(float64) bool) *time.Time {
	for i := diasAhora - 1; i >= 0; i-- {
		if d.v[i] != nil && se(*d.v[i]) {
			t, _ := b.lapso(i, i+1)
			return &t
		}
	}
	return nil
}

// tambien: lo que se vio en el puerto en estos 7 días y también lo explicaría.
func (b Base) tambien(puerto string, ev []series.EventoGuardado, hechas []HechaEn) func(t *Tendencia, velocidad bool) {
	corte := b.ahora() - diasAhora*series.Dia
	var equipo, vel bool
	for _, e := range ev {
		if e.TS < corte {
			continue
		}
		vel = vel || e.Tipo == "velocidad" && e.Objeto == puerto
		equipo = equipo || e.Tipo != "velocidad" && (texto(e.De) == puerto || texto(e.A) == puerto)
	}
	accion := slices.ContainsFunc(hechas, func(h HechaEn) bool { return h.Puerto == puerto && h.TS >= corte })
	return func(t *Tendencia, velocidad bool) {
		if equipo {
			t.puede("Cambió el equipo conectado", textos.T("tendencia.puede.equipo"))
		}
		if vel && velocidad {
			t.puede("Cambió la velocidad del enlace", textos.T("tendencia.puede.velocidad"))
		}
		if accion {
			t.puede("Se hizo una acción en ese puerto", textos.T("tendencia.puede.accion"))
		}
	}
}

// velocidad que más tiempo tuvo el enlace, antes y ahora.
// shortcut: un cambio que pasó con el enlace caído entre dos lecturas no deja evento, así que cuenta desde el último que sí se vio; guardar la velocidad por día si hace falta.
func (b Base) velocidad(o Objeto, p lectura.Puerto, dias []series.DiaPuerto, ev []series.EventoGuardado) (*Tendencia, *SinHistoria) {
	if p.Estado != "arriba" || p.Mbps <= 0 {
		return nil, nil
	}
	var d porDia
	for _, x := range dias {
		if v := 1.; x.Segundos >= diaConDatos {
			d.v[x.Hace], d.muestras[x.Hace] = &v, x.Muestras
		}
	}
	hacia, n, ahora, faltan := d.historia()
	if faltan > 0 {
		s := sinDias(o, n+ahora, faltan)
		return nil, &s
	}
	t := nueva(o, p.Puerto)
	seg := [2]map[int]int64{{}, {}} // ahora, antes
	corte, fin, actual := b.ahora()-diasAhora*series.Dia, b.ahora(), p.Mbps
	suma := func(ini int64, v int) {
		if v > 0 { // sin enlace no hay velocidad
			seg[0][v] += max(0, fin-max(ini, corte))
			seg[1][v] += max(0, min(fin, corte)-ini)
		}
		fin = ini
	}
	for _, e := range slices.Backward(ev) {
		if e.Tipo != "velocidad" || e.Objeto != p.Puerto {
			continue
		}
		suma(e.TS, actual)
		actual, _ = strconv.Atoi(texto(e.De))
		if len(t.Cambios) < maxCambiosT {
			t.Cambios = append(t.Cambios, CambioVisto{time.Unix(e.TS, 0).UTC(), e.De, e.A})
		}
	}
	suma(b.ahora()-int64(diasAhora+hacia)*series.Dia, actual)
	if len(seg[1]) == 0 {
		seg[1] = seg[0]
	}
	mas := func(m map[int]int64) *float64 {
		mejor, v := int64(-1), 0
		for k, s := range m {
			if s > mejor || s == mejor && k > v {
				mejor, v = s, k
			}
		}
		x := float64(v)
		return &x
	}
	t.Unidad = "Mb/s"
	t.Antes, t.Ahora = b.medidas(d, promedio)
	t.Antes.Valor, t.Ahora.Valor = mas(seg[1]), mas(seg[0])
	t.Regla = t.decir("regla", "La velocidad que más tiempo tuvo, antes y ahora", textos.T("tendencia.regla.velocidad"))
	a, z := *t.Antes.Valor, *t.Ahora.Valor
	switch {
	case a == z:
		t.cambio("estable")
	default:
		t.Veredicto = "se_degrada"
		if z > a {
			t.Veredicto = "mejora"
		}
		m := fmt.Sprintf("De %s a %s Mb/s; %d cambios", cifra(a), cifra(z), len(t.Cambios))
		if len(t.Cambios) == 1 {
			m = fmt.Sprintf("De %s a %s Mb/s; 1 cambio", cifra(a), cifra(z))
		}
		t.Motivo = t.decir("motivo", m, textos.T("tendencia.velocidad", "de", cifra(a), "a", cifra(z), "n", len(t.Cambios)))
		t.Desde = &t.Cambios[0].Cuando
	}
	t.cierra(d, hacia)
	return &t, nil
}

var parCable = regexp.MustCompile(`^par (\S+) (.+?)(?: \(\d+ [^)]*\)| a \d+ .*)?$`)

// parejas de una prueba: par → estado.
func parejas(texto string) map[string]string {
	r := map[string]string{}
	for _, x := range strings.Split(texto, " · ") {
		if m := parCable.FindStringSubmatch(x); m != nil {
			r[m[1]] = m[2]
		}
	}
	return r
}

// cable: las dos últimas pruebas de cada puerto, par por par.
func (b Base) cable(objeto func(p, que string) Objeto, pruebas []Prueba) (r []Tendencia, sin []SinHistoria) {
	por, orden := map[string][]Prueba{}, []string{}
	for _, p := range pruebas {
		if len(parejas(p.Texto)) == 0 {
			continue
		}
		if por[p.Puerto] == nil {
			orden = append(orden, p.Puerto)
		}
		por[p.Puerto] = append(por[p.Puerto], p)
	}
	slices.Sort(orden)
	for _, p := range orden {
		l, o := por[p], objeto(p, "cable")
		if len(l) < 2 {
			sin = append(sin, SinHistoria{Objeto: o, Dias: 1, Faltan: 1, Motivo: "Hay 1 prueba de cable; hacen falta dos", Textos: textos.Textos{"motivo": textos.T("tendencia.sin_pruebas", "n", 1)}})
			continue
		}
		t := nueva(o, p)
		peor, mejor := false, false
		for i := len(l) - 1; i > 0 && len(t.Cambios) < maxCambiosT; i-- {
			if l[i].Texto != l[i-1].Texto {
				t.Cambios = append(t.Cambios, CambioVisto{l[i].Cuando, &l[i-1].Texto, &l[i].Texto})
			}
		}
		x, y := l[len(l)-2], l[len(l)-1]
		a, z := parejas(x.Texto), parejas(y.Texto)
		bien := func(m map[string]string) *float64 {
			n := 0.
			for _, e := range m {
				if e == "bien" {
					n++
				}
			}
			return &n
		}
		for k, e := range z {
			peor = peor || a[k] == "bien" && e != "bien" && malo(e)
			mejor = mejor || malo(a[k]) && e == "bien"
		}
		t.Unidad = "pares"
		t.Antes = Medida{x.Cuando, x.Cuando, bien(a), 1, 1}
		t.Ahora = Medida{y.Cuando, y.Cuando, bien(z), 1, 1}
		t.Muestras = 2
		t.Regla = t.decir("regla", "Las dos últimas pruebas de cable, par por par", textos.T("tendencia.regla.cable"))
		switch {
		case peor:
			t.Veredicto, t.Desde = "se_degrada", &y.Cuando
			t.Motivo = t.decir("motivo", "Una prueba de cable salió peor que la anterior", textos.T("tendencia.cable"))
		case mejor:
			t.cambio("mejora")
		default:
			t.cambio("estable")
		}
		t.revisarCable()
		r = append(r, t)
	}
	return r, sin
}

// malo: la prueba vio una falla; «no se puede medir» o «sin terminar» no dicen nada del cable.
func malo(estado string) bool {
	return slices.Contains([]string{"abierto", "en corto", "impedancia mala", "roto"}, estado)
}

// senales de los clientes Wi-Fi fijos.
func (b Base) senales(ctx context.Context) (r []Tendencia, sin []SinHistoria, err error) {
	fijos := b.Inv.Fijos()
	macs := []string{}
	for m := range fijos {
		macs = append(macs, m)
	}
	slices.Sort(macs)
	for _, mac := range macs {
		tr, err := b.S.DeCliente(ctx, mac, b.ahora()-series.DiasCrudo*series.Dia, b.ahora())
		if err != nil {
			return nil, nil, err
		}
		type peso struct {
			v   float64
			seg int64
		}
		var l [series.DiasCrudo][]peso
		donde := [2]map[string]int64{{}, {}} // ahora, antes: AP
		canal := [2]map[string]int64{{}, {}}
		var d porDia
		for _, t := range tr {
			if !t.ConSenal() {
				continue
			}
			for i := range l {
				fin := b.ahora() - int64(i)*series.Dia
				if s := t.Segundos(fin-series.Dia, fin); s > 0 {
					l[i] = append(l[i], peso{float64(t.RSSI), s})
					d.muestras[i] += int(max(1, s/series.CadaLectura))
					k := 0
					if i >= diasAhora {
						k = 1
					}
					donde[k][t.AP] += s
					canal[k][t.Banda+" "+strconv.Itoa(t.Canal)] += s
				}
			}
		}
		alguno := false
		for i := range l {
			total := int64(0)
			for _, x := range l[i] {
				total += x.seg
			}
			if total < diaConDatos {
				continue
			}
			slices.SortFunc(l[i], func(a, b peso) int { return cmp.Compare(a.v, b.v) })
			mitad := int64(0)
			for _, x := range l[i] {
				if mitad += x.seg; 2*mitad >= total {
					d.v[i], alguno = &x.v, true
					break
				}
			}
		}
		if !alguno { // va por cable, o no está
			continue
		}
		e := fijos[mac]
		o := Objeto{Objeto: "cliente", MAC: &mac, Equipo: &e.ID, Nombre: &e.Nombre, Que: "senal"}
		hacia, n, ahora, faltan := d.historia()
		if faltan > 0 {
			sin = append(sin, sinDias(o, n+ahora, faltan))
			continue
		}
		t := nueva(o, mac)
		t.Unidad = "dBm"
		t.Antes, t.Ahora = b.medidas(d, mediana)
		t.Regla = t.decir("regla", "La mediana de la señal de los últimos 7 días contra la de antes", textos.T("tendencia.regla.senal"))
		a, z := *t.Antes.Valor, *t.Ahora.Valor
		switch {
		case z <= a-minDB:
			t.cambio("se_degrada")
			t.Desde = b.desde(d, func(v float64) bool { return v <= a-minDB })
			s := t.decir("revisar", "Ver si se movió el aparato o el AP, o cambió el canal", textos.T("tendencia.revisar.senal"))
			t.Revisar = &s
		case z >= a+minDB:
			t.cambio("mejora")
		default:
			t.cambio("estable")
		}
		if t.Veredicto != "estable" {
			if x, y := deMas(donde[1]), deMas(donde[0]); x != y {
				t.puede(fmt.Sprintf("Cambió de AP: de %s a %s", x, y), textos.T("tendencia.puede.ap", "de", x, "a", y))
			}
			if deMas(canal[1]) != deMas(canal[0]) {
				t.puede("Cambió el canal o la banda", textos.T("tendencia.puede.canal"))
			}
		}
		t.Serie = &SerieT{"wifi." + mac + ".rssi", series.DiasCrudo * 24}
		t.cierra(d, hacia)
		r = append(r, t)
	}
	return r, sin, nil
}

func deMas(m map[string]int64) (k string) {
	n := int64(math.MinInt64)
	for x, s := range m {
		if s > n || s == n && x < k {
			k, n = x, s
		}
	}
	return k
}
