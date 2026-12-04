package series

import (
	"cmp"
	"context"
	"database/sql"
	"path"
	"slices"
	"sort"
	"strings"
	"time"

	"tonatiuh/backend/internal/lectura"
)

// Tramo de una métrica: valió V entre Desde y Hasta (la última lectura).
type Tramo struct {
	Desde, Hasta int64
	V            float64
	tope         int64 // donde empieza el siguiente; 0 = no hay
}

// Peso son los segundos del tramo dentro de [ini, fin).
func (t Tramo) Peso(ini, fin int64) int64 { return peso(t.Desde, t.Hasta, t.tope, ini, fin) }

// peso: una lectura vale CadaLectura, pero nunca pasa de donde empieza el siguiente tramo (B3: lecturas cada 10 s contaban seis veces).
func peso(desde, hasta, tope, ini, fin int64) int64 {
	f := min(hasta+CadaLectura, fin)
	if tope > 0 {
		f = min(f, tope)
	}
	return max(0, f-max(desde, ini))
}

// Valor: el tramo Wi-Fi como tramo de una métrica con valor v, sin perder dónde empieza el siguiente.
func (t TramoWiFi) Valor(v float64) Tramo {
	return Tramo{Desde: t.Desde, Hasta: t.Hasta, V: v, tope: t.tope}
}

// Segundos del tramo dentro de [ini, fin).
func (t TramoWiFi) Segundos(ini, fin int64) int64 { return peso(t.Desde, t.Hasta, t.tope, ini, fin) }

// Metrica devuelve los tramos de una clave que tocan [ini, fin).
func (s *Series) Metrica(ctx context.Context, clave string, ini, fin int64) ([]Tramo, error) {
	r := []Tramo{}
	err := cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var t Tramo
		err := f.Scan(&t.Desde, &t.Hasta, &t.V)
		r = append(r, t)
		return err
	}, "SELECT desde, hasta, valor FROM metricas WHERE clave = ? AND hasta >= ? AND desde < ? ORDER BY desde", clave, ini, fin)
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.metricas[clave]; a != nil && a.desde < fin && a.hasta >= ini {
		if n := len(r); n > 0 && r[n-1].Desde == a.desde {
			r[n-1].Hasta = a.hasta
		} else {
			r = append(r, Tramo{Desde: a.desde, Hasta: a.hasta, V: a.valor})
		}
	}
	for i := 1; i < len(r); i++ {
		r[i-1].tope = r[i].Desde
	}
	return r, err
}

// Hora es el resumen de una hora.
type Hora struct {
	TS             int64
	Min, Prom, Max float64
	Segundos       int64
}

// MetricaHoras devuelve el resumen por hora de una clave.
func (s *Series) MetricaHoras(ctx context.Context, clave string, ini, fin int64) ([]Hora, error) {
	r := []Hora{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var h Hora
		err := f.Scan(&h.TS, &h.Min, &h.Prom, &h.Max, &h.Segundos)
		r = append(r, h)
		return err
	}, "SELECT ts, min, prom, max, segundos FROM metricas_hora WHERE clave = ? AND ts >= ? AND ts < ? ORDER BY ts", clave, ini, fin)
}

// HorasDe devuelve, por clave, el promedio y el número de horas con datos desde ini. patron usa GLOB.
func (s *Series) HorasDe(ctx context.Context, patron string, ini int64) (map[string]Hora, error) {
	r := map[string]Hora{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var k string
		var h Hora
		err := f.Scan(&k, &h.Prom, &h.Segundos)
		r[k] = h
		return err
	}, "SELECT clave, AVG(prom), COUNT(*) FROM metricas_hora WHERE clave GLOB ? AND ts >= ? GROUP BY clave", patron, ini)
}

// Promedios ponderados por duración, por clave, desde ini.
func (s *Series) Promedios(ctx context.Context, patron string, ini int64) (map[string]float64, error) {
	r := map[string]float64{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var k string
		var v float64
		err := f.Scan(&k, &v)
		r[k] = v
		return err
	}, "SELECT clave, SUM(valor * (hasta + ?1 - MAX(desde, ?2))) / SUM(hasta + ?1 - MAX(desde, ?2)) FROM metricas WHERE clave GLOB ?3 AND hasta >= ?2 GROUP BY clave",
		CadaLectura, ini, patron)
}

