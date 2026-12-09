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

	"tonatiuh/backend/internal/reading"
)

// Tramo de una métrica: valió V entre Desde y Hasta (la última lectura).
type Segment struct {
	Since, Until int64
	V            float64
	limit        int64 // donde empieza el siguiente; 0 = no hay
}

// Peso son los segundos del tramo dentro de [ini, fin).
func (t Segment) Weight(ini, end int64) int64 { return weight(t.Since, t.Until, t.limit, ini, end) }

// peso: una lectura vale CadaLectura, pero nunca pasa de donde empieza el siguiente tramo (B3: lecturas cada 10 s contaban seis veces).
func weight(since, until, limit, ini, end int64) int64 {
	f := min(until+EveryReading, end)
	if limit > 0 {
		f = min(f, limit)
	}
	return max(0, f-max(since, ini))
}

// Valor: el tramo Wi-Fi como tramo de una métrica con valor v, sin perder dónde empieza el siguiente.
func (t WiFiSegment) Value(v float64) Segment {
	return Segment{Since: t.Since, Until: t.Until, V: v, limit: t.limit}
}

// Segundos del tramo dentro de [ini, fin).
func (t WiFiSegment) Seconds(ini, end int64) int64 {
	return weight(t.Since, t.Until, t.limit, ini, end)
}

// Metrica devuelve los tramos de una clave que tocan [ini, fin).
func (s *Series) Metric(ctx context.Context, keyName string, ini, end int64) ([]Segment, error) {
	r := []Segment{}
	err := every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var t Segment
		err := f.Scan(&t.Since, &t.Until, &t.V)
		r = append(r, t)
		return err
	}, "SELECT desde, hasta, valor FROM metricas WHERE clave = ? AND hasta >= ? AND desde < ? ORDER BY desde", keyName, ini, end)
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.metrics[keyName]; a != nil && a.since < end && a.until >= ini {
		if n := len(r); n > 0 && r[n-1].Since == a.since {
			r[n-1].Until = a.until
		} else {
			r = append(r, Segment{Since: a.since, Until: a.until, V: a.value})
		}
	}
	for i := 1; i < len(r); i++ {
		r[i-1].limit = r[i].Since
	}
	return r, err
}

// Hora es el resumen de una hora.
type Hour struct {
	TS            int64
	Min, Avg, Max float64
	Seconds       int64
}

// MetricaHoras devuelve el resumen por hora de una clave.
func (s *Series) HoursMetric(ctx context.Context, keyName string, ini, end int64) ([]Hour, error) {
	r := []Hour{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var h Hour
		err := f.Scan(&h.TS, &h.Min, &h.Avg, &h.Max, &h.Seconds)
		r = append(r, h)
		return err
	}, "SELECT ts, min, prom, max, segundos FROM metricas_hora WHERE clave = ? AND ts >= ? AND ts < ? ORDER BY ts", keyName, ini, end)
}

// HorasDe devuelve, por clave, el promedio y el número de horas con datos desde ini. patron usa GLOB.
func (s *Series) HoursOf(ctx context.Context, pattern string, ini int64) (map[string]Hour, error) {
	r := map[string]Hour{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var k string
		var h Hour
		err := f.Scan(&k, &h.Avg, &h.Seconds)
		r[k] = h
		return err
	}, "SELECT clave, AVG(prom), COUNT(*) FROM metricas_hora WHERE clave GLOB ? AND ts >= ? GROUP BY clave", pattern, ini)
}

// Promedios ponderados por duración, por clave, desde ini.
func (s *Series) Averages(ctx context.Context, pattern string, ini int64) (map[string]float64, error) {
	r := map[string]float64{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var k string
		var v float64
		err := f.Scan(&k, &v)
		r[k] = v
		return err
	}, "SELECT clave, SUM(valor * (hasta + ?1 - MAX(desde, ?2))) / SUM(hasta + ?1 - MAX(desde, ?2)) FROM metricas WHERE clave GLOB ?3 AND hasta >= ?2 GROUP BY clave",
		EveryReading, ini, pattern)
}

