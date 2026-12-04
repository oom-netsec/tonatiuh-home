package informes

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strconv"
	"time"

	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/series"
)

// Expediente de un equipo o de una MAC.
type Expediente struct {
	Primera, Ultima     int64
	Minutos             int
	PorAP, PorBanda     map[string]int
	SSIDs, IPs, Puertos []string
	Senal               *struct{ Min, Prom, Max float64 }
	PorHora             [24]int
	Saltos, Salidas     int
}

// Expediente de unas MAC (las de un equipo, o una sin alta): dónde vive, a qué horas está, su señal, sus saltos y las IP que ha usado. Nulo si nunca se ha visto.
func (b Base) Expediente(ctx context.Context, macs []string, dias int) (*Expediente, error) {
	ini, fin := b.ahora()-int64(dias)*series.Dia, b.ahora()+1
	r := &Expediente{PorAP: map[string]int{}, PorBanda: map[string]int{}, SSIDs: []string{}, IPs: []string{}, Puertos: []string{}}
	vistos := b.S.Vistos()
	seg, banda, ssid, ips, hora := map[string]int64{}, map[string]int64{}, map[string]int64{}, map[string]int64{}, [24]int64{}
	var total, suma float64
	for _, m := range macs {
		v, hay := vistos[m]
		if !hay {
			continue
		}
		if r.Primera == 0 || v.Primera < r.Primera {
			r.Primera = v.Primera
		}
		r.Ultima = max(r.Ultima, v.Ultima)
		if p, hay := b.S.PuertoDe(m); hay && !slices.Contains(r.Puertos, p) {
			r.Puertos = append(r.Puertos, p)
		}
		tr, err := b.S.DeCliente(ctx, m, ini, fin)
		if err != nil {
			return nil, err
		}
		for _, t := range tr {
			s := t.Segundos(ini, fin+series.CadaLectura)
			seg[t.AP] += s
			if b := t.BandaSabida(); b != "" {
				banda[b] += s
			}
			if t.SSID != "" {
				ssid[t.SSID] += s
			}
			if t.IP != "" {
				ips[t.IP] = max(ips[t.IP], t.Hasta)
			}
			if x := float64(t.RSSI); t.ConSenal() {
				if r.Senal == nil {
					r.Senal = &struct{ Min, Prom, Max float64 }{x, 0, x}
				}
				r.Senal.Min, r.Senal.Max = min(r.Senal.Min, x), max(r.Senal.Max, x)
				total, suma = total+float64(s), suma+float64(s)*x
			}
			b.porHoras(max(t.Desde, ini), min(t.Hasta+series.CadaLectura, fin+series.CadaLectura), &hora)
		}
		ev, err := b.S.Eventos(ctx, series.FiltroEventos{Desde: ini, Objetos: []string{m}, Tipos: []string{"roaming", "desconecta"}})
		if err != nil {
			return nil, err
		}
		for _, x := range ev {
			if x.Tipo == "roaming" {
				r.Saltos++
			} else {
				r.Salidas++
			}
		}
	}
	if r.Ultima == 0 {
		return nil, nil
	}
	if r.Senal != nil {
		r.Senal.Prom = math.Round(suma / total)
	}
	for k, s := range seg {
		r.PorAP[k] = int(s / 60)
		r.Minutos += int(s / 60)
	}
	for k, s := range banda {
		r.PorBanda[k] = int(s / 60)
	}
	for i, s := range hora {
		r.PorHora[i] = int(s / 60)
	}
	r.SSIDs = porValor(ssid)
	if r.IPs = porValor(ips); len(r.IPs) > 10 {
		r.IPs = r.IPs[:10]
	}
	return r, nil
}

func (b Base) porHoras(ini, fin int64, hora *[24]int64) {
	for ini < fin {
		t := time.Unix(ini, 0).In(b.Zona)
		sig := min(fin, ini-ini%900+900) // por cuartos de hora: sirve en cualquier zona horaria
		hora[t.Hour()] += sig - ini
		ini = sig
	}
}

