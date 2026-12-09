// Package vivo recibe lo que lee el recolector: guarda la última foto, alimenta el historial, calcula el estado de cada equipo y avisa.
package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
)

const (
	lead       = 2 * time.Minute // un lote del futuro es un reloj mal puesto
	lag        = 2 * time.Hour   // lo más viejo que se acepta tras un corte del núcleo
	late       = 3               // lecturas perdidas para pasar de ok a aviso, y el doble a caído
	maxLoss    = 5               // %
	maxLatency = 150             // ms
	cpuMax     = 80              // % del switch
	tempMax    = 70              // °C del switch
	gapOutage  = 300             // s sin lecturas: la caída acaba en la última que la vio
	minOutage  = 60              // s sin internet para contar como caída
	pcQuiet    = 10 * time.Minute
)

// Foto es lo último que se sabe de todo. No se modifica: cada lote hace una nueva.
type Snapshot struct {
	Switch        *reading.SwitchData
	ReadSwitch    time.Time
	Others        map[string]OtherSwitch // los demás switches por clave; el principal es Switch
	WiFi          *reading.WiFiData
	ReadWiFi      time.Time
	Neighbors     []reading.Neighbor
	ReadNeighbors time.Time
	Internet      *reading.InternetData
	Speed         *reading.SpeedData
	SpeedIn       time.Time
	Usage         *reading.UsageData
	PCs           map[string]reading.PCData
	ListenPCs     map[string]time.Time         // desde cuándo se escucha a cada una sin interrupción
	Agents        map[string]reading.AgentData // por equipo, de los que tienen credencial; Leido cero: no ha dicho nada
	AgentsSince   time.Time                    // desde cuándo se escucha a los agentes sin interrupción
	Printer       *reading.PrinterData
	OKPrinter     bool
	Bambu         *reading.BambuData
	Syslog        *reading.SyslogData // lo que cuenta el receptor (cuándo topó un CONFIG_I)
	Tplink        *reading.TplinkData // los clientes del TP-Link
	TplinkRead    time.Time
	TplinkPort    string    // el puerto del switch donde cuelga, deducido; vacío: no se sabe
	TplinkMAC     string    // la MAC del propio TP-Link con que se dedujo: él no está «vía TP-Link»
	TplinkSince   time.Time // desde cuándo vale lo deducido: lo guardado antes no se reetiqueta
	Host          *reading.HostData
	Names         map[string]string // 0.1: MAC → el nombre que el aparato dijo de sí (mDNS), de la última vuelta del descubridor
	SeenNetwork   netip.Prefix      // 0.2: la subred que reporta el descubridor (la última que sirve); sin red importada, la de la casa
	SeenGateway   netip.Addr        // 0.2: su puerta de enlace; sin equipos que vigilar, la mide sondas
	GatewayProbe  *reading.Probe    // 0.2: lo último que midió sondas de ella; nil si no la mide
	Cameras       map[string]reading.CameraData
	Probes        map[string]reading.Probe
}

// PC de un equipo, por cualquiera de sus MAC.
func (f Snapshot) PC(e *inventory.Device) (reading.PCData, bool) {
	for _, m := range e.MACs() {
		if d, there := f.PCs[m]; there {
			return d, true
		}
	}
	return reading.PCData{}, false
}

// Agente de un equipo: lo último que dijo.
func (f Snapshot) Agent(e *inventory.Device) (reading.AgentData, bool) {
	d, there := f.Agents[e.ID]
	return d, there && !d.Read.IsZero()
}

func (f Snapshot) listen(e *inventory.Device) (time.Time, bool) {
	for _, m := range e.MACs() {
		if t, there := f.ListenPCs[m]; there {
			return t, true
		}
	}
	return time.Time{}, false
}

// Clientes Wi-Fi ahora.
func (f Snapshot) Clients() []reading.Client {
	if f.WiFi == nil {
		return nil
	}
	return f.WiFi.Clients
}

// APs ahora.
func (f Snapshot) APs() []reading.AP {
	if f.WiFi == nil {
		return nil
	}
	return f.WiFi.APs
}

// OtroSwitch: lo último leído de un switch que no es el principal.
type OtherSwitch struct {
	Data *reading.SwitchData
	Read time.Time
}

// DeSwitch: lo último leído de un switch por su clave; nulo si nunca se ha leído.
func (f Snapshot) FromSwitch(keyName string) (*reading.SwitchData, time.Time) {
	if keyName == reading.Main {
		return f.Switch, f.ReadSwitch
	}
	or := f.Others[keyName]
	return or.Data, or.Read
}

// Puertos del switch ahora.
func (f Snapshot) Ports() []reading.Port {
	if f.Switch == nil {
		return nil
	}
	return f.Switch.Ports
}

// Fuente es el estado de un módulo del recolector.
type Source struct {
	ID       string
	State    string // ok | aviso | caido
	LastGood *time.Time
	Error    *string
	EveryS   int
	Note     string // 0.2: clave del texto de algo que conviene saber de una fuente sana (fuente.sondas.*, fuente.syslog.*)
	DataNote []any  // its data, as key/value pairs

	failures int  // lecturas fallidas seguidas
	partial  bool // la última trajo datos y error
}

// Avisos que salen al flujo en vivo.
type Notices struct {
	State   func(device, state string, since time.Time)
	Traffic func(when time.Time, ports []reading.Port)
	// TraficoDe es el de otro switch; nula: nadie lo quiere.
	TrafficOf func(keyName string, when time.Time, ports []reading.Port)
	Network   func(series.Event)
	Change    func(what string) // resumen, internet, bambu: la portada se recalcula
	Source    func(Source)
	Version   func([]reading.Version) // nula: nadie las quiere
}