// Claves con datos recientes (en memoria), más lo que sale de cada puerto conocido y de quien está en el Wi-Fi.
func (s *Series) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := []string{}
	for k := range s.metrics {
		r = append(r, k)
	}
	for internal := range s.ports {
		c, p := reading.SplitPort(internal)
		pre := "sw."
		if c != reading.Main {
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
func RatePort(keyName string) (port, direction string, is bool) {
	if m := ratePort.FindStringSubmatch(keyName); m != nil && fromOtherSwitch(keyName) {
		c := m[1]
		if c == "" {
			c = reading.Main
		}
		return reading.InternalPort(c, m[2]), m[3], true
	}
	return "", "", false
}

// ClienteDeSenal separa «wifi.<mac>.rssi».
func SignalClient(keyName string) (mac string, is bool) {
	if m := wifiSignal.FindStringSubmatch(keyName); m != nil {
		return m[1], true
	}
	return "", false
}

// MuestraPuerto es un minuto de tráfico de un puerto, que termina en TS.
type PortSample struct {
	Port             string
	TS, Seconds      int64
	InBps, OutBps    int64
	Errors, Discards int64
}

const portColumns = "puerto, ts, segundos, entrada_bps, salida_bps, errores, descartes"

func (s *Series) portSamples(ctx context.Context, q string, a ...any) ([]PortSample, error) {
	r := []PortSample{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var m PortSample
		err := f.Scan(&m.Port, &m.TS, &m.Seconds, &m.InBps, &m.OutBps, &m.Errors, &m.Discards)
		r = append(r, m)
		return err
	}, q, a...)
}

// Puerto devuelve el tráfico de un puerto en [ini, fin).
func (s *Series) Port(ctx context.Context, port string, ini, end int64) ([]PortSample, error) {
	return s.portSamples(ctx, "SELECT "+portColumns+" FROM puertos_muestras WHERE puerto = ? AND ts >= ? AND ts < ? ORDER BY ts", port, ini, end)
}

// PuertosEn devuelve lo último de cada puerto en (ts-cerca, ts].
func (s *Series) PortsIn(ctx context.Context, ts, near int64) (map[string]PortSample, error) {
	l, err := s.portSamples(ctx, "SELECT puerto, MAX(ts), segundos, entrada_bps, salida_bps, errores, descartes FROM puertos_muestras WHERE ts <= ? AND ts > ? GROUP BY puerto", ts, ts-near)
	r := map[string]PortSample{}
	for _, m := range l {
		r[m.Port] = m
	}
	return r, err
}

// SumaPuerto son totales de un puerto en un periodo.
type PortSum struct {
	Port             string
	Errors, Discards int64
	Bytes            int64
}

// SumaPuertos suma por puerto en [ini, fin), de más a menos tráfico.
func (s *Series) PortsSum(ctx context.Context, ini, end int64) ([]PortSum, error) {
	r := []PortSum{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var x PortSum
		err := f.Scan(&x.Port, &x.Errors, &x.Discards, &x.Bytes)
		r = append(r, x)
		return err
	}, "SELECT puerto, SUM(errores), SUM(descartes), SUM((entrada_bps + salida_bps) * segundos) / 8 AS b FROM puertos_muestras WHERE ts >= ? AND ts < ? GROUP BY puerto ORDER BY b DESC, puerto", ini, end)
}

// LapsoPuertos: de cuándo a cuándo hay muestras en [ini, fin), y cuántos segundos del puerto más medido; ceros si no hay.
func (s *Series) PortsSpan(ctx context.Context, ini, end int64) (since, until, seconds int64, err error) {
	err = s.b.Reads().QueryRowContext(ctx, "SELECT COALESCE(MIN(a), 0), COALESCE(MAX(z), 0), COALESCE(MAX(s), 0) FROM (SELECT MIN(ts) a, MAX(ts) z, SUM(segundos) s FROM puertos_muestras WHERE ts >= ? AND ts < ? GROUP BY puerto)", ini, end).Scan(&since, &until, &seconds)
	return
}

// DiaPuerto es lo de un puerto en un día de 24 h; Hace: cuántos días atrás, desde fin.
type PortDay struct {
	Port                             string
	Ago                              int
	Seconds, Errors, Discards, Bytes int64
	Samples                          int
}

// DiasPuertos de los últimos días hasta fin.
func (s *Series) PortsDays(ctx context.Context, days int, end int64) ([]PortDay, error) {
	r := []PortDay{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var x PortDay
		err := f.Scan(&x.Port, &x.Ago, &x.Seconds, &x.Errors, &x.Discards, &x.Bytes, &x.Samples)
		r = append(r, x)
		return err
	}, "SELECT puerto, (?1 - 1 - ts) / 86400 AS hace, SUM(segundos), SUM(errores), SUM(descartes), SUM((entrada_bps + salida_bps) * segundos) / 8, COUNT(*) FROM puertos_muestras WHERE ts >= ?2 AND ts < ?1 GROUP BY puerto, hace ORDER BY puerto, hace", end, end-int64(days)*Day)
}

