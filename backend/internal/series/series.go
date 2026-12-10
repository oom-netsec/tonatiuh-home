// Package series guarda el historial: muestras como tramos, eventos y su resumen por hora (series.db).
// Escribe agrupado para cuidar la SD; lo abierto vive en memoria y se alarga en disco cada pocos minutos.
package series

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/reading"
)

const (
	Day             = 86400
	RawDays         = 30   // muestras
	LengthDays      = 183  // por hora, eventos y vistos: 6 meses
	EveryReading    = 60   // s que representa una lectura sola
	maxMACs         = 2048 // MACs de puertos de orilla que se siguen: una inundación no crece sin fin
	maxNewByReading = 64   // eventos mac_nueva por lectura: una inundación no llena la tabla de eventos
	extendEvery     = 300  // s: cada cuánto se escribe «hasta» de un tramo que sigue igual
	maxPending      = 20000
)

// Evento de la red: Wi-Fi (nuevo, conecta, desconecta, roaming) o switch (puerto, velocidad, poe, mac_nueva, mac_movida).
type Event struct {
	TS      int64
	Type    string
	Object  string
	From, A *string
}

// Visto es la última vez que se vio una MAC, por Wi-Fi o por cable (gana lo más reciente).
type Seen struct {
	MAC         string
	First, Last int64
	IP, Where   string
}

type metricSegment struct {
	keyName                 string
	since, until, persisted int64
	value                   float64
}

// TramoWiFi es un periodo en que un cliente estuvo igual.
type WiFiSegment struct {
	Since, Until int64
	reading.Client
	persisted int64
	limit     int64 // donde empieza el siguiente de la misma MAC; 0 = no hay
}

type cableSegment struct {
	mac, port               string
	since, until, persisted int64
}

type portState struct {
	state string
	mbps  int
	poe   *string
}

type seenMac struct {
	location    string
	ip          string
	first, last int64
	persisted   int64
}

type operations func(context.Context, db.Querier) error

// Series es el almacén. Todo método es seguro entre hilos.
type Series struct {
	b   *db.Base
	now func() time.Time
	log *slog.Logger

	writes     sync.Mutex // un vaciado a la vez
	mu         sync.Mutex // la memoria; nunca se tiene mientras se escribe la base
	pending    []operations
	Discarded  int64 // escrituras perdidas por tope (la base no aceptó a tiempo)
	Impossible int64 // writes dropped because the database can never take them (audit 0.3); s.escribe guards it
	metrics    map[string]*metricSegment
	wifi       map[string]*WiFiSegment
	cable      map[string]*cableSegment
	present    map[string]string // MAC → AP
	ports      map[string]portState
	byPort     map[string]*portAcc
	seen       map[string]*seenMac // Wi-Fi
	portMac    map[string]*seenMac // puertos de orilla
	name       func(string) string // nombre de otro switch por su clave
	known      func(string) bool   // la MAC es de un equipo del inventario: nunca se desaloja
	macsLimit  int64               // la última vez que se llegó al tope de MACs
	newIn      int64               // lectura de las que se cuentan las nuevas
	new        int
}

type portAcc struct {
	seconds         float64
	entrance, out   float64 // bits
	errors, discard int64
	since           int64
}

// Abrir carga el estado que debe sobrevivir a un reinicio (quién estaba, cómo estaban los puertos).
func Open(ctx context.Context, b *db.Base, now func() time.Time, log *slog.Logger) (*Series, error) {
	s := &Series{b: b, now: now, log: log, metrics: map[string]*metricSegment{}, wifi: map[string]*WiFiSegment{}, cable: map[string]*cableSegment{},
		present: map[string]string{}, ports: map[string]portState{}, byPort: map[string]*portAcc{}, seen: map[string]*seenMac{}, portMac: map[string]*seenMac{}}
	loads := []struct {
		q string
		f func(*sql.Rows) error
	}{
		{q: "SELECT mac, ap FROM present", f: func(r *sql.Rows) error {
			var m, ap string
			err := r.Scan(&m, &ap)
			s.present[m] = ap
			return err
		}},
		{q: "SELECT port, state, mbps, poe FROM port_state", f: func(r *sql.Rows) error {
			var p string
			var e portState
			err := r.Scan(&p, &e.state, &e.mbps, &e.poe)
			s.ports[p] = e
			return err
		}},
		{q: "SELECT mac, location, ip, first, last FROM seen", f: func(r *sql.Rows) error { return loadSeen(r, s.seen) }},
		{q: "SELECT mac, port, '', first, last FROM mac_port", f: func(r *sql.Rows) error { return loadSeen(r, s.portMac) }},
	}
	for _, c := range loads {
		if err := every(ctx, b.Reads(), c.f, c.q); err != nil {
			return nil, fmt.Errorf("series: %w", err)
		}
	}
	return s, nil
}