// Claves con datos recientes (en memoria), más lo que sale de cada puerto conocido y de quien está en el Wi-Fi.
func (s *Series) Claves() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := []string{}
	for k := range s.metricas {
		r = append(r, k)
	}
	for interno := range s.puertos {
		c, p := lectura.SepararPuerto(interno)
		pre := "sw."
		if c != lectura.Principal {
			pre = "sw-" + c + "."
		}
		r = append(r, pre+p+".entrada", pre+p+".salida", pre+p+".descartes")
	}
	for m := range s.wifi {
		r = append(r, "wifi."+m+".rssi")
	}
	sort.Strings(r)
	return r
}

// PuertoDeTasa separa «sw.Gi0/9.entrada».
func PuertoDeTasa(clave string) (puerto, sentido string, es bool) {
	if m := puertoTasa.FindStringSubmatch(clave); m != nil && deOtroSwitch(clave) {
		c := m[1]
		if c == "" {
			c = lectura.Principal
		}
		return lectura.PuertoInterno(c, m[2]), m[3], true
	}
	return "", "", false
}

// ClienteDeSenal separa «wifi.<mac>.rssi».
func ClienteDeSenal(clave string) (mac string, es bool) {
	if m := senalWiFi.FindStringSubmatch(clave); m != nil {
		return m[1], true
	}
	return "", false
}

// MuestraPuerto es un minuto de tráfico de un puerto, que termina en TS.
type MuestraPuerto struct {
	Puerto                string
	TS, Segundos          int64
	EntradaBps, SalidaBps int64
	Errores, Descartes    int64
}

const columnasPuerto = "puerto, ts, segundos, entrada_bps, salida_bps, errores, descartes"

func (s *Series) muestrasPuerto(ctx context.Context, q string, a ...any) ([]MuestraPuerto, error) {
	r := []MuestraPuerto{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var m MuestraPuerto
		err := f.Scan(&m.Puerto, &m.TS, &m.Segundos, &m.EntradaBps, &m.SalidaBps, &m.Errores, &m.Descartes)
		r = append(r, m)
		return err
	}, q, a...)
}

// Puerto devuelve el tráfico de un puerto en [ini, fin).
func (s *Series) Puerto(ctx context.Context, puerto string, ini, fin int64) ([]MuestraPuerto, error) {
	return s.muestrasPuerto(ctx, "SELECT "+columnasPuerto+" FROM puertos_muestras WHERE puerto = ? AND ts >= ? AND ts < ? ORDER BY ts", puerto, ini, fin)
}

// PuertosEn devuelve lo último de cada puerto en (ts-cerca, ts].
func (s *Series) PuertosEn(ctx context.Context, ts, cerca int64) (map[string]MuestraPuerto, error) {
	l, err := s.muestrasPuerto(ctx, "SELECT puerto, MAX(ts), segundos, entrada_bps, salida_bps, errores, descartes FROM puertos_muestras WHERE ts <= ? AND ts > ? GROUP BY puerto", ts, ts-cerca)
	r := map[string]MuestraPuerto{}
	for _, m := range l {
		r[m.Puerto] = m
	}
	return r, err
}

// SumaPuerto son totales de un puerto en un periodo.
type SumaPuerto struct {
	Puerto             string
	Errores, Descartes int64
	Bytes              int64
}

// SumaPuertos suma por puerto en [ini, fin), de más a menos tráfico.
func (s *Series) SumaPuertos(ctx context.Context, ini, fin int64) ([]SumaPuerto, error) {
	r := []SumaPuerto{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var x SumaPuerto
		err := f.Scan(&x.Puerto, &x.Errores, &x.Descartes, &x.Bytes)
		r = append(r, x)
		return err
	}, "SELECT puerto, SUM(errores), SUM(descartes), SUM((entrada_bps + salida_bps) * segundos) / 8 AS b FROM puertos_muestras WHERE ts >= ? AND ts < ? GROUP BY puerto ORDER BY b DESC, puerto", ini, fin)
}

