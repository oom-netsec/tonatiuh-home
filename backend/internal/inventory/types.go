// Package inventario es la única verdad de los equipos: qué son, dónde están y cómo se conectan. La identidad es la MAC, no la IP.
package inventory

import (
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/reading"
)

// Etapas de un equipo.
const (
	Approved = "aprobado"
	InUse    = "en_uso"
	Retired  = "retirado"
)

// Principal es el diagrama que siempre existe.
const Main = "principal"

// Catálogos: lista cerrada, para que el frontend tenga un dibujo de cada uno.
var (
	Types = []string{"internet", "modem", "switch", "controlador", "ap", "router", "camara", "dvr", "servidor", "computadora", "laptop", "telefono", "tableta",
		"tv", "bocina", "impresora", "impresora3d", "lavadora", "enchufe", "consola", "iot", "otro"}
	Icons = Types
	Rules = []string{"en_linea", "internet", "switch", "camaras", "computadora", "impresora", "fijo"}
	// Personales: van al grupo automático «Dispositivos comunes» mientras no tengan nodo; al darse de alta no reciben uno.
	Personal = []string{"telefono", "tableta", "computadora", "laptop"}
)

// Comunes: el id fijo del grupo automático «Dispositivos comunes»; no se guarda.
const Common = "00000000-0000-4000-8000-00000000c0e5"

// Equipo es un aparato.
type Device struct {
	ID            string      `json:"id"`
	Name          string      `json:"nombre"`
	Type          string      `json:"tipo"`
	Icon          string      `json:"icono"`
	Model         string      `json:"modelo"`
	Owner         string      `json:"dueno"`
	Notes         string      `json:"notas"`
	Stage         string      `json:"etapa"`
	PreviousStage string      `json:"etapaPrevia,omitempty"`
	Interfaces    []Interface `json:"interfaces"`
	Location      *Location   `json:"lugar"`
	Monitoring    Monitoring  `json:"vigilancia"`
	NetworkRole   NetworkRole `json:"rolRed"`
	Streams       []Stream    `json:"flujos"`
	ToReplaces    *string     `json:"reemplazaA"`
	Revision      int         `json:"revision"`
	Token
}

// Interfaz de red de un equipo.
type Interface struct {
	ID         string  `json:"id"`
	MAC        *string `json:"mac"`
	IPMode     string  `json:"modoIp"` // fija | reserva | dhcp | ninguna
	ExpectedIP *string `json:"ipEsperada"`
}

// Lugar en cm reales de la casa.
type Location struct {
	Floor string    `json:"piso"`
	X     float64   `json:"x"`
	And   float64   `json:"y"`
	Angle *float64  `json:"angulo"`
	Label []float64 `json:"etiqueta"`
}

// Vigilancia dice cómo se sabe si está bien.
type Monitoring struct {
	Type              string `json:"tipo"` // ping | tcp | fuente | ninguna
	Port              *int   `json:"puerto"`
	Quality           bool   `json:"calidad"`
	PurposeToTurnsoff bool   `json:"seApagaAProposito"`
}

// RolRed es su papel en la red.
type NetworkRole struct {
	SyslogSender bool    `json:"emisorSyslog"`
	Presence     bool    `json:"presencia"`
	FixedPoint   bool    `json:"puntoFijo"`
	AP           *string `json:"ap"`    // nombre del AP como lo llama el EWC
	Rule         *string `json:"regla"` // regla de estado propia
}

// Flujo de una cámara. Secreto lo pone el núcleo, no quien edita.
type Stream struct {
	Type    string  `json:"tipo"` // tapo | dahua | onvif | rtsp
	Channel *int    `json:"canal"`
	Secret  string  `json:"secreto"`          // puesto | falta
	Path    *string `json:"ruta,omitempty"`   // rtsp: ruta y consulta en la cámara
	Port    *int    `json:"puerto,omitempty"` // rtsp: RTSP (sin él, 554); onvif: el del servicio (sin él, 80)
	Profile *string `json:"perfil,omitempty"` // onvif: token del perfil (sin él, el de menor resolución)
}

// RutaRTSP: la de un flujo rtsp, sin usuario ni contraseña (esos van en el secreto).
var RTSPPath = regexp.MustCompile(`^/[A-Za-z0-9._~!$&'()*+,;=:@/%?-]{0,200}$`)

