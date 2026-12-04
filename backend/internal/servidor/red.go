package servidor

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/google/uuid"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/cisco"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/syslogred"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/wifi"
)

func calidad(rssi int) string { return wifi.Calidad(float64(rssi)) }

// enlaceVivo es un enlace con lo que se sabe de él ahora.
type enlaceVivo struct {
	inventario.Enlace
	mbps            *int
	entrada, salida *int64 // del puerto del switch
}

// enlaces hechos a mano más los que la red descubre: quién está en qué AP y en qué puerto.
func (s *Servidor) enlaces() []enlaceVivo {
	inv, f := s.Inventario.Foto(), s.Vivo.Foto()
	var r []enlaceVivo
	unidos := map[[2]string]int{}
	par := func(a, b string) [2]string {
		if a > b {
			a, b = b, a
		}
		return [2]string{a, b}
	}
	for _, e := range inv.Enlaces {
		a, b := inv.Equipo(e.A.Equipo), inv.Equipo(e.B.Equipo)
		if a == nil || b == nil || a.Etapa == inventario.Retirado || b.Etapa == inventario.Retirado {
			continue
		}
		unidos[par(a.ID, b.ID)] = len(r)
		r = append(r, enlaceVivo{Enlace: e})
	}
	descubrir := func(a, b *inventario.Equipo, puerto *string, tipo string, mbps int, p *lectura.Puerto) {
		if a == nil || b == nil || a == b {
			return
		}
		k := par(a.ID, b.ID)
		i, hay := unidos[k]
		if !hay {
			i = len(r)
			unidos[k] = i
			r = append(r, enlaceVivo{Enlace: inventario.Enlace{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte("tonatiuh enlace "+k[0]+k[1])).String(),
				A: inventario.Extremo{Equipo: a.ID}, B: inventario.Extremo{Equipo: b.ID, Puerto: puerto}, Tipo: tipo, Origen: "descubierto"}})
		}
		if mbps > 0 {
			r[i].mbps = &mbps
		}
		if p != nil {
			r[i].entrada, r[i].salida = p.EntradaBps, p.SalidaBps
		}
	}
	sw := inv.DeTipo("switch")
	for _, p := range f.Puertos() {
		if p.Vecino != nil {
			descubrir(inv.DeAP(cisco.NombreAP(p.Vecino.Nombre)), sw, &p.Puerto, "cable", p.Mbps, &p)
			continue
		}
		var dueno *inventario.Equipo // un router en el puerto: lo demás cuelga de él
		for _, m := range p.MACs {
			if e := inv.DeMAC(m.MAC); e != nil && (e.Tipo == "router" || e.Tipo == "modem" || len(p.MACs) == 1) {
				dueno = e
			}
		}
		descubrir(dueno, sw, &p.Puerto, "cable", p.Mbps, &p)
		for _, m := range p.MACs {
			if e := inv.DeMAC(m.MAC); e != nil && e != dueno && dueno != nil && dueno.Tipo == "router" {
				descubrir(e, dueno, nil, "logico", 0, nil)
			}
		}
	}
	for _, c := range f.Clientes() {
		descubrir(inv.DeMAC(c.MAC), inv.DeAP(c.AP), nil, "wifi", c.Mbps, nil)
	}
	return r
}

func enlace(e enlaceVivo) api.Enlace {
	r := api.Enlace{Id: uid(e.ID), Tipo: api.EnlaceTipo(e.Tipo), Origen: api.EnlaceOrigen(e.Origen), Mbps: e.mbps}
	r.A.Equipo, r.A.Puerto, r.B.Equipo, r.B.Puerto = uid(e.A.Equipo), e.A.Puerto, uid(e.B.Equipo), e.B.Puerto
	return r
}

func (s *Servidor) diagrama(d inventario.Diagrama) (api.Diagrama, error) {
	inv := s.Inventario.Foto()
	r, err := pasar[api.Diagrama](map[string]any{"id": d.ID, "titulo": d.Titulo, "revision": d.Revision, "nodos": inv.Visibles(d), "grupos": d.Grupos, "enlaces": []string{}})
	if err != nil {
		return r, err
	}
	if r.Grupos == nil {
		r.Grupos = []api.Grupo{}
	}
	dentro := map[string]bool{}
	for _, n := range inv.Visibles(d) {
		dentro[n.Equipo] = true
	}
	if d.ID == inventario.Principal {
		g := s.comunes(d, inv)
		r.Grupos = append(r.Grupos, g)
		for _, e := range *g.Equipos { // 1.20: los del automático también están en el diagrama, con sus enlaces
			dentro[e.String()] = true
		}
	}
	for _, e := range s.enlaces() {
		if dentro[e.A.Equipo] && dentro[e.B.Equipo] {
			r.Enlaces = append(r.Enlaces, enlace(e))
		}
	}
	return r, nil
}