// Vivo es el estado en memoria del núcleo.
type LiveHub struct {
	s       *series.Series
	inv     func() *inventory.Snapshot
	now     func() time.Time
	log     *slog.Logger
	notices Notices

	mu       sync.RWMutex
	snapshot Snapshot
	sources  map[string]Source
	states   map[string]series.State
	outage   *series.Outage // de internet, en curso: Fin es la última lectura que la vio
	live     bool

	Agents func() []reading.OrderAgent // los que tienen credencial; se pone antes de recibir lotes
}

// Nuevo, con los estados guardados.
func New(ctx context.Context, s *series.Series, inv func() *inventory.Snapshot, now func() time.Time, log *slog.Logger, a Notices) (*LiveHub, error) {
	e, err := s.States(ctx)
	if err != nil {
		return nil, err
	}
	v := &LiveHub{s: s, inv: inv, now: now, log: log, notices: a, sources: map[string]Source{}, states: e,
		snapshot: Snapshot{PCs: map[string]reading.PCData{}, ListenPCs: map[string]time.Time{}, Cameras: map[string]reading.CameraData{}, Probes: map[string]reading.Probe{}}}
	if v.snapshot.Speed, v.snapshot.SpeedIn, err = lastSpeed(ctx, s, now()); err != nil {
		return nil, err
	}
	l, err := s.Outages(ctx, now().Unix()-series.LengthDays*series.Day)
	if len(l) > 0 { // si seguía al apagarse el núcleo, la siguiente lectura la continúa
		v.outage = &l[0]
	}
	return v, err
}

// ultimaVelocidad guardada (también la importada): se mide cada tantas horas y un reinicio no la olvida.
func lastSpeed(ctx context.Context, s *series.Series, now time.Time) (*reading.SpeedData, time.Time, error) {
	var t [2]series.Segment
	for i, k := range []string{"net.bajada", "net.subida"} {
		l, err := s.Metric(ctx, k, now.Unix()-series.RawDays*series.Day, now.Unix()+1)
		if err != nil || len(l) == 0 {
			return nil, time.Time{}, err
		}
		t[i] = l[len(l)-1]
	}
	return &reading.SpeedData{DownloadMbps: t[0].V, UploadMbps: t[1].V}, time.Unix(t[0].Until, 0).UTC(), nil
}

// Foto de ahora.
func (v *LiveHub) Snapshot() Snapshot { v.mu.RLock(); defer v.mu.RUnlock(); return v.snapshot }

const (
	tplinkMeasured = 17 * time.Minute // la vuelta del TP-Link (15 min) y un margen: más vieja, ya no dice quién está
	currentWifi    = 3 * time.Minute  // la del controlador (cada minuto): más vieja, ya no dice quién está
)

// deTplink: los clientes Wi-Fi del TP-Link (sin los de cable) como clientes de la historia, sin los que ve el controlador en
// su lectura vigente: a quien ven los dos lo lleva el controlador.
func fromTplink(x reading.TplinkData, f Snapshot, now time.Time) []reading.Client {
	r := []reading.Client{}
	for _, c := range x.Clients {
		if and, is := c.Client(now); is && !inEWC(f, c.MAC, now) {
			r = append(r, and)
		}
	}
	return r
}

func inEWC(f Snapshot, mac string, now time.Time) bool {
	return f.WiFi != nil && now.Sub(f.ReadWiFi) <= currentWifi && slices.ContainsFunc(f.WiFi.Clients, func(c reading.Client) bool { return c.MAC == mac })
}

func inTplink(f Snapshot, mac string, now time.Time) bool {
	return f.Tplink != nil && now.Sub(f.TplinkRead) <= tplinkMeasured && slices.ContainsFunc(f.Tplink.Clients, func(c reading.TplinkClient) bool { return c.MAC == mac && !c.Wired })
}

// PuertoTplink: el puerto del switch principal donde cuelga el TP-Link; vacío si no se sabe.
func (v *LiveHub) TplinkPort() string { return v.Snapshot().TplinkPort }

// tplinkEn: vuelve a deducir el puerto del TP-Link con lo que hay en f; si cambió, vale desde cuando.
func tplinkIn(f *Snapshot, inv *inventory.Snapshot, when time.Time) {
	p, m := inferTplink(f.Switch, f.Tplink, inv)
	if p != f.TplinkPort || m != f.TplinkMAC {
		f.TplinkPort, f.TplinkMAC, f.TplinkSince = p, m, when
	}
}

// deducirTplink: el puerto de orilla (sin vecino CDP) donde el switch ve la MAC de un equipo vigente del inventario con la IP del
// TP-Link (su IP fija, o la que le da la ARP), y esa MAC; si no se deduce, el configurado. Sin lectura del TP-Link, nada.
func inferTplink(sw *reading.SwitchData, tp *reading.TplinkData, inv *inventory.Snapshot) (port, mac string) {
	if tp == nil || tp.IP == "" {
		return "", ""
	}
	var macs []string
	if inv != nil {
		for _, e := range inv.Devices {
			if e.Stage == inventory.Retired {
				continue
			}
			for _, i := range e.Interfaces {
				if i.MAC != nil && (i.ExpectedIP != nil && *i.ExpectedIP == tp.IP || sw != nil && sw.ARP[*i.MAC] == tp.IP) {
					macs = append(macs, *i.MAC)
				}
			}
		}
	}
	if sw != nil {
		for _, p := range sw.Ports {
			if p.Neighbor != nil {
				continue
			}
			for _, x := range p.MACs {
				if slices.Contains(macs, x.MAC) {
					return p.Port, x.MAC
				}
			}
		}
	}
	if tp.Port != "" && len(macs) > 0 { // el configurado: su MAC, si el inventario la sabe, para que él no salga «vía TP-Link»
		return tp.Port, macs[0]
	}
	return tp.Port, ""
}

// EnVivo: alguien mira.
func (v *LiveHub) Live(yes bool) { v.mu.Lock(); v.live = yes; v.mu.Unlock() }

// Estado de un equipo; desconocido si no hay con qué saberlo.
func (v *LiveHub) State(device string) (string, *time.Time) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	e, there := v.states[device]
	if !there {
		return "desconocido", nil
	}
	t := time.Unix(e.Since, 0).UTC()
	return e.State, &t
}

