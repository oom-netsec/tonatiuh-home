// Package vivo recibe lo que lee el recolector: guarda la última foto, alimenta el historial, calcula el estado de cada equipo y avisa.
package vivo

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

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/series"
)

const (
	adelanto    = 2 * time.Minute // un lote del futuro es un reloj mal puesto
	atraso      = 2 * time.Hour   // lo más viejo que se acepta tras un corte del núcleo
	tarde       = 3               // lecturas perdidas para pasar de ok a aviso, y el doble a caído
	perdidaMax  = 5               // %
	latenciaMax = 150             // ms
	cpuMax      = 80              // % del switch
	tempMax     = 70              // °C del switch
	caidaHueco  = 300             // s sin lecturas: la caída acaba en la última que la vio
	caidaMin    = 60              // s sin internet para contar como caída
	pcCallada   = 10 * time.Minute
)

// Foto es lo último que se sabe de todo. No se modifica: cada lote hace una nueva.
type Foto struct {
	Switch       *lectura.DatosSwitch
	SwitchLeido  time.Time
	Otros        map[string]OtroSwitch // los demás switches por clave; el principal es Switch
	WiFi         *lectura.DatosWiFi
	WiFiLeido    time.Time
	Vecinos      []lectura.Vecino
	VecinosLeido time.Time
	Internet     *lectura.DatosInternet
	Velocidad    *lectura.DatosVelocidad
	VelocidadEn  time.Time
	Consumo      *lectura.DatosConsumo
	PCs          map[string]lectura.DatosPC
	PCsEscucha   map[string]time.Time           // desde cuándo se escucha a cada una sin interrupción
	Agentes      map[string]lectura.DatosAgente // por equipo, de los que tienen credencial; Leido cero: no ha dicho nada
	AgentesDesde time.Time                      // desde cuándo se escucha a los agentes sin interrupción
	Impresora    *lectura.DatosImpresora
	ImpresoraOK  bool
	Bambu        *lectura.DatosBambu
	Syslog       *lectura.DatosSyslog // lo que cuenta el receptor (cuándo topó un CONFIG_I)
	Tplink       *lectura.DatosTplink // los clientes del TP-Link
	TplinkLeido  time.Time
	TplinkPuerto string    // el puerto del switch donde cuelga, deducido; vacío: no se sabe
	TplinkMAC    string    // la MAC del propio TP-Link con que se dedujo: él no está «vía TP-Link»
	TplinkDesde  time.Time // desde cuándo vale lo deducido: lo guardado antes no se reetiqueta
	Host         *lectura.DatosHost
	Nombres      map[string]string // 0.1: MAC → el nombre que el aparato dijo de sí (mDNS), de la última vuelta del descubridor
	RedVista     netip.Prefix      // 0.2: la subred que reporta el descubridor (la última que sirve); sin red importada, la de la casa
	PuertaVista  netip.Addr        // 0.2: su puerta de enlace; sin equipos que vigilar, la mide sondas
	SondaPuerta  *lectura.Sonda    // 0.2: lo último que midió sondas de ella; nil si no la mide
	Camaras      map[string]lectura.DatosCamara
	Sondas       map[string]lectura.Sonda
}

// PC de un equipo, por cualquiera de sus MAC.
func (f Foto) PC(e *inventario.Equipo) (lectura.DatosPC, bool) {
	for _, m := range e.MACs() {
		if d, hay := f.PCs[m]; hay {
			return d, true
		}
	}
	return lectura.DatosPC{}, false
}

// Agente de un equipo: lo último que dijo.
func (f Foto) Agente(e *inventario.Equipo) (lectura.DatosAgente, bool) {
	d, hay := f.Agentes[e.ID]
	return d, hay && !d.Leido.IsZero()
}

func (f Foto) escucha(e *inventario.Equipo) (time.Time, bool) {
	for _, m := range e.MACs() {
		if t, hay := f.PCsEscucha[m]; hay {
			return t, true
		}
	}
	return time.Time{}, false
}

// Clientes Wi-Fi ahora.
func (f Foto) Clientes() []lectura.Cliente {
	if f.WiFi == nil {
		return nil
	}
	return f.WiFi.Clientes
}

// APs ahora.
func (f Foto) APs() []lectura.AP {
	if f.WiFi == nil {
		return nil
	}
	return f.WiFi.APs
}

// OtroSwitch: lo último leído de un switch que no es el principal.
type OtroSwitch struct {
	Datos *lectura.DatosSwitch
	Leido time.Time
}

// DeSwitch: lo último leído de un switch por su clave; nulo si nunca se ha leído.
func (f Foto) DeSwitch(clave string) (*lectura.DatosSwitch, time.Time) {
	if clave == lectura.Principal {
		return f.Switch, f.SwitchLeido
	}
	o := f.Otros[clave]
	return o.Datos, o.Leido
}

// Puertos del switch ahora.
func (f Foto) Puertos() []lectura.Puerto {
	if f.Switch == nil {
		return nil
	}
	return f.Switch.Puertos
}

// Fuente es el estado de un módulo del recolector.
type Fuente struct {
	ID          string
	Estado      string // ok | aviso | caido
	UltimaBuena *time.Time
	Error       *string
	CadaS       int
	Nota        string // 0.2: clave del texto de algo que conviene saber de una fuente sana (fuente.sondas.*, fuente.syslog.*)
	NotaDatos   []any  // its data, as key/value pairs

	fallas  int  // lecturas fallidas seguidas
	parcial bool // la última trajo datos y error
}

// Avisos que salen al flujo en vivo.
type Avisos struct {
	Estado  func(equipo, estado string, desde time.Time)
	Trafico func(cuando time.Time, puertos []lectura.Puerto)
	// TraficoDe es el de otro switch; nula: nadie lo quiere.
	TraficoDe func(clave string, cuando time.Time, puertos []lectura.Puerto)
	Red       func(series.Evento)
	Cambio    func(que string) // resumen, internet, bambu: la portada se recalcula
	Fuente    func(Fuente)
	Version   func([]lectura.Version) // nula: nadie las quiere
}