// cabeEnComunes (1.20): personal, o «otro» que lo último que lo vio fue el Wi-Fi (del controlador o del TP-Link).
func (s *Servidor) cabeEnComunes(e *inventario.Equipo) bool {
	if slices.Contains(inventario.Personales, e.Tipo) {
		return true
	}
	return e.Tipo == "otro" && slices.ContainsFunc(e.MACs(), func(m string) bool {
		v, hay := s.Series.Visto(m)
		return hay && (strings.HasPrefix(v.Donde, "AP ") || v.Donde == lectura.ViaTplink)
	})
}

// comunes (1.20): el grupo automático. Los equipos vigentes sin nodo que son personales, o «otro» vistos por Wi-Fi, por nombre;
// debajo de los grupos del dueño, a lo ancho de su franja; el alto lo pone el frontend con su rejilla.
func (s *Servidor) comunes(d inventario.Diagrama, inv *inventario.Foto) api.Grupo {
	con := map[string]bool{}
	for _, n := range d.Nodos {
		con[n.Equipo] = true
	}
	var l []*inventario.Equipo
	for _, e := range inv.Equipos {
		if e.Etapa != inventario.Retirado && !con[e.ID] && s.cabeEnComunes(e) {
			l = append(l, e)
		}
	}
	slices.SortFunc(l, func(a, b *inventario.Equipo) int {
		return cmp.Or(strings.Compare(a.Nombre, b.Nombre), strings.Compare(a.ID, b.ID))
	})
	equipos := []openapi_types.UUID{}
	for _, e := range l {
		equipos = append(equipos, uid(e.ID))
	}
	g, si := api.Grupo{Id: uid(inventario.Comunes), Titulo: "Dispositivos comunes", Color: "#e5e7eb", Ancho: 400, Automatico: new(true), Equipos: &equipos,
		Textos: enAPI(textos.Textos{"titulo": textos.T("diagrama.grupo.comunes")})}, false
	var x0, x1 float64
	for _, x := range d.Grupos {
		if !si {
			x0, x1, si = x.X, x.X+x.Ancho, true
		}
		x0, x1 = min(x0, x.X), max(x1, x.X+x.Ancho)
		g.Y = max(g.Y, float32(x.Y+x.Alto+40))
	}
	if si {
		g.X, g.Ancho = float32(x0), float32(max(400, x1-x0))
	}
	return g
}

func (s *Servidor) Diagrama(_ context.Context, q api.DiagramaRequestObject) (api.DiagramaResponseObject, error) {
	d, hay := s.Inventario.Foto().Diagramas[q.Diagrama]
	if !hay && q.Diagrama == inventario.Principal { // aún sin equipos
		d, hay = inventario.Diagrama{ID: inventario.Principal, Titulo: "Red de la casa", Nodos: []inventario.Nodo{}, Grupos: []inventario.Grupo{}}, true
	}
	if !hay {
		return nil, fallo.NoExiste("Ese diagrama no existe").T("error.diagrama.no_existe")
	}
	r, err := s.diagrama(d)
	return api.Diagrama200JSONResponse(r), err
}

func (s *Servidor) GuardarDiagrama(ctx context.Context, q api.GuardarDiagramaRequestObject) (api.GuardarDiagramaResponseObject, error) {
	// 1.20: el automático no se guarda (ni lo que solo es suyo: automatico, equipos, textos)
	q.Body.Grupos = slices.DeleteFunc(q.Body.Grupos, func(g api.Grupo) bool {
		return g.Id.String() == inventario.Comunes || g.Automatico != nil && *g.Automatico
	})
	for i := range q.Body.Grupos {
		q.Body.Grupos[i].Automatico, q.Body.Grupos[i].Equipos, q.Body.Grupos[i].Textos = nil, nil, nil
	}
	x, err := pasar[struct {
		Revision int                `json:"revision"`
		Nodos    []inventario.Nodo  `json:"nodos"`
		Grupos   []inventario.Grupo `json:"grupos"`
	}](q.Body)
	if err != nil {
		return nil, err
	}
	// un nodo dejado en el automático no se guarda y el equipo vuelve a él; si no cabe ahí, nada se guarda (1.20)
	for _, n := range x.Nodos {
		if e := s.Inventario.Foto().Equipo(n.Equipo); n.Grupo != nil && *n.Grupo == inventario.Comunes && (e == nil || !s.cabeEnComunes(e)) {
			return nil, fallo.Invalido("solo_comunes", "Ese grupo se llena solo con equipos personales (y los sin clasificar que se ven por Wi-Fi)").T("error.diagrama.solo_comunes")
		}
	}
	x.Nodos = slices.DeleteFunc(x.Nodos, func(n inventario.Nodo) bool { return n.Grupo != nil && *n.Grupo == inventario.Comunes })
	d, err := s.Inventario.GuardarDiagrama(ctx, s.actor(ctx), q.Diagrama, x.Revision, x.Nodos, x.Grupos)
	if f := fallo.De(err); f != nil && f.Codigo == "revision" {
		actual, e := s.diagrama(s.Inventario.Foto().Diagramas[q.Diagrama])
		if e != nil {
			return nil, e
		}
		return nil, f.Con(map[string]any{"actual": actual})
	}
	if err != nil {
		return nil, err
	}
	r, err := s.diagrama(d)
	return api.GuardarDiagrama200JSONResponse(r), err
}