// Fuentes por nombre. Una que dejó de mandar se nota sola.
func (v *LiveHub) Sources() []Source {
	v.mu.RLock()
	defer v.mu.RUnlock()
	r := []Source{}
	for _, k := range slices.Sorted(maps.Keys(v.sources)) {
		r = append(r, v.age(v.sources[k]))
	}
	return r
}

// continuas: dicen una vez que se cayeron (o que las rechazaron) y no lo repiten en cada intervalo.
var continuous = []string{reading.Bambu, reading.PC, reading.Syslog, reading.Agents}

func every(s int) time.Duration { return time.Duration(max(s, 30)) * time.Second }

func (v *LiveHub) age(f Source) Source {
	if f.ID == reading.Tplink && f.Error != nil { // Otra sesión abierta, o la nuestra sin caducar, es un aviso; el bloqueo de 2 h y la contraseña mala, caído
		switch *f.Error {
		case reading.TplinkBusy, reading.TplinkOwnSession:
			f.State = "aviso"
			return f
		case reading.TplinkBlocked, reading.TplinkPassword, reading.TplinkRejection:
			f.State = "caido"
			return f
		}
	}
	if f.LastGood == nil {
		f.State = "caido"
		return f
	}
	c := every(f.EveryS)
	switch d := v.now().Sub(*f.LastGood); {
	case d > 2*late*c+time.Minute:
		f.State = "caido"
	case d > late*c, f.Error != nil && (f.partial || f.failures > 1 || c > 10*time.Minute || slices.Contains(continuous, f.ID)): // una sola falla se espera a la siguiente, si es pronto
		f.State = "aviso"
	default:
		f.State, f.Error = "ok", nil // el de una falla suelta no es noticia; quedó en el log
	}
	return f
}

func read[T any](l reading.Batch) (T, error) {
	var x T
	d := json.NewDecoder(bytes.NewReader(l.Data))
	d.DisallowUnknownFields()
	if err := d.Decode(&x); err != nil {
		return x, fault.Invalid("datos", "Datos ilegibles de %s", l.Source)
	}
	return x, nil
}

// Recibir un lote. Lo inválido se rechaza con 400 y el recolector no lo repite.
func (v *LiveHub) Receive(ctx context.Context, l reading.Batch) (reading.Orders, error) {
	if _, sw := reading.SwitchKey(l.Source); !sw && !slices.Contains([]string{reading.WiFi, reading.Neighbors, reading.Probes, reading.Internet, reading.Speed, reading.Usage, reading.PC,
		reading.Printer, reading.Host, reading.ObservedSet, reading.Cameras, reading.Syslog, reading.Bambu, reading.Agents, reading.Tplink}, l.Source) {
		return reading.Orders{}, fault.Invalid("fuente", "Fuente desconocida")
	}
	if d := v.now().Sub(l.When); d < -lead || d > lag {
		return reading.Orders{}, fault.Invalid("hora", "Lote fuera de tiempo")
	}
	v.followListen(l)
	if l.WithData() {
		if err := v.apply(l); err != nil {
			return reading.Orders{}, err
		}
	}
	v.recordSource(l)
	v.Watch()
	return v.orders(), ctx.Err()
}

// puertoDeSalida «192.0.2.9:41234->» de los errores de red: cambia en cada intento y no dice nada.
var outPort = regexp.MustCompile(`\S+:\d+->`)

func (v *LiveHub) recordSource(l reading.Batch) {
	v.mu.Lock()
	before := v.age(v.sources[l.Source])
	f := v.sources[l.Source]
	f.ID, f.EveryS, f.Error = l.Source, l.EveryS, nil
	if l.Error != "" {
		e := []rune(outPort.ReplaceAllString(l.Error, ""))
		t := string(e[:min(len(e), 200)])
		f.Error = &t
	}
	f.failures++
	if f.partial = l.WithData(); f.partial {
		t := l.When.UTC()
		f.LastGood, f.failures = &t, 0
	}
	v.sources[l.Source] = f
	after := v.age(f)
	v.mu.Unlock()
	if before.ID == "" || before.State != after.State || text(before.Error) != text(after.Error) {
		v.notices.Source(after)
	}
}