func loadSeen(r *sql.Rows, m map[string]*seenMac) error {
	var mac string
	var v seenMac
	err := r.Scan(&mac, &v.location, &v.ip, &v.first, &v.last)
	if v.persisted = v.last; !reading.DeviceIP(v.ip) { // lo que se guardó antes de filtrarlo
		v.ip = ""
	}
	m[mac] = &v
	return err
}

func every(ctx context.Context, c db.Querier, f func(*sql.Rows) error, q string, a ...any) error {
	rows, err := c.QueryContext(ctx, q, a...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *Series) enqueue(q string, a ...any) {
	if len(s.pending) >= maxPending {
		s.pending = s.pending[1:]
		s.Discarded++
	}
	s.pending = append(s.pending, func(ctx context.Context, tx db.Querier) error {
		_, err := tx.ExecContext(ctx, q, a...)
		return err
	})
}

// Metricas anota una lectura. Una clave que nadie usa es un error de programación: se rechaza.
func (s *Series) Metrics(ts int64, values map[string]float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var bad error
	for k, v := range values {
		c, there := classOf(k)
		if !there { // una que sobra no se lleva a las demás
			bad = errors.Join(bad, fmt.Errorf("métrica sin uso declarado: %s", k))
			continue
		}
		a := s.metrics[k]
		if a != nil && ts <= a.until && a.until-ts <= c.gapS { // lectura repetida o que llegó un poco tarde
			continue
		}
		if a != nil && ts < a.until { // the clock came back from being ahead: a new segment, or nothing would be saved until it
			s.closeMetric(a) // caught up (audit 0.3 D3)
			a = nil
		}
		if a != nil && ts-a.until <= c.gapS && c.equal(a.value, v) {
			a.until = ts
			continue
		}
		if a != nil {
			s.closeMetric(a)
		}
		s.metrics[k] = &metricSegment{keyName: k, since: ts, until: ts, persisted: -1, value: v}
	}
	return bad
}

func (s *Series) closeMetric(a *metricSegment) {
	if a.persisted != a.until {
		s.enqueue(metricKeeps, a.keyName, a.since, a.until, a.value)
	}
}

const (
	metricKeeps = "INSERT INTO metrics VALUES (?,?,?,?) ON CONFLICT (key, since) DO UPDATE SET until = excluded.until"
	wifiKeeps   = "INSERT INTO samples VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT (mac, since) DO UPDATE SET until = excluded.until"
	cableKeeps  = "INSERT INTO cable_samples VALUES (?,?,?,?) ON CONFLICT (mac, since) DO UPDATE SET until = excluded.until"
	seenKeeps   = "INSERT INTO seen VALUES (?,?,?,?,?) ON CONFLICT (mac) DO UPDATE SET last = excluded.last, ip = excluded.ip, location = excluded.location"
	ptoMacKeeps = "INSERT INTO mac_port VALUES (?,?,?,?) ON CONFLICT (mac) DO UPDATE SET port = excluded.port, last = excluded.last"
)

func (s *Series) event(ev *[]Event, ts int64, typ, object string, de, a *string) {
	e := Event{ts, typ, object, de, a}
	*ev = append(*ev, e)
	s.enqueue("INSERT INTO events VALUES (?,?,?,?,?)", ts, typ, object, de, a)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// sigue: lo mismo, con la tolerancia de siempre. Lo no medido nunca se une con lo medido: se inventaría o se perdería una medición.
func (t *WiFiSegment) continues(c reading.Client) bool {
	measured := t.WithSignal() == c.WithSignal() && (t.SNR == 0) == (c.SNR == 0) && (t.Mbps == 0) == (c.Mbps == 0)
	return measured && t.AP == c.AP && t.SSID == c.SSID && t.Band == c.Band && t.Channel == c.Channel && t.IP == c.IP && abs(t.RSSI-c.RSSI) <= 3 && abs(t.SNR-c.SNR) <= 5
}

// HuecoTplink: el TP-Link se lee cada 15 min (es su ritmo: gracia y mínimo de desconexión de sus clientes); entre dos lecturas (y un margen) su cliente sigue en el mismo tramo.
const TplinkGap = 17 * 60

func gapOf(ap string) int64 {
	if ap == reading.APTplink {
		return TplinkGap
	}
	return normalGap
}

// WiFi anota una lectura EXITOSA del EWC (junto con los clientes vigentes del TP-Link) y devuelve los eventos que salen de compararla con la anterior.
func (s *Series) WiFi(ts int64, clients []reading.Client) []Event {
	return s.WiFiOf(ts, clients, nil)
}

// EnLaRed: dónde está lo que solo vio el descubridor (0.1).
const InNetwork = "en la red"

// Descubiertos (0.1): lo que vio el descubridor. Lo nuevo entra «en la red»; lo que ya se veía por Wi-Fi o por el switch conserva dónde
// y solo se estira su última vez (y su IP, si no la tenía).
func (s *Series) Discovered(ts int64, l []reading.Observed) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ev []Event
	for _, o := range l {
		if !reading.ValidMAC(o.MAC) {
			continue
		}
		v := s.seen[o.MAC]
		if v == nil {
			v = s.portMac[o.MAC]
		}
		if v == nil {
			if len(s.seen) >= maxMACs && !s.evict(s.seen, "seen", ts) { // audit 0.3: it used to stop recording, silently
				continue
			}
			location := InNetwork
			s.event(&ev, ts, "new_mac", o.MAC, nil, &location)
			v = &seenMac{location: InNetwork, first: ts, persisted: -1}
			s.seen[o.MAC] = v
		}
		if v.ip == "" && o.IP != "" {
			v.ip, v.persisted = o.IP, changed(v.persisted)
		}
		v.last = max(v.last, ts)
	}
	return ev
}

// WiFiDe es WiFi de una fuente (el controlador o el TP-Link): solo da por idos (y cierra) a los que son suyos (suyo(mac, ap)
// con el AP donde estaban); a los de la otra no los toca: ni se van, ni se estiran. Una fuente sin leer deja lo suyo en hueco.
// suyo nulo: todos.
func (s *Series) WiFiOf(ts int64, clients []reading.Client, its func(mac, ap string) bool) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ev []Event
	now := map[string]string{}
	for _, c := range clients {
		now[c.MAC] = c.AP
		v := s.seen[c.MAC]
		if v == nil {
			s.event(&ev, ts, "new", c.MAC, nil, &c.AP)
			v = &seenMac{first: ts, persisted: -1}
			s.seen[c.MAC] = v
		}
		before, was := s.present[c.MAC]
		if !was {
			s.event(&ev, ts, "connected", c.MAC, nil, &c.AP)
			s.enqueue("INSERT OR REPLACE INTO present VALUES (?,?)", c.MAC, c.AP)
		} else if before != c.AP {
			s.event(&ev, ts, "roaming", c.MAC, &before, &c.AP)
			s.enqueue("INSERT OR REPLACE INTO present VALUES (?,?)", c.MAC, c.AP)
		}
		location, ip := "AP "+c.AP, c.IP
		if c.AP == reading.APTplink { // No es un AP del controlador
			location = reading.ViaTplink
		}
		if ip == "" {
			ip = v.ip
		}
		if v.location != location || v.ip != ip {
			v.location, v.ip, v.persisted = location, ip, changed(v.persisted)
		}
		v.last = max(v.last, ts)
		t := s.wifi[c.MAC]
		switch {
		case t != nil && ts <= t.Until:
		case t != nil && ts-t.Until <= gapOf(c.AP) && t.continues(c):
			t.Until = ts
		default:
			if t != nil {
				s.closeWiFi(t)
			}
			s.wifi[c.MAC] = &WiFiSegment{Since: ts, Until: ts, Client: c, persisted: -1}
		}
	}
	remain := map[string]string{}
	for mac, ap := range s.present {
		if _, continues := now[mac]; !continues {
			if its != nil && !its(mac, ap) {
				remain[mac] = ap
				continue
			}
			s.event(&ev, ts, "disconnected", mac, &ap, nil)
			s.enqueue("DELETE FROM present WHERE mac = ?", mac)
		}
	}
	for mac, t := range s.wifi {
		if _, continues := now[mac]; !continues {
			if _, remains := remain[mac]; remains {
				continue // el tramo no se cierra ni se alarga: lo de en medio es hueco
			}
			s.closeWiFi(t)
			delete(s.wifi, mac)
		}
	}
	maps.Copy(now, remain)
	s.present = now
	return ev
}