// RutaConClave: la consulta de la ruta lleva usuario o contraseña (van en el secreto de la cámara, nunca en el inventario).
func PathWithKey(rpath string) bool {
	_, q, _ := strings.Cut(rpath, "?")
	for _, pair := range strings.FieldsFunc(q, func(r rune) bool { return r == '&' || r == ';' }) {
		k, _, _ := strings.Cut(pair, "=")
		if k, err := url.QueryUnescape(k); err == nil && slices.Contains([]string{"user", "usuario", "username", "pass", "pwd", "password", "passwd", "contrasena", "clave", "secret"}, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

// generico: onvif o rtsp.
func generic(typ string) bool { return typ == "onvif" || typ == "rtsp" }

// flujoBien: lo de cada tipo, y nada que no sea suyo.
func okStream(f Stream) bool {
	switch f.Type {
	case "tapo", "dahua":
		return (f.Type == "dahua") == (f.Channel != nil) && (f.Channel == nil || *f.Channel >= 1 && *f.Channel <= 32) && f.Path == nil && f.Port == nil && f.Profile == nil
	case "rtsp":
		return f.Channel == nil && f.Profile == nil && f.Path != nil && RTSPPath.MatchString(*f.Path) && (f.Port == nil || *f.Port >= 1 && *f.Port <= 65535)
	case "onvif":
		return f.Channel == nil && f.Path == nil && (f.Port == nil || *f.Port >= 1 && *f.Port <= 65535) &&
			(f.Profile == nil || *f.Profile != "" && len(*f.Profile) <= 64 && strings.IndexFunc(*f.Profile, func(r rune) bool { return r < 32 || r == 127 }) < 0)
	}
	return false
}

// Extremo de un enlace.
type End struct {
	Device string  `json:"equipo"`
	Port   *string `json:"puerto"`
}

// Enlace entre dos equipos.
type Link struct {
	ID     string `json:"id"`
	A      End    `json:"a"`
	B      End    `json:"b"`
	Type   string `json:"tipo"` // cable | wifi | logico
	Origin string `json:"origen"`
}

// Nodo de un diagrama.
type Node struct {
	Device string  `json:"equipo"`
	X      float64 `json:"x"`
	And    float64 `json:"y"`
	Group  *string `json:"grupo"`
}

// Grupo de un diagrama.
type Group struct {
	ID     string  `json:"id"`
	Title  string  `json:"titulo"`
	Color  string  `json:"color"`
	X      float64 `json:"x"`
	And    float64 `json:"y"`
	Width  float64 `json:"ancho"`
	Height float64 `json:"alto"`
}

// Diagrama es una vista: dónde va cada nodo.
type Diagram struct {
	ID       string  `json:"id"`
	Title    string  `json:"titulo"`
	Revision int     `json:"revision"`
	Nodes    []Node  `json:"nodos"`
	Groups   []Group `json:"grupos"`
}

// Piso de la casa. Muros: cada uno es una línea [x1, y1, x2, y2, …].
type Floor struct {
	ID           string      `json:"id"`
	Title        string      `json:"titulo"`
	HeightCm     int         `json:"alturaCm"`
	Walls        [][]float64 `json:"muros"`
	Rooms        []Room      `json:"cuartos"`
	Drawing      Drawing     `json:"dibujo"`
	WidthCm      *int        `json:"anchoCm,omitempty"` // 0.2: las medidas que estiran la imagen de fondo; nulas en un piso de antes
	BackgroundCm *int        `json:"fondoCm,omitempty"`
	Background   *Background `json:"fondo,omitempty"` // lo que se sabe de su imagen de fondo; el archivo lo guarda el servidor
}

// Fondo: la imagen de fondo de un piso, ya saneada.
type Background struct {
	Type    string    `json:"tipo"`
	Bytes   int       `json:"bytes"`
	Width   *int      `json:"ancho"`
	Height  *int      `json:"alto"`
	Changed time.Time `json:"cambiado"`
}

// Cuarto con su contorno real (Puntos) y cómo se pinta en el plano imprimible.
type Room struct {
	Name       string      `json:"nombre"`
	X          float64     `json:"x"`
	And        float64     `json:"y"`
	Width      float64     `json:"ancho"`
	Background float64     `json:"fondo"`
	Points     [][]float64 `json:"puntos,omitempty"`
	Color      string      `json:"color,omitempty"`
	Note       string      `json:"nota,omitempty"`
	Style      string      `json:"estilo,omitempty"` // punteado | pergola
	Label      []float64   `json:"etiqueta,omitempty"`
	Vertical   bool        `json:"vertical,omitempty"`
	Lying      []float64   `json:"acostado,omitempty"` // dónde va el nombre en la versión acostada
}

// Dibujo es lo que el plano imprimible lleva además de los cuartos.
type Drawing struct {
	Stairs     [][]float64 `json:"escalera,omitempty"`
	NameStairs string      `json:"escaleraNombre,omitempty"`
	In         [][]float64 `json:"entrada,omitempty"`
}

// Red son las direcciones de la casa.
type Network struct {
	Prefix    string `json:"prefijo"`   // 192.0.2.0/24
	DHCPSince string `json:"dhcpDesde"` // primera que reparte el módem
	Until     int    `json:"hasta"`     // de la app anterior: ya no acota nada
}

// Nuevo son los campos que se pueden poner; nulo = sin cambio.
type New struct {
	Name, Type                string
	Icon, Model, Owner, Notes *string
	MACs                      *[]string
	Interfaces                *[]NewInterface // si viene, manda sobre MACs
	Location                  *Location
	Monitoring                *Monitoring
	NetworkRole               *NetworkRole
	Streams                   *[]Stream
	Token                     NewToken
	KeepSecret                bool // Quien llama ya comprobó el PIN; sin él, cambiar IP, MAC o flujo deja la contraseña en «falta»
}

// InterfazNueva es lo que se puede decir de una interfaz. PoneIP distingue «IP nula» de «sin cambio».
type NewInterface struct {
	MAC    string
	IPMode *string
	IP     *string
	IPSets bool
}

func text(field, t string, max int, required bool) (string, error) {
	t = strings.TrimSpace(t)
	if !utf8.ValidString(t) || utf8.RuneCountInString(t) > max || (required && t == "") {
		return "", fault.Invalid(field, "%s: hasta %d caracteres", field, max).T("error.equipo.hasta", "campo", field, "n", max)
	}
	for _, r := range t {
		if unicode.IsControl(r) && (r != '\n' || field != "notas") {
			return "", fault.Invalid(field, "%s: sin caracteres de control", field).T("error.equipo.control", "campo", field)
		}
	}
	return t, nil
}

func (n New) apply(e *Device, floors map[string]bool) (err error) {
	if e.Name, err = text("nombre", n.Name, 40, true); err != nil {
		return err
	}
	if !slices.Contains(Types, n.Type) {
		return fault.Invalid("tipo", "Tipo desconocido: %s", n.Type).T("error.equipo.tipo", "tipo", n.Type)
	}
	e.Type = n.Type
	for _, c := range []struct {
		v           *string
		field       string
		max         int
		destination *string
	}{{n.Icon, "icono", 40, &e.Icon}, {n.Model, "modelo", 60, &e.Model}, {n.Owner, "dueno", 40, &e.Owner}, {n.Notes, "notas", 2000, &e.Notes}} {
		if c.v != nil {
			if *c.destination, err = text(c.field, *c.v, c.max, false); err != nil {
				return err
			}
		}
	}
	if e.Icon == "" {
		e.Icon = e.Type
	}
	if !slices.Contains(Icons, e.Icon) {
		return fault.Invalid("icono", "Icono desconocido: %s", e.Icon).T("error.equipo.icono", "icono", e.Icon)
	}
	if err := n.Token.apply(&e.Token); err != nil {
		return err
	}
	if n.Interfaces != nil {
		if err := e.setInterfaces(*n.Interfaces); err != nil {
			return err
		}
	} else if n.MACs != nil {
		if err := e.setMACs(*n.MACs); err != nil {
			return err
		}
	}
	if n.Location != nil {
		if err := n.Location.validate(floors); err != nil {
			return err
		}
		e.Location = n.Location
	}
	if n.Monitoring != nil {
		if err := n.Monitoring.validate(); err != nil {
			return err
		}
		e.Monitoring = *n.Monitoring
	}
	if n.NetworkRole != nil {
		if err := n.NetworkRole.validate(); err != nil {
			return err
		}
		e.NetworkRole = *n.NetworkRole
	}
	if n.Streams != nil {
		return e.setStreams(*n.Streams)
	}
	return nil
}

func (e *Device) setMACs(macs []string) error {
	if len(macs) > 16 {
		return fault.Invalid("macs", "Hasta 16 interfaces por equipo").T("error.equipo.interfaces", "n", 16)
	}
	var r []Interface
	for i, m := range macs {
		if !reading.ValidMAC(m) || slices.Contains(macs[:i], m) {
			return fault.Invalid("macs", "MAC inválida o repetida: %s", m).T("error.equipo.mac_invalida_o_repetida", "mac", m)
		}
		k := slices.IndexFunc(e.Interfaces, func(x Interface) bool { return x.MAC != nil && *x.MAC == m })
		if k >= 0 {
			r = append(r, e.Interfaces[k])
		} else {
			r = append(r, Interface{ID: ids.New(), MAC: &m, IPMode: "dhcp"})
		}
	}
	for k, i := range e.Interfaces { // las que no tienen MAC (p. ej. solo IP) se conservan en su lugar: de la primera con IP sale la del equipo
		if i.MAC == nil {
			r = slices.Insert(r, min(k, len(r)), i)
		}
	}
	e.Interfaces = r
	return nil
}

// ponerInterfaces reemplaza el conjunto; una MAC que ya estaba conserva lo que no se mande.
func (e *Device) setInterfaces(l []NewInterface) error {
	macs := make([]string, len(l))
	for i, x := range l {
		macs[i] = x.MAC
	}
	if err := e.setMACs(macs); err != nil {
		return err
	}
	for _, x := range l {
		i := &e.Interfaces[slices.IndexFunc(e.Interfaces, func(and Interface) bool { return and.MAC != nil && *and.MAC == x.MAC })]
		if x.IPMode != nil {
			if !slices.Contains([]string{"fija", "reserva", "dhcp", "ninguna"}, *x.IPMode) {
				return fault.Invalid("modoIp", "Modo de IP desconocido").T("error.equipo.modo_ip")
			}
			i.IPMode = *x.IPMode
			if (i.IPMode == "dhcp" || i.IPMode == "ninguna") && !x.IPSets {
				i.ExpectedIP = nil
			}
		}
		if x.IPSets {
			i.ExpectedIP = x.IP
		}
		if err := i.validateIP(); err != nil {
			return err
		}
	}
	return nil
}

// validarIP: el modo, y la IP esperada con «fija» o «reserva» y solo con ellas. La deja en su forma corta.
func (i *Interface) validateIP() error {
	if !slices.Contains([]string{"fija", "reserva", "dhcp", "ninguna"}, i.IPMode) {
		return fault.Invalid("modoIp", "Modo de IP desconocido").T("error.equipo.modo_ip")
	}
	fixed := i.IPMode == "fija" || i.IPMode == "reserva"
	if fixed != (i.ExpectedIP != nil) {
		return fault.Invalid("ipEsperada", "La IP esperada va con «fija» o «reserva», y solo con ellas").T("error.equipo.ip_esperada")
	}
	if i.ExpectedIP != nil {
		a, err := netip.ParseAddr(*i.ExpectedIP)
		if err != nil || !a.Is4() || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() {
			return fault.Invalid("ipEsperada", "IP inválida").T("error.equipo.ip_invalida")
		}
		t := a.String()
		i.ExpectedIP = &t
	}
	return nil
}

func (e *Device) setStreams(fl []Stream) error {
	if len(fl) > 16 {
		return fault.Invalid("flujos", "Hasta 16 flujos por equipo").T("error.equipo.flujos", "n", 16)
	}
	secret := "falta"
	if len(e.Streams) > 0 {
		secret = e.Streams[0].Secret // la contraseña es del equipo, no del canal
	}
	r := []Stream{}
	for i, f := range fl {
		if f.Path != nil && PathWithKey(*f.Path) {
			return fault.Invalid("flujos", "La ruta lleva usuario o contraseña: van en el secreto de la cámara").T("error.equipo.ruta_clave")
		}
		if generic(f.Type) && (!okStream(f) || len(fl) > 1) { // una cámara onvif o rtsp es un solo flujo
			return fault.Invalid("flujos", "Flujo inválido: rtsp con su ruta, onvif sin ella; uno solo por cámara").T("error.equipo.flujo_generico")
		}
		if !okStream(f) {
			return fault.Invalid("flujos", "Flujo inválido: tapo sin canal, o dahua con canal del 1 al 32").T("error.equipo.flujo")
		}
		if slices.ContainsFunc(fl[:i], func(or Stream) bool { return or.Type == f.Type && ptrSame(or.Channel, f.Channel) }) {
			return fault.Invalid("flujos", "Flujo repetido").T("error.equipo.flujo_repetido")
		}
		f.Secret = secret
		r = append(r, f)
	}
	e.Streams = r
	return nil
}

func ptrSame[T comparable](a, b *T) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func (l *Location) validate(floors map[string]bool) error {
	if !floors[l.Floor] {
		return fault.Invalid("lugar", "Piso desconocido: %s", l.Floor).T("error.equipo.piso", "piso", l.Floor)
	}
	for _, v := range append([]float64{l.X, l.And}, l.Label...) {
		if v < -100_000 || v > 100_000 || v != v {
			return fault.Invalid("lugar", "Coordenada fuera de rango").T("error.equipo.coordenada")
		}
	}
	if len(l.Label) != 0 && len(l.Label) != 2 {
		return fault.Invalid("lugar", "La etiqueta es [dx, dy]").T("error.equipo.etiqueta")
	}
	if l.Angle != nil && (*l.Angle < -360 || *l.Angle > 360 || *l.Angle != *l.Angle) {
		return fault.Invalid("lugar", "Ángulo fuera de rango").T("error.equipo.angulo")
	}
	return nil
}

func (v Monitoring) validate() error {
	if !slices.Contains([]string{"ping", "tcp", "fuente", "ninguna"}, v.Type) {
		return fault.Invalid("vigilancia", "Vigilancia desconocida: %s", v.Type).T("error.equipo.vigilancia", "tipo", v.Type)
	}
	if (v.Type == "tcp") != (v.Port != nil) || (v.Port != nil && (*v.Port < 1 || *v.Port > 65535)) {
		return fault.Invalid("vigilancia", "El puerto va solo con tcp, del 1 al 65535").T("error.equipo.vigilancia_puerto")
	}
	return nil
}

func (r NetworkRole) validate() error {
	if r.AP != nil {
		if _, err := text("ap", *r.AP, 40, true); err != nil {
			return err
		}
	}
	if r.Rule != nil && !slices.Contains(Rules, *r.Rule) {
		return fault.Invalid("regla", "Regla desconocida: %s", *r.Rule).T("error.equipo.regla", "regla", *r.Rule)
	}
	return nil
}

// MACs del equipo.
func (e *Device) MACs() (r []string) {
	for _, i := range e.Interfaces {
		if i.MAC != nil {
			r = append(r, *i.MAC)
		}
	}
	return r
}

// IPFija es la IP que debe tener (fija o reservada), si la hay.
func (e *Device) FixedIP() string {
	for _, i := range e.Interfaces {
		if i.ExpectedIP != nil && (i.IPMode == "fija" || i.IPMode == "reserva") {
			return *i.ExpectedIP
		}
	}
	return ""
}

// Regla de estado que aplica.
func (e *Device) Rule() string {
	if e.NetworkRole.Rule != nil {
		return *e.NetworkRole.Rule
	}
	if e.Type == "computadora" && e.Monitoring.Type == "fuente" { // el alta de la interfaz no pone regla
		return "computadora"
	}
	return "en_linea"
}

func validateNetwork(r Network) error {
	p, err := netip.ParsePrefix(r.Prefix)
	d, err2 := netip.ParseAddr(r.DHCPSince)
	if err != nil || err2 != nil || !p.Addr().Is4() || !p.Contains(d) || r.Until < 1 || r.Until > 254 {
		return fault.Invalid("red", "Direcciones inválidas").T("error.inventario.red")
	}
	return nil
}