func text(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func one(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func (v *LiveHub) set(f func(*Snapshot)) { v.mu.Lock(); f(&v.snapshot); v.mu.Unlock() }

func (v *LiveHub) versions(l []reading.Version) {
	if v.notices.Version != nil && len(l) > 0 {
		v.notices.Version(l)
	}
}

func (v *LiveHub) apply(l reading.Batch) error {
	ts := l.When.Unix()
	var m map[string]float64
	var err error
	if c, sw := reading.SwitchKey(l.Source); sw && c != reading.Main {
		m, err = v.applyOtherSwitch(c, l, ts)
	}
	switch l.Source {
	case reading.Switch:
		m, err = v.applySwitch(l, ts)
	case reading.WiFi:
		m, err = v.applyWiFi(l, ts)
	case reading.ObservedSet:
		var x reading.ObservedData
		if x, err = read[reading.ObservedData](l); err == nil {
			for _, e := range v.s.Discovered(ts, x.Devices) {
				v.notices.Network(e)
			}
			n := map[string]string{}
			for _, or := range x.Devices {
				if or.Name != "" && reading.ValidMAC(or.MAC) {
					n[or.MAC] = or.Name
				}
			}
			network, e := netip.ParsePrefix(x.Network)
			serves := e == nil && network.Addr().Is4() && network.Bits() >= 16 && network.Bits() <= 30
			gateway, e := netip.ParseAddr(x.Gateway)
			v.set(func(f *Snapshot) {
				f.Names = n
				if serves {
					f.SeenNetwork = network.Masked()
				}
				if e == nil && reading.DeviceIP(x.Gateway) {
					f.SeenGateway = gateway
				}
			})
		}
	case reading.Neighbors:
		var x []reading.Neighbor
		if x, err = read[[]reading.Neighbor](l); err == nil {
			for i := range x { // someone else's broadcast name (audit 0.3)
				x[i].SSID = cleanSsid(x[i].SSID)
			}
			v.set(func(f *Snapshot) { f.Neighbors, f.ReadNeighbors = x, l.When })
		}
	case reading.Probes:
		m, err = v.applyProbes(l)
	case reading.Internet:
		m, err = v.applyInternet(l, ts)
	case reading.Speed:
		var x reading.SpeedData
		if x, err = read[reading.SpeedData](l); err == nil {
			v.set(func(f *Snapshot) { f.Speed, f.SpeedIn = &x, l.When })
			m = map[string]float64{"net.bajada": x.DownloadMbps, "net.subida": x.UploadMbps}
			defer v.notices.Change("internet")
		}
	case reading.Usage:
		var x reading.UsageData
		if x, err = read[reading.UsageData](l); err == nil {
			v.set(func(f *Snapshot) { f.Usage = &x })
			m = map[string]float64{"net.consumo_bajada": x.DownloadBps, "net.consumo_subida": x.UploadBps}
			defer v.notices.Change("internet")
		}
	case reading.PC:
		var x reading.PCData
		if x, err = read[reading.PCData](l); err == nil {
			m = v.applyPC(x)
		}
	case reading.Agents:
		var x []reading.AgentData
		if x, err = read[[]reading.AgentData](l); err == nil {
			m = v.applyAgents(x)
		}
	case reading.Printer:
		var x reading.PrinterData
		if x, err = read[reading.PrinterData](l); err == nil {
			defer v.versions(x.Versions)
			x.Versions = nil
			v.set(func(f *Snapshot) { f.Printer = &x })
		}
	case reading.Bambu:
		var x reading.BambuData
		if x, err = read[reading.BambuData](l); err == nil {
			v.set(func(f *Snapshot) { f.Bambu = &x })
			defer v.notices.Change("bambu")
		}
	case reading.Tplink:
		var x reading.TplinkData
		if x, err = read[reading.TplinkData](l); err == nil {
			inv := v.inv()
			// A la historia, solo lo suyo (sin los que ahora ve el controlador: ahí gana él), y solo cierra lo suyo
			for _, e := range v.s.WiFiOf(l.When.Unix(), fromTplink(x, v.Snapshot(), l.When), func(_, ap string) bool { return ap == reading.APTplink }) {
				v.notices.Network(e)
			}
			m = map[string]float64{"tplink.medido": 1} // cuándo se midió el TP-Link: lo demás es hueco de sus clientes
			v.set(func(f *Snapshot) { f.Tplink, f.TplinkRead = &x, l.When; tplinkIn(f, inv, l.When) })
		}
	case reading.Syslog:
		var x reading.SyslogData
		if x, err = read[reading.SyslogData](l); err == nil {
			v.set(func(f *Snapshot) { f.Syslog = &x })
			if x.Foreign+x.Dropped > 0 { // what wasn't stored is said (audit 0.3)
				v.notice(l.Source, "fuente.syslog.descartados", "ajenos", x.Foreign, "descartados", x.Dropped)
			} else {
				v.notice(l.Source, "")
			}
		}
	case reading.Host:
		var x reading.HostData
		if x, err = read[reading.HostData](l); err == nil {
			defer v.versions(x.Versions)
			x.Versions = nil // van aparte: no son parte de esta lectura
			v.set(func(f *Snapshot) { f.Host = &x })
			m = map[string]float64{}
			if x.Temperature != nil {
				m["host.temperatura"] = *x.Temperature
			}
			if x.Undervoltage != nil {
				m["host.bajo_voltaje"] = one(*x.Undervoltage)
			}
		}
	case reading.Cameras:
		var x []reading.CameraData
		if x, err = read[[]reading.CameraData](l); err == nil {
			c := map[string]reading.CameraData{}
			var vs []reading.Version
			for _, k := range x {
				if k.Version != nil { // lo que dijo por ONVIF: a la ficha, no a la foto
					vs = append(vs, *k.Version)
					k.Version = nil
				}
				c[k.Stream] = k
			}
			v.set(func(f *Snapshot) { f.Cameras = c })
			v.versions(vs)
		}
	}
	if err != nil || len(m) == 0 {
		return err
	}
	if err := v.s.Metrics(ts, m); err != nil { // error de programación, no del lote
		v.log.Error("métricas", "fuente", l.Source, "error", err)
	}
	return nil
}

func (v *LiveHub) applySwitch(l reading.Batch, ts int64) (map[string]float64, error) {
	d, err := read[reading.SwitchData](l)
	if err != nil {
		return nil, err
	}
	chooseIPs(&d, v.inv())
	defer v.versions(d.Versions)
	d.Versions = nil
	consecutive := map[string]bool{}
	for _, e := range v.inv().Presence() {
		for _, m := range e.MACs() {
			consecutive[m] = true
		}
	}
	inv := v.inv()
	port, _ := inferTplink(&d, v.Snapshot().Tplink, inv)
	for _, e := range v.s.Switch(ts, d.Ports, port, func(m string) bool { return consecutive[m] }) { // 0.1: sin puerto fijo; el deducido del TP-Link, si lo hay
		v.notices.Network(e)
	}
	v.set(func(f *Snapshot) { f.Switch, f.ReadSwitch = &d, l.When; tplinkIn(f, inv, l.When) })
	v.notices.Traffic(l.When, d.Ports)
	m := map[string]float64{}
	for k, x := range map[string]*float64{"sw.temperatura": d.Temperature, "sw.cpu": d.CPU, "sw.poe_w": d.PoEUsedW} {
		if x != nil {
			m[k] = *x
		}
	}
	for _, p := range d.Ports {
		if p.PoE != nil {
			m["sw."+p.Port+".poe_uso_w"] = p.PoE.Watts
		}
	}
	return m, nil
}

// aplicarOtroSwitch: lo mismo que el principal, con sus puertos guardados como «<clave> <puerto>» y métricas sw-<clave>.…; sin puerto
// del TP-Link (la presencia es del principal).
func (v *LiveHub) applyOtherSwitch(keyName string, l reading.Batch, ts int64) (map[string]float64, error) {
	d, err := read[reading.SwitchData](l)
	if err != nil {
		return nil, err
	}
	chooseIPs(&d, v.inv())
	defer v.versions(d.Versions)
	d.Versions = nil
	internal := make([]reading.Port, len(d.Ports))
	for i, p := range d.Ports {
		p.Port = reading.InternalPort(keyName, p.Port)
		internal[i] = p
	}
	for _, e := range v.s.Switch(ts, internal, "", func(string) bool { return false }) {
		v.notices.Network(e)
	}
	v.set(func(f *Snapshot) {
		f.Others = maps.Clone(f.Others)
		if f.Others == nil {
			f.Others = map[string]OtherSwitch{}
		}
		f.Others[keyName] = OtherSwitch{&d, l.When}
	})
	if v.notices.TrafficOf != nil {
		v.notices.TrafficOf(keyName, l.When, d.Ports)
	}
	pre := "sw-" + keyName + "."
	m := map[string]float64{}
	for k, x := range map[string]*float64{"temperatura": d.Temperature, "cpu": d.CPU, "poe_w": d.PoEUsedW} {
		if x != nil {
			m[pre+k] = *x
		}
	}
	for _, p := range d.Ports {
		if p.PoE != nil {
			m[pre+p.Port+".poe_uso_w"] = p.PoE.Watts
		}
	}
	return m, nil
}

// elegirIPs: de las varias que puede tener una MAC vale la que debe tener, si está; lo que no es de la casa no es de nadie.
func chooseIPs(d *reading.SwitchData, inv *inventory.Snapshot) {
	for m, ip := range d.ARP {
		l := d.IPs[m]
		if len(l) == 0 {
			l = []string{ip}
		}
		l = slices.DeleteFunc(slices.Clone(l), func(x string) bool { return !inv.FromHome(x) })
		delete(d.IPs, m)
		switch expected := inv.Expected(m); {
		case len(l) == 0:
			delete(d.ARP, m)
			continue
		case slices.Contains(l, expected):
			d.ARP[m] = expected
		case !slices.Contains(l, ip):
			d.ARP[m] = l[len(l)-1]
		}
	}
	for i := range d.Ports {
		for j := range d.Ports[i].MACs {
			x := &d.Ports[i].MACs[j]
			if x.IP != "" && !inv.FromHome(x.IP) {
				x.IP = ""
			}
			if ip := d.ARP[x.MAC]; ip != "" {
				x.IP = ip
			}
		}
	}
}

// OtraIP: está en la red ahora mismo, pero con una IP distinta de la que debe tener.
func (f Snapshot) OtherIP(e *inventory.Device) (other, must string) {
	for _, i := range e.Interfaces {
		if i.MAC == nil || i.ExpectedIP == nil {
			continue
		}
		for _, c := range f.Clients() {
			if c.MAC == *i.MAC && c.IP != "" && c.IP != *i.ExpectedIP {
				return c.IP, *i.ExpectedIP
			}
		}
		for _, p := range f.Ports() { // la tabla ARP recuerda horas; la de MAC, minutos: solo esta dice que está
			for _, m := range p.MACs {
				if m.MAC == *i.MAC && m.IP != "" && m.IP != *i.ExpectedIP {
					return m.IP, *i.ExpectedIP
				}
			}
		}
	}
	return "", ""
}

func (v *LiveHub) applyWiFi(l reading.Batch, ts int64) (map[string]float64, error) {
	d, err := read[reading.WiFiData](l)
	if err != nil {
		return nil, err
	}
	for _, c := range d.Clients {
		if !reading.ValidMAC(c.MAC) {
			return nil, fault.Invalid("datos", "Cliente inválido")
		}
	}
	for i, inv := 0, v.inv(); i < len(d.Clients); i++ {
		if !inv.FromHome(d.Clients[i].IP) {
			d.Clients[i].IP = ""
		}
	}
	defer v.versions(d.Versions)
	d.Versions = nil
	f := v.Snapshot()
	// Solo cierra lo suyo; quien se fue del controlador y ahora lo ve el TP-Link lo pasa la vuelta del TP-Link (sin salida)
	its := func(mac, ap string) bool { return ap != reading.APTplink && !inTplink(f, mac, l.When) }
	for _, e := range v.s.WiFiOf(ts, d.Clients, its) {
		v.notices.Network(e)
	}
	v.set(func(f *Snapshot) { f.WiFi, f.ReadWiFi = &d, l.When })
	m := map[string]float64{}
	for _, a := range d.APs {
		n := 0
		for _, c := range d.Clients {
			if c.AP == a.Name {
				n++
			}
		}
		k := "ap." + strings.ReplaceAll(a.Name, ".", "-") // el punto separa las partes de la clave
		m[k+".clientes"] = float64(n)
		for _, r := range a.Radios {
			if r.On && r.ChannelUse != nil && r.Band != "?" {
				m[k+"."+strings.TrimSuffix(r.Band, " GHz")+".uso_canal"] = float64(*r.ChannelUse)
			}
		}
	}
	return m, nil
}

func (v *LiveHub) applyProbes(l reading.Batch) (map[string]float64, error) {
	d, err := read[[]reading.Probe](l)
	if err != nil {
		return nil, err
	}
	s, m, inv := map[string]reading.Probe{}, map[string]float64{}, v.inv()
	switch {
	case len(d) == 0:
		v.notice(l.Source, "fuente.sondas.nada")
	case len(d) == 1 && d[0].Device == reading.GatewayProbe:
		v.notice(l.Source, "fuente.sondas.puerta", "ip", v.Snapshot().SeenGateway.String())
	default:
		v.notice(l.Source, "")
	}
	var gateway *reading.Probe
	for _, x := range d {
		if x.Device == reading.GatewayProbe { // como un objetivo más: su pérdida y su latencia
			gateway = &x
			m["net.puerta.perdida"] = x.LossPct
			if x.LatencyMs != nil {
				m["net.puerta.latencia"] = *x.LatencyMs
			}
			continue
		}
		e := inv.Device(x.Device)
		if e == nil { // se borró mientras se vigilaba
			continue
		}
		s[x.Device] = x
		if e.Monitoring.Quality {
			m["eq."+x.Device+".perdida"] = x.LossPct
			if x.LatencyMs != nil {
				m["eq."+x.Device+".latencia"] = *x.LatencyMs
			}
		}
	}
	before := v.Snapshot().GatewayProbe
	v.set(func(f *Snapshot) { f.Probes, f.GatewayProbe = s, gateway })
	if (before == nil || before.OK) != (gateway == nil || gateway.OK) { // cayó o volvió: la portada la cuenta como un equipo caído
		defer v.notices.Change("resumen")
	}
	return m, nil
}

func (v *LiveHub) applyInternet(l reading.Batch, ts int64) (map[string]float64, error) {
	d, err := read[reading.InternetData](l)
	if err != nil {
		return nil, err
	}
	provider := !d.Online && d.Modem
	v.mu.Lock()
	v.snapshot.Internet = &d
	consecutive := v.outage != nil && ts-v.outage.End <= gapOutage // sin lecturas en medio no se sabe si seguía
	if provider && !consecutive {
		v.outage = &series.Outage{Start: ts, End: ts}
	} else if consecutive && ts > v.outage.End {
		c := series.Outage{Start: v.outage.Start, End: ts}
		if c.End-c.Start >= minOutage {
			v.s.SetOutage(c)
		}
		v.outage = &c
	}
	if !provider {
		v.outage = nil
	}
	v.mu.Unlock()
	m := map[string]float64{"net.internet": one(d.Online), "net.modem": one(d.Modem), "net.proveedor_falla": one(provider)}
	if d.LatencyMs != nil {
		m["net.latencia"] = *d.LatencyMs
	}
	if d.LossPct != nil {
		m["net.perdida"] = *d.LossPct
	}
	v.notices.Change("internet")
	return m, nil
}

// seguirEscucha corta la cuenta del silencio si la fuente de las PC no se oyó: el tiempo sin escuchar no es silencio de nadie.
func (v *LiveHub) followListen(l reading.Batch) {
	if l.Source != reading.PC && l.Source != reading.Agents {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	u := v.sources[l.Source].LastGood
	if !l.WithData() || u != nil && l.When.Sub(*u) > late*every(l.EveryS) {
		if l.Source == reading.PC {
			v.snapshot.ListenPCs = map[string]time.Time{}
		} else {
			v.snapshot.AgentsSince = time.Time{}
		}
	}
}

func (v *LiveHub) agentsList() map[string]reading.OrderAgent {
	r := map[string]reading.OrderAgent{}
	if v.Agents != nil {
		for _, or := range v.Agents() {
			r[or.User] = or
		}
	}
	return r
}

// OlvidarAgente: al revocar o dar de alta la credencial de un equipo, lo último que dijo el agente anterior ya no es de nadie.
func (v *LiveHub) ForgetAgent(device string) {
	v.set(func(f *Snapshot) {
		if _, there := f.Agents[device]; there {
			m := maps.Clone(f.Agents)
			delete(m, device)
			f.Agents = m
		}
	})
}

// aplicarAgentes: solo lo de usuarios con credencial vigente, puesto en el equipo de la credencial. CPU y RAM a la gráfica como las PC.
func (v *LiveHub) applyAgents(l []reading.AgentData) map[string]float64 {
	who, before := v.agentsList(), v.Snapshot().Agents
	newer, m := map[string]reading.AgentData{}, map[string]float64{}
	var vers []reading.Version
	for _, d := range l {
		or, there := who[d.User]
		if !there {
			continue
		}
		eq := or.Device
		d.Device = eq
		if or.Pending || d.Read.Before(or.Since) { // llegó antes del acuse de la credencial vigente: puede ser del revocado
			d = reading.AgentData{User: d.User, Device: eq, Dropped: d.Dropped}
		}
		if a, there := before[eq]; there && !or.Pending && !a.Read.Before(or.Since) && !d.Read.After(a.Read) { // nada nuevo (p. ej. el recolector se reinició): se queda lo último, con su cuenta
			a.Dropped = d.Dropped
			newer[eq] = a
			continue
		}
		newer[eq] = d
		if d.Read.IsZero() {
			continue
		}
		if d.CPU != nil {
			m["pc."+eq+".cpu"] = *d.CPU
		}
		if d.RAM != nil {
			m["pc."+eq+".ram"] = *d.RAM
		}
		if d.OS != "" {
			vers = append(vers, reading.Version{OS: d.OS, Source: reading.ByAgent, Read: d.Read, Device: eq})
		}
	}
	v.set(func(f *Snapshot) {
		f.Agents = newer
		if f.AgentsSince.IsZero() {
			f.AgentsSince = v.now()
		}
	})
	v.versions(vers)
	return m
}

// pcOlvidada: after this long without publishing, a computer leaves the live maps.
const pcForgotten = 24 * time.Hour

func (v *LiveHub) applyPC(x reading.PCData) map[string]float64 {
	v.set(func(f *Snapshot) {
		if _, there := f.ListenPCs[x.MAC]; !there {
			f.ListenPCs = maps.Clone(f.ListenPCs)
			f.ListenPCs[x.MAC] = v.now()
		}
	})
	if x.Read.IsZero() {
		return nil
	}
	v.set(func(f *Snapshot) {
		f.PCs, f.ListenPCs = maps.Clone(f.PCs), maps.Clone(f.ListenPCs)
		f.PCs[x.MAC] = x
		for m, d := range f.PCs { // one that hasn't said anything in a day leaves (audit 0.3: they stayed forever)
			if x.Read.Sub(d.Read) > pcForgotten {
				delete(f.PCs, m)
				delete(f.ListenPCs, m)
			}
		}
	})
	m := map[string]float64{}
	e := v.inv().FromMAC(x.MAC)
	if e == nil { // aún no está en el inventario: no hay a quién ponérselo
		return nil
	}
	n := e.ID
	if x.CPU != nil {
		m["pc."+n+".cpu"] = *x.CPU
	}
	if x.RAM != nil {
		m["pc."+n+".ram"] = *x.RAM
	}
	return m
}

// Clave de métrica para un nombre: minúsculas, números y guiones.
func Key(n string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			return r
		case r >= 'A' && r <= 'Z':
			return r + 32
		}
		return '-'
	}, n)
}