func (s *Series) closeWiFi(t *WiFiSegment) {
	if t.persisted != t.Until {
		s.enqueue(wifiKeeps, t.MAC, t.Since, t.Until, t.AP, t.SSID, t.Band, t.Channel, t.RSSI, t.SNR, t.Mbps, t.IP)
	}
}

func textSame(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// Switch anota una lectura EXITOSA del switch. presencia(mac) dice qué MACs se siguen por el puerto del TP-Link.
func (s *Series) Switch(ts int64, ports []reading.Port, tplinkPort string, presence func(string) bool) []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ev []Event
	for _, p := range ports {
		var poe *string
		if p.PoE != nil {
			poe = &p.PoE.State
		}
		a, was := s.ports[p.Port]
		n := portState{p.State, p.Mbps, poe}
		if was { // la primera lectura solo fija el punto de partida
			if a.state != p.State {
				s.event(&ev, ts, "port", p.Port, &a.state, &n.state)
			} else if p.State == "up" && a.mbps != p.Mbps {
				de, aa := fmt.Sprint(a.mbps), fmt.Sprint(p.Mbps)
				s.event(&ev, ts, "speed", p.Port, &de, &aa)
			}
			if poe != nil && !textSame(a.poe, poe) {
				s.event(&ev, ts, "poe", p.Port, a.poe, poe)
			}
		}
		if !was || a.state != n.state || a.mbps != n.mbps || !textSame(a.poe, poe) {
			s.ports[p.Port] = n
			s.enqueue("INSERT OR REPLACE INTO port_state VALUES (?,?,?,?)", p.Port, n.state, n.mbps, n.poe)
		}
		if p.Neighbor == nil { // puerto de orilla: aquí una MAC = un equipo por cable (o detrás del TP-Link)
			for _, m := range p.MACs {
				s.macInPort(&ev, ts, m, p.Port)
			}
		}
		if p.Port == tplinkPort {
			s.inTplink(ts, p, presence)
		}
		s.traffic(ts, p)
	}
	return ev
}