// Vivo es el estado en memoria del núcleo.
type Vivo struct {
	s      *series.Series
	inv    func() *inventario.Foto
	ahora  func() time.Time
	log    *slog.Logger
	avisos Avisos

	mu      sync.RWMutex
	foto    Foto
	fuentes map[string]Fuente
	estados map[string]series.Estado
	caida   *series.Caida // de internet, en curso: Fin es la última lectura que la vio
	enVivo  bool

	Agentes func() []lectura.AgenteOrden // los que tienen credencial; se pone antes de recibir lotes
}

// Nuevo, con los estados guardados.
func Nuevo(ctx context.Context, s *series.Series, inv func() *inventario.Foto, ahora func() time.Time, log *slog.Logger, a Avisos) (*Vivo, error) {
	e, err := s.Estados(ctx)
	if err != nil {
		return nil, err
	}
	v := &Vivo{s: s, inv: inv, ahora: ahora, log: log, avisos: a, fuentes: map[string]Fuente{}, estados: e,
		foto: Foto{PCs: map[string]lectura.DatosPC{}, PCsEscucha: map[string]time.Time{}, Camaras: map[string]lectura.DatosCamara{}, Sondas: map[string]lectura.Sonda{}}}
	if v.foto.Velocidad, v.foto.VelocidadEn, err = ultimaVelocidad(ctx, s, ahora()); err != nil {
		return nil, err
	}
	l, err := s.Caidas(ctx, ahora().Unix()-series.DiasLargo*series.Dia)
	if len(l) > 0 { // si seguía al apagarse el núcleo, la siguiente lectura la continúa
		v.caida = &l[0]
	}
	return v, err
}

// ultimaVelocidad guardada (también la importada): se mide cada tantas horas y un reinicio no la olvida.
func ultimaVelocidad(ctx context.Context, s *series.Series, ahora time.Time) (*lectura.DatosVelocidad, time.Time, error) {
	var t [2]series.Tramo
	for i, k := range []string{"net.bajada", "net.subida"} {
		l, err := s.Metrica(ctx, k, ahora.Unix()-series.DiasCrudo*series.Dia, ahora.Unix()+1)
		if err != nil || len(l) == 0 {
			return nil, time.Time{}, err
		}
		t[i] = l[len(l)-1]
	}
	return &lectura.DatosVelocidad{BajadaMbps: t[0].V, SubidaMbps: t[1].V}, time.Unix(t[0].Hasta, 0).UTC(), nil
}

// Foto de ahora.
func (v *Vivo) Foto() Foto { v.mu.RLock(); defer v.mu.RUnlock(); return v.foto }

const (
	tplinkMedido = 17 * time.Minute // la vuelta del TP-Link (15 min) y un margen: más vieja, ya no dice quién está
	wifiVigente  = 3 * time.Minute  // la del controlador (cada minuto): más vieja, ya no dice quién está
)

// deTplink: los clientes Wi-Fi del TP-Link (sin los de cable) como clientes de la historia, sin los que ve el controlador en
// su lectura vigente: a quien ven los dos lo lleva el controlador.
func deTplink(x lectura.DatosTplink, f Foto, ahora time.Time) []lectura.Cliente {
	r := []lectura.Cliente{}
	for _, c := range x.Clientes {
		if y, es := c.Cliente(ahora); es && !enEWC(f, c.MAC, ahora) {
			r = append(r, y)
		}
	}
	return r
}

func enEWC(f Foto, mac string, ahora time.Time) bool {
	return f.WiFi != nil && ahora.Sub(f.WiFiLeido) <= wifiVigente && slices.ContainsFunc(f.WiFi.Clientes, func(c lectura.Cliente) bool { return c.MAC == mac })
}

func enTplink(f Foto, mac string, ahora time.Time) bool {
	return f.Tplink != nil && ahora.Sub(f.TplinkLeido) <= tplinkMedido && slices.ContainsFunc(f.Tplink.Clientes, func(c lectura.ClienteTplink) bool { return c.MAC == mac && !c.Cableado })
}

// PuertoTplink: el puerto del switch principal donde cuelga el TP-Link; vacío si no se sabe.
func (v *Vivo) PuertoTplink() string { return v.Foto().TplinkPuerto }

// tplinkEn: vuelve a deducir el puerto del TP-Link con lo que hay en f; si cambió, vale desde cuando.
func tplinkEn(f *Foto, inv *inventario.Foto, cuando time.Time) {
	p, m := deducirTplink(f.Switch, f.Tplink, inv)
	if p != f.TplinkPuerto || m != f.TplinkMAC {
		f.TplinkPuerto, f.TplinkMAC, f.TplinkDesde = p, m, cuando
	}
}

// deducirTplink: el puerto de orilla (sin vecino CDP) donde el switch ve la MAC de un equipo vigente del inventario con la IP del
// TP-Link (su IP fija, o la que le da la ARP), y esa MAC; si no se deduce, el configurado. Sin lectura del TP-Link, nada.
func deducirTplink(sw *lectura.DatosSwitch, tp *lectura.DatosTplink, inv *inventario.Foto) (puerto, mac string) {
	if tp == nil || tp.IP == "" {
		return "", ""
	}
	var macs []string
	if inv != nil {
		for _, e := range inv.Equipos {
			if e.Etapa == inventario.Retirado {
				continue
			}
			for _, i := range e.Interfaces {
				if i.MAC != nil && (i.IPEsperada != nil && *i.IPEsperada == tp.IP || sw != nil && sw.ARP[*i.MAC] == tp.IP) {
					macs = append(macs, *i.MAC)
				}
			}
		}
	}
	if sw != nil {
		for _, p := range sw.Puertos {
			if p.Vecino != nil {
				continue
			}
			for _, x := range p.MACs {
				if slices.Contains(macs, x.MAC) {
					return p.Puerto, x.MAC
				}
			}
		}
	}
	if tp.Puerto != "" && len(macs) > 0 { // el configurado: su MAC, si el inventario la sabe, para que él no salga «vía TP-Link»
		return tp.Puerto, macs[0]
	}
	return tp.Puerto, ""
}

// EnVivo: alguien mira.
func (v *Vivo) EnVivo(si bool) { v.mu.Lock(); v.enVivo = si; v.mu.Unlock() }

// Estado de un equipo; desconocido si no hay con qué saberlo.
func (v *Vivo) Estado(equipo string) (string, *time.Time) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	e, hay := v.estados[equipo]
	if !hay {
		return "desconocido", nil
	}
	t := time.Unix(e.Desde, 0).UTC()
	return e.Estado, &t
}