// CaidaEnCurso de internet; nulo si no hay o dejó de medirse.
func (v *LiveHub) OutageInProgress() *series.Outage {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.outage == nil || v.now().Unix()-v.outage.End > gapOutage {
		return nil
	}
	c := *v.outage
	return &c
}

// IPDe es la IP de un equipo: la que debe tener, o si no tiene una fija la observada por su MAC. Verse en otra es un aviso, no otra dirección que vigilar.
func (v *LiveHub) IPOf(e *inventory.Device) string {
	if ip := e.FixedIP(); ip != "" {
		return ip
	}
	f, seen := v.Snapshot(), v.s.SeenAll()
	for _, m := range e.MACs() {
		for _, c := range f.Clients() {
			if c.MAC == m && c.IP != "" {
				return c.IP
			}
		}
		if f.Switch != nil && f.Switch.ARP[m] != "" {
			return f.Switch.ARP[m]
		}
	}
	for _, m := range e.MACs() {
		if x := seen[m]; x.IP != "" {
			return x.IP
		}
	}
	return ""
}

func (v *LiveHub) orders() reading.Orders {
	v.mu.RLock()
	live := v.live
	v.mu.RUnlock()
	or := reading.Orders{Live: live, Targets: []reading.Target{}, Senders: []reading.Sender{}, Cameras: []reading.Camera{}}
	if v.Agents != nil {
		or.Agents = v.Agents()
	}
	f := v.Snapshot()
	several, hosts := len(f.Others) > 0, switchesHosts(f)
	for _, e := range v.inv().Current() {
		ip := v.IPOf(e)
		if a, err := netip.ParseAddr(ip); err != nil || !a.Is4() || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() {
			continue
		}
		if t := e.Monitoring.Type; t == "ping" || t == "tcp" {
			x := reading.Target{Device: e.ID, IP: ip, Type: t}
			if e.Monitoring.Port != nil {
				x.Port = *e.Monitoring.Port
			}
			or.Targets = append(or.Targets, x)
		}
		if e.NetworkRole.SyslogSender {
			or.Senders = append(or.Senders, reading.Sender{IP: ip, Name: senderOf(e, several, hosts)})
		}
		for _, x := range e.Streams {
			c := reading.Camera{Device: e.ID, IP: ip, Type: x.Type, Stream: Stream(e, x), NoSecret: x.Secret != "puesto"}
			if x.Channel != nil {
				c.Channel = *x.Channel
			}
			if x.Path != nil { // onvif y rtsp
				c.Path = *x.Path
			}
			if x.Port != nil {
				c.Port = *x.Port
			}
			if x.Profile != nil {
				c.Profile = *x.Profile
			}
			or.Cameras = append(or.Cameras, c)
		}
	}
	if len(or.Targets) == 0 && f.SeenGateway.IsValid() { // 0.2: sin equipos que vigilar, la salud de la red es la puerta de enlace
		or.Targets = append(or.Targets, reading.Target{Device: reading.GatewayProbe, IP: f.SeenGateway.String(), Type: "ping"})
	}
	return or
}

