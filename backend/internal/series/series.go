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

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/lectura"
)

const (
	Dia                 = 86400
	DiasCrudo           = 30   // muestras
	DiasLargo           = 183  // por hora, eventos y vistos: 6 meses
	CadaLectura         = 60   // s que representa una lectura sola
	maxMACs             = 2048 // MACs de puertos de orilla que se siguen: una inundación no crece sin fin
	maxNuevasPorLectura = 64   // eventos mac_nueva por lectura: una inundación no llena la tabla de eventos
	alargarCada         = 300  // s: cada cuánto se escribe «hasta» de un tramo que sigue igual
	maxPendiente        = 20000
)

// Evento de la red: Wi-Fi (nuevo, conecta, desconecta, roaming) o switch (puerto, velocidad, poe, mac_nueva, mac_movida).
type Evento struct {
	TS     int64
	Tipo   string
	Objeto string
	De, A  *string
}

// Visto es la última vez que se vio una MAC, por Wi-Fi o por cable (gana lo más reciente).
type Visto struct {
	MAC             string
	Primera, Ultima int64
	IP, Donde       string
}

type tramoMetrica struct {
	clave                    string
	desde, hasta, persistida int64
	valor                    float64
}

// TramoWiFi es un periodo en que un cliente estuvo igual.
type TramoWiFi struct {
	Desde, Hasta int64
	lectura.Cliente
	persistida int64
	tope       int64 // donde empieza el siguiente de la misma MAC; 0 = no hay
}

type tramoCable struct {
	mac, puerto              string
	desde, hasta, persistida int64
}

type estadoPuerto struct {
	estado string
	mbps   int
	poe    *string
}

type macVista struct {
	lugar           string
	ip              string
	primera, ultima int64
	persistida      int64
}

type operacion func(context.Context, base.Consultor) error

// Series es el almacén. Todo método es seguro entre hilos.
type Series struct {
	b     *base.Base
	ahora func() time.Time
	log   *slog.Logger

	escribe     sync.Mutex // un vaciado a la vez
	mu          sync.Mutex // la memoria; nunca se tiene mientras se escribe la base
	pendientes  []operacion
	Descartadas int64 // escrituras perdidas por tope (la base no aceptó a tiempo)
	Imposibles  int64 // writes dropped because the database can never take them (audit 0.3); s.escribe guards it
	metricas    map[string]*tramoMetrica
	wifi        map[string]*TramoWiFi
	cable       map[string]*tramoCable
	presentes   map[string]string // MAC → AP
	puertos     map[string]estadoPuerto
	porPuerto   map[string]*acumPuerto
	vistos      map[string]*macVista // Wi-Fi
	macPuerto   map[string]*macVista // puertos de orilla
	nombrar     func(string) string  // nombre de otro switch por su clave
	conocida    func(string) bool    // la MAC es de un equipo del inventario: nunca se desaloja
	topeMACs    int64                // la última vez que se llegó al tope de MACs
	nuevasEn    int64                // lectura de las que se cuentan las nuevas
	nuevas      int
}

type acumPuerto struct {
	segundos          float64
	entrada, salida   float64 // bits
	errores, descarte int64
	desde             int64
}