func porValor(m map[string]int64) []string {
	r := []string{}
	for k := range m {
		r = append(r, k)
	}
	slices.SortFunc(r, func(x, y string) int { return cmp.Or(cmp.Compare(m[y], m[x]), cmp.Compare(x, y)) })
	return r
}

// Dia resume un día local.
type Dia struct {
	Fecha                         string
	MaxClientes                   int
	HoraMax                       *string
	Nuevos, Saltos, CaidasPuertos int
	Top                           []series.SumaPuerto
	PresenciaMin                  map[string]int
}

// Estadisticas de los últimos días, de hoy hacia atrás. Lo crudo dura 30 días: los más viejos salen en cero.
func (b Base) Estadisticas(ctx context.Context, dias int) ([]Dia, error) {
	r := []Dia{}
	for i := range dias {
		d, err := b.unDia(ctx, b.Hoy.In(b.Zona).AddDate(0, 0, -i))
		if err != nil {
			return nil, err
		}
		r = append(r, d)
	}
	return r, nil
}

func (b Base) unDia(ctx context.Context, t time.Time) (Dia, error) {
	ini, fin := b.dia(t)
	d := Dia{Fecha: t.Format("2006-01-02"), Top: []series.SumaPuerto{}, PresenciaMin: map[string]int{}}
	n, cuando, err := b.pico(ctx, ini, fin)
	if err != nil {
		return d, err
	}
	if n > 0 {
		h := time.Unix(cuando, 0).In(b.Zona).Format("15:04")
		d.MaxClientes, d.HoraMax = n, &h
	}
	ev, err := b.S.Eventos(ctx, series.FiltroEventos{Desde: ini, Hasta: fin - 1, Tipos: []string{"nuevo", "roaming", "puerto"}})
	if err != nil {
		return d, err
	}
	for _, e := range ev {
		switch {
		case e.Tipo == "nuevo":
			d.Nuevos++
		case e.Tipo == "roaming":
			d.Saltos++
		case texto(e.A) == "abajo":
			d.CaidasPuertos++
		}
	}
	top, err := b.S.SumaPuertos(ctx, ini, fin)
	if err != nil {
		return d, err
	}
	for _, x := range top {
		if x.Bytes > 0 && len(d.Top) < 5 {
			d.Top = append(d.Top, x)
		}
	}
	for _, e := range b.Inv.Presencia() {
		m, err := b.minutosPresente(ctx, e, ini, fin)
		if err != nil {
			return d, err
		}
		if m > 0 {
			d.PresenciaMin[e.Nombre] += m
		}
	}
	return d, nil
}

// pico de clientes Wi-Fi sumando todos los AP.
func (b Base) pico(ctx context.Context, ini, fin int64) (int, int64, error) {
	claves, err := b.S.ClavesDe(ctx, "ap.*.clientes", ini)
	if err != nil {
		return 0, 0, err
	}
	for _, k := range b.S.Claves() {
		if len(k) > 12 && k[:3] == "ap." && k[len(k)-9:] == ".clientes" && !slices.Contains(claves, k) {
			claves = append(claves, k)
		}
	}
	type paso struct {
		ts int64
		v  float64
	}
	var pasos []paso
	for _, k := range claves {
		tr, err := b.S.Metrica(ctx, k, ini, fin)
		if err != nil {
			return 0, 0, err
		}
		for _, t := range tr {
			pasos = append(pasos, paso{max(t.Desde, ini), t.V}, paso{min(t.Hasta+series.CadaLectura, fin), -t.V})
		}
	}
	slices.SortStableFunc(pasos, func(a, b paso) int { return cmp.Or(cmp.Compare(a.ts, b.ts), cmp.Compare(a.v, b.v)) }) // primero lo que termina
	var v, mejor float64
	var cuando int64
	for i, p := range pasos {
		v += p.v
		if (i+1 == len(pasos) || pasos[i+1].ts > p.ts) && v > mejor {
			mejor, cuando = v, p.ts
		}
	}
	return int(mejor + .5), cuando, nil
}