const wifiColumns = "mac, desde, hasta, ap, ssid, banda, canal, rssi, snr, mbps, ip"

func (s *Series) wifiSegments(ctx context.Context, where string, a ...any) ([]WiFiSegment, error) {
	r := []WiFiSegment{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var t WiFiSegment
		err := f.Scan(&t.MAC, &t.Since, &t.Until, &t.AP, &t.SSID, &t.Band, &t.Channel, &t.RSSI, &t.SNR, &t.Mbps, &t.IP)
		r = append(r, t)
		return err
	}, "SELECT "+wifiColumns+" FROM muestras WHERE "+where, a...)
}

// conAbiertos agrega lo que aún está solo en memoria.
func (s *Series) withOpen(r []WiFiSegment, serves func(*WiFiSegment) bool) []WiFiSegment {
	s.mu.Lock()
	defer s.mu.Unlock()
	where := map[string]int{}
	for i, t := range r {
		where[t.MAC] = i // ordenados por desde: queda el último de cada MAC
	}
	for mac, a := range s.wifi {
		if !serves(a) {
			continue
		}
		if i, there := where[mac]; there && r[i].Since == a.Since {
			r[i].Until = a.Until
		} else {
			r = append(r, *a)
		}
	}
	sig := map[string]int64{} // el siguiente de cada MAC
	for i := len(r) - 1; i >= 0; i-- {
		r[i].limit = sig[r[i].MAC]
		sig[r[i].MAC] = r[i].Since
	}
	return r
}

// DeCliente devuelve los tramos Wi-Fi de una MAC que tocan [ini, fin), en orden.
func (s *Series) FromClient(ctx context.Context, mac string, ini, end int64) ([]WiFiSegment, error) {
	r, err := s.wifiSegments(ctx, "mac = ? AND hasta >= ? AND desde < ? ORDER BY desde", mac, ini, end)
	return s.withOpen(r, func(t *WiFiSegment) bool { return t.MAC == mac && t.Until >= ini && t.Since < end }), err
}

// ClientesEn devuelve quién estaba en el Wi-Fi en ts. cuando es la lectura más cercana; 0 si no hay ninguna a menos de cerca.
func (s *Series) ClientsIn(ctx context.Context, ts, near int64) (clients []WiFiSegment, when int64, err error) {
	r, err := s.wifiSegments(ctx, "desde <= ? AND hasta > ? ORDER BY desde", ts, ts-near)
	if err != nil {
		return nil, 0, err
	}
	r = s.withOpen(r, func(t *WiFiSegment) bool { return t.Since <= ts && t.Until > ts-near })
	for _, t := range r {
		when = max(when, min(t.Until, ts))
	}
	last := map[string]WiFiSegment{}
	for _, t := range r {
		if min(t.Until, ts) > when-EveryReading { // los que ya se habían ido en esa lectura no cuentan
			if a, there := last[t.MAC]; !there || t.Since > a.Since {
				last[t.MAC] = t
			}
		}
	}
	clients = []WiFiSegment{}
	for _, t := range last {
		clients = append(clients, t)
	}
	sort.Slice(clients, func(i, j int) bool {
		a, b := clients[i], clients[j]
		return a.AP < b.AP || a.AP == b.AP && (a.RSSI > b.RSSI || a.RSSI == b.RSSI && a.MAC < b.MAC)
	})
	return clients, when, nil
}

// Senal es la señal de una MAC en un periodo.
type Signal struct {
	MAC     string
	Avg     float64
	Seconds int64
}

// Senales resume por MAC desde ini.
func (s *Series) Signals(ctx context.Context, ini int64) ([]Signal, error) {
	r := []Signal{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var x Signal
		err := f.Scan(&x.MAC, &x.Avg, &x.Seconds)
		r = append(r, x)
		return err
	}, `SELECT mac, SUM(rssi * (hasta + ?1 - MAX(desde, ?2))) * 1.0 / SUM(hasta + ?1 - MAX(desde, ?2)), SUM(hasta + ?1 - MAX(desde, ?2))
		FROM muestras WHERE hasta >= ?2 AND rssi > ?3 GROUP BY mac ORDER BY mac`, EveryReading, ini, reading.NoSignal)
}

// EnBandaRapida dice qué MAC usaron desde ini una banda más rápida que 2.4 GHz. Solo cuenta la que se sabe (lectura.Cliente.BandaSabida).
func (s *Series) InFastBand(ctx context.Context, ini int64) (map[string]bool, error) {
	r := map[string]bool{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var mac string
		err := f.Scan(&mac)
		r[mac] = true
		return err
	}, "SELECT DISTINCT mac FROM muestras WHERE hasta >= ? AND (banda = '6 GHz' OR banda = '5 GHz' AND canal > 0)", ini)
}