func deEnlace(n api.EnlaceNuevo) inventario.Enlace {
	return inventario.Enlace{A: inventario.Extremo{Equipo: n.A.Equipo.String(), Puerto: n.A.Puerto}, B: inventario.Extremo{Equipo: n.B.Equipo.String(), Puerto: n.B.Puerto}, Tipo: string(n.Tipo)}
}

func (s *Servidor) CrearEnlace(ctx context.Context, q api.CrearEnlaceRequestObject) (api.CrearEnlaceResponseObject, error) {
	e, err := s.Inventario.CrearEnlace(ctx, s.actor(ctx), deEnlace(*q.Body))
	return api.CrearEnlace201JSONResponse(enlace(enlaceVivo{Enlace: e})), err
}

func (s *Servidor) EditarEnlace(ctx context.Context, q api.EditarEnlaceRequestObject) (api.EditarEnlaceResponseObject, error) {
	e, err := s.Inventario.EditarEnlace(ctx, s.actor(ctx), q.Enlace, deEnlace(*q.Body))
	return api.EditarEnlace200JSONResponse(enlace(enlaceVivo{Enlace: e})), err
}

func (s *Servidor) BorrarEnlace(ctx context.Context, q api.BorrarEnlaceRequestObject) (api.BorrarEnlaceResponseObject, error) {
	return api.BorrarEnlace204Response{}, s.Inventario.BorrarEnlace(ctx, s.actor(ctx), q.Enlace)
}

// ── Wi-Fi ───────────────────────────────────────────────────────────────────

func (s *Servidor) clientes(l []lectura.Cliente) []api.ClienteWifi {
	r := []api.ClienteWifi{}
	for _, c := range l {
		r = append(r, s.cliente(c))
	}
	return r
}

// paraPared: la misma regla que la ficha (revisión de 1.17): la pared no recibe IP, VLAN ni autenticación de un cliente.
func paraPared(ctx context.Context, r []api.ClienteWifi) []api.ClienteWifi {
	if de(ctx).ses.Rol == sesiones.Pared {
		for i := range r {
			r[i].Ip, r[i].Vlan, r[i].Autenticacion = nil, nil, nil
		}
	}
	return r
}

func (s *Servidor) ClientesWifi(ctx context.Context, q api.ClientesWifiRequestObject) (api.ClientesWifiResponseObject, error) {
	f := s.Vivo.Foto()
	tplink := f.Tplink != nil && s.c.Ahora().Sub(f.TplinkLeido) <= 2*cadaTplink
	if f.WiFi == nil && !tplink { // sin el EWC, los del TP-Link salen igual (el estado de la fuente ewc dice lo demás)
		return nil, sinDatos("del Wi-Fi", "error.sin_datos.wifi")
	}
	l := f.Clientes()
	if q.Params.Ap != nil {
		l = slices.DeleteFunc(slices.Clone(l), func(c lectura.Cliente) bool { return !strings.EqualFold(c.AP, *q.Params.Ap) })
	}
	r := s.clientes(l)
	if tplink && (q.Params.Ap == nil || strings.EqualFold(*q.Params.Ap, apTplink)) {
		for _, c := range f.Tplink.Clientes {
			if !slices.ContainsFunc(l, func(x lectura.Cliente) bool { return x.MAC == c.MAC }) { // si el controlador también lo ve, gana él
				r = append(r, s.clienteTplink(c, f.TplinkLeido))
			}
		}
	}
	return api.ClientesWifi200JSONResponse(paraPared(ctx, r)), nil
}

func (s *Servidor) SinIdentificar(ctx context.Context, _ api.SinIdentificarRequestObject) (api.SinIdentificarResponseObject, error) {
	if s.Vivo.Foto().WiFi == nil {
		return nil, sinDatos("del Wi-Fi", "error.sin_datos.wifi")
	}
	return api.SinIdentificar200JSONResponse(paraPared(ctx, s.clientes(s.informe().SinIdentificar(s.Vivo.Foto().Clientes())))), nil
}

// mensajes de syslog de los últimos días con alguno de los patrones; descomprimir cuesta, se comparte entre quienes miran.
func (s *Servidor) mensajes(ctx context.Context, dias int, patrones ...string) ([]syslogred.Mensaje, error) {
	return recordar(&s.memo, "syslog "+strconv.Itoa(dias)+strings.Join(patrones, "|"), 2*time.Minute, func() ([]syslogred.Mensaje, error) {
		h := s.c.Ahora().In(s.c.Zona)
		return syslogred.Entre(context.WithoutCancel(ctx), s.c.Syslog, h.AddDate(0, 0, -dias), h, patrones...)
	})
}