// hostsDeSwitches: dirección de cada switch leído → su clave.
func switchesHosts(f Snapshot) map[string]string {
	r := map[string]string{}
	if f.Switch != nil && f.Switch.Host != "" {
		r[f.Switch.Host] = reading.Main
	}
	for c, or := range f.Others {
		if or.Data != nil && or.Data.Host != "" {
			r[or.Data.Host] = c
		}
	}
	return r
}

// claveDeEquipo: qué switch es un equipo del inventario. Si se lee uno solo, el principal (como siempre); si se leen varios, el que tiene
// su IP fija; vacío si no es ninguno.
func deviceKey(e *inventory.Device, several bool, hosts map[string]string) string {
	if !several {
		return reading.Main
	}
	return hosts[e.FixedIP()]
}

// emisorDe: la carpeta de syslog; la de un switch es su clave («switch» el principal, como siempre), o su nombre si no se lee.
func senderOf(e *inventory.Device, several bool, hosts map[string]string) string {
	if e.Type == "switch" {
		if c := deviceKey(e, several, hosts); c != "" {
			return c
		}
		return strings.Trim(Key(e.Name), "-")
	}
	return Sender(e)
}

// Emisor es la carpeta de syslog de un equipo: «switch» y «ewc» siguen siendo las de siempre.
func Sender(e *inventory.Device) string {
	switch e.Type {
	case "switch":
		return "switch"
	case "controlador":
		return "ewc"
	}
	return strings.Trim(Key(e.Name), "-")
}