// Fuentes por nombre. Una que dejó de mandar se nota sola.
func (v *Vivo) Fuentes() []Fuente {
	v.mu.RLock()
	defer v.mu.RUnlock()
	r := []Fuente{}
	for _, k := range slices.Sorted(maps.Keys(v.fuentes)) {
		r = append(r, v.envejecer(v.fuentes[k]))
	}
	return r
}

// continuas: dicen una vez que se cayeron (o que las rechazaron) y no lo repiten en cada intervalo.
var continuas = []string{lectura.Bambu, lectura.PC, lectura.Syslog, lectura.Agentes}

func cada(s int) time.Duration { return time.Duration(max(s, 30)) * time.Second }

func (v *Vivo) envejecer(f Fuente) Fuente {
	if f.ID == lectura.Tplink && f.Error != nil { // Otra sesión abierta, o la nuestra sin caducar, es un aviso; el bloqueo de 2 h y la contraseña mala, caído
		switch *f.Error {
		case lectura.TplinkOcupado, lectura.TplinkSesionPropia:
			f.Estado = "aviso"
			return f
		case lectura.TplinkBloqueado, lectura.TplinkContrasena, lectura.TplinkRechazo:
			f.Estado = "caido"
			return f
		}
	}
	if f.UltimaBuena == nil {
		f.Estado = "caido"
		return f
	}
	c := cada(f.CadaS)
	switch d := v.ahora().Sub(*f.UltimaBuena); {
	case d > 2*tarde*c+time.Minute:
		f.Estado = "caido"
	case d > tarde*c, f.Error != nil && (f.parcial || f.fallas > 1 || c > 10*time.Minute || slices.Contains(continuas, f.ID)): // una sola falla se espera a la siguiente, si es pronto
		f.Estado = "aviso"
	default:
		f.Estado, f.Error = "ok", nil // el de una falla suelta no es noticia; quedó en el log
	}
	return f
}

func leer[T any](l lectura.Lote) (T, error) {
	var x T
	d := json.NewDecoder(bytes.NewReader(l.Datos))
	d.DisallowUnknownFields()
	if err := d.Decode(&x); err != nil {
		return x, fallo.Invalido("datos", "Datos ilegibles de %s", l.Fuente)
	}
	return x, nil
}

// Recibir un lote. Lo inválido se rechaza con 400 y el recolector no lo repite.
func (v *Vivo) Recibir(ctx context.Context, l lectura.Lote) (lectura.Ordenes, error) {
	if _, sw := lectura.ClaveSwitch(l.Fuente); !sw && !slices.Contains([]string{lectura.WiFi, lectura.Vecinos, lectura.Sondas, lectura.Internet, lectura.Velocidad, lectura.Consumo, lectura.PC,
		lectura.Impresora, lectura.Host, lectura.Observados, lectura.Camaras, lectura.Syslog, lectura.Bambu, lectura.Agentes, lectura.Tplink}, l.Fuente) {
		return lectura.Ordenes{}, fallo.Invalido("fuente", "Fuente desconocida")
	}
	if d := v.ahora().Sub(l.Cuando); d < -adelanto || d > atraso {
		return lectura.Ordenes{}, fallo.Invalido("hora", "Lote fuera de tiempo")
	}
	v.seguirEscucha(l)
	if l.ConDatos() {
		if err := v.aplicar(l); err != nil {
			return lectura.Ordenes{}, err
		}
	}
	v.anotarFuente(l)
	v.Vigilar()
	return v.ordenes(), ctx.Err()
}

// puertoDeSalida «192.0.2.9:41234->» de los errores de red: cambia en cada intento y no dice nada.
var puertoDeSalida = regexp.MustCompile(`\S+:\d+->`)

func (v *Vivo) anotarFuente(l lectura.Lote) {
	v.mu.Lock()
	antes := v.envejecer(v.fuentes[l.Fuente])
	f := v.fuentes[l.Fuente]
	f.ID, f.CadaS, f.Error = l.Fuente, l.CadaS, nil
	if l.Error != "" {
		e := []rune(puertoDeSalida.ReplaceAllString(l.Error, ""))
		t := string(e[:min(len(e), 200)])
		f.Error = &t
	}
	f.fallas++
	if f.parcial = l.ConDatos(); f.parcial {
		t := l.Cuando.UTC()
		f.UltimaBuena, f.fallas = &t, 0
	}
	v.fuentes[l.Fuente] = f
	despues := v.envejecer(f)
	v.mu.Unlock()
	if antes.ID == "" || antes.Estado != despues.Estado || texto(antes.Error) != texto(despues.Error) {
		v.avisos.Fuente(despues)
	}
}