func (b Base) minutosPresente(ctx context.Context, e *inventario.Equipo, ini, fin int64) (int, error) {
	var l []intervalo
	for _, m := range e.MACs() {
		w, err := b.S.DeCliente(ctx, m, ini, fin)
		if err != nil {
			return 0, err
		}
		for _, t := range w {
			l = append(l, intervalo{ini: max(t.Desde, ini), fin: min(t.Hasta+series.CadaLectura, fin)})
		}
		c, err := b.S.Cable(ctx, m, ini, fin)
		if err != nil {
			return 0, err
		}
		for _, t := range c {
			l = append(l, intervalo{ini: max(t.Desde, ini), fin: min(t.Hasta+series.CadaLectura, fin)})
		}
	}
	slices.SortFunc(l, func(a, b intervalo) int { return cmp.Compare(a.ini, b.ini) })
	var seg, hasta int64
	for _, x := range l { // unión: un minuto visto por Wi-Fi y por cable cuenta una vez
		a := max(x.ini, hasta)
		if x.fin > a {
			seg += x.fin - a
			hasta = x.fin
		}
	}
	return int(seg / 60), nil
}

// Periodo de calidad del internet: un día o un mes. porProveedor = sin internet con el módem respondiendo; enCasa = ni el módem respondía.
type Periodo struct {
	Nombre                                     string
	Minutos, SinInternet, PorProveedor, EnCasa int
	Disponibilidad                             float64
	Latencia, Bajada, Subida                   *float64
}

type acumulado struct{ suma, seg map[string]float64 }

func (a acumulado) mas(clave string, v, seg float64) {
	a.suma[clave] += v * seg
	a.seg[clave] += seg
}

func (a acumulado) prom(clave string) *float64 {
	if a.seg[clave] == 0 {
		return nil
	}
	v := redondo(a.suma[clave]/a.seg[clave], 10)
	return &v
}

func (a acumulado) periodo(nombre string) (Periodo, bool) {
	s := a.seg["net.internet"]
	if s == 0 {
		return Periodo{}, false
	}
	p := Periodo{Nombre: nombre, Minutos: int(math.Round(s / 60)), SinInternet: int(math.Round((s - a.suma["net.internet"]) / 60)), PorProveedor: int(math.Round(a.suma["net.proveedor_falla"] / 60)),
		Disponibilidad: redondo(100*a.suma["net.internet"]/s, 100), Latencia: a.prom("net.latencia"), Bajada: a.prom("net.bajada"), Subida: a.prom("net.subida")}
	p.EnCasa = max(0, p.SinInternet-p.PorProveedor)
	return p, true
}

var clavesProveedor = []string{"net.internet", "net.proveedor_falla", "net.latencia", "net.bajada", "net.subida"}

// Proveedor: calidad por día (30 días, crudo) y por mes (6 meses, por hora), de lo más nuevo a lo más viejo.
func (b Base) Proveedor(ctx context.Context) (dias, meses []Periodo, err error) {
	ini := b.ahora() - series.DiasCrudo*series.Dia
	porDia, porMes := map[string]acumulado{}, map[string]acumulado{}
	tramos, horas := map[string][]series.Tramo{}, map[string][]series.Hora{}
	for _, k := range clavesProveedor {
		tr, err := b.S.Metrica(ctx, k, ini, b.ahora()+1)
		if err != nil {
			return nil, nil, err
		}
		for _, t := range tr {
			a, z := max(t.Desde, ini), t.Hasta+series.CadaLectura
			for a < z { // un tramo puede cruzar la medianoche
				d := time.Unix(a, 0)
				_, fin := b.dia(d)
				corte := min(z, fin)
				de(porDia, d.In(b.Zona).Format("2006-01-02")).mas(k, t.V, float64(corte-a))
				a = corte
			}
		}
		h, err := b.S.MetricaHoras(ctx, k, b.ahora()-series.DiasLargo*series.Dia, b.ahora())
		if err != nil {
			return nil, nil, err
		}
		for _, x := range h {
			de(porMes, time.Unix(x.TS, 0).In(b.Zona).Format("2006-01")).mas(k, x.Prom, float64(x.Segundos))
		}
		tramos[k], horas[k] = tr, h
	}
	caidas, err := b.S.Caidas(ctx, b.ahora()-series.DiasLargo*series.Dia)
	if err != nil {
		return nil, nil, err
	}
	// Las caídas guardadas (también las importadas de HA) cuentan aunque la medición de aquí no las viera, y una sola vez: lo mismo que dice internet.
	b.caidasEnDias(caidas, ini, tramos, porDia)
	b.caidasPorHora(caidas, horas, porMes, "2006-01")
	return periodos(porDia), periodos(porMes), nil
}

