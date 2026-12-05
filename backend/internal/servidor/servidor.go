package servidor

import (
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"tonatiuh/backend/internal/acciones"
	"tonatiuh/backend/internal/agentes"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/auditoria"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/bloqueos"
	"tonatiuh/backend/internal/eventos"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/informes"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/oui"
	"tonatiuh/backend/internal/paneles"
	"tonatiuh/backend/internal/primer"
	"tonatiuh/backend/internal/programadas"
	"tonatiuh/backend/internal/respaldos"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/tareas"
	"tonatiuh/backend/internal/versiones"
	"tonatiuh/backend/internal/vivo"
	"tonatiuh/backend/internal/wifi"
)

// Config de la API.
type Config struct {
	Hosts   []string       // nombres e IP con que se llega: todo lo demás se rechaza
	Puertas []netip.Prefix // de quién se cree X-Forwarded-For
	Zona    *time.Location
	Syslog  string // carpeta
	Version string
	Commit  string
	Ahora   func() time.Time
	Datos   string // carpeta del núcleo: ahí van datos/importaciones (1.15)
	Avisos  string // lo que release deja dicho: ahí está disponible.json (1.15)
	CA      string // certificado de la CA local (DER o PEM): una ruta, o una URL http(s) de la puerta por la red interna (0.1)
	Ajustes string // carpeta de ajustes.json, que lee el recolector; vacía, Datos
}

// Recolector es lo que se le pide al recolector.
type Recolector interface {
	Pedir(ctx context.Context, metodo, ruta string, datos, destino any) error
}

// Servidor junta los dominios detrás de la API.
type Servidor struct {
	c           Config
	log         *slog.Logger
	Sesiones    *sesiones.Servicio
	Libro       *bitacora.Bitacora
	Inventario  *inventario.Inventario
	Series      *series.Series
	Vivo        *vivo.Vivo
	Eventos     *eventos.Centro
	Acciones    *acciones.Acciones
	Respaldos   *respaldos.Respaldos
	Silencios   *auditoria.Silencios
	Juegos      *paneles.Paneles
	Recolector  Recolector
	OUI         *oui.Lista
	Tareas      *tareas.Registro
	Agenda      *programadas.Servicio      // cambios programados
	Bloqueos    *bloqueos.Servicio         // en el Wi-Fi
	Software    *versiones.Servicio        // lo que cada equipo dice de sí mismo
	Agentes     *agentes.Servicio          // credenciales de los agentes (1.14)
	Propios     func() []informes.Hallazgo // lo que el núcleo sabe de sí mismo (bitácora)
	Desde       time.Time                  // cuándo arrancó por primera vez esta versión (1.15); cero si no se sabe
	Primer      *primer.Primer             // el asistente del primer arranque (0.1)
	primerHecho primerHecho

	simulacros simulacros
	configs    configs

	limite *cubeta
	video  []byte
	guias  map[string][]api.Guia // por idioma
	memo   memoria
	fin    chan struct{}
	unaVez sync.Once
}

//go:embed guias.json
var guiasJSON []byte

//go:embed guias.en.json
var guiasEnJSON []byte

// Nuevo servidor; los dominios se ponen antes de Manejador.
func Nuevo(c Config, log *slog.Logger) (*Servidor, error) {
	s := &Servidor{c: c, log: log, fin: make(chan struct{}), limite: &cubeta{porIP: map[string]*gotas{}, ahora: c.Ahora}, video: make([]byte, 32), memo: memoria{ahora: c.Ahora, m: map[string]*recuerdo{}}}
	_, _ = rand.Read(s.video)
	s.guias = map[string][]api.Guia{}
	for i, d := range map[string][]byte{"es": guiasJSON, "en": guiasEnJSON} {
		var l []api.Guia
		if err := json.Unmarshal(d, &l); err != nil {
			return nil, err
		}
		s.guias[i] = l
	}
	return s, nil
}