func texto(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func uno(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

func (v *Vivo) poner(f func(*Foto)) { v.mu.Lock(); f(&v.foto); v.mu.Unlock() }

func (v *Vivo) versiones(l []lectura.Version) {
	if v.avisos.Version != nil && len(l) > 0 {
		v.avisos.Version(l)
	}
}

func (v *Vivo) aplicar(l lectura.Lote) error {
	ts := l.Cuando.Unix()
	var m map[string]float64
	var err error
	if c, sw := lectura.ClaveSwitch(l.Fuente); sw && c != lectura.Principal {
		m, err = v.aplicarOtroSwitch(c, l, ts)
	}
	switch l.Fuente {
	case lectura.Switch:
		m, err = v.aplicarSwitch(l, ts)
	case lectura.WiFi:
		m, err = v.aplicarWiFi(l, ts)
	case lectura.Observados:
		var x lectura.DatosObservados
		if x, err = leer[lectura.DatosObservados](l); err == nil {
			for _, e := range v.s.Descubiertos(ts, x.Equipos) {
				v.avisos.Red(e)
			}
			n := map[string]string{}
			for _, o := range x.Equipos {
				if o.Nombre != "" && lectura.MACValida(o.MAC) {
					n[o.MAC] = o.Nombre
				}
			}
			red, e := netip.ParsePrefix(x.Red)
			sirve := e == nil && red.Addr().Is4() && red.Bits() >= 16 && red.Bits() <= 30
			puerta, e := netip.ParseAddr(x.Puerta)
			v.poner(func(f *Foto) {
				f.Nombres = n
				if sirve {
					f.RedVista = red.Masked()
				}
				if e == nil && lectura.IPDeAparato(x.Puerta) {
					f.PuertaVista = puerta
				}
			})
		}
	case lectura.Vecinos:
		var x []lectura.Vecino
		if x, err = leer[[]lectura.Vecino](l); err == nil {
			for i := range x { // someone else's broadcast name (audit 0.3)
				x[i].SSID = ssidLimpio(x[i].SSID)
			}
			v.poner(func(f *Foto) { f.Vecinos, f.VecinosLeido = x, l.Cuando })
		}
	case lectura.Sondas:
		m, err = v.aplicarSondas(l)
	case lectura.Internet:
		m, err = v.aplicarInternet(l, ts)
	case lectura.Velocidad:
		var x lectura.DatosVelocidad
		if x, err = leer[lectura.DatosVelocidad](l); err == nil {
			v.poner(func(f *Foto) { f.Velocidad, f.VelocidadEn = &x, l.Cuando })
			m = map[string]float64{"net.bajada": x.BajadaMbps, "net.subida": x.SubidaMbps}
			defer v.avisos.Cambio("internet")
		}
	case lectura.Consumo:
		var x lectura.DatosConsumo
		if x, err = leer[lectura.DatosConsumo](l); err == nil {
			v.poner(func(f *Foto) { f.Consumo = &x })
			m = map[string]float64{"net.consumo_bajada": x.BajadaBps, "net.consumo_subida": x.SubidaBps}
			defer v.avisos.Cambio("internet")
		}
	case lectura.PC:
		var x lectura.DatosPC
		if x, err = leer[lectura.DatosPC](l); err == nil {
			m = v.aplicarPC(x)
		}
	case lectura.Agentes:
		var x []lectura.DatosAgente
		if x, err = leer[[]lectura.DatosAgente](l); err == nil {
			m = v.aplicarAgentes(x)
		}
	case lectura.Impresora:
		var x lectura.DatosImpresora
		if x, err = leer[lectura.DatosImpresora](l); err == nil {
			defer v.versiones(x.Versiones)
			x.Versiones = nil
			v.poner(func(f *Foto) { f.Impresora = &x })
		}
	case lectura.Bambu:
		var x lectura.DatosBambu
		if x, err = leer[lectura.DatosBambu](l); err == nil {
			v.poner(func(f *Foto) { f.Bambu = &x })
			defer v.avisos.Cambio("bambu")
		}
	case lectura.Tplink:
		var x lectura.DatosTplink
		if x, err = leer[lectura.DatosTplink](l); err == nil {
			inv := v.inv()
			// A la historia, solo lo suyo (sin los que ahora ve el controlador: ahí gana él), y solo cierra lo suyo
			for _, e := range v.s.WiFiDe(l.Cuando.Unix(), deTplink(x, v.Foto(), l.Cuando), func(_, ap string) bool { return ap == lectura.APTplink }) {
				v.avisos.Red(e)
			}
			m = map[string]float64{"tplink.medido": 1} // cuándo se midió el TP-Link: lo demás es hueco de sus clientes
			v.poner(func(f *Foto) { f.Tplink, f.TplinkLeido = &x, l.Cuando; tplinkEn(f, inv, l.Cuando) })
		}
	case lectura.Syslog:
		var x lectura.DatosSyslog
		if x, err = leer[lectura.DatosSyslog](l); err == nil {
			v.poner(func(f *Foto) { f.Syslog = &x })
			if x.Ajenos+x.Descartados > 0 { // what wasn't stored is said (audit 0.3)
				v.notar(l.Fuente, "fuente.syslog.descartados", "ajenos", x.Ajenos, "descartados", x.Descartados)
			} else {
				v.notar(l.Fuente, "")
			}
		}
	case lectura.Host:
		var x lectura.DatosHost
		if x, err = leer[lectura.DatosHost](l); err == nil {
			defer v.versiones(x.Versiones)
			x.Versiones = nil // van aparte: no son parte de esta lectura
			v.poner(func(f *Foto) { f.Host = &x })
			m = map[string]float64{}
			if x.Temperatura != nil {
				m["host.temperatura"] = *x.Temperatura
			}
			if x.BajoVoltaje != nil {
				m["host.bajo_voltaje"] = uno(*x.BajoVoltaje)
			}
		}
	case lectura.Camaras:
		var x []lectura.DatosCamara
		if x, err = leer[[]lectura.DatosCamara](l); err == nil {
			c := map[string]lectura.DatosCamara{}
			var vs []lectura.Version
			for _, k := range x {
				if k.Version != nil { // lo que dijo por ONVIF: a la ficha, no a la foto
					vs = append(vs, *k.Version)
					k.Version = nil
				}
				c[k.Flujo] = k
			}
			v.poner(func(f *Foto) { f.Camaras = c })
			v.versiones(vs)
		}
	}
	if err != nil || len(m) == 0 {
		return err
	}
	if err := v.s.Metricas(ts, m); err != nil { // error de programación, no del lote
		v.log.Error("métricas", "fuente", l.Fuente, "error", err)
	}
	return nil
}

func (v *Vivo) aplicarSwitch(l lectura.Lote, ts int64) (map[string]float64, error) {
	d, err := leer[lectura.DatosSwitch](l)
	if err != nil {
		return nil, err
	}
	elegirIPs(&d, v.inv())
	defer v.versiones(d.Versiones)
	d.Versiones = nil
	seguidas := map[string]bool{}
	for _, e := range v.inv().Presencia() {
		for _, m := range e.MACs() {
			seguidas[m] = true
		}
	}
	inv := v.inv()
	puerto, _ := deducirTplink(&d, v.Foto().Tplink, inv)
	for _, e := range v.s.Switch(ts, d.Puertos, puerto, func(m string) bool { return seguidas[m] }) { // 0.1: sin puerto fijo; el deducido del TP-Link, si lo hay
		v.avisos.Red(e)
	}
	v.poner(func(f *Foto) { f.Switch, f.SwitchLeido = &d, l.Cuando; tplinkEn(f, inv, l.Cuando) })
	v.avisos.Trafico(l.Cuando, d.Puertos)
	m := map[string]float64{}
	for k, x := range map[string]*float64{"sw.temperatura": d.Temperatura, "sw.cpu": d.CPU, "sw.poe_w": d.PoEUsadoW} {
		if x != nil {
			m[k] = *x
		}
	}
	for _, p := range d.Puertos {
		if p.PoE != nil {
			m["sw."+p.Puerto+".poe_uso_w"] = p.PoE.Watts
		}
	}
	return m, nil
}

// aplicarOtroSwitch: lo mismo que el principal, con sus puertos guardados como «<clave> <puerto>» y métricas sw-<clave>.…; sin puerto
// del TP-Link (la presencia es del principal).
func (v *Vivo) aplicarOtroSwitch(clave string, l lectura.Lote, ts int64) (map[string]float64, error) {
	d, err := leer[lectura.DatosSwitch](l)
	if err != nil {
		return nil, err
	}
	elegirIPs(&d, v.inv())
	defer v.versiones(d.Versiones)
	d.Versiones = nil
	internos := make([]lectura.Puerto, len(d.Puertos))
	for i, p := range d.Puertos {
		p.Puerto = lectura.PuertoInterno(clave, p.Puerto)
		internos[i] = p
	}
	for _, e := range v.s.Switch(ts, internos, "", func(string) bool { return false }) {
		v.avisos.Red(e)
	}
	v.poner(func(f *Foto) {
		f.Otros = maps.Clone(f.Otros)
		if f.Otros == nil {
			f.Otros = map[string]OtroSwitch{}
		}
		f.Otros[clave] = OtroSwitch{&d, l.Cuando}
	})
	if v.avisos.TraficoDe != nil {
		v.avisos.TraficoDe(clave, l.Cuando, d.Puertos)
	}
	pre := "sw-" + clave + "."
	m := map[string]float64{}
	for k, x := range map[string]*float64{"temperatura": d.Temperatura, "cpu": d.CPU, "poe_w": d.PoEUsadoW} {
		if x != nil {
			m[pre+k] = *x
		}
	}
	for _, p := range d.Puertos {
		if p.PoE != nil {
			m[pre+p.Puerto+".poe_uso_w"] = p.PoE.Watts
		}
	}
	return m, nil
}

// elegirIPs: de las varias que puede tener una MAC vale la que debe tener, si está; lo que no es de la casa no es de nadie.
func elegirIPs(d *lectura.DatosSwitch, inv *inventario.Foto) {
	for m, ip := range d.ARP {
		l := d.IPs[m]
		if len(l) == 0 {
			l = []string{ip}
		}
		l = slices.DeleteFunc(slices.Clone(l), func(x string) bool { return !inv.DeCasa(x) })
		delete(d.IPs, m)
		switch esperada := inv.Esperada(m); {
		case len(l) == 0:
			delete(d.ARP, m)
			continue
		case slices.Contains(l, esperada):
			d.ARP[m] = esperada
		case !slices.Contains(l, ip):
			d.ARP[m] = l[len(l)-1]
		}
	}
	for i := range d.Puertos {
		for j := range d.Puertos[i].MACs {
			x := &d.Puertos[i].MACs[j]
			if x.IP != "" && !inv.DeCasa(x.IP) {
				x.IP = ""
			}
			if ip := d.ARP[x.MAC]; ip != "" {
				x.IP = ip
			}
		}
	}
}

// OtraIP: está en la red ahora mismo, pero con una IP distinta de la que debe tener.
func (f Foto) OtraIP(e *inventario.Equipo) (otra, debe string) {
	for _, i := range e.Interfaces {
		if i.MAC == nil || i.IPEsperada == nil {
			continue
		}
		for _, c := range f.Clientes() {
			if c.MAC == *i.MAC && c.IP != "" && c.IP != *i.IPEsperada {
				return c.IP, *i.IPEsperada
			}
		}
		for _, p := range f.Puertos() { // la tabla ARP recuerda horas; la de MAC, minutos: solo esta dice que está
			for _, m := range p.MACs {
				if m.MAC == *i.MAC && m.IP != "" && m.IP != *i.IPEsperada {
					return m.IP, *i.IPEsperada
				}
			}
		}
	}
	return "", ""
}

func (v *Vivo) aplicarWiFi(l lectura.Lote, ts int64) (map[string]float64, error) {
	d, err := leer[lectura.DatosWiFi](l)
	if err != nil {
		return nil, err
	}
	for _, c := range d.Clientes {
		if !lectura.MACValida(c.MAC) {
			return nil, fallo.Invalido("datos", "Cliente inválido")
		}
	}
	for i, inv := 0, v.inv(); i < len(d.Clientes); i++ {
		if !inv.DeCasa(d.Clientes[i].IP) {
			d.Clientes[i].IP = ""
		}
	}
	defer v.versiones(d.Versiones)
	d.Versiones = nil
	f := v.Foto()
	// Solo cierra lo suyo; quien se fue del controlador y ahora lo ve el TP-Link lo pasa la vuelta del TP-Link (sin salida)
	suyo := func(mac, ap string) bool { return ap != lectura.APTplink && !enTplink(f, mac, l.Cuando) }
	for _, e := range v.s.WiFiDe(ts, d.Clientes, suyo) {
		v.avisos.Red(e)
	}
	v.poner(func(f *Foto) { f.WiFi, f.WiFiLeido = &d, l.Cuando })
	m := map[string]float64{}
	for _, a := range d.APs {
		n := 0
		for _, c := range d.Clientes {
			if c.AP == a.Nombre {
				n++
			}
		}
		k := "ap." + strings.ReplaceAll(a.Nombre, ".", "-") // el punto separa las partes de la clave
		m[k+".clientes"] = float64(n)
		for _, r := range a.Radios {
			if r.Encendido && r.UsoCanal != nil && r.Banda != "?" {
				m[k+"."+strings.TrimSuffix(r.Banda, " GHz")+".uso_canal"] = float64(*r.UsoCanal)
			}
		}
	}
	return m, nil
}

func (v *Vivo) aplicarSondas(l lectura.Lote) (map[string]float64, error) {
	d, err := leer[[]lectura.Sonda](l)
	if err != nil {
		return nil, err
	}
	s, m, inv := map[string]lectura.Sonda{}, map[string]float64{}, v.inv()
	switch {
	case len(d) == 0:
		v.notar(l.Fuente, "fuente.sondas.nada")
	case len(d) == 1 && d[0].Equipo == lectura.SondaPuerta:
		v.notar(l.Fuente, "fuente.sondas.puerta", "ip", v.Foto().PuertaVista.String())
	default:
		v.notar(l.Fuente, "")
	}
	var puerta *lectura.Sonda
	for _, x := range d {
		if x.Equipo == lectura.SondaPuerta { // como un objetivo más: su pérdida y su latencia
			puerta = &x
			m["net.puerta.perdida"] = x.PerdidaPct
			if x.LatenciaMs != nil {
				m["net.puerta.latencia"] = *x.LatenciaMs
			}
			continue
		}
		e := inv.Equipo(x.Equipo)
		if e == nil { // se borró mientras se vigilaba
			continue
		}
		s[x.Equipo] = x
		if e.Vigilancia.Calidad {
			m["eq."+x.Equipo+".perdida"] = x.PerdidaPct
			if x.LatenciaMs != nil {
				m["eq."+x.Equipo+".latencia"] = *x.LatenciaMs
			}
		}
	}
	antes := v.Foto().SondaPuerta
	v.poner(func(f *Foto) { f.Sondas, f.SondaPuerta = s, puerta })
	if (antes == nil || antes.OK) != (puerta == nil || puerta.OK) { // cayó o volvió: la portada la cuenta como un equipo caído
		defer v.avisos.Cambio("resumen")
	}
	return m, nil
}

func (v *Vivo) aplicarInternet(l lectura.Lote, ts int64) (map[string]float64, error) {
	d, err := leer[lectura.DatosInternet](l)
	if err != nil {
		return nil, err
	}
	proveedor := !d.EnLinea && d.Modem
	v.mu.Lock()
	v.foto.Internet = &d
	seguida := v.caida != nil && ts-v.caida.Fin <= caidaHueco // sin lecturas en medio no se sabe si seguía
	if proveedor && !seguida {
		v.caida = &series.Caida{Inicio: ts, Fin: ts}
	} else if seguida && ts > v.caida.Fin {
		c := series.Caida{Inicio: v.caida.Inicio, Fin: ts}
		if c.Fin-c.Inicio >= caidaMin {
			v.s.PonerCaida(c)
		}
		v.caida = &c
	}
	if !proveedor {
		v.caida = nil
	}
	v.mu.Unlock()
	m := map[string]float64{"net.internet": uno(d.EnLinea), "net.modem": uno(d.Modem), "net.proveedor_falla": uno(proveedor)}
	if d.LatenciaMs != nil {
		m["net.latencia"] = *d.LatenciaMs
	}
	if d.PerdidaPct != nil {
		m["net.perdida"] = *d.PerdidaPct
	}
	v.avisos.Cambio("internet")
	return m, nil
}

// seguirEscucha corta la cuenta del silencio si la fuente de las PC no se oyó: el tiempo sin escuchar no es silencio de nadie.
func (v *Vivo) seguirEscucha(l lectura.Lote) {
	if l.Fuente != lectura.PC && l.Fuente != lectura.Agentes {
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	u := v.fuentes[l.Fuente].UltimaBuena
	if !l.ConDatos() || u != nil && l.Cuando.Sub(*u) > tarde*cada(l.CadaS) {
		if l.Fuente == lectura.PC {
			v.foto.PCsEscucha = map[string]time.Time{}
		} else {
			v.foto.AgentesDesde = time.Time{}
		}
	}
}

func (v *Vivo) listaAgentes() map[string]lectura.AgenteOrden {
	r := map[string]lectura.AgenteOrden{}
	if v.Agentes != nil {
		for _, o := range v.Agentes() {
			r[o.Usuario] = o
		}
	}
	return r
}

// OlvidarAgente: al revocar o dar de alta la credencial de un equipo, lo último que dijo el agente anterior ya no es de nadie.
func (v *Vivo) OlvidarAgente(equipo string) {
	v.poner(func(f *Foto) {
		if _, hay := f.Agentes[equipo]; hay {
			m := maps.Clone(f.Agentes)
			delete(m, equipo)
			f.Agentes = m
		}
	})
}

// aplicarAgentes: solo lo de usuarios con credencial vigente, puesto en el equipo de la credencial. CPU y RAM a la gráfica como las PC.
func (v *Vivo) aplicarAgentes(l []lectura.DatosAgente) map[string]float64 {
	quien, antes := v.listaAgentes(), v.Foto().Agentes
	nuevo, m := map[string]lectura.DatosAgente{}, map[string]float64{}
	var vers []lectura.Version
	for _, d := range l {
		o, hay := quien[d.Usuario]
		if !hay {
			continue
		}
		eq := o.Equipo
		d.Equipo = eq
		if o.Pendiente || d.Leido.Before(o.Desde) { // llegó antes del acuse de la credencial vigente: puede ser del revocado
			d = lectura.DatosAgente{Usuario: d.Usuario, Equipo: eq, Descartados: d.Descartados}
		}
		if a, hay := antes[eq]; hay && !o.Pendiente && !a.Leido.Before(o.Desde) && !d.Leido.After(a.Leido) { // nada nuevo (p. ej. el recolector se reinició): se queda lo último, con su cuenta
			a.Descartados = d.Descartados
			nuevo[eq] = a
			continue
		}
		nuevo[eq] = d
		if d.Leido.IsZero() {
			continue
		}
		if d.CPU != nil {
			m["pc."+eq+".cpu"] = *d.CPU
		}
		if d.RAM != nil {
			m["pc."+eq+".ram"] = *d.RAM
		}
		if d.SO != "" {
			vers = append(vers, lectura.Version{SO: d.SO, Fuente: lectura.PorAgente, Leido: d.Leido, Equipo: eq})
		}
	}
	v.poner(func(f *Foto) {
		f.Agentes = nuevo
		if f.AgentesDesde.IsZero() {
			f.AgentesDesde = v.ahora()
		}
	})
	v.versiones(vers)
	return m
}

// pcOlvidada: after this long without publishing, a computer leaves the live maps.
const pcOlvidada = 24 * time.Hour

func (v *Vivo) aplicarPC(x lectura.DatosPC) map[string]float64 {
	v.poner(func(f *Foto) {
		if _, hay := f.PCsEscucha[x.MAC]; !hay {
			f.PCsEscucha = maps.Clone(f.PCsEscucha)
			f.PCsEscucha[x.MAC] = v.ahora()
		}
	})
	if x.Leido.IsZero() {
		return nil
	}
	v.poner(func(f *Foto) {
		f.PCs, f.PCsEscucha = maps.Clone(f.PCs), maps.Clone(f.PCsEscucha)
		f.PCs[x.MAC] = x
		for m, d := range f.PCs { // one that hasn't said anything in a day leaves (audit 0.3: they stayed forever)
			if x.Leido.Sub(d.Leido) > pcOlvidada {
				delete(f.PCs, m)
				delete(f.PCsEscucha, m)
			}
		}
	})
	m := map[string]float64{}
	e := v.inv().DeMAC(x.MAC)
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
func Clave(n string) string {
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
func (v *Vivo) CaidaEnCurso() *series.Caida {
	v.mu.RLock()
	defer v.mu.RUnlock()
	if v.caida == nil || v.ahora().Unix()-v.caida.Fin > caidaHueco {
		return nil
	}
	c := *v.caida
	return &c
}

// IPDe es la IP de un equipo: la que debe tener, o si no tiene una fija la observada por su MAC. Verse en otra es un aviso, no otra dirección que vigilar.
func (v *Vivo) IPDe(e *inventario.Equipo) string {
	if ip := e.IPFija(); ip != "" {
		return ip
	}
	f, vistos := v.Foto(), v.s.Vistos()
	for _, m := range e.MACs() {
		for _, c := range f.Clientes() {
			if c.MAC == m && c.IP != "" {
				return c.IP
			}
		}
		if f.Switch != nil && f.Switch.ARP[m] != "" {
			return f.Switch.ARP[m]
		}
	}
	for _, m := range e.MACs() {
		if x := vistos[m]; x.IP != "" {
			return x.IP
		}
	}
	return ""
}

func (v *Vivo) ordenes() lectura.Ordenes {
	v.mu.RLock()
	vivo := v.enVivo
	v.mu.RUnlock()
	o := lectura.Ordenes{EnVivo: vivo, Objetivos: []lectura.Objetivo{}, Emisores: []lectura.Emisor{}, Camaras: []lectura.Camara{}}
	if v.Agentes != nil {
		o.Agentes = v.Agentes()
	}
	f := v.Foto()
	varios, hosts := len(f.Otros) > 0, hostsDeSwitches(f)
	for _, e := range v.inv().Vigentes() {
		ip := v.IPDe(e)
		if a, err := netip.ParseAddr(ip); err != nil || !a.Is4() || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() {
			continue
		}
		if t := e.Vigilancia.Tipo; t == "ping" || t == "tcp" {
			x := lectura.Objetivo{Equipo: e.ID, IP: ip, Tipo: t}
			if e.Vigilancia.Puerto != nil {
				x.Puerto = *e.Vigilancia.Puerto
			}
			o.Objetivos = append(o.Objetivos, x)
		}
		if e.RolRed.EmisorSyslog {
			o.Emisores = append(o.Emisores, lectura.Emisor{IP: ip, Nombre: emisorDe(e, varios, hosts)})
		}
		for _, x := range e.Flujos {
			c := lectura.Camara{Equipo: e.ID, IP: ip, Tipo: x.Tipo, Flujo: Flujo(e, x), SinSecreto: x.Secreto != "puesto"}
			if x.Canal != nil {
				c.Canal = *x.Canal
			}
			if x.Ruta != nil { // onvif y rtsp
				c.Ruta = *x.Ruta
			}
			if x.Puerto != nil {
				c.Puerto = *x.Puerto
			}
			if x.Perfil != nil {
				c.Perfil = *x.Perfil
			}
			o.Camaras = append(o.Camaras, c)
		}
	}
	if len(o.Objetivos) == 0 && f.PuertaVista.IsValid() { // 0.2: sin equipos que vigilar, la salud de la red es la puerta de enlace
		o.Objetivos = append(o.Objetivos, lectura.Objetivo{Equipo: lectura.SondaPuerta, IP: f.PuertaVista.String(), Tipo: "ping"})
	}
	return o
}

// hostsDeSwitches: dirección de cada switch leído → su clave.
func hostsDeSwitches(f Foto) map[string]string {
	r := map[string]string{}
	if f.Switch != nil && f.Switch.Host != "" {
		r[f.Switch.Host] = lectura.Principal
	}
	for c, o := range f.Otros {
		if o.Datos != nil && o.Datos.Host != "" {
			r[o.Datos.Host] = c
		}
	}
	return r
}

// claveDeEquipo: qué switch es un equipo del inventario. Si se lee uno solo, el principal (como siempre); si se leen varios, el que tiene
// su IP fija; vacío si no es ninguno.
func claveDeEquipo(e *inventario.Equipo, varios bool, hosts map[string]string) string {
	if !varios {
		return lectura.Principal
	}
	return hosts[e.IPFija()]
}

// emisorDe: la carpeta de syslog; la de un switch es su clave («switch» el principal, como siempre), o su nombre si no se lee.
func emisorDe(e *inventario.Equipo, varios bool, hosts map[string]string) string {
	if e.Tipo == "switch" {
		if c := claveDeEquipo(e, varios, hosts); c != "" {
			return c
		}
		return strings.Trim(Clave(e.Nombre), "-")
	}
	return Emisor(e)
}

// Emisor es la carpeta de syslog de un equipo: «switch» y «ewc» siguen siendo las de siempre.
func Emisor(e *inventario.Equipo) string {
	switch e.Tipo {
	case "switch":
		return "switch"
	case "controlador":
		return "ewc"
	}
	return strings.Trim(Clave(e.Nombre), "-")
}

// Flujo es el nombre de un flujo de video en go2rtc.
func Flujo(e *inventario.Equipo, f inventario.Flujo) string {
	if f.Canal != nil {
		return fmt.Sprintf("%s-%d", e.ID, *f.Canal)
	}
	return e.ID
}

// Vigilar recalcula el estado de cada equipo y avisa los cambios.
func (v *Vivo) Vigilar() {
	inv := v.inv()
	f := v.Foto()
	fuentes := map[string]Fuente{}
	for _, x := range v.Fuentes() {
		fuentes[x.ID] = x
	}
	type cambio struct {
		id string
		e  series.Estado
	}
	var cambios []cambio
	v.mu.Lock()
	for _, e := range inv.Vigentes() {
		n := estadoDe(e, f, fuentes, v.ahora())
		if a, hay := v.estados[e.ID]; !hay && n == "desconocido" || hay && a.Estado == n {
			continue
		}
		x := series.Estado{Estado: n, Desde: v.ahora().Unix()}
		v.estados[e.ID] = x
		cambios = append(cambios, cambio{e.ID, x})
	}
	v.mu.Unlock()
	for _, c := range cambios {
		v.s.PonerEstado(c.id, c.e)
		v.avisos.Estado(c.id, c.e.Estado, time.Unix(c.e.Desde, 0).UTC())
	}
	if len(cambios) > 0 {
		v.avisos.Cambio("resumen")
	}
}

func estadoDe(e *inventario.Equipo, f Foto, fuentes map[string]Fuente, ahora time.Time) string {
	fresca := func(id string) bool { x, hay := fuentes[id]; return hay && x.Estado != "caido" }
	apagado := "caido"
	if e.Vigilancia.SeApagaAProposito {
		apagado = "aviso"
	}
	enLinea := func() string {
		s, hay := f.Sondas[e.ID]
		switch {
		case !hay || !fresca(lectura.Sondas):
			return "desconocido"
		case !s.OK:
			if otra, _ := f.OtraIP(e); otra != "" {
				return "aviso" // está, pero no donde debe
			}
			return apagado
		case e.Vigilancia.Calidad && (s.PerdidaPct > perdidaMax || s.LatenciaMs != nil && *s.LatenciaMs > latenciaMax):
			return "aviso"
		}
		return "ok"
	}
	if _, tiene := f.Agentes[e.ID]; tiene && e.Regla() == "en_linea" && e.Vigilancia.Tipo == "fuente" { // un servidor con agente
		return estadoAgente(e, f, fresca(lectura.Agentes), apagado, ahora)
	}
	switch e.Regla() {
	case "fijo":
		return "ok"
	case "internet":
		sigue := f.Internet == nil || f.Internet.PerdidaRecientePct == nil || *f.Internet.PerdidaRecientePct > 0 // el porcentaje tarda 10 min en olvidar un corte; el estado, 3
		switch i := f.Internet; {
		case i == nil || !fresca(lectura.Internet):
			return "desconocido"
		case !i.EnLinea:
			return "caido"
		case i.PerdidaPct != nil && *i.PerdidaPct > perdidaMax && sigue || i.LatenciaMs != nil && *i.LatenciaMs > latenciaMax:
			return "aviso"
		}
		return "ok"
	case "switch":
		n := enLinea()
		if n == "caido" || n == "desconocido" {
			return n
		}
		c := claveDeEquipo(e, len(f.Otros) > 0, hostsDeSwitches(f)) // con varios, la lectura del suyo
		if x, _ := f.DeSwitch(c); x == nil || fuentes[lectura.FuenteSwitch(c)].Estado == "caido" || x.CPU != nil && *x.CPU > cpuMax || x.Temperatura != nil && *x.Temperatura > tempMax {
			return "aviso"
		}
		return n
	case "camaras":
		if !fresca(lectura.Camaras) || len(e.Flujos) == 0 {
			return "desconocido"
		}
		mal := 0
		for _, x := range e.Flujos {
			if !f.Camaras[Flujo(e, x)].OK {
				mal++
			}
		}
		switch mal {
		case 0:
			return "ok"
		case len(e.Flujos):
			return "caido"
		}
		return "aviso"
	case "computadora":
		if n := estadoAgente(e, f, fresca(lectura.Agentes), apagado, ahora); n != "desconocido" {
			return n
		}
		x, hay := f.PC(e)
		desde, seEscucha := f.escucha(e)
		switch {
		case !fresca(lectura.PC): // sin quien escuche no se sabe
			return "desconocido"
		case hay && ahora.Sub(x.Leido) <= pcCallada:
			if x.SSH != nil && !*x.SSH {
				return "aviso"
			}
			return "ok"
		case seEscucha && ahora.Sub(desde) > pcCallada && e.Vigilancia.Tipo != "ninguna":
			return apagado
		}
		return "desconocido"
	case "impresora": // nunca es crítica
		if n := enLinea(); n != "ok" {
			if n == "desconocido" {
				return n
			}
			return "aviso"
		}
		if f.Impresora == nil || fuentes[lectura.Impresora].Estado == "caido" || f.Impresora.Estado == "detenida" {
			return "aviso"
		}
		return "ok"
	}
	if t := e.Vigilancia.Tipo; t != "ping" && t != "tcp" {
		return "desconocido"
	}
	return enLinea()
}

// estadoAgente: callado más de pcCallada mientras se escucha, apagado; un servicio vigilado que no corre, aviso.
func estadoAgente(e *inventario.Equipo, f Foto, fresca bool, apagado string, ahora time.Time) string {
	d, tiene := f.Agentes[e.ID]
	switch {
	case !tiene || !fresca:
		return "desconocido"
	case !d.Leido.IsZero() && ahora.Sub(d.Leido) <= pcCallada:
		for _, s := range d.Servicios {
			if !s.Activo && slices.Contains(e.Ficha.Servicios, s.Nombre) {
				return "aviso"
			}
		}
		return "ok"
	case !f.AgentesDesde.IsZero() && ahora.Sub(f.AgentesDesde) > pcCallada && e.Vigilancia.Tipo != "ninguna":
		return apagado
	}
	return "desconocido"
}

// Olvidar el estado de equipos que ya no existen.
func (v *Vivo) Olvidar() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	inv := v.inv()
	if inv == nil {
		return errors.New("sin inventario")
	}
	for id := range v.estados {
		if inv.Equipo(id) == nil {
			delete(v.estados, id)
		}
	}
	return nil
}

// ssidLimpio: without control characters or broken UTF-8, and at most 32 bytes, an SSID's limit (whole characters).
func ssidLimpio(s string) string {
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
func (v *Vivo) notar(fuente, clave string, datos ...any) {
	v.mu.Lock()
	defer v.mu.Unlock()
	f := v.fuentes[fuente]
	f.Nota, f.NotaDatos = clave, datos
	v.fuentes[fuente] = f
}