func de(m map[string]acumulado, k string) acumulado {
	if _, hay := m[k]; !hay {
		m[k] = acumulado{map[string]float64{}, map[string]float64{}}
	}
	return m[k]
}

// sinMedir: un día con caída y sin ninguna medición cuenta entero: quien guardó la caída estaba mirando.
func (b Base) sinMedir(a acumulado, ini, fin int64) {
	a.mas("net.internet", 1, float64(min(fin, b.ahora())-ini))
}

func (b Base) caidasEnDias(l []series.Caida, desde int64, tramos map[string][]series.Tramo, porDia map[string]acumulado) {
	medido, lleno := map[string]bool{}, map[string]bool{}
	for k, a := range porDia {
		medido[k] = a.seg["net.internet"] > 0
	}
	cruce := func(clave string, a, z int64) (seg, suma float64) {
		for _, t := range tramos[clave] {
			if x := float64(min(z, t.Hasta+series.CadaLectura) - max(a, t.Desde)); x > 0 {
				seg, suma = seg+x, suma+x*t.V
			}
		}
		return
	}
	for _, c := range l {
		for a := max(c.Inicio, desde); a < c.Fin; {
			ini, fin := b.dia(time.Unix(a, 0))
			z := min(c.Fin, fin)
			k := time.Unix(a, 0).In(b.Zona).Format("2006-01-02")
			d := de(porDia, k)
			dura := float64(z - a)
			seg, bien := cruce("net.internet", a, z)
			if !medido[k] {
				if !lleno[k] {
					b.sinMedir(d, ini, fin)
					lleno[k] = true
				}
				seg, bien = dura, dura
			}
			_, proveedor := cruce("net.proveedor_falla", a, z)
			d.seg["net.internet"] += max(0, dura-seg)
			d.suma["net.internet"] -= bien
			d.suma["net.proveedor_falla"] += max(0, dura-proveedor)
			a = z
		}
	}
}

// caidasPorHora las suma a lo medido por hora, juntado por día o por mes según el formato.
func (b Base) caidasPorHora(l []series.Caida, horas map[string][]series.Hora, por map[string]acumulado, formato string) {
	dia := func(ts int64) string { return time.Unix(ts, 0).In(b.Zona).Format("2006-01-02") }
	medido, lleno, red, proveedor := map[string]bool{}, map[string]bool{}, map[int64]series.Hora{}, map[int64]float64{}
	for _, h := range horas["net.internet"] {
		medido[dia(h.TS)], red[h.TS] = true, h
	}
	for _, h := range horas["net.proveedor_falla"] {
		proveedor[h.TS] = h.Prom * float64(h.Segundos)
	}
	caido := map[int64]float64{}
	for _, c := range l {
		for a := c.Inicio; a < c.Fin; {
			h := a - a%3600
			z := min(c.Fin, h+3600)
			caido[h] += float64(z - a)
			a = z
		}
	}
	for h, s := range caido {
		t := time.Unix(h, 0)
		m, x, k := de(por, t.In(b.Zona).Format(formato)), red[h], dia(h)
		falta := max(0, s-(1-x.Prom)*float64(x.Segundos)) // lo que la medición de esa hora no contó ya
		libre := max(0, 3600-float64(x.Segundos))
		if !medido[k] {
			if !lleno[k] {
				ini, fin := b.dia(t)
				b.sinMedir(m, ini, fin)
				lleno[k] = true
			}
			libre = 0
		}
		m.seg["net.internet"] += min(falta, libre)
		m.suma["net.internet"] -= max(0, falta-libre)
		m.suma["net.proveedor_falla"] += max(0, s-proveedor[h])
	}
}