// TramoCable es un periodo en que una MAC se vio en un puerto de orilla.
type CableSegment struct {
	Since, Until int64
	Port         string
}

// Cable devuelve los tramos por cable de una MAC seguida que tocan [ini, fin).
func (s *Series) Cable(ctx context.Context, mac string, ini, end int64) ([]CableSegment, error) {
	r := []CableSegment{}
	err := every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var t CableSegment
		err := f.Scan(&t.Since, &t.Until, &t.Port)
		r = append(r, t)
		return err
	}, "SELECT desde, hasta, puerto FROM muestras_cable WHERE mac = ? AND hasta >= ? AND desde < ? ORDER BY desde", mac, ini, end)
	s.mu.Lock()
	defer s.mu.Unlock()
	if a := s.cable[mac]; a != nil && a.until >= ini && a.since < end {
		if n := len(r); n > 0 && r[n-1].Since == a.since {
			r[n-1].Until = a.until
		} else {
			r = append(r, CableSegment{a.since, a.until, a.port})
		}
	}
	return r, err
}

// FiltroEventos acota Eventos; los ceros no filtran.
type EventsFilter struct {
	Since, Until int64
	Types        []string
	Objects      []string
	Before       int64 // cursor: renglones anteriores a este
	Limit        int
	Ascending    bool
}

// EventoGuardado trae su cursor.
type SavedEvent struct {
	N int64
	Event
}

// Eventos devuelve los que cumplen el filtro (por omisión, del más nuevo al más viejo).
func (s *Series) Events(ctx context.Context, f EventsFilter) ([]SavedEvent, error) {
	where, a := []string{"1"}, []any{}
	yes := func(passes bool, q string, v ...any) {
		if passes {
			where, a = append(where, q), append(a, v...)
		}
	}
	yes(f.Since > 0, "ts >= ?", f.Since)
	yes(f.Until > 0, "ts <= ?", f.Until)
	yes(f.Before > 0, "rowid < ?", f.Before)
	for col, l := range map[string][]string{"tipo": f.Types, "objeto": f.Objects} {
		if len(l) > 0 {
			v := make([]any, len(l))
			for i, t := range l {
				v[i] = t
			}
			yes(true, col+" IN (?"+strings.Repeat(",?", len(v)-1)+")", v...)
		}
	}
	q := "SELECT rowid, ts, tipo, objeto, de, a FROM eventos WHERE " + strings.Join(where, " AND ") + " ORDER BY rowid"
	if !f.Ascending {
		q += " DESC"
	}
	if f.Limit > 0 {
		q += " LIMIT ?"
		a = append(a, f.Limit)
	}
	r := []SavedEvent{}
	return r, every(ctx, s.b.Reads(), func(x *sql.Rows) error {
		var e SavedEvent
		err := x.Scan(&e.N, &e.TS, &e.Type, &e.Object, &e.De, &e.A)
		r = append(r, e)
		return err
	}, q, a...)
}

// Vistos devuelve todas las MAC conocidas por la red, uniendo Wi-Fi y cable: gana lo más reciente. Un puerto de otro switch se dice con
// el nombre de ese switch, fuera del candado: nombrarlo consulta el inventario.
func (s *Series) SeenAll() map[string]Seen {
	r := s.rawSeenAll()
	s.mu.Lock()
	name := s.name
	s.mu.Unlock()
	for mac, v := range r {
		r[mac] = nameWhere(v, name)
	}
	return r
}

// Visto de una MAC, como en Vistos, sin copiar todo el mapa.
func (s *Series) Seen(mac string) (Seen, bool) {
	s.mu.Lock()
	v, there := s.rawSeen(mac)
	name := s.name
	s.mu.Unlock()
	return nameWhere(v, name), there
}

func nameWhere(v Seen, name func(string) string) Seen {
	if p, ok := strings.CutPrefix(v.Where, "switch "); ok {
		if c, port, ok := reading.FromOtherSwitch(p); ok {
			n := c
			if name != nil {
				n = name(c)
			}
			v.Where = n + " " + port
		}
	}
	return v
}

// Nombrar: cómo se llama un switch que no es el principal, para decir dónde está una MAC; sin esto, su clave.
func (s *Series) Name(f func(keyName string) string) {
	s.mu.Lock()
	s.name = f
	s.mu.Unlock()
}