// Flujo es el nombre de un flujo de video en go2rtc.
func Stream(e *inventory.Device, f inventory.Stream) string {
	if f.Channel != nil {
		return fmt.Sprintf("%s-%d", e.ID, *f.Channel)
	}
	return e.ID
}

// Vigilar recalcula el estado de cada equipo y avisa los cambios.
func (v *LiveHub) Watch() {
	inv := v.inv()
	f := v.Snapshot()
	sources := map[string]Source{}
	for _, x := range v.Sources() {
		sources[x.ID] = x
	}
	type change struct {
		id string
		e  series.State
	}
	var changes []change
	v.mu.Lock()
	for _, e := range inv.Current() {
		n := stateOf(e, f, sources, v.now())
		if a, there := v.states[e.ID]; !there && n == "desconocido" || there && a.State == n {
			continue
		}
		x := series.State{State: n, Since: v.now().Unix()}
		v.states[e.ID] = x
		changes = append(changes, change{e.ID, x})
	}
	v.mu.Unlock()
	for _, c := range changes {
		v.s.SetState(c.id, c.e)
		v.notices.State(c.id, c.e.State, time.Unix(c.e.Since, 0).UTC())
	}
	if len(changes) > 0 {
		v.notices.Change("resumen")
	}
}

func stateOf(e *inventory.Device, f Snapshot, sources map[string]Source, now time.Time) string {
	fresh := func(id string) bool { x, there := sources[id]; return there && x.State != "caido" }
	off := "caido"
	if e.Monitoring.PurposeToTurnsoff {
		off = "aviso"
	}
	online := func() string {
		s, there := f.Probes[e.ID]
		switch {
		case !there || !fresh(reading.Probes):
			return "desconocido"
		case !s.OK:
			if other, _ := f.OtherIP(e); other != "" {
				return "aviso" // está, pero no donde debe
			}
			return off
		case e.Monitoring.Quality && (s.LossPct > maxLoss || s.LatencyMs != nil && *s.LatencyMs > maxLatency):
			return "aviso"
		}
		return "ok"
	}
	if _, has := f.Agents[e.ID]; has && e.Rule() == "en_linea" && e.Monitoring.Type == "fuente" { // un servidor con agente
		return agentState(e, f, fresh(reading.Agents), off, now)
	}
	switch e.Rule() {
	case "fijo":
		return "ok"
	case "internet":
		continues := f.Internet == nil || f.Internet.RecentLossPct == nil || *f.Internet.RecentLossPct > 0 // el porcentaje tarda 10 min en olvidar un corte; el estado, 3
		switch i := f.Internet; {
		case i == nil || !fresh(reading.Internet):
			return "desconocido"
		case !i.Online:
			return "caido"
		case i.LossPct != nil && *i.LossPct > maxLoss && continues || i.LatencyMs != nil && *i.LatencyMs > maxLatency:
			return "aviso"
		}
		return "ok"
	case "switch":
		n := online()
		if n == "caido" || n == "desconocido" {
			return n
		}
		c := deviceKey(e, len(f.Others) > 0, switchesHosts(f)) // con varios, la lectura del suyo
		if x, _ := f.FromSwitch(c); x == nil || sources[reading.SwitchSource(c)].State == "caido" || x.CPU != nil && *x.CPU > cpuMax || x.Temperature != nil && *x.Temperature > tempMax {
			return "aviso"
		}
		return n
	case "camaras":
		if !fresh(reading.Cameras) || len(e.Streams) == 0 {
			return "desconocido"
		}
		bad := 0
		for _, x := range e.Streams {
			if !f.Cameras[Stream(e, x)].OK {
				bad++
			}
		}
		switch bad {
		case 0:
			return "ok"
		case len(e.Streams):
			return "caido"
		}
		return "aviso"
	case "computadora":
		if n := agentState(e, f, fresh(reading.Agents), off, now); n != "desconocido" {
			return n
		}
		x, there := f.PC(e)
		since, listen := f.listen(e)
		switch {
		case !fresh(reading.PC): // sin quien escuche no se sabe
			return "desconocido"
		case there && now.Sub(x.Read) <= pcQuiet:
			if x.SSH != nil && !*x.SSH {
				return "aviso"
			}
			return "ok"
		case listen && now.Sub(since) > pcQuiet && e.Monitoring.Type != "ninguna":
			return off
		}
		return "desconocido"
	case "impresora": // nunca es crítica
		if n := online(); n != "ok" {
			if n == "desconocido" {
				return n
			}
			return "aviso"
		}
		if f.Printer == nil || sources[reading.Printer].State == "caido" || f.Printer.State == "detenida" {
			return "aviso"
		}
		return "ok"
	}
	if t := e.Monitoring.Type; t != "ping" && t != "tcp" {
		return "desconocido"
	}
	return online()
}