func periodos(m map[string]acumulado) []Periodo {
	r := []Periodo{}
	for k, a := range m {
		if p, hay := a.periodo(k); hay {
			r = append(r, p)
		}
	}
	slices.SortFunc(r, func(a, b Periodo) int { return cmp.Compare(b.Nombre, a.Nombre) })
	return r
}

// PuertoPoE es la energía de un puerto.
type PuertoPoE struct {
	Puerto, Descripcion string
	Watts, KWhMes       float64
}

// Energia que entrega el switch por PoE: promedio por hora de los últimos 30 días.
// huecos (1.16): tramos sin lectura del switch, que no cuentan como cero.
func (b Base) Energia(ctx context.Context, puertos []lectura.Puerto) (total PuertoPoE, horas int, lista []PuertoPoE, huecos [][2]int64, err error) {
	ini := b.ahora() - series.DiasCrudo*series.Dia
	if huecos, err = b.S.Huecos(ctx, ini, b.ahora()+1, gracia, "sw.poe_w"); err != nil {
		return
	}
	h, err := b.S.HorasDe(ctx, "sw.Gi*.poe_uso_w", ini)
	if err != nil {
		return
	}
	lista = []PuertoPoE{}
	var w float64
	mes := func(w float64) float64 { return redondo(w*24*30/1000, 10) }
	for k, x := range h {
		horas = max(horas, int(x.Segundos))
		w += x.Prom
		if x.Prom == 0 {
			continue
		}
		n := k[len("sw.") : len(k)-len(".poe_uso_w")]
		e := PuertoPoE{Puerto: n, Watts: redondo(x.Prom, 10), KWhMes: mes(x.Prom)}
		if p := puertoDe(puertos, n); p != nil {
			e.Descripcion = p.Descripcion
		}
		lista = append(lista, e)
	}
	slices.SortFunc(lista, func(a, b PuertoPoE) int {
		return cmp.Or(cmp.Compare(b.Watts, a.Watts), cmp.Compare(a.Puerto, b.Puerto))
	})
	return PuertoPoE{Watts: redondo(w, 10), KWhMes: mes(w)}, horas, lista, huecos, nil
}

// PuertoFoto es un puerto en un momento.
type PuertoFoto struct {
	Puerto, Descripcion, Estado string
	Mbps                        int
	Entrada, Salida             *int64
}

const cerca = 150 // s: si no hay lectura así de cerca, no se inventa nada

// Foto de la red en un momento: clientes (30 días) y puertos (lo de ahora, deshaciendo sus eventos).
func (b Base) Foto(ctx context.Context, ts int64, puertos []lectura.Puerto) (clientes []series.TramoWiFi, cuando int64, sale []PuertoFoto, err error) {
	if clientes, cuando, err = b.S.ClientesEn(ctx, ts, cerca); err != nil {
		return
	}
	ev, err := b.S.Eventos(ctx, series.FiltroEventos{Desde: ts + 1, Tipos: []string{"puerto", "velocidad"}, Ascendente: true})
	if err != nil {
		return
	}
	antes := map[string]string{} // valor justo antes de su primer evento posterior
	for _, e := range ev {
		if k := e.Tipo + e.Objeto; antes[k] == "" {
			antes[k] = texto(e.De)
		}
	}
	tr, err := b.S.PuertosEn(ctx, ts, cerca)
	if err != nil {
		return
	}
	sale = []PuertoFoto{}
	if len(tr) == 0 { // sin lectura del switch cerca: no se inventa cómo estaban (1.16)
		return
	}
	for _, p := range puertos {
		x := PuertoFoto{Puerto: p.Puerto, Descripcion: p.Descripcion, Estado: p.Estado}
		if v := antes["puerto"+p.Puerto]; v != "" {
			x.Estado = v
		}
		if x.Estado == "arriba" {
			x.Mbps = p.Mbps
			if v, e := strconv.Atoi(antes["velocidad"+p.Puerto]); e == nil && v > 0 {
				x.Mbps = v
			}
			if t, hay := tr[p.Puerto]; hay {
				x.Entrada, x.Salida = &t.EntradaBps, &t.SalidaBps
			}
		}
		sale = append(sale, x)
	}
	return
}