func (s *Series) macInPort(ev *[]Event, ts int64, m reading.MACPort, port string) {
	v := s.portMac[m.MAC]
	if v == nil && len(s.portMac) >= maxMACs && !s.evictMAC(ts) {
		return // todas son del inventario
	}
	if s.newIn != ts {
		s.newIn, s.new = ts, 0
	}
	switch {
	case v == nil:
		if s.new++; s.new <= maxNewByReading {
			s.event(ev, ts, "new_mac", m.MAC, nil, &port)
		}
		v = &seenMac{location: port, first: ts, persisted: -1}
		s.portMac[m.MAC] = v
	case v.location != port:
		de := v.location
		s.event(ev, ts, "mac_moved", m.MAC, &de, &port)
		v.location, v.persisted = port, changed(v.persisted)
	}
	if m.IP != "" {
		v.ip = m.IP
	}
	v.last = max(v.last, ts)
}

// desalojarMAC: al tope, sale la vista hace más tiempo que no es de un equipo del inventario; así una inundación no deja ciego al
// detector de equipos nuevos. Queda dicho cuándo se topó, para Salud.
func (s *Series) evictMAC(ts int64) bool { return s.evict(s.portMac, "mac_port", ts) }

// desalojar from m (saved in tabla) the one seen longest ago that isn't an inventory device; the limit is noted for Salud.
func (s *Series) evict(m map[string]*seenMac, table string, ts int64) bool {
	s.macsLimit = ts
	old, when := "", int64(0)
	for mac, v := range m {
		if (old == "" || v.last < when) && (s.known == nil || !s.known(mac)) {
			old, when = mac, v.last
		}
	}
	if old == "" {
		return false
	}
	delete(m, old)
	s.enqueue("DELETE FROM "+table+" WHERE mac = ?", old)
	return true
}