// LapsoPuertos: de cuándo a cuándo hay muestras en [ini, fin), y cuántos segundos del puerto más medido; ceros si no hay.
func (s *Series) LapsoPuertos(ctx context.Context, ini, fin int64) (desde, hasta, segundos int64, err error) {
	err = s.b.Lee().QueryRowContext(ctx, "SELECT COALESCE(MIN(a), 0), COALESCE(MAX(z), 0), COALESCE(MAX(s), 0) FROM (SELECT MIN(ts) a, MAX(ts) z, SUM(segundos) s FROM puertos_muestras WHERE ts >= ? AND ts < ? GROUP BY puerto)", ini, fin).Scan(&desde, &hasta, &segundos)
	return
}

// DiaPuerto es lo de un puerto en un día de 24 h; Hace: cuántos días atrás, desde fin.
type DiaPuerto struct {
	Puerto                              string
	Hace                                int
	Segundos, Errores, Descartes, Bytes int64
	Muestras                            int
}

// DiasPuertos de los últimos días hasta fin.
func (s *Series) DiasPuertos(ctx context.Context, dias int, fin int64) ([]DiaPuerto, error) {
	r := []DiaPuerto{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var x DiaPuerto
		err := f.Scan(&x.Puerto, &x.Hace, &x.Segundos, &x.Errores, &x.Descartes, &x.Bytes, &x.Muestras)
		r = append(r, x)
		return err
	}, "SELECT puerto, (?1 - 1 - ts) / 86400 AS hace, SUM(segundos), SUM(errores), SUM(descartes), SUM((entrada_bps + salida_bps) * segundos) / 8, COUNT(*) FROM puertos_muestras WHERE ts >= ?2 AND ts < ?1 GROUP BY puerto, hace ORDER BY puerto, hace", fin, fin-int64(dias)*Dia)
}

const columnasWiFi = "mac, desde, hasta, ap, ssid, banda, canal, rssi, snr, mbps, ip"

func (s *Series) tramosWiFi(ctx context.Context, donde string, a ...any) ([]TramoWiFi, error) {
	r := []TramoWiFi{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var t TramoWiFi
		err := f.Scan(&t.MAC, &t.Desde, &t.Hasta, &t.AP, &t.SSID, &t.Banda, &t.Canal, &t.RSSI, &t.SNR, &t.Mbps, &t.IP)
		r = append(r, t)
		return err
	}, "SELECT "+columnasWiFi+" FROM muestras WHERE "+donde, a...)
}

// conAbiertos agrega lo que aún está solo en memoria.
func (s *Series) conAbiertos(r []TramoWiFi, sirve func(*TramoWiFi) bool) []TramoWiFi {
	s.mu.Lock()
	defer s.mu.Unlock()
	donde := map[string]int{}
	for i, t := range r {
		donde[t.MAC] = i // ordenados por desde: queda el último de cada MAC
	}
	for mac, a := range s.wifi {
		if !sirve(a) {
			continue
		}
		if i, hay := donde[mac]; hay && r[i].Desde == a.Desde {
			r[i].Hasta = a.Hasta
		} else {
			r = append(r, *a)
		}
	}
	sig := map[string]int64{} // el siguiente de cada MAC
	for i := len(r) - 1; i >= 0; i-- {
		r[i].tope = sig[r[i].MAC]
		sig[r[i].MAC] = r[i].Desde
	}
	return r
}

// DeCliente devuelve los tramos Wi-Fi de una MAC que tocan [ini, fin), en orden.
func (s *Series) DeCliente(ctx context.Context, mac string, ini, fin int64) ([]TramoWiFi, error) {
	r, err := s.tramosWiFi(ctx, "mac = ? AND hasta >= ? AND desde < ? ORDER BY desde", mac, ini, fin)
	return s.conAbiertos(r, func(t *TramoWiFi) bool { return t.MAC == mac && t.Hasta >= ini && t.Desde < fin }), err
}