func (s *Servidor) Aps(ctx context.Context, _ api.ApsRequestObject) (api.ApsResponseObject, error) {
	if s.Vivo.Foto().WiFi == nil {
		return nil, sinDatos("del Wi-Fi", "error.sin_datos.wifi")
	}
	m, err := s.mensajes(ctx, 30, informes.PatronDominio)
	if err != nil {
		return nil, err
	}
	motivos, inv, f := informes.MotivosApagado(m), s.Inventario.Foto(), s.Vivo.Foto()
	r := api.Aps200JSONResponse{}
	for _, a := range f.APs() {
		x := map[string]any{"nombre": a.Nombre, "equipo": idEquipo(inv.DeAP(a.Nombre)), "modelo": a.Modelo, "ip": a.IP, "calidad": "sin_clientes", "senalPromedio": nil}
		n, medidos, suma := 0, 0, 0
		for _, c := range f.Clientes() {
			if c.AP == a.Nombre {
				n++
				if c.ConSenal() {
					medidos++
					suma += c.RSSI
				}
			}
		}
		x["clientes"] = n
		if n > 0 {
			x["calidad"] = "sin_senal"
		}
		if medidos > 0 {
			p := int(math.Round(float64(suma) / float64(medidos)))
			x["senalPromedio"], x["calidad"] = p, calidad(p)
		}
		var rad []map[string]any
		for _, y := range a.Radios {
			var motivo *string
			var tt textos.Textos
			if t, hay := motivos[strings.ReplaceAll(a.MACRadio, ":", "")]; !y.Encendido && hay {
				motivo, tt = &t.Dicho, textos.Textos{"motivoApagado": t.Texto}
			}
			rad = append(rad, map[string]any{"textos": enAPI(tt), "banda": y.Banda, "canal": y.Canal, "anchoMhz": y.AnchoMHz, "encendido": y.Encendido, "usoCanal": y.UsoCanal, "estaciones": y.Estaciones, "motivoApagado": motivo})
		}
		if x["radios"] = rad; rad == nil {
			x["radios"] = []string{}
		}
		y, err := pasar[api.Ap](x)
		if err != nil {
			return nil, err
		}
		r = append(r, y)
	}
	return r, nil
}

func (s *Servidor) Vecinos(context.Context, api.VecinosRequestObject) (api.VecinosResponseObject, error) {
	f, inv := s.Vivo.Foto(), s.Inventario.Foto()
	if f.VecinosLeido.IsZero() {
		return nil, sinDatos("de las redes vecinas", "error.sin_datos.vecinas")
	}
	nombres := map[string]string{}
	for _, e := range inv.Vigentes() {
		for _, m := range e.MACs() {
			nombres[m] = inv.Nombre(m)
		}
	}
	v, c, sug := wifi.Vecinos(f.Vecinos, f.APs(), nombres)
	m := map[string]any{"leido": noCero(f.VecinosLeido)}
	lv, lc, ls := []map[string]any{}, []map[string]any{}, []map[string]any{}
	for _, x := range v {
		lv = append(lv, map[string]any{"mac": x.MAC, "ssid": x.SSID, "rssi": x.RSSI, "ap": x.AP, "banda": x.Banda, "canal": x.Canal, "propio": x.Propio})
	}
	for _, x := range c {
		lc = append(lc, map[string]any{"banda": x.Banda, "canal": x.Canal, "redes": x.Redes, "masFuerte": x.MasFuerte})
	}
	for _, x := range sug {
		ls = append(ls, map[string]any{"ap": x.AP, "canal": x.Canal, "sugerido": x.Sugerido, "carga": x.Carga})
	}
	m["vecinos"], m["canales"], m["sugerencias"] = lv, lc, ls
	return pasar[api.Vecinos200JSONResponse](m)
}

func anillos(inv *inventario.Foto, l []wifi.Anillo) []api.Anillo {
	r := []api.Anillo{}
	for _, a := range l {
		r = append(r, api.Anillo{Mac: a.MAC, Equipo: idEquipo(inv.DeMAC(a.MAC)), Ap: a.AP, DCm: float32(a.D), DMinCm: float32(a.DMin), DMaxCm: float32(a.DMax), RealCm: f32(a.Real)})
	}
	return r
}

// mediana de la última hora: una lectura sola brinca varios dB.
func (s *Servidor) mediana(ctx context.Context) func(lectura.Cliente) float64 {
	fin := s.c.Ahora().Unix() + 1
	return func(c lectura.Cliente) float64 {
		tr, err := s.Series.DeCliente(ctx, c.MAC, fin-3600, fin)
		if err != nil || len(tr) == 0 {
			return float64(c.RSSI)
		}
		tr = slices.DeleteFunc(tr, func(t series.TramoWiFi) bool { return !t.ConSenal() })
		slices.SortFunc(tr, func(a, b series.TramoWiFi) int { return a.RSSI - b.RSSI })
		var total, va int64
		for _, t := range tr {
			total += t.Segundos(fin-3600, fin)
		}
		for _, t := range tr {
			if va += t.Segundos(fin-3600, fin); 2*va >= total {
				return float64(t.RSSI)
			}
		}
		return float64(c.RSSI)
	}
}