// Manejador HTTP completo.
func (s *Servidor) Manejador() (http.Handler, error) {
	ops, err := leerOperaciones()
	if err != nil {
		return nil, err
	}
	if s.Series != nil {
		s.Series.Nombrar(s.NombreSwitch)
		if s.Inventario != nil {
			s.Series.Inventariadas(func(m string) bool { return s.Inventario.Foto().DeMAC(m) != nil })
		}
	}
	r := &rutas{mux: http.NewServeMux(), s: s, ops: ops}
	si := api.NewStrictHandlerWithOptions(s, nil, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, q *http.Request, _ error) {
			s.errar(w, q, fallo.Invalido("forma", "Petición inválida").T("error.peticion.forma"))
		},
		ResponseErrorHandlerFunc: s.errar,
	})
	api.HandlerWithOptions(si, api.StdHTTPServerOptions{BaseURL: prefijo, BaseRouter: r,
		ErrorHandlerFunc: func(w http.ResponseWriter, q *http.Request, _ error) {
			s.errar(w, q, fallo.Invalido("forma", "Petición inválida").T("error.peticion.forma"))
		}})
	if r.n != len(ops) {
		return nil, fmt.Errorf("el contrato tiene %d operaciones y se sirven %d", len(ops), r.n)
	}
	r.mux.HandleFunc("GET /interno/video", s.permisoVideo)
	r.mux.HandleFunc("/", func(w http.ResponseWriter, q *http.Request) {
		s.errar(w, q, fallo.NoExiste("No existe").T("error.peticion.no_existe"))
	})
	return s.manejador(r), nil
}

// memoria comparte unos segundos lo que cuesta calcular, entre quienes miran. Una sola vez a la vez por clave.
type memoria struct {
	ahora func() time.Time
	mu    sync.Mutex
	m     map[string]*recuerdo
}

type recuerdo struct {
	mu sync.Mutex
	t  time.Time
	v  any
}

const maxRecuerdos = 64

func recordar[T any](m *memoria, clave string, dura time.Duration, f func() (T, error)) (T, error) {
	m.mu.Lock()
	r := m.m[clave]
	if r == nil {
		if len(m.m) >= maxRecuerdos {
			clear(m.m)
		}
		r = &recuerdo{}
		m.m[clave] = r
	}
	m.mu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.t.IsZero() && m.ahora().Sub(r.t) < dura {
		return r.v.(T), nil
	}
	v, err := f()
	if err == nil {
		r.v, r.t = v, m.ahora()
	}
	return v, err
}

// ── conversiones ────────────────────────────────────────────────────────────

func (s *Servidor) informe() informes.Base {
	return informes.Base{S: s.Series, Inv: s.Inventario.Foto(), Zona: s.c.Zona, Hoy: s.c.Ahora(), PuertoTplink: s.Vivo.PuertoTplink()}
}

func (s *Servidor) actor(ctx context.Context) inventario.Actor {
	p := de(ctx)
	return inventario.Actor{Quien: p.ses.Usuario, Desde: p.ip}
}

func uid(id string) openapi_types.UUID { return ids.UUID(id) }

func uidP(id *string) *openapi_types.UUID {
	if id == nil {
		return nil
	}
	u := ids.UUID(*id)
	return &u
}

func idEquipo(e *inventario.Equipo) *openapi_types.UUID {
	if e == nil {
		return nil
	}
	return uidP(&e.ID)
}

func texto(t string) *string {
	if t == "" {
		return nil
	}
	return &t
}

func f32(v *float64) *float32 {
	if v == nil {
		return nil
	}
	x := float32(*v)
	return &x
}

func ent(v *int64) *int {
	if v == nil {
		return nil
	}
	x := int(*v)
	return &x
}

func fecha(ts int64) time.Time { return time.Unix(ts, 0).UTC() }

func fechaP(ts *int64) *time.Time {
	if ts == nil {
		return nil
	}
	t := fecha(*ts)
	return &t
}

// medido: cero es que no se midió (canal, SNR y velocidad de un cliente Wi-Fi).
// mbps del controlador (entera) como número del contrato (1.19); 0 es «sin dato».
func mbps(n int) *float64 {
	if n == 0 {
		return nil
	}
	return new(float64(n))
}