// ClientesEn devuelve quién estaba en el Wi-Fi en ts. cuando es la lectura más cercana; 0 si no hay ninguna a menos de cerca.
func (s *Series) ClientesEn(ctx context.Context, ts, cerca int64) (clientes []TramoWiFi, cuando int64, err error) {
	r, err := s.tramosWiFi(ctx, "desde <= ? AND hasta > ? ORDER BY desde", ts, ts-cerca)
	if err != nil {
		return nil, 0, err
	}
	r = s.conAbiertos(r, func(t *TramoWiFi) bool { return t.Desde <= ts && t.Hasta > ts-cerca })
	for _, t := range r {
		cuando = max(cuando, min(t.Hasta, ts))
	}
	ultimo := map[string]TramoWiFi{}
	for _, t := range r {
		if min(t.Hasta, ts) > cuando-CadaLectura { // los que ya se habían ido en esa lectura no cuentan
			if a, hay := ultimo[t.MAC]; !hay || t.Desde > a.Desde {
				ultimo[t.MAC] = t
			}
		}
	}
	clientes = []TramoWiFi{}
	for _, t := range ultimo {
		clientes = append(clientes, t)
	}
	sort.Slice(clientes, func(i, j int) bool {
		a, b := clientes[i], clientes[j]
		return a.AP < b.AP || a.AP == b.AP && (a.RSSI > b.RSSI || a.RSSI == b.RSSI && a.MAC < b.MAC)
	})
	return clientes, cuando, nil
}

// Senal es la señal de una MAC en un periodo.
type Senal struct {
	MAC      string
	Prom     float64
	Segundos int64
}

// Senales resume por MAC desde ini.
func (s *Series) Senales(ctx context.Context, ini int64) ([]Senal, error) {
	r := []Senal{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var x Senal
		err := f.Scan(&x.MAC, &x.Prom, &x.Segundos)
		r = append(r, x)
		return err
	}, `SELECT mac, SUM(rssi * (hasta + ?1 - MAX(desde, ?2))) * 1.0 / SUM(hasta + ?1 - MAX(desde, ?2)), SUM(hasta + ?1 - MAX(desde, ?2))
		FROM muestras WHERE hasta >= ?2 AND rssi > ?3 GROUP BY mac ORDER BY mac`, CadaLectura, ini, lectura.SinSenal)
}

// EnBandaRapida dice qué MAC usaron desde ini una banda más rápida que 2.4 GHz. Solo cuenta la que se sabe (lectura.Cliente.BandaSabida).
func (s *Series) EnBandaRapida(ctx context.Context, ini int64) (map[string]bool, error) {
	r := map[string]bool{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var mac string
		err := f.Scan(&mac)
		r[mac] = true
		return err
	}, "SELECT DISTINCT mac FROM muestras WHERE hasta >= ? AND (banda = '6 GHz' OR banda = '5 GHz' AND canal > 0)", ini)
}

// TramoCable es un periodo en que una MAC se vio en un puerto de orilla.
type TramoCable struct {
	Desde, Hasta int64
	Puerto       string
}

// Cable devuelve los tramos por cable de una MAC seguida que tocan [ini, fin).
func (s *Series) Cable(ctx context.Context, mac string, ini, fin int64) ([]TramoCable, error) {
	r := []TramoCable{}
	err := cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var t TramoCable
		err := f.Scan(&t.Desde, &t.Hasta, &t.Puerto)
		r = append(r, t)
		return err
	}, "SELECT desde, hasta, puerto FROM muestras_cable WHERE mac = ? AND hasta >= ? AND desde < ? ORDER BY desde", mac, ini, fin)
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.cable[mac]; a != nil && a.hasta >= ini && a.desde < fin {
		if n := len(r); n > 0 && r[n-1].Desde == a.desde {
			r[n-1].Hasta = a.hasta
		} else {
			r = append(r, TramoCable{a.desde, a.hasta, a.puerto})
		}
	}
	return r, err
}

// FiltroEventos acota Eventos; los ceros no filtran.
type FiltroEventos struct {
	Desde, Hasta int64
	Tipos        []string
	Objetos      []string
	Antes        int64 // cursor: renglones anteriores a este
	Limite       int
	Ascendente   bool
}