// Abrir carga el estado que debe sobrevivir a un reinicio (quién estaba, cómo estaban los puertos).
func Abrir(ctx context.Context, b *base.Base, ahora func() time.Time, log *slog.Logger) (*Series, error) {
	s := &Series{b: b, ahora: ahora, log: log, metricas: map[string]*tramoMetrica{}, wifi: map[string]*TramoWiFi{}, cable: map[string]*tramoCable{},
		presentes: map[string]string{}, puertos: map[string]estadoPuerto{}, porPuerto: map[string]*acumPuerto{}, vistos: map[string]*macVista{}, macPuerto: map[string]*macVista{}}
	cargas := []struct {
		q string
		f func(*sql.Rows) error
	}{
		{"SELECT mac, ap FROM presentes", func(r *sql.Rows) error {
			var m, ap string
			err := r.Scan(&m, &ap)
			s.presentes[m] = ap
			return err
		}},
		{"SELECT puerto, estado, mbps, poe FROM puertos_estado", func(r *sql.Rows) error {
			var p string
			var e estadoPuerto
			err := r.Scan(&p, &e.estado, &e.mbps, &e.poe)
			s.puertos[p] = e
			return err
		}},
		{"SELECT mac, donde, ip, primera, ultima FROM vistos", func(r *sql.Rows) error { return cargarVista(r, s.vistos) }},
		{"SELECT mac, puerto, '', primera, ultima FROM mac_puerto", func(r *sql.Rows) error { return cargarVista(r, s.macPuerto) }},
	}
	for _, c := range cargas {
		if err := cada(ctx, b.Lee(), c.f, c.q); err != nil {
			return nil, fmt.Errorf("series: %w", err)
		}
	}
	return s, nil
}

func cargarVista(r *sql.Rows, m map[string]*macVista) error {
	var mac string
	var v macVista
	err := r.Scan(&mac, &v.lugar, &v.ip, &v.primera, &v.ultima)
	if v.persistida = v.ultima; !lectura.IPDeAparato(v.ip) { // lo que se guardó antes de filtrarlo
		v.ip = ""
	}
	m[mac] = &v
	return err
}

func cada(ctx context.Context, c base.Consultor, f func(*sql.Rows) error, q string, a ...any) error {
	filas, err := c.QueryContext(ctx, q, a...)
	if err != nil {
		return err
	}
	defer filas.Close()
	for filas.Next() {
		if err := f(filas); err != nil {
			return err
		}
	}
	return filas.Err()
}

func (s *Series) encolar(q string, a ...any) {
	if len(s.pendientes) >= maxPendiente {
		s.pendientes = s.pendientes[1:]
		s.Descartadas++
	}
	s.pendientes = append(s.pendientes, func(ctx context.Context, tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, q, a...)
		return err
	})
}

// Metricas anota una lectura. Una clave que nadie usa es un error de programación: se rechaza.
func (s *Series) Metricas(ts int64, valores map[string]float64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var mal error
	for k, v := range valores {
		c, hay := claseDe(k)
		if !hay { // una que sobra no se lleva a las demás
			mal = errors.Join(mal, fmt.Errorf("métrica sin uso declarado: %s", k))
			continue
		}
		a := s.metricas[k]
		if a != nil && ts <= a.hasta && a.hasta-ts <= c.huecoS { // lectura repetida o que llegó un poco tarde
			continue
		}
		if a != nil && ts < a.hasta { // the clock came back from being ahead: a new segment, or nothing would be saved until it
			s.cerrarMetrica(a) // caught up (audit 0.3 D3)
			a = nil
		}
		if a != nil && ts-a.hasta <= c.huecoS && c.igual(a.valor, v) {
			a.hasta = ts
			continue
		}
		if a != nil {
			s.cerrarMetrica(a)
		}
		s.metricas[k] = &tramoMetrica{clave: k, desde: ts, hasta: ts, persistida: -1, valor: v}
	}
	return mal
}

func (s *Series) cerrarMetrica(a *tramoMetrica) {
	if a.persistida != a.hasta {
		s.encolar(guardaMetrica, a.clave, a.desde, a.hasta, a.valor)
	}
}

const (
	guardaMetrica = "INSERT INTO metricas VALUES (?,?,?,?) ON CONFLICT (clave, desde) DO UPDATE SET hasta = excluded.hasta"
	guardaWiFi    = "INSERT INTO muestras VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT (mac, desde) DO UPDATE SET hasta = excluded.hasta"
	guardaCable   = "INSERT INTO muestras_cable VALUES (?,?,?,?) ON CONFLICT (mac, desde) DO UPDATE SET hasta = excluded.hasta"
	guardaVisto   = "INSERT INTO vistos VALUES (?,?,?,?,?) ON CONFLICT (mac) DO UPDATE SET ultima = excluded.ultima, ip = excluded.ip, donde = excluded.donde"
	guardaMacPto  = "INSERT INTO mac_puerto VALUES (?,?,?,?) ON CONFLICT (mac) DO UPDATE SET puerto = excluded.puerto, ultima = excluded.ultima"
)