// Inventariadas: qué MACs son de equipos del inventario (nunca se desalojan al llegar al tope).
func (s *Series) Inventoried(f func(mac string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.known = f
}

// MaxMACs que se siguen.
const MaxMACs = maxMACs

// TopeMACs: la última vez que se llegó al tope de MACs seguidas; 0 si nunca.
func (s *Series) MACsLimit() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.macsLimit
}

func (s *Series) inTplink(ts int64, p reading.Port, presence func(string) bool) {
	now := map[string]bool{}
	for _, m := range p.MACs {
		if !presence(m.MAC) {
			continue
		}
		now[m.MAC] = true
		t := s.cable[m.MAC]
		switch {
		case t != nil && ts <= t.until:
		case t != nil && ts-t.until <= normalGap && t.port == p.Port:
			t.until = ts
		default:
			s.closeCable(t)
			s.cable[m.MAC] = &cableSegment{m.MAC, p.Port, ts, ts, -1}
		}
	}
	for mac, t := range s.cable {
		if !now[mac] {
			s.closeCable(t)
			delete(s.cable, mac)
		}
	}
}

func (s *Series) closeCable(t *cableSegment) {
	if t != nil && t.persisted != t.until {
		s.enqueue(cableKeeps, t.mac, t.since, t.until, t.port)
	}
}

// trafico junta lecturas (en vivo llegan cada 10 s) hasta un minuto por fila.
func (s *Series) traffic(ts int64, p reading.Port) {
	if p.State != "up" || p.InBps == nil || p.OutBps == nil || p.Seconds <= 0 {
		return
	}
	a := s.byPort[p.Port]
	if a == nil {
		a = &portAcc{}
		s.byPort[p.Port] = a
	}
	a.seconds += p.Seconds
	a.entrance += float64(*p.InBps) * p.Seconds
	a.out += float64(*p.OutBps) * p.Seconds
	if p.Errors != nil {
		a.errors += *p.Errors
	}
	if p.Discards != nil {
		a.discard += *p.Discards
	}
	if a.seconds >= EveryReading-5 {
		s.enqueue("INSERT OR IGNORE INTO port_samples VALUES (?,?,?,?,?,?,?)", p.Port, ts, int64(a.seconds),
			int64(a.entrance/a.seconds), int64(a.out/a.seconds), a.errors, a.discard)
		delete(s.byPort, p.Port)
	}
}

// cambiada: falta escribirla (negativa), y distinta de como estaba por si se está escribiendo lo de antes.
func changed(persisted int64) int64 { return min(persisted, 0) - 1 }