// EventoGuardado trae su cursor.
type EventoGuardado struct {
	N int64
	Evento
}

// Eventos devuelve los que cumplen el filtro (por omisión, del más nuevo al más viejo).
func (s *Series) Eventos(ctx context.Context, f FiltroEventos) ([]EventoGuardado, error) {
	donde, a := []string{"1"}, []any{}
	si := func(cumple bool, q string, v ...any) {
		if cumple {
			donde, a = append(donde, q), append(a, v...)
		}
	}
	si(f.Desde > 0, "ts >= ?", f.Desde)
	si(f.Hasta > 0, "ts <= ?", f.Hasta)
	si(f.Antes > 0, "rowid < ?", f.Antes)
	for col, l := range map[string][]string{"tipo": f.Tipos, "objeto": f.Objetos} {
		if len(l) > 0 {
			v := make([]any, len(l))
			for i, t := range l {
				v[i] = t
			}
			si(true, col+" IN (?"+strings.Repeat(",?", len(v)-1)+")", v...)
		}
	}
	q := "SELECT rowid, ts, tipo, objeto, de, a FROM eventos WHERE " + strings.Join(donde, " AND ") + " ORDER BY rowid"
	if !f.Ascendente {
		q += " DESC"
	}
	if f.Limite > 0 {
		q += " LIMIT ?"
		a = append(a, f.Limite)
	}
	r := []EventoGuardado{}
	return r, cada(ctx, s.b.Lee(), func(x *sql.Rows) error {
		var e EventoGuardado
		err := x.Scan(&e.N, &e.TS, &e.Tipo, &e.Objeto, &e.De, &e.A)
		r = append(r, e)
		return err
	}, q, a...)
}

// Vistos devuelve todas las MAC conocidas por la red, uniendo Wi-Fi y cable: gana lo más reciente. Un puerto de otro switch se dice con
// el nombre de ese switch (contrato 1.12), fuera del candado: nombrarlo consulta el inventario.
func (s *Series) Vistos() map[string]Visto {
	r := s.vistosCrudos()
	s.mu.Lock()
	nombrar := s.nombrar
	s.mu.Unlock()
	for mac, v := range r {
		r[mac] = nombrarDonde(v, nombrar)
	}
	return r
}

// Visto de una MAC, como en Vistos, sin copiar todo el mapa (1.20).
func (s *Series) Visto(mac string) (Visto, bool) {
	s.mu.Lock()
	v, hay := s.vistoCrudo(mac)
	nombrar := s.nombrar
	s.mu.Unlock()
	return nombrarDonde(v, nombrar), hay
}

func nombrarDonde(v Visto, nombrar func(string) string) Visto {
	if p, ok := strings.CutPrefix(v.Donde, "switch "); ok {
		if c, puerto, ok := lectura.DeOtroSwitch(p); ok {
			n := c
			if nombrar != nil {
				n = nombrar(c)
			}
			v.Donde = n + " " + puerto
		}
	}
	return v
}

// Nombrar: cómo se llama un switch que no es el principal, para decir dónde está una MAC; sin esto, su clave.
func (s *Series) Nombrar(f func(clave string) string) {
	s.mu.Lock()
	s.nombrar = f
	s.mu.Unlock()
}

func (s *Series) vistosCrudos() map[string]Visto {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := make(map[string]Visto, len(s.vistos))
	for mac := range s.vistos {
		r[mac], _ = s.vistoCrudo(mac)
	}
	for mac := range s.macPuerto {
		r[mac], _ = s.vistoCrudo(mac)
	}
	return r
}

// vistoCrudo de una MAC, por Wi-Fi y por cable: gana lo más reciente. Con s.mu tomado.
func (s *Series) vistoCrudo(mac string) (Visto, bool) {
	var x Visto
	w, hayW := s.vistos[mac]
	if hayW {
		x = Visto{mac, w.primera, w.ultima, w.ip, w.lugar}
	}
	v, hayC := s.macPuerto[mac]
	if hayC {
		if !hayW {
			x = Visto{MAC: mac, Primera: v.primera}
		}
		x.Primera = min(x.Primera, v.primera)
		if v.ultima > x.Ultima {
			x.Ultima, x.Donde = v.ultima, "switch "+v.lugar
			if v.ip != "" {
				x.IP = v.ip
			}
		}
	}
	return x, hayW || hayC
}