func (s *Series) evento(ev *[]Evento, ts int64, tipo, objeto string, de, a *string) {
	e := Evento{ts, tipo, objeto, de, a}
	*ev = append(*ev, e)
	s.encolar("INSERT INTO eventos VALUES (?,?,?,?,?)", ts, tipo, objeto, de, a)
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// sigue: lo mismo, con la tolerancia de siempre. Lo no medido nunca se une con lo medido: se inventaría o se perdería una medición.
func (t *TramoWiFi) sigue(c lectura.Cliente) bool {
	medido := t.ConSenal() == c.ConSenal() && (t.SNR == 0) == (c.SNR == 0) && (t.Mbps == 0) == (c.Mbps == 0)
	return medido && t.AP == c.AP && t.SSID == c.SSID && t.Banda == c.Banda && t.Canal == c.Canal && t.IP == c.IP && abs(t.RSSI-c.RSSI) <= 3 && abs(t.SNR-c.SNR) <= 5
}

// HuecoTplink: el TP-Link se lee cada 15 min (es su ritmo: gracia y mínimo de desconexión de sus clientes); entre dos lecturas (y un margen) su cliente sigue en el mismo tramo.
const HuecoTplink = 17 * 60

func huecoDe(ap string) int64 {
	if ap == lectura.APTplink {
		return HuecoTplink
	}
	return huecoNormal
}

// WiFi anota una lectura EXITOSA del EWC (junto con los clientes vigentes del TP-Link) y devuelve los eventos que salen de compararla con la anterior.
func (s *Series) WiFi(ts int64, clientes []lectura.Cliente) []Evento {
	return s.WiFiDe(ts, clientes, nil)
}

// EnLaRed: dónde está lo que solo vio el descubridor (0.1).
const EnLaRed = "en la red"

// Descubiertos (0.1): lo que vio el descubridor. Lo nuevo entra «en la red»; lo que ya se veía por Wi-Fi o por el switch conserva dónde
// y solo se estira su última vez (y su IP, si no la tenía).
func (s *Series) Descubiertos(ts int64, l []lectura.Observado) []Evento {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ev []Evento
	for _, o := range l {
		if !lectura.MACValida(o.MAC) {
			continue
		}
		v := s.vistos[o.MAC]
		if v == nil {
			v = s.macPuerto[o.MAC]
		}
		if v == nil {
			if len(s.vistos) >= maxMACs && !s.desalojar(s.vistos, "vistos", ts) { // audit 0.3: it used to stop recording, silently
				continue
			}
			lugar := EnLaRed
			s.evento(&ev, ts, "mac_nueva", o.MAC, nil, &lugar)
			v = &macVista{lugar: EnLaRed, primera: ts, persistida: -1}
			s.vistos[o.MAC] = v
		}
		if v.ip == "" && o.IP != "" {
			v.ip, v.persistida = o.IP, cambiada(v.persistida)
		}
		v.ultima = max(v.ultima, ts)
	}
	return ev
}

// WiFiDe es WiFi de una fuente (el controlador o el TP-Link): solo da por idos (y cierra) a los que son suyos (suyo(mac, ap)
// con el AP donde estaban); a los de la otra no los toca: ni se van, ni se estiran. Una fuente sin leer deja lo suyo en hueco.
// suyo nulo: todos.
func (s *Series) WiFiDe(ts int64, clientes []lectura.Cliente, suyo func(mac, ap string) bool) []Evento {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ev []Evento
	ahora := map[string]string{}
	for _, c := range clientes {
		ahora[c.MAC] = c.AP
		v := s.vistos[c.MAC]
		if v == nil {
			s.evento(&ev, ts, "nuevo", c.MAC, nil, &c.AP)
			v = &macVista{primera: ts, persistida: -1}
			s.vistos[c.MAC] = v
		}
		antes, estaba := s.presentes[c.MAC]
		if !estaba {
			s.evento(&ev, ts, "conecta", c.MAC, nil, &c.AP)
			s.encolar("INSERT OR REPLACE INTO presentes VALUES (?,?)", c.MAC, c.AP)
		} else if antes != c.AP {
			s.evento(&ev, ts, "roaming", c.MAC, &antes, &c.AP)
			s.encolar("INSERT OR REPLACE INTO presentes VALUES (?,?)", c.MAC, c.AP)
		}
		lugar, ip := "AP "+c.AP, c.IP
		if c.AP == lectura.APTplink { // No es un AP del controlador
			lugar = lectura.ViaTplink
		}
		if ip == "" {
			ip = v.ip
		}
		if v.lugar != lugar || v.ip != ip {
			v.lugar, v.ip, v.persistida = lugar, ip, cambiada(v.persistida)
		}
		v.ultima = max(v.ultima, ts)
		t := s.wifi[c.MAC]
		switch {
		case t != nil && ts <= t.Hasta:
		case t != nil && ts-t.Hasta <= huecoDe(c.AP) && t.sigue(c):
			t.Hasta = ts
		default:
			if t != nil {
				s.cerrarWiFi(t)
			}
			s.wifi[c.MAC] = &TramoWiFi{Desde: ts, Hasta: ts, Cliente: c, persistida: -1}
		}
	}
	quedan := map[string]string{}
	for mac, ap := range s.presentes {
		if _, sigue := ahora[mac]; !sigue {
			if suyo != nil && !suyo(mac, ap) {
				quedan[mac] = ap
				continue
			}
			s.evento(&ev, ts, "desconecta", mac, &ap, nil)
			s.encolar("DELETE FROM presentes WHERE mac = ?", mac)
		}
	}
	for mac, t := range s.wifi {
		if _, sigue := ahora[mac]; !sigue {
			if _, queda := quedan[mac]; queda {
				continue // el tramo no se cierra ni se alarga: lo de en medio es hueco
			}
			s.cerrarWiFi(t)
			delete(s.wifi, mac)
		}
	}
	maps.Copy(ahora, quedan)
	s.presentes = ahora
	return ev
}

func (s *Series) cerrarWiFi(t *TramoWiFi) {
	if t.persistida != t.Hasta {
		s.encolar(guardaWiFi, t.MAC, t.Desde, t.Hasta, t.AP, t.SSID, t.Banda, t.Canal, t.RSSI, t.SNR, t.Mbps, t.IP)
	}
}

func igualTexto(a, b *string) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// Switch anota una lectura EXITOSA del switch. presencia(mac) dice qué MACs se siguen por el puerto del TP-Link.
func (s *Series) Switch(ts int64, puertos []lectura.Puerto, puertoTplink string, presencia func(string) bool) []Evento {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ev []Evento
	for _, p := range puertos {
		var poe *string
		if p.PoE != nil {
			poe = &p.PoE.Estado
		}
		a, habia := s.puertos[p.Puerto]
		n := estadoPuerto{p.Estado, p.Mbps, poe}
		if habia { // la primera lectura solo fija el punto de partida
			if a.estado != p.Estado {
				s.evento(&ev, ts, "puerto", p.Puerto, &a.estado, &n.estado)
			} else if p.Estado == "arriba" && a.mbps != p.Mbps {
				de, aa := fmt.Sprint(a.mbps), fmt.Sprint(p.Mbps)
				s.evento(&ev, ts, "velocidad", p.Puerto, &de, &aa)
			}
			if poe != nil && !igualTexto(a.poe, poe) {
				s.evento(&ev, ts, "poe", p.Puerto, a.poe, poe)
			}
		}
		if !habia || a.estado != n.estado || a.mbps != n.mbps || !igualTexto(a.poe, poe) {
			s.puertos[p.Puerto] = n
			s.encolar("INSERT OR REPLACE INTO puertos_estado VALUES (?,?,?,?)", p.Puerto, n.estado, n.mbps, n.poe)
		}
		if p.Vecino == nil { // puerto de orilla: aquí una MAC = un equipo por cable (o detrás del TP-Link)
			for _, m := range p.MACs {
				s.macEnPuerto(&ev, ts, m, p.Puerto)
			}
		}
		if p.Puerto == puertoTplink {
			s.enTplink(ts, p, presencia)
		}
		s.trafico(ts, p)
	}
	return ev
}

func (s *Series) macEnPuerto(ev *[]Evento, ts int64, m lectura.MACPuerto, puerto string) {
	v := s.macPuerto[m.MAC]
	if v == nil && len(s.macPuerto) >= maxMACs && !s.desalojarMAC(ts) {
		return // todas son del inventario
	}
	if s.nuevasEn != ts {
		s.nuevasEn, s.nuevas = ts, 0
	}
	switch {
	case v == nil:
		if s.nuevas++; s.nuevas <= maxNuevasPorLectura {
			s.evento(ev, ts, "mac_nueva", m.MAC, nil, &puerto)
		}
		v = &macVista{lugar: puerto, primera: ts, persistida: -1}
		s.macPuerto[m.MAC] = v
	case v.lugar != puerto:
		de := v.lugar
		s.evento(ev, ts, "mac_movida", m.MAC, &de, &puerto)
		v.lugar, v.persistida = puerto, cambiada(v.persistida)
	}
	if m.IP != "" {
		v.ip = m.IP
	}
	v.ultima = max(v.ultima, ts)
}

// desalojarMAC: al tope, sale la vista hace más tiempo que no es de un equipo del inventario; así una inundación no deja ciego al
// detector de equipos nuevos. Queda dicho cuándo se topó, para Salud.
func (s *Series) desalojarMAC(ts int64) bool { return s.desalojar(s.macPuerto, "mac_puerto", ts) }

// desalojar from m (saved in tabla) the one seen longest ago that isn't an inventory device; the limit is noted for Salud.
func (s *Series) desalojar(m map[string]*macVista, tabla string, ts int64) bool {
	s.topeMACs = ts
	vieja, cuando := "", int64(0)
	for mac, v := range m {
		if (vieja == "" || v.ultima < cuando) && (s.conocida == nil || !s.conocida(mac)) {
			vieja, cuando = mac, v.ultima
		}
	}
	if vieja == "" {
		return false
	}
	delete(m, vieja)
	s.encolar("DELETE FROM "+tabla+" WHERE mac = ?", vieja)
	return true
}

// Inventariadas: qué MACs son de equipos del inventario (nunca se desalojan al llegar al tope).
func (s *Series) Inventariadas(f func(mac string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.conocida = f
}

// MaxMACs que se siguen.
const MaxMACs = maxMACs

// TopeMACs: la última vez que se llegó al tope de MACs seguidas; 0 si nunca.
func (s *Series) TopeMACs() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.topeMACs
}

func (s *Series) enTplink(ts int64, p lectura.Puerto, presencia func(string) bool) {
	ahora := map[string]bool{}
	for _, m := range p.MACs {
		if !presencia(m.MAC) {
			continue
		}
		ahora[m.MAC] = true
		t := s.cable[m.MAC]
		switch {
		case t != nil && ts <= t.hasta:
		case t != nil && ts-t.hasta <= huecoNormal && t.puerto == p.Puerto:
			t.hasta = ts
		default:
			s.cerrarCable(t)
			s.cable[m.MAC] = &tramoCable{m.MAC, p.Puerto, ts, ts, -1}
		}
	}
	for mac, t := range s.cable {
		if !ahora[mac] {
			s.cerrarCable(t)
			delete(s.cable, mac)
		}
	}
}

func (s *Series) cerrarCable(t *tramoCable) {
	if t != nil && t.persistida != t.hasta {
		s.encolar(guardaCable, t.mac, t.desde, t.hasta, t.puerto)
	}
}

// trafico junta lecturas (en vivo llegan cada 10 s) hasta un minuto por fila.
func (s *Series) trafico(ts int64, p lectura.Puerto) {
	if p.Estado != "arriba" || p.EntradaBps == nil || p.SalidaBps == nil || p.Segundos <= 0 {
		return
	}
	a := s.porPuerto[p.Puerto]
	if a == nil {
		a = &acumPuerto{}
		s.porPuerto[p.Puerto] = a
	}
	a.segundos += p.Segundos
	a.entrada += float64(*p.EntradaBps) * p.Segundos
	a.salida += float64(*p.SalidaBps) * p.Segundos
	if p.Errores != nil {
		a.errores += *p.Errores
	}
	if p.Descartes != nil {
		a.descarte += *p.Descartes
	}
	if a.segundos >= CadaLectura-5 {
		s.encolar("INSERT OR IGNORE INTO puertos_muestras VALUES (?,?,?,?,?,?,?)", p.Puerto, ts, int64(a.segundos),
			int64(a.entrada/a.segundos), int64(a.salida/a.segundos), a.errores, a.descarte)
		delete(s.porPuerto, p.Puerto)
	}
}

// cambiada: falta escribirla (negativa), y distinta de como estaba por si se está escribiendo lo de antes.
func cambiada(persistida int64) int64 { return min(persistida, 0) - 1 }

// Vaciar escribe lo pendiente en una transacción. Con todo=true, también alarga los tramos abiertos (apagado, resumen por hora).
func (s *Series) Vaciar(ctx context.Context, todo bool) error {
	s.escribe.Lock()
	defer s.escribe.Unlock()
	s.mu.Lock()
	n, tiradas := len(s.pendientes), s.Descartadas
	ops := s.pendientes[:n:n]
	var hechas []func()
	agrega := func(persistida *int64, hasta int64, q string, a ...any) {
		if *persistida == hasta || (!todo && *persistida >= 0 && hasta-*persistida < alargarCada) {
			return
		}
		ops = append(ops, func(ctx context.Context, tx base.Consultor) error { _, err := tx.ExecContext(ctx, q, a...); return err })
		antes := *persistida
		hechas = append(hechas, func() {
			if *persistida == antes { // si cambió mientras se escribía, sigue pendiente
				*persistida = hasta
			}
		})
	}
	for _, t := range s.metricas {
		agrega(&t.persistida, t.hasta, guardaMetrica, t.clave, t.desde, t.hasta, t.valor)
	}
	for _, t := range s.wifi {
		agrega(&t.persistida, t.Hasta, guardaWiFi, t.MAC, t.Desde, t.Hasta, t.AP, t.SSID, t.Banda, t.Canal, t.RSSI, t.SNR, t.Mbps, t.IP)
	}
	for _, t := range s.cable {
		agrega(&t.persistida, t.hasta, guardaCable, t.mac, t.desde, t.hasta, t.puerto)
	}
	for mac, v := range s.vistos {
		agrega(&v.persistida, v.ultima, guardaVisto, mac, v.primera, v.ultima, v.ip, v.lugar)
	}
	for mac, v := range s.macPuerto {
		agrega(&v.persistida, v.ultima, guardaMacPto, mac, v.lugar, v.primera, v.ultima)
	}
	s.mu.Unlock()
	if len(ops) == 0 {
		return nil
	}
	if err := s.b.Tx(ctx, func(tx base.Consultor) error {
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
			if err := s.b.Tx(ctx, func(tx base.Consultor) error { return op(ctx, tx) }); err != nil {
				if ctx.Err() != nil {
					return fmt.Errorf("series: %w", err)
				}
				s.Imposibles++
				s.log.Error("series: a write that can't be done was dropped", "error", err)
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pendientes = slices.Clone(s.pendientes[max(0, n-int(s.Descartadas-tiradas)):]) // lo que entró mientras tanto
	for _, f := range hechas {
		f()
	}
	return nil
}

// Mantener resume las horas terminadas y, si la hora es de fiar, poda lo viejo.
func (s *Series) Mantener(ctx context.Context, horaBuena bool) error {
	if err := s.Vaciar(ctx, true); err != nil {
		return err
	}
	ts := s.ahora().Unix()
	if err := s.resumirHoras(ctx, ts); err != nil {
		return err
	}
	if !horaBuena {
		return nil
	}
	return s.podar(ctx, ts)
}

const resumeHora = `INSERT OR REPLACE INTO metricas_hora
SELECT clave, ?1, MIN(valor), SUM(valor * peso) / SUM(peso), MAX(valor), SUM(peso) FROM (
  SELECT clave, valor, MIN(hasta + ?3, ?2, COALESCE(sig, ?2)) - MAX(desde, ?1) AS peso FROM (
    SELECT clave, valor, desde, hasta, LEAD(desde) OVER (PARTITION BY clave ORDER BY desde) AS sig
    FROM metricas WHERE hasta >= ?1 - ?3 AND desde < ?2))
WHERE peso > 0 GROUP BY clave`

func (s *Series) resumirHoras(ctx context.Context, ts int64) error {
	fin := ts / 3600 * 3600
	var ultima, primera sql.NullInt64
	// Only hours before now: one summarized while the clock was ahead must not stop the hours after it (audit 0.3 D3).
	if err := s.b.Lee().QueryRowContext(ctx, "SELECT MAX(ts) FROM metricas_hora WHERE ts < ?", fin).Scan(&ultima); err != nil {
		return err
	}
	if err := s.b.Lee().QueryRowContext(ctx, "SELECT MIN(desde) FROM metricas").Scan(&primera); err != nil {
		return err
	}
	if !primera.Valid {
		return nil
	}
	ini := primera.Int64 / 3600 * 3600
	if ultima.Valid {
		ini = max(ini, ultima.Int64) // la última se recalcula: pudo quedar a medias
	}
	for h := ini; h < fin; h += 3600 {
		if err := s.b.Tx(ctx, func(tx base.Consultor) error {
			_, err := tx.ExecContext(ctx, resumeHora, h, h+3600, CadaLectura)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

func (s *Series) podar(ctx context.Context, ts int64) error {
	crudo, largo := ts-DiasCrudo*Dia, ts-DiasLargo*Dia
	s.mu.Lock()
	for _, m := range []map[string]*macVista{s.vistos, s.macPuerto} {
		for mac, v := range m {
			if v.ultima < largo {
				delete(m, mac)
			}
		}
	}
	s.mu.Unlock()
	for _, p := range []struct {
		q     string
		corte int64
	}{
		{"DELETE FROM muestras WHERE hasta < ?", crudo}, {"DELETE FROM muestras_cable WHERE hasta < ?", crudo}, {"DELETE FROM metricas WHERE hasta < ?", crudo},
		{"DELETE FROM puertos_muestras WHERE ts < ?", crudo}, {"DELETE FROM metricas_hora WHERE ts < ?", largo}, {"DELETE FROM eventos WHERE ts < ?", largo},
		{"DELETE FROM caidas_internet WHERE inicio < ?", largo}, {"DELETE FROM vistos WHERE ultima < ?", largo}, {"DELETE FROM mac_puerto WHERE ultima < ?", largo},
	} {
		if err := s.b.Tx(ctx, func(tx base.Consultor) error { _, err := tx.ExecContext(ctx, p.q, p.corte); return err }); err != nil {
			return err
		}
	}
	return nil
}