func (s *Servidor) MapaDistancia(ctx context.Context, _ api.MapaDistanciaRequestObject) (api.MapaDistanciaResponseObject, error) {
	if s.Vivo.Foto().WiFi == nil {
		return nil, sinDatos("del Wi-Fi", "error.sin_datos.wifi")
	}
	inv := s.Inventario.Foto()
	aps, an := wifi.Mapa(inv, s.Vivo.Foto().Clientes(), s.mediana(ctx))
	la := []map[string]any{}
	for _, a := range aps {
		la = append(la, map[string]any{"ap": a.AP, "lugar": lugar(&a.Lugar), "p0": a.P0, "n": a.N, "fuente": a.Fuente})
	}
	return pasar[api.MapaDistancia200JSONResponse](map[string]any{"aps": la, "anillos": anillos(inv, an)})
}

// ── switch ──────────────────────────────────────────────────────────────────

// puertoAPI de un switch; los protegidos son del principal (a los demás no se les escribe).
func (s *Servidor) puertoAPI(clave string, p lectura.Puerto) (api.Puerto, error) {
	inv := s.Inventario.Foto()
	macs := []map[string]any{}
	for _, m := range p.MACs {
		macs = append(macs, map[string]any{"mac": m.MAC, "equipo": idEquipo(inv.DeMAC(m.MAC)), "ip": texto(m.IP)})
	}
	x := map[string]any{"puerto": p.Puerto, "descripcion": p.Descripcion, "estado": p.Estado, "mbps": p.Mbps, "duplex": p.Duplex, "vlan": p.VLAN, "troncal": p.Troncal, "entradaBps": p.EntradaBps,
		"salidaBps": p.SalidaBps, "errores": p.Errores, "descartes": p.Descartes, "poe": p.PoE, "vecino": p.Vecino, "macs": macs, "cambioHaceS": p.CambioHaceS, "protegido": nil,
		"lento": p.Estado == "arriba" && p.Mbps > 0 && p.Mbps < 1000}
	if r, hay := s.Acciones.ProtegidosDe(clave)[p.Puerto]; hay {
		b := r.Bloquea
		if b == nil {
			b = []string{}
		}
		x["protegido"] = map[string]any{"bloquea": b, "aviso": r.Aviso}
	}
	return pasar[api.Puerto](x)
}