// PuertoDe dice en qué puerto de orilla se vio una MAC por última vez.
func (s *Series) PuertoDe(mac string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.macPuerto[mac]
	if v == nil {
		return "", false
	}
	return v.lugar, true
}

// Ahora es el reloj del almacén.
func (s *Series) Ahora() time.Time { return s.ahora() }

// ClavesDe devuelve las claves guardadas que cumplen el patrón (GLOB) desde ini.
func (s *Series) ClavesDe(ctx context.Context, patron string, ini int64) ([]string, error) {
	r := []string{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var k string
		err := f.Scan(&k)
		r = append(r, k)
		return err
	}, "SELECT DISTINCT clave FROM metricas WHERE clave GLOB ? AND hasta >= ? ORDER BY clave", patron, ini)
}

// HayDatosCrudos dice si un instante aún está dentro de lo que se guarda crudo.
func HayDatosCrudos(ts int64, ahora time.Time) bool { return ts >= ahora.Unix()-DiasCrudo*Dia }

// Estado guardado de un equipo.
type Estado struct {
	Estado string
	Desde  int64
}

// Estados guardados de todos los equipos.
func (s *Series) Estados(ctx context.Context) (map[string]Estado, error) {
	r := map[string]Estado{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var id string
		var e Estado
		err := f.Scan(&id, &e.Estado, &e.Desde)
		r[id] = e
		return err
	}, "SELECT equipo, estado, desde FROM estados")
}

// PonerEstado de un equipo (se escribe con el siguiente grupo).
func (s *Series) PonerEstado(equipo string, e Estado) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.encolar("INSERT OR REPLACE INTO estados VALUES (?,?,?)", equipo, e.Estado, e.Desde)
}

// Caida de internet.
type Caida struct{ Inicio, Fin int64 }

// PonerCaida terminada.
func (s *Series) PonerCaida(c Caida) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.encolar("INSERT OR REPLACE INTO caidas_internet VALUES (?,?)", c.Inicio, c.Fin)
}

// Caidas de internet desde ini, de la más nueva a la más vieja.
func (s *Series) Caidas(ctx context.Context, ini int64) ([]Caida, error) {
	r := []Caida{}
	return r, cada(ctx, s.b.Lee(), func(f *sql.Rows) error {
		var c Caida
		err := f.Scan(&c.Inicio, &c.Fin)
		r = append(r, c)
		return err
	}, "SELECT inicio, fin FROM caidas_internet WHERE inicio >= ? ORDER BY inicio DESC", ini)
}

// Huecos (1.16): los tramos de [ini, fin) de al menos minimo s en que ninguna clave de los patrones (GLOB) tuvo lectura, del más viejo.
// Una lectura cubre CadaLectura después de la última de su tramo.
func (s *Series) Huecos(ctx context.Context, ini, fin, minimo int64, patrones ...string) ([][2]int64, error) {
	var cubre [][2]int64
	for _, p := range patrones {
		ks, err := s.ClavesDe(ctx, p, ini)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		for k := range s.metricas { // las que aún no se escriben
			if ok, _ := path.Match(p, k); ok && !slices.Contains(ks, k) {
				ks = append(ks, k)
			}
		}
		s.mu.Unlock()
		for _, k := range ks {
			l, err := s.Metrica(ctx, k, ini, fin)
			if err != nil {
				return nil, err
			}
			for _, t := range l {
				cubre = append(cubre, [2]int64{t.Desde, t.Hasta + CadaLectura})
			}
		}
	}
	slices.SortFunc(cubre, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	r, desde := [][2]int64{}, ini
	for _, c := range cubre {
		if c[0]-desde >= minimo {
			r = append(r, [2]int64{desde, c[0]})
		}
		desde = max(desde, c[1])
	}
	if fin-desde >= minimo {
		r = append(r, [2]int64{desde, fin})
	}
	return r, nil
}