// Vaciar escribe lo pendiente en una transacción. Con todo=true, también alarga los tramos abiertos (apagado, resumen por hora).
func (s *Series) Empty(ctx context.Context, all bool) error {
	s.writes.Lock()
	defer s.writes.Unlock()
	s.mu.Lock()
	n, dropped := len(s.pending), s.Discarded
	ops := s.pending[:n:n]
	var done []func()
	adds := func(persisted *int64, until int64, q string, a ...any) {
		if *persisted == until || (!all && *persisted >= 0 && until-*persisted < extendEvery) {
			return
		}
		ops = append(ops, func(ctx context.Context, tx db.Querier) error { _, err := tx.ExecContext(ctx, q, a...); return err })
		before := *persisted
		done = append(done, func() {
			if *persisted == before { // si cambió mientras se escribía, sigue pendiente
				*persisted = until
			}
		})
	}
	for _, t := range s.metrics {
		adds(&t.persisted, t.until, metricKeeps, t.keyName, t.since, t.until, t.value)
	}
	for _, t := range s.wifi {
		adds(&t.persisted, t.Until, wifiKeeps, t.MAC, t.Since, t.Until, t.AP, t.SSID, t.Band, t.Channel, t.RSSI, t.SNR, t.Mbps, t.IP)
	}
	for _, t := range s.cable {
		adds(&t.persisted, t.until, cableKeeps, t.mac, t.since, t.until, t.port)
	}
	for mac, v := range s.seen {
		adds(&v.persisted, v.last, seenKeeps, mac, v.first, v.last, v.ip, v.location)
	}
	for mac, v := range s.portMac {
		adds(&v.persisted, v.last, ptoMacKeeps, mac, v.location, v.first, v.last)
	}
	s.mu.Unlock()
	if len(ops) == 0 {
		return nil
	}
	if err := s.b.Tx(ctx, func(tx db.Querier) error {
		for _, op := range ops {
			if err := op(ctx, tx); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("series: %w", err)
		}
		// One write that can never succeed used to block the whole history, again on every try (audit 0.3): one by one, what
		// can't be written is dropped and counted, and the rest is saved.
		for _, op := range ops {
			if err := s.b.Tx(ctx, func(tx db.Querier) error { return op(ctx, tx) }); err != nil {
				if ctx.Err() != nil {
					return fmt.Errorf("series: %w", err)
				}
				s.Impossible++
				s.log.Error("series: a write that can't be done was dropped", "error", err)
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = slices.Clone(s.pending[max(0, n-int(s.Discarded-dropped)):]) // lo que entró mientras tanto
	for _, f := range done {
		f()
	}
	return nil
}

// Mantener resume las horas terminadas y, si la hora es de fiar, poda lo viejo.
func (s *Series) Keep(ctx context.Context, goodHour bool) error {
	if err := s.Empty(ctx, true); err != nil {
		return err
	}
	ts := s.now().Unix()
	if err := s.summarizeHours(ctx, ts); err != nil {
		return err
	}
	if !goodHour {
		return nil
	}
	return s.prune(ctx, ts)
}

const hourResume = `INSERT OR REPLACE INTO hourly_metrics
SELECT key, ?1, MIN(value), SUM(value * peso) / SUM(peso), MAX(value), SUM(peso) FROM (
  SELECT key, value, MIN(until + ?3, ?2, COALESCE(sig, ?2)) - MAX(since, ?1) AS peso FROM (
    SELECT key, value, since, until, LEAD(since) OVER (PARTITION BY key ORDER BY since) AS sig
    FROM metrics WHERE until >= ?1 - ?3 AND since < ?2))
WHERE peso > 0 GROUP BY key`

func (s *Series) summarizeHours(ctx context.Context, ts int64) error {
	end := ts / 3600 * 3600
	var last, first sql.NullInt64
	// Only hours before now: one summarized while the clock was ahead must not stop the hours after it (audit 0.3 D3).
	if err := s.b.Reads().QueryRowContext(ctx, "SELECT MAX(ts) FROM hourly_metrics WHERE ts < ?", end).Scan(&last); err != nil {
		return err
	}
	if err := s.b.Reads().QueryRowContext(ctx, "SELECT MIN(since) FROM metrics").Scan(&first); err != nil {
		return err
	}
	if !first.Valid {
		return nil
	}
	ini := first.Int64 / 3600 * 3600
	if last.Valid {
		ini = max(ini, last.Int64) // la última se recalcula: pudo quedar a medias
	}
	for h := ini; h < end; h += 3600 {
		if err := s.b.Tx(ctx, func(tx db.Querier) error {
			_, err := tx.ExecContext(ctx, hourResume, h, h+3600, EveryReading)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Series) prune(ctx context.Context, ts int64) error {
	raw, length := ts-RawDays*Day, ts-LengthDays*Day
	s.mu.Lock()
	for _, m := range []map[string]*seenMac{s.seen, s.portMac} {
		for mac, v := range m {
			if v.last < length {
				delete(m, mac)
			}
		}
	}
	s.mu.Unlock()
	for _, p := range []struct {
		q   string
		cut int64
	}{
		{q: "DELETE FROM samples WHERE until < ?", cut: raw}, {q: "DELETE FROM cable_samples WHERE until < ?", cut: raw}, {q: "DELETE FROM metrics WHERE until < ?", cut: raw},
		{q: "DELETE FROM port_samples WHERE ts < ?", cut: raw}, {q: "DELETE FROM hourly_metrics WHERE ts < ?", cut: length}, {q: "DELETE FROM events WHERE ts < ?", cut: length},
		{q: "DELETE FROM internet_outages WHERE start < ?", cut: length}, {q: "DELETE FROM seen WHERE last < ?", cut: length}, {q: "DELETE FROM mac_port WHERE last < ?", cut: length},
	} {
		if err := s.b.Tx(ctx, func(tx db.Querier) error { _, err := tx.ExecContext(ctx, p.q, p.cut); return err }); err != nil {
			return err
		}
	}
	return nil
}