func (s *Servidor) Switch(ctx context.Context, q api.SwitchRequestObject) (api.SwitchResponseObject, error) {
	clave, err := s.claveSwitch(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	d, leido := s.Vivo.Foto().DeSwitch(clave)
	r := api.Switch200JSONResponse{Puertos: []api.Puerto{}, Vlans: []int{}, Leido: noCero(leido)}
	if clave == principal { // sin guardar lo sabe el ejecutor, y solo escribe en el principal
		if r.SinGuardar, err = s.Acciones.SinGuardar(ctx); err != nil {
			return nil, err
		}
	}
	for _, x := range s.Vivo.Fuentes() {
		if x.ID == lectura.FuenteSwitch(clave) {
			r.Error = x.Error
		}
	}
	if d == nil {
		return nil, sinDatos("del switch", "error.sin_datos.switch")
	}
	r.Temperatura, r.Cpu, r.PoeUsadoW, r.PoePresupuestoW, r.EncendidoS, r.StpCambios = f32(d.Temperatura), f32(d.CPU), f32(d.PoEUsadoW), f32(d.PoEPresupW), ent(d.EncendidoS), ent(d.STPCambios)
	r.Vlans = append(r.Vlans, d.VLANs...)
	for _, p := range d.Puertos {
		x, err := s.puertoAPI(clave, p)
		if err != nil {
			return nil, err
		}
		r.Puertos = append(r.Puertos, x)
	}
	return r, nil
}

func (s *Servidor) Puerto(ctx context.Context, q api.PuertoRequestObject) (api.PuertoResponseObject, error) {
	clave, err := s.claveSwitch(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	d, _ := s.Vivo.Foto().DeSwitch(clave)
	if d == nil {
		return nil, sinDatos("del switch", "error.sin_datos.switch")
	}
	pre := "sw."
	if clave != principal {
		pre = "sw-" + clave + "."
	}
	for _, p := range d.Puertos {
		if p.Puerto != q.Puerto {
			continue
		}
		x, err := s.puertoAPI(clave, p)
		if err != nil {
			return nil, err
		}
		r := api.Puerto200JSONResponse{Puerto: x}
		for _, k := range []string{"entrada", "salida"} {
			se, err := s.serie(ctx, pre+p.Puerto+"."+k, o(q.Params.Horas, 24))
			if err != nil {
				return nil, err
			}
			r.Serie = append(r.Serie, se)
		}
		return r, nil
	}
	return nil, fallo.NoExiste("Ese puerto no existe").T("error.red.puerto")
}

func (s *Servidor) EventosRed(ctx context.Context, q api.EventosRedRequestObject) (api.EventosRedResponseObject, error) {
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	limite := o(q.Params.Limite, 100)
	var objetos []string
	if x := o(q.Params.Objeto, ""); x != "" { // vale el equipo (con todas sus MAC), una MAC o un puerto
		objetos = []string{x}
		if e := s.Inventario.Foto().Equipo(x); e != nil {
			objetos = append(objetos, e.MACs()...)
		}
	}
	l, err := s.Series.Eventos(ctx, series.FiltroEventos{Objetos: objetos, Antes: n, Limite: limite + 1})
	if err != nil {
		return nil, err
	}
	r := api.EventosRed200JSONResponse{Datos: []api.EventoRed{}}
	for i, e := range l {
		if i == limite {
			c := strconv.FormatInt(l[i-1].N, 10)
			r.Siguiente = &c
			break
		}
		r.Datos = append(r.Datos, s.EventoRed(e.Evento))
	}
	return r, nil
}

// ── direcciones y buscador ──────────────────────────────────────────────────

func (s *Servidor) Direcciones(context.Context, api.DireccionesRequestObject) (api.DireccionesResponseObject, error) {
	inv, vistos := s.Inventario.Foto(), s.Series.Vistos()
	red, err := netip.ParsePrefix(inv.Red.Prefijo)
	if err != nil {
		return nil, fallo.NoDisponible("sin_datos", "Aún no se importa el inventario: no se sabe la red de la casa").T("error.inventario.sin_importar")
	}
	dhcp, _ := netip.ParseAddr(inv.Red.DHCPDesde)
	lista, corta := utiles(red, dhcp)
	todas := map[netip.Addr]api.Direccion{}
	for a := lista.Addr(); lista.Contains(a); a = a.Next() {
		if util(red, a) {
			todas[a] = api.Direccion{Ip: a.String(), Modo: "libre"}
		}
	}
	ahora, leida := s.ipsAhora()
	hoy := s.c.Ahora().Unix()
	usan := map[netip.Addr][]string{} // MAC que la tienen en este momento
	for _, m := range slices.Sorted(maps.Keys(ahora)) {
		for _, ip := range ahora[m] {
			if a, err := netip.ParseAddr(ip); err == nil && util(red, a) {
				usan[a] = append(usan[a], m)
			}
		}
	}
	pon := func(a netip.Addr, mac string, vista int64) {
		d := api.Direccion{Ip: a.String(), Modo: "dhcp", Mac: texto(mac), Vista: fechaP(&vista)}
		if e := inv.DeMAC(mac); e != nil {
			d.Equipo, d.Nombre = idEquipo(e), texto(e.Nombre)
		}
		todas[a] = d
	}
	for _, m := range slices.Sorted(maps.Keys(vistos)) { // lo recordado: si ahora está en otra, esa ya no es suya
		v := vistos[m]
		a, err := netip.ParseAddr(v.IP)
		if err != nil || !util(red, a) || hoy-v.Ultima > 7*series.Dia || len(ahora[m]) > 0 || len(usan[a]) > 0 {
			continue
		}
		if x, hay := todas[a]; hay && x.Vista != nil && x.Vista.Unix() >= v.Ultima {
			continue
		}
		pon(a, m, v.Ultima)
		if dias := (hoy - v.Ultima) / series.Dia; dias >= 1 {
			d := todas[a]
			difiere(&d, "No se ve desde "+haceDias(dias)+": quizá ya está libre", textos.T("direccion.no_se_ve", "n", dias))
			todas[a] = d
		}
	}
	for a, l := range usan {
		pon(a, l[0], max(vistos[l[0]].Ultima, leida[l[0]])) // tras un vecino se ve, pero no se recuerda
		if len(l) > 1 {
			d := todas[a]
			difiere(&d, "La usan dos a la vez: también "+strings.Join(l[1:], ", "), textos.T("direccion.la_usan_dos", "macs", l[1:]))
			todas[a] = d
		}
	}
	for _, e := range inv.Vigentes() {
		for _, i := range e.Interfaces {
			d := api.Direccion{Equipo: idEquipo(e), Nombre: texto(e.Nombre), Mac: i.MAC, Modo: api.DireccionModo(i.ModoIP)}
			actual := ""
			if i.MAC != nil {
				if v, hay := vistos[*i.MAC]; hay {
					d.Vista, actual = fechaP(&v.Ultima), v.IP
				}
			}
			if i.IPEsperada == nil {
				continue // DHCP: ya salió por lo observado
			}
			if i.MAC != nil { // se marca, no se corrige sola
				switch l := ahora[*i.MAC]; {
				case slices.Contains(l, *i.IPEsperada):
				case len(l) > 0:
					difiere(&d, "Se ve en "+l[0], textos.T("direccion.se_ve", "ip", l[0]))
				case actual != "" && actual != *i.IPEsperada && d.Vista != nil:
					difiere(&d, "Se vio en "+actual+" hace poco", textos.T("direccion.se_vio", "ip", actual))
					if dias := (hoy - d.Vista.Unix()) / series.Dia; dias >= 1 {
						difiere(&d, "Se vio en "+actual+" "+haceDias(dias), textos.T("direccion.se_vio_hace", "ip", actual, "n", dias))
					}
				}
			}
			if a, err := netip.ParseAddr(*i.IPEsperada); err == nil {
				d.Ip = a.String()
				if i.MAC != nil && d.Diferencia == nil {
					if otras := slices.DeleteFunc(slices.Clone(usan[a]), func(m string) bool { return m == *i.MAC }); len(otras) > 0 {
						difiere(&d, "La está usando "+strings.Join(otras, ", "), textos.T("direccion.la_usa", "macs", otras))
					}
				}
				todas[a] = d
			}
		}
	}
	nombre := red.String()
	if corta {
		nombre += " (solo se lista " + lista.String() + ")"
	}
	r := api.Direcciones200JSONResponse{Red: nombre, DhcpDesde: inv.Red.DHCPDesde, Direcciones: []api.Direccion{}}
	claves := make([]netip.Addr, 0, len(todas))
	for a := range todas {
		claves = append(claves, a)
	}
	slices.SortFunc(claves, netip.Addr.Compare)
	for _, a := range claves {
		r.Direcciones = append(r.Direcciones, todas[a])
	}
	return r, nil
}

func difiere(d *api.Direccion, dicho string, t textos.Texto) {
	d.Diferencia, d.Textos = texto(dicho), enAPI(textos.Textos{"diferencia": t})
}

// dondeT es el lugar que se guardó («AP Norte», «switch Gi0/9») por clave; nulo si es otra cosa.
func (s *Servidor) dondeT(donde string) textos.Textos {
	if ap, es := strings.CutPrefix(donde, "AP "); es {
		return textos.Textos{"donde": textos.T("lugar.ap", "ap", ap)}
	}
	if donde == viaTplink {
		return textos.Textos{"donde": textos.T("lugar.tplink")}
	}
	if donde == series.EnLaRed {
		return textos.Textos{"donde": textos.T("lugar.red")}
	}
	if p, es := strings.CutPrefix(donde, "switch "); es && formaPuerto.MatchString(p) {
		return textos.Textos{"donde": textos.T("lugar.switch", "puerto", p)}
	}
	return nil
}

var formaPuerto = regexp.MustCompile(`^Gi\d+/\d+$`)

const (
	viaTplink  = lectura.ViaTplink
	cadaTplink = 15 * time.Minute // se lee cada 15 min: más viejo que dos vueltas ya no es «ahora»
)

// dondeCrudo: lo que se ve detrás del puerto donde cuelga el TP-Link del estudio no es «cable al switch» (1.17). Revisión de 1.17: solo
// con el puerto deducido (sin lectura del TP-Link, nadie), nunca el propio TP-Link, y solo lo visto ahí desde que se dedujo.
func (s *Servidor) dondeCrudo(mac, donde string, visto int64) string {
	f := s.Vivo.Foto()
	if p, es := strings.CutPrefix(donde, "switch "); es && p != "" && p == f.TplinkPuerto && mac != f.TplinkMAC && visto >= f.TplinkDesde.Unix() {
		return viaTplink
	}
	return donde
}

const haceRato = 10 * time.Minute // más viejo que esto ya no es «ahora»

// ipsAhora de cada MAC que está en la red en este momento, y de cuándo es esa lectura; la tabla ARP sola no prueba que esté.
func (s *Servidor) ipsAhora() (r map[string][]string, leida map[string]int64) {
	f, t := s.Vivo.Foto(), s.c.Ahora()
	r, leida = map[string][]string{}, map[string]int64{}
	pon := func(leido time.Time, m string, l ...string) {
		for _, ip := range l {
			if ip != "" && !slices.Contains(r[m], ip) {
				r[m], leida[m] = append(r[m], ip), max(leida[m], leido.Unix())
			}
		}
	}
	if t.Sub(f.WiFiLeido) <= haceRato {
		for _, c := range f.Clientes() {
			pon(f.WiFiLeido, c.MAC, c.IP)
		}
	}
	if f.Switch != nil && t.Sub(f.SwitchLeido) <= haceRato {
		for _, p := range f.Puertos() {
			for _, m := range p.MACs {
				if len(r[m.MAC]) == 0 || len(f.Switch.IPs[m.MAC]) > 0 { // si el Wi-Fi ya dijo su IP, la ARP puede ser la de antes
					pon(f.SwitchLeido, m.MAC, append([]string{m.IP}, f.Switch.IPs[m.MAC]...)...)
				}
			}
		}
	}
	return r, leida
}

func haceDias(n int64) string {
	if n == 1 {
		return "hace 1 día"
	}
	return fmt.Sprintf("hace %d días", n)
}

// utiles es lo que se lista: la red entera o, si es mayor que una /24, la /24 donde reparte el módem.
func utiles(red netip.Prefix, dhcp netip.Addr) (lista netip.Prefix, corta bool) {
	red = red.Masked()
	if red.Bits() >= 24 {
		return red, false
	}
	if !red.Contains(dhcp) {
		dhcp = red.Addr()
	}
	return netip.PrefixFrom(dhcp, 24).Masked(), true
}

// util: de la red, sin la de red ni la de difusión.
func util(red netip.Prefix, a netip.Addr) bool {
	if red = red.Masked(); !red.Contains(a) || red.Bits() >= 31 {
		return red.Contains(a)
	}
	return a != red.Addr() && red.Contains(a.Next())
}

const maxHallados = 50

// nadaLeido: ni ahora ni nunca.
func (s *Servidor) nadaLeido() bool {
	f := s.Vivo.Foto()
	return f.WiFi == nil && f.Switch == nil && len(s.Series.Vistos()) == 0
}

func (s *Servidor) Buscar(_ context.Context, q api.BuscarRequestObject) (api.BuscarResponseObject, error) {
	t := strings.ToLower(strings.TrimSpace(q.Params.Q))
	r := api.Buscar200JSONResponse{}
	if len([]rune(t)) < 2 || len(t) > 64 {
		return r, nil
	}
	inv, f, ahora := s.Inventario.Foto(), s.Vivo.Foto(), s.c.Ahora().UTC()
	if s.nadaLeido() {
		return nil, sinDatos("de la red", "error.sin_datos.red")
	}
	ya := map[string]bool{}
	pon := func(tipo, mac, ip, donde string, tt textos.Textos, vista *time.Time) {
		e := inv.DeMAC(mac)
		nombre := ""
		if e != nil {
			nombre = e.Nombre
		}
		if ya[mac] || !strings.Contains(strings.ToLower(nombre+"\n"+mac+"\n"+ip), t) {
			return
		}
		ya[mac] = true
		r = append(r, api.Hallado{Tipo: api.HalladoTipo(tipo), Equipo: idEquipo(e), Nombre: nombre, Mac: mac, Ip: texto(ip), Donde: donde, Vista: vista, Textos: enAPI(tt)})
	}
	for _, c := range f.Clientes() {
		donde, detalle := "AP "+c.AP, []string{}
		for _, x := range []string{c.SSID, c.BandaSabida()} {
			if x != "" {
				donde += " · " + x
				detalle = append(detalle, x)
			}
		}
		t := s.dondeT(donde)
		if len(detalle) > 0 {
			t = textos.Textos{"donde": textos.T("lugar.ap_detalle", "ap", c.AP, "detalle", detalle)}
		}
		pon("wifi", c.MAC, c.IP, donde, t, &ahora)
	}
	for _, p := range f.Puertos() {
		for _, m := range p.MACs {
			donde := s.dondeCrudo(m.MAC, "switch "+p.Puerto, ahora.Unix())
			t := s.dondeT(donde)
			switch {
			case donde == viaTplink:
			case p.Vecino != nil:
				donde += " (detrás de " + p.Vecino.Nombre + ")"
				t = textos.Textos{"donde": textos.T("lugar.switch_detras", "puerto", p.Puerto, "de", p.Vecino.Nombre)}
			case p.Descripcion != "":
				donde += " · " + p.Descripcion
				t = textos.Textos{"donde": textos.T("lugar.switch_descripcion", "puerto", p.Puerto, "descripcion", p.Descripcion)}
			}
			pon("cable", m.MAC, m.IP, donde, t, &ahora)
		}
	}
	vistos := []series.Visto{}
	for _, v := range s.Series.Vistos() {
		vistos = append(vistos, v)
	}
	slices.SortFunc(vistos, func(a, b series.Visto) int { return cmp.Or(cmp.Compare(b.Ultima, a.Ultima), cmp.Compare(a.MAC, b.MAC)) })
	for _, v := range vistos {
		t := s.dondeT(s.dondeCrudo(v.MAC, v.Donde, v.Ultima))
		if t != nil {
			t = textos.Textos{"donde": textos.T("lugar.no_esta", "donde", t["donde"])}
		}
		pon("visto", v.MAC, v.IP, "no está; lo último fue "+s.dondeCrudo(v.MAC, v.Donde, v.Ultima), t, fechaP(&v.Ultima))
	}
	return r[:min(len(r), maxHallados)], nil
}

// Observados (0.1, «En tu red»): todo lo visto en los últimos días, esté o no en el inventario.
func (s *Servidor) Observados(context.Context, api.ObservadosRequestObject) (api.ObservadosResponseObject, error) {
	if s.nadaLeido() {
		return nil, sinDatos("de la red", "error.sin_datos.red")
	}
	inv, ahora := s.Inventario.Foto(), s.c.Ahora().Unix()
	r := api.Observados200JSONResponse{}
	for m, v := range s.Series.Vistos() {
		if v.Ultima < ahora-diasPorAprobar*series.Dia {
			continue
		}
		r = append(r, api.Observado{Mac: m, Ip: texto(v.IP), Fabricante: texto(s.OUI.Fabricante(m)), NombreSugerido: texto(s.nombreSugerido(m)),
			VistoUltimo: fecha(v.Ultima), Conectado: v.Ultima >= ahora-diezMin, EnInventario: inv.DeMAC(m) != nil})
	}
	slices.SortFunc(r, func(a, b api.Observado) int {
		return cmp.Or(b.VistoUltimo.Compare(a.VistoUltimo), cmp.Compare(a.Mac, b.Mac))
	})
	return r, nil
}

// nombreSugerido de una MAC: lo que el aparato dijo de sí (mDNS, por el descubridor); si nada, el fabricante; si tampoco, vacío.
func (s *Servidor) nombreSugerido(mac string) string {
	return cmp.Or(s.Vivo.Foto().Nombres[mac], s.OUI.Fabricante(mac))
}