func medido(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

func noCero(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func o[T any](p *T, defecto T) T {
	if p == nil {
		return defecto
	}
	return *p
}

// pasar convierte entre estructuras con el mismo JSON, sin dejar campos de más.
func pasar[T any](x any) (T, error) {
	var r T
	j, err := json.Marshal(x)
	if err != nil {
		return r, err
	}
	d := json.NewDecoder(strings.NewReader(string(j)))
	d.DisallowUnknownFields()
	return r, d.Decode(&r)
}

func cursor(c *string) (int64, error) {
	if c == nil || *c == "" {
		return 0, nil
	}
	n, err := strconv.ParseInt(*c, 10, 64)
	if err != nil || n <= 0 {
		return 0, fallo.Invalido("cursor", "Cursor inválido").T("error.peticion.cursor")
	}
	return n, nil
}

func lugar(l *inventario.Lugar) *api.Lugar {
	if l == nil {
		return nil
	}
	r := &api.Lugar{Piso: l.Piso, X: float32(l.X), Y: float32(l.Y), Angulo: f32(l.Angulo)}
	if len(l.Etiqueta) == 2 {
		r.Etiqueta = &[]float32{float32(l.Etiqueta[0]), float32(l.Etiqueta[1])}
	}
	return r
}

func deLugar(l *api.Lugar) *inventario.Lugar {
	if l == nil {
		return nil
	}
	r := &inventario.Lugar{Piso: l.Piso, X: float64(l.X), Y: float64(l.Y)}
	if l.Angulo != nil {
		a := float64(*l.Angulo)
		r.Angulo = &a
	}
	if l.Etiqueta != nil {
		for _, x := range *l.Etiqueta {
			r.Etiqueta = append(r.Etiqueta, float64(x))
		}
	}
	return r
}

func (s *Servidor) equipo(ctx context.Context, e *inventario.Equipo) api.Equipo {
	estado, desde := s.Vivo.Estado(e.ID)
	if e.Etapa == inventario.Retirado {
		estado, desde = "desconocido", nil
	}
	r := api.Equipo{Id: uid(e.ID), Nombre: e.Nombre, Tipo: e.Tipo, Icono: e.Icono, Modelo: e.Modelo, Dueno: e.Dueno, Notas: e.Notas, Etapa: api.EquipoEtapa(e.Etapa),
		Estado: api.EquipoEstado(estado), EstadoDesde: desde, Interfaces: []api.Interfaz{}, Lugar: lugar(e.Lugar), Flujos: []api.Flujo{}, ReemplazaA: uidP(e.ReemplazaA), Revision: e.Revision,
		Vigilancia: api.Vigilancia{Tipo: api.VigilanciaTipo(e.Vigilancia.Tipo), Puerto: e.Vigilancia.Puerto, Calidad: e.Vigilancia.Calidad, SeApagaAProposito: e.Vigilancia.SeApagaAProposito},
		RolRed:     api.RolRed{EmisorSyslog: e.RolRed.EmisorSyslog, Presencia: e.RolRed.Presencia, PuntoFijo: e.RolRed.PuntoFijo, Ap: e.RolRed.AP, Regla: e.RolRed.Regla}}
	vistos, foto := s.Series.Vistos(), s.Vivo.Foto()
	for _, i := range e.Interfaces {
		x := api.Interfaz{Id: uid(i.ID), Mac: i.MAC, ModoIp: api.InterfazModoIp(i.ModoIP), IpEsperada: i.IPEsperada}
		if i.MAC != nil {
			x.MacPrivada, x.Fabricante = lectura.MACPrivada(*i.MAC), s.OUI.Fabricante(*i.MAC)
			if v, hay := vistos[*i.MAC]; hay {
				x.Vista, x.Donde, x.Ip = fechaP(&v.Ultima), texto(s.dondeCrudo(v.MAC, v.Donde, v.Ultima)), texto(v.IP)
				x.Textos = enAPI(s.dondeT(s.dondeCrudo(v.MAC, v.Donde, v.Ultima)))
			}
			if foto.Switch != nil && foto.Switch.ARP[*i.MAC] != "" {
				x.Ip = texto(foto.Switch.ARP[*i.MAC])
			}
		}
		if r.Fabricante == "" {
			r.Fabricante = x.Fabricante
		}
		r.Interfaces = append(r.Interfaces, x)
	}
	for _, f := range e.Flujos {
		r.Flujos = append(r.Flujos, api.Flujo{Tipo: api.FlujoTipo(f.Tipo), Canal: f.Canal, Secreto: api.FlujoSecreto(f.Secreto), Ruta: f.Ruta, Puerto: f.Puerto, Perfil: f.Perfil})
	}
	s.ficha(&r, e, de(ctx).ses.Rol)
	return r
}

// interfaces del cuerpo tal como llegaron: aquí importa si un campo vino nulo o no vino.
func (s *Servidor) interfaces(ctx context.Context, ruta ...string) *[]inventario.InterfazNueva {
	crudo := json.RawMessage(de(ctx).cuerpo)
	for _, k := range ruta {
		var m map[string]json.RawMessage
		if json.Unmarshal(crudo, &m) != nil || m[k] == nil {
			return nil
		}
		crudo = m[k]
	}
	var l []map[string]*string
	if json.Unmarshal(crudo, &l) != nil || l == nil {
		return nil
	}
	r := []inventario.InterfazNueva{}
	for _, x := range l {
		n := inventario.InterfazNueva{MAC: o(x["mac"], ""), ModoIP: x["modoIp"], IP: x["ipEsperada"]}
		_, n.PoneIP = x["ipEsperada"]
		r = append(r, n)
	}
	return &r
}

func nuevo(n api.EquipoNuevo, ifaz *[]inventario.InterfazNueva) inventario.Nuevo {
	r := inventario.Nuevo{Nombre: n.Nombre, Tipo: n.Tipo, Icono: n.Icono, Modelo: n.Modelo, Dueno: n.Dueno, Notas: n.Notas, MACs: n.Macs, Interfaces: ifaz, Lugar: deLugar(n.Lugar)}
	r.Ficha = inventario.FichaNueva{Serie: n.Serie, SoftwareSO: n.SoftwareSO, SoftwareVersion: n.SoftwareVersion, Compra: n.Compra, Garantia: n.Garantia, Etiquetas: n.Etiquetas, Servicios: n.ServiciosVigilados}
	if n.Documentos != nil {
		l := []inventario.Documento{}
		for _, d := range *n.Documentos {
			l = append(l, inventario.Documento{Titulo: d.Titulo, Tipo: string(d.Tipo), Valor: d.Valor})
		}
		r.Ficha.Documentos = &l
	}
	if v := n.Vigilancia; v != nil {
		r.Vigilancia = &inventario.Vigilancia{Tipo: string(v.Tipo), Puerto: v.Puerto, Calidad: v.Calidad, SeApagaAProposito: v.SeApagaAProposito}
	}
	if v := n.RolRed; v != nil {
		r.RolRed = &inventario.RolRed{EmisorSyslog: v.EmisorSyslog, Presencia: v.Presencia, PuntoFijo: v.PuntoFijo, AP: v.Ap, Regla: v.Regla}
	}
	if n.Flujos != nil {
		f := []inventario.Flujo{}
		for _, x := range *n.Flujos {
			f = append(f, inventario.Flujo{Tipo: string(x.Tipo), Canal: x.Canal, Ruta: x.Ruta, Puerto: x.Puerto, Perfil: x.Perfil})
		}
		r.Flujos = &f
	}
	return r
}

func (s *Servidor) cliente(c lectura.Cliente) api.ClienteWifi {
	inv := s.Inventario.Foto()
	r := api.ClienteWifi{Bloqueable: true, Mac: c.MAC, Equipo: idEquipo(inv.DeMAC(c.MAC)), Nombre: texto(inv.Nombre(c.MAC)), Ip: texto(c.IP), Ap: c.AP, Ssid: texto(c.SSID), Canal: medido(c.Canal), Snr: medido(c.SNR), Mbps: mbps(c.Mbps), Desde: c.Desde}
	if b := api.ClienteWifiBanda(c.BandaSabida()); b != "" {
		r.Banda = &b
	}
	porRssi, porSnr := "", ""
	if c.ConSenal() {
		r.Rssi, porRssi = &c.RSSI, calidad(c.RSSI)
	}
	if c.SNR > 0 {
		porSnr = wifi.CalidadSNR(float64(c.SNR))
	}
	if q := api.ClienteWifiCalidad(wifi.Peor(porRssi, porSnr)); q != "" { // 1.17: gana la peor
		r.Calidad = &q
	}
	if c.Protocolo != "" {
		p := api.ProtocoloWifi(c.Protocolo)
		r.Protocolo = &p
	}
	r.Flujos, r.Vlan, r.Autenticacion = c.Flujos, c.VLAN, texto(c.Autenticacion)
	return r
}

// clienteTplink en la lista del Wi-Fi (1.17): «vía TP-Link estudio», sin señal ni calidad (su firmware no la da).
// 1.19: con su velocidad, «desde» (leido menos el tiempo conectado) y el SSID de su banda; no se bloquea.
func (s *Servidor) clienteTplink(c lectura.ClienteTplink, leido time.Time) api.ClienteWifi {
	inv, via := s.Inventario.Foto(), api.ClienteWifiViaTplink
	r := api.ClienteWifi{Mac: c.MAC, Equipo: idEquipo(inv.DeMAC(c.MAC)), Nombre: texto(cmp.Or(inv.Nombre(c.MAC), c.Nombre)), Ip: texto(c.IP), Ap: apTplink, Via: &via,
		Mbps: c.Mbps, Ssid: texto(c.SSID)}
	if b := api.ClienteWifiBanda(c.Banda); b != "" {
		r.Banda = &b
	}
	if x, es := c.Cliente(leido); es {
		r.Desde = x.Desde
	}
	return r
}

const apTplink = lectura.APTplink

// EventoRed en la forma del contrato (también sale por el flujo en vivo).
func (s *Servidor) EventoRed(e series.Evento) api.EventoRed {
	r := api.EventoRed{Cuando: fecha(e.TS), Tipo: api.EventoRedTipo(e.Tipo), Objeto: e.Objeto, Equipo: idEquipo(s.Inventario.Foto().DeMAC(e.Objeto)), De: s.lugarDe(e.De), A: s.lugarDe(e.A)}
	if c, p, ok := lectura.DeOtroSwitch(e.Objeto); ok { // un puerto de otro switch: su clave aparte (1.12)
		r.Switch, r.Objeto = &c, p
		if d, _ := s.Vivo.Foto().DeSwitch(c); d != nil {
			for _, x := range d.Puertos {
				if x.Puerto == p {
					r.Nombre = texto(x.Descripcion)
				}
			}
		}
		return r
	}
	r.Nombre = s.nombre(e.Objeto, nil)
	return r
}

// lugarDe un evento (de dónde a dónde se movió una MAC): un puerto de otro switch, con el nombre de ese switch.
func (s *Servidor) lugarDe(l *string) *string {
	if l == nil {
		return nil
	}
	if c, p, ok := lectura.DeOtroSwitch(*l); ok {
		return texto(s.NombreSwitch(c) + " " + p)
	}
	return l
}

// nombre con que se muestra un objeto: el del equipo, o la descripción del puerto. Nulo si no tiene.
func (s *Servidor) nombre(objeto string, equipo *string) *string {
	inv := s.Inventario.Foto()
	if equipo != nil {
		if e := inv.Equipo(*equipo); e != nil {
			return texto(e.Nombre)
		}
	}
	for _, p := range s.Vivo.Foto().Puertos() {
		if p.Puerto == objeto {
			return texto(p.Descripcion)
		}
	}
	return texto(inv.Nombre(objeto))
}

// sinDatos: la fuente aún no entrega su primera lectura.
func sinDatos(que, clave string) error {
	return fallo.NoDisponible("sin_datos", "Aún no hay lectura %s", que).T(clave)
}

// ── video ───────────────────────────────────────────────────────────────────

const dura = 2 * time.Minute

func (s *Servidor) firmaVideo(flujo, sesion string, vence int64) string {
	m := hmac.New(sha256.New, s.video)
	fmt.Fprintf(m, "%s\n%s\n%d", flujo, sesion, vence)
	return strconv.FormatInt(vence, 36) + "." + base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// permisoVideo contesta a la puerta (Caddy, forward_auth) si ese flujo se le puede dar a esa sesión. La clave es corta y de esa sesión.
func (s *Servidor) permisoVideo(w http.ResponseWriter, r *http.Request) {
	err := func() error {
		g, err := r.Cookie(galleta)
		if err != nil {
			return fallo.SinSesion("sin_sesion", "Entra primero").T("error.sesion.entra")
		}
		ses, err := s.Sesiones.Validar(r.Context(), g.Value)
		if err != nil {
			return err
		}
		u, err := url.Parse(r.Header.Get("X-Forwarded-Uri"))
		if err != nil || !strings.HasPrefix(u.Path, "/video/") || r.Method != http.MethodGet {
			return fallo.Prohibido("video", "Dirección inválida").T("error.video.direccion")
		}
		q := u.Query()
		v, _, _ := strings.Cut(q.Get("clave"), ".")
		vence, err := strconv.ParseInt(v, 36, 64)
		if err != nil || s.c.Ahora().Unix() > vence || !hmac.Equal([]byte(q.Get("clave")), []byte(s.firmaVideo(q.Get("src"), ses.ID, vence))) {
			return fallo.Prohibido("video", "Permiso de video vencido").T("error.video.vencido")
		}
		return nil
	}()
	if err != nil {
		s.errar(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