func (s *Series) rawSeenAll() map[string]Seen {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := make(map[string]Seen, len(s.seen))
	for mac := range s.seen {
		r[mac], _ = s.rawSeen(mac)
	}
	for mac := range s.portMac {
		r[mac], _ = s.rawSeen(mac)
	}
	return r
}

// vistoCrudo de una MAC, por Wi-Fi y por cable: gana lo más reciente. Con s.mu tomado.
func (s *Series) rawSeen(mac string) (Seen, bool) {
	var x Seen
	w, hasW := s.seen[mac]
	if hasW {
		x = Seen{mac, w.first, w.last, w.ip, w.location}
	}
	v, hasC := s.portMac[mac]
	if hasC {
		if !hasW {
			x = Seen{MAC: mac, First: v.first}
		}
		x.First = min(x.First, v.first)
		if v.last > x.Last {
			x.Last, x.Where = v.last, "switch "+v.location
			if v.ip != "" {
				x.IP = v.ip
			}
		}
	}
	return x, hasW || hasC
}

// PuertoDe dice en qué puerto de orilla se vio una MAC por última vez.
func (s *Series) PortOf(mac string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.portMac[mac]
	if v == nil {
		return "", false
	}
	return v.location, true
}

// Ahora es el reloj del almacén.
func (s *Series) Now() time.Time { return s.now() }

// ClavesDe devuelve las claves guardadas que cumplen el patrón (GLOB) desde ini.
func (s *Series) KeysOf(ctx context.Context, pattern string, ini int64) ([]string, error) {
	r := []string{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var k string
		err := f.Scan(&k)
		r = append(r, k)
		return err
	}, "SELECT DISTINCT clave FROM metricas WHERE clave GLOB ? AND hasta >= ? ORDER BY clave", pattern, ini)
}

// HayDatosCrudos dice si un instante aún está dentro de lo que se guarda crudo.
func HasRawData(ts int64, now time.Time) bool { return ts >= now.Unix()-RawDays*Day }

// Estado guardado de un equipo.
type State struct {
	State string
	Since int64
}

// Estados guardados de todos los equipos.
func (s *Series) States(ctx context.Context) (map[string]State, error) {
	r := map[string]State{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var id string
		var e State
		err := f.Scan(&id, &e.State, &e.Since)
		r[id] = e
		return err
	}, "SELECT equipo, estado, desde FROM estados")
}

// PonerEstado de un equipo (se escribe con el siguiente grupo).
func (s *Series) SetState(device string, e State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enqueue("INSERT OR REPLACE INTO estados VALUES (?,?,?)", device, e.State, e.Since)
}

// Caida de internet.
type Outage struct{ Start, End int64 }

// PonerCaida terminada.
func (s *Series) SetOutage(c Outage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.enqueue("INSERT OR REPLACE INTO caidas_internet VALUES (?,?)", c.Start, c.End)
}

// Caidas de internet desde ini, de la más nueva a la más vieja.
func (s *Series) Outages(ctx context.Context, ini int64) ([]Outage, error) {
	r := []Outage{}
	return r, every(ctx, s.b.Reads(), func(f *sql.Rows) error {
		var c Outage
		err := f.Scan(&c.Start, &c.End)
		r = append(r, c)
		return err
	}, "SELECT inicio, fin FROM caidas_internet WHERE inicio >= ? ORDER BY inicio DESC", ini)
}

// Huecos: los tramos de [ini, fin) de al menos minimo s en que ninguna clave de los patrones (GLOB) tuvo lectura, del más viejo.
// Una lectura cubre CadaLectura después de la última de su tramo.
func (s *Series) Gaps(ctx context.Context, ini, end, minimum int64, patterns ...string) ([][2]int64, error) {
	var covers [][2]int64
	for _, p := range patterns {
		ks, err := s.KeysOf(ctx, p, ini)
		if err != nil {
			return nil, err
		}
		s.mu.Lock()
		for k := range s.metrics { // las que aún no se escriben
			if ok, _ := path.Match(p, k); ok && !slices.Contains(ks, k) {
				ks = append(ks, k)
			}
		}
		s.mu.Unlock()
		for _, k := range ks {
			l, err := s.Metric(ctx, k, ini, end)
			if err != nil {
				return nil, err
			}
			for _, t := range l {
				covers = append(covers, [2]int64{t.Since, t.Until + EveryReading})
			}
		}
	}
	slices.SortFunc(covers, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	r, since := [][2]int64{}, ini
	for _, c := range covers {
		if c[0]-since >= minimum {
			r = append(r, [2]int64{since, c[0]})
		}
		since = max(since, c[1])
	}
	if end-since >= minimum {
		r = append(r, [2]int64{since, end})
	}
	return r, nil
}