// estadoAgente: callado más de pcCallada mientras se escucha, apagado; un servicio vigilado que no corre, aviso.
func agentState(e *inventory.Device, f Snapshot, fresh bool, off string, now time.Time) string {
	d, has := f.Agents[e.ID]
	switch {
	case !has || !fresh:
		return "desconocido"
	case !d.Read.IsZero() && now.Sub(d.Read) <= pcQuiet:
		for _, s := range d.Services {
			if !s.Active && slices.Contains(e.Token.Services, s.Name) {
				return "aviso"
			}
		}
		return "ok"
	case !f.AgentsSince.IsZero() && now.Sub(f.AgentsSince) > pcQuiet && e.Monitoring.Type != "ninguna":
		return off
	}
	return "desconocido"
}

// Olvidar el estado de equipos que ya no existen.
func (v *LiveHub) Forget() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	inv := v.inv()
	if inv == nil {
		return errors.New("sin inventario")
	}
	for id := range v.states {
		if inv.Device(id) == nil {
			delete(v.states, id)
		}
	}
	return nil
}

// ssidLimpio: without control characters or broken UTF-8, and at most 32 bytes, an SSID's limit (whole characters).
func cleanSsid(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	for len(s) > 32 {
		_, n := utf8.DecodeLastRuneInString(s)
		s = s[:len(s)-n]
	}
	return s
}

// notar on a source what is worth knowing (the key of its text and its data); before anotarFuente, the first time it isn't there yet.
func (v *LiveHub) notice(source, keyName string, data ...any) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f := v.sources[source]
	f.Note, f.DataNote = keyName, data
	v.sources[source] = f
}
