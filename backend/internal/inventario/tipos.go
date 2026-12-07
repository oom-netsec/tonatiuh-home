// Package inventario es la única verdad de los equipos: qué son, dónde están y cómo se conectan. La identidad es la MAC, no la IP.
package inventario

import (
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/lectura"
)

// Etapas de un equipo.
const (
	Aprobado = "aprobado"
	EnUso    = "en_uso"
	Retirado = "retirado"
)

// Principal es el diagrama que siempre existe.
const Principal = "principal"

// Catálogos: lista cerrada, para que el frontend tenga un dibujo de cada uno.
var (
	Tipos = []string{"internet", "modem", "switch", "controlador", "ap", "router", "camara", "dvr", "servidor", "computadora", "laptop", "telefono", "tableta",
		"tv", "bocina", "impresora", "impresora3d", "lavadora", "enchufe", "consola", "iot", "otro"}
	Iconos = Tipos
	Reglas = []string{"en_linea", "internet", "switch", "camaras", "computadora", "impresora", "fijo"}
	// Personales: van al grupo automático «Dispositivos comunes» mientras no tengan nodo; al darse de alta no reciben uno.
	Personales = []string{"telefono", "tableta", "computadora", "laptop"}
)

// Comunes: el id fijo del grupo automático «Dispositivos comunes»; no se guarda.
const Comunes = "00000000-0000-4000-8000-00000000c0e5"

// Equipo es un aparato.
type Equipo struct {
	ID          string     `json:"id"`
	Nombre      string     `json:"nombre"`
	Tipo        string     `json:"tipo"`
	Icono       string     `json:"icono"`
	Modelo      string     `json:"modelo"`
	Dueno       string     `json:"dueno"`
	Notas       string     `json:"notas"`
	Etapa       string     `json:"etapa"`
	EtapaPrevia string     `json:"etapaPrevia,omitempty"`
	Interfaces  []Interfaz `json:"interfaces"`
	Lugar       *Lugar     `json:"lugar"`
	Vigilancia  Vigilancia `json:"vigilancia"`
	RolRed      RolRed     `json:"rolRed"`
	Flujos      []Flujo    `json:"flujos"`
	ReemplazaA  *string    `json:"reemplazaA"`
	Revision    int        `json:"revision"`
	Ficha
}

// Interfaz de red de un equipo.
type Interfaz struct {
	ID         string  `json:"id"`
	MAC        *string `json:"mac"`
	ModoIP     string  `json:"modoIp"` // fija | reserva | dhcp | ninguna
	IPEsperada *string `json:"ipEsperada"`
}

// Lugar en cm reales de la casa.
type Lugar struct {
	Piso     string    `json:"piso"`
	X        float64   `json:"x"`
	Y        float64   `json:"y"`
	Angulo   *float64  `json:"angulo"`
	Etiqueta []float64 `json:"etiqueta"`
}

// Vigilancia dice cómo se sabe si está bien.
type Vigilancia struct {
	Tipo              string `json:"tipo"` // ping | tcp | fuente | ninguna
	Puerto            *int   `json:"puerto"`
	Calidad           bool   `json:"calidad"`
	SeApagaAProposito bool   `json:"seApagaAProposito"`
}

// RolRed es su papel en la red.
type RolRed struct {
	EmisorSyslog bool    `json:"emisorSyslog"`
	Presencia    bool    `json:"presencia"`
	PuntoFijo    bool    `json:"puntoFijo"`
	AP           *string `json:"ap"`    // nombre del AP como lo llama el EWC
	Regla        *string `json:"regla"` // regla de estado propia
}

// Flujo de una cámara. Secreto lo pone el núcleo, no quien edita.
type Flujo struct {
	Tipo    string  `json:"tipo"` // tapo | dahua | onvif | rtsp
	Canal   *int    `json:"canal"`
	Secreto string  `json:"secreto"`          // puesto | falta
	Ruta    *string `json:"ruta,omitempty"`   // rtsp: ruta y consulta en la cámara
	Puerto  *int    `json:"puerto,omitempty"` // rtsp: RTSP (sin él, 554); onvif: el del servicio (sin él, 80)
	Perfil  *string `json:"perfil,omitempty"` // onvif: token del perfil (sin él, el de menor resolución)
}

// RutaRTSP: la de un flujo rtsp, sin usuario ni contraseña (esos van en el secreto).
var RutaRTSP = regexp.MustCompile(`^/[A-Za-z0-9._~!$&'()*+,;=:@/%?-]{0,200}$`)

// RutaConClave: la consulta de la ruta lleva usuario o contraseña (van en el secreto de la cámara, nunca en el inventario).
func RutaConClave(ruta string) bool {
	_, q, _ := strings.Cut(ruta, "?")
	for _, par := range strings.FieldsFunc(q, func(r rune) bool { return r == '&' || r == ';' }) {
		k, _, _ := strings.Cut(par, "=")
		if k, err := url.QueryUnescape(k); err == nil && slices.Contains([]string{"user", "usuario", "username", "pass", "pwd", "password", "passwd", "contrasena", "clave", "secret"}, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

// generico: onvif o rtsp.
func generico(tipo string) bool { return tipo == "onvif" || tipo == "rtsp" }

// flujoBien: lo de cada tipo, y nada que no sea suyo.
func flujoBien(f Flujo) bool {
	switch f.Tipo {
	case "tapo", "dahua":
		return (f.Tipo == "dahua") == (f.Canal != nil) && (f.Canal == nil || *f.Canal >= 1 && *f.Canal <= 32) && f.Ruta == nil && f.Puerto == nil && f.Perfil == nil
	case "rtsp":
		return f.Canal == nil && f.Perfil == nil && f.Ruta != nil && RutaRTSP.MatchString(*f.Ruta) && (f.Puerto == nil || *f.Puerto >= 1 && *f.Puerto <= 65535)
	case "onvif":
		return f.Canal == nil && f.Ruta == nil && (f.Puerto == nil || *f.Puerto >= 1 && *f.Puerto <= 65535) &&
			(f.Perfil == nil || *f.Perfil != "" && len(*f.Perfil) <= 64 && strings.IndexFunc(*f.Perfil, func(r rune) bool { return r < 32 || r == 127 }) < 0)
	}
	return false
}

// Extremo de un enlace.
type Extremo struct {
	Equipo string  `json:"equipo"`
	Puerto *string `json:"puerto"`
}

// Enlace entre dos equipos.
type Enlace struct {
	ID     string  `json:"id"`
	A      Extremo `json:"a"`
	B      Extremo `json:"b"`
	Tipo   string  `json:"tipo"` // cable | wifi | logico
	Origen string  `json:"origen"`
}

// Nodo de un diagrama.
type Nodo struct {
	Equipo string  `json:"equipo"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Grupo  *string `json:"grupo"`
}

// Grupo de un diagrama.
type Grupo struct {
	ID     string  `json:"id"`
	Titulo string  `json:"titulo"`
	Color  string  `json:"color"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Ancho  float64 `json:"ancho"`
	Alto   float64 `json:"alto"`
}

// Diagrama es una vista: dónde va cada nodo.
type Diagrama struct {
	ID       string  `json:"id"`
	Titulo   string  `json:"titulo"`
	Revision int     `json:"revision"`
	Nodos    []Nodo  `json:"nodos"`
	Grupos   []Grupo `json:"grupos"`
}

// Piso de la casa. Muros: cada uno es una línea [x1, y1, x2, y2, …].
type Piso struct {
	ID       string      `json:"id"`
	Titulo   string      `json:"titulo"`
	AlturaCm int         `json:"alturaCm"`
	Muros    [][]float64 `json:"muros"`
	Cuartos  []Cuarto    `json:"cuartos"`
	Dibujo   Dibujo      `json:"dibujo"`
	AnchoCm  *int        `json:"anchoCm,omitempty"` // 0.2: las medidas que estiran la imagen de fondo; nulas en un piso de antes
	FondoCm  *int        `json:"fondoCm,omitempty"`
	Fondo    *Fondo      `json:"fondo,omitempty"` // lo que se sabe de su imagen de fondo; el archivo lo guarda el servidor
}

// Fondo: la imagen de fondo de un piso, ya saneada.
type Fondo struct {
	Tipo     string    `json:"tipo"`
	Bytes    int       `json:"bytes"`
	Ancho    *int      `json:"ancho"`
	Alto     *int      `json:"alto"`
	Cambiado time.Time `json:"cambiado"`
}

// Cuarto con su contorno real (Puntos) y cómo se pinta en el plano imprimible.
type Cuarto struct {
	Nombre   string      `json:"nombre"`
	X        float64     `json:"x"`
	Y        float64     `json:"y"`
	Ancho    float64     `json:"ancho"`
	Fondo    float64     `json:"fondo"`
	Puntos   [][]float64 `json:"puntos,omitempty"`
	Color    string      `json:"color,omitempty"`
	Nota     string      `json:"nota,omitempty"`
	Estilo   string      `json:"estilo,omitempty"` // punteado | pergola
	Etiqueta []float64   `json:"etiqueta,omitempty"`
	Vertical bool        `json:"vertical,omitempty"`
	Acostado []float64   `json:"acostado,omitempty"` // dónde va el nombre en la versión acostada
}

// Dibujo es lo que el plano imprimible lleva además de los cuartos.
type Dibujo struct {
	Escalera       [][]float64 `json:"escalera,omitempty"`
	EscaleraNombre string      `json:"escaleraNombre,omitempty"`
	Entrada        [][]float64 `json:"entrada,omitempty"`
}

// Red son las direcciones de la casa.
type Red struct {
	Prefijo   string `json:"prefijo"`   // 192.0.2.0/24
	DHCPDesde string `json:"dhcpDesde"` // primera que reparte el módem
	Hasta     int    `json:"hasta"`     // de la app anterior: ya no acota nada
}

// Nuevo son los campos que se pueden poner; nulo = sin cambio.
type Nuevo struct {
	Nombre, Tipo                string
	Icono, Modelo, Dueno, Notas *string
	MACs                        *[]string
	Interfaces                  *[]InterfazNueva // si viene, manda sobre MACs
	Lugar                       *Lugar
	Vigilancia                  *Vigilancia
	RolRed                      *RolRed
	Flujos                      *[]Flujo
	Ficha                       FichaNueva
	ConservarSecreto            bool // Quien llama ya comprobó el PIN; sin él, cambiar IP, MAC o flujo deja la contraseña en «falta»
}

// InterfazNueva es lo que se puede decir de una interfaz. PoneIP distingue «IP nula» de «sin cambio».
type InterfazNueva struct {
	MAC    string
	ModoIP *string
	IP     *string
	PoneIP bool
}

func texto(campo, t string, max int, obligatorio bool) (string, error) {
	t = strings.TrimSpace(t)
	if !utf8.ValidString(t) || utf8.RuneCountInString(t) > max || (obligatorio && t == "") {
		return "", fallo.Invalido(campo, "%s: hasta %d caracteres", campo, max).T("error.equipo.hasta", "campo", campo, "n", max)
	}
	for _, r := range t {
		if unicode.IsControl(r) && (r != '\n' || campo != "notas") {
			return "", fallo.Invalido(campo, "%s: sin caracteres de control", campo).T("error.equipo.control", "campo", campo)
		}
	}
	return t, nil
}

func (n Nuevo) aplicar(e *Equipo, pisos map[string]bool) (err error) {
	if e.Nombre, err = texto("nombre", n.Nombre, 40, true); err != nil {
		return err
	}
	if !slices.Contains(Tipos, n.Tipo) {
		return fallo.Invalido("tipo", "Tipo desconocido: %s", n.Tipo).T("error.equipo.tipo", "tipo", n.Tipo)
	}
	e.Tipo = n.Tipo
	for _, c := range []struct {
		v       *string
		campo   string
		max     int
		destino *string
	}{{n.Icono, "icono", 40, &e.Icono}, {n.Modelo, "modelo", 60, &e.Modelo}, {n.Dueno, "dueno", 40, &e.Dueno}, {n.Notas, "notas", 2000, &e.Notas}} {
		if c.v != nil {
			if *c.destino, err = texto(c.campo, *c.v, c.max, false); err != nil {
				return err
			}
		}
	}
	if e.Icono == "" {
		e.Icono = e.Tipo
	}
	if !slices.Contains(Iconos, e.Icono) {
		return fallo.Invalido("icono", "Icono desconocido: %s", e.Icono).T("error.equipo.icono", "icono", e.Icono)
	}
	if err := n.Ficha.aplicar(&e.Ficha); err != nil {
		return err
	}
	if n.Interfaces != nil {
		if err := e.ponerInterfaces(*n.Interfaces); err != nil {
			return err
		}
	} else if n.MACs != nil {
		if err := e.ponerMACs(*n.MACs); err != nil {
			return err
		}
	}
	if n.Lugar != nil {
		if err := n.Lugar.validar(pisos); err != nil {
			return err
		}
		e.Lugar = n.Lugar
	}
	if n.Vigilancia != nil {
		if err := n.Vigilancia.validar(); err != nil {
			return err
		}
		e.Vigilancia = *n.Vigilancia
	}
	if n.RolRed != nil {
		if err := n.RolRed.validar(); err != nil {
			return err
		}
		e.RolRed = *n.RolRed
	}
	if n.Flujos != nil {
		return e.ponerFlujos(*n.Flujos)
	}
	return nil
}

func (e *Equipo) ponerMACs(macs []string) error {
	if len(macs) > 16 {
		return fallo.Invalido("macs", "Hasta 16 interfaces por equipo").T("error.equipo.interfaces", "n", 16)
	}
	var r []Interfaz
	for i, m := range macs {
		if !lectura.MACValida(m) || slices.Contains(macs[:i], m) {
			return fallo.Invalido("macs", "MAC inválida o repetida: %s", m).T("error.equipo.mac_invalida_o_repetida", "mac", m)
		}
		k := slices.IndexFunc(e.Interfaces, func(x Interfaz) bool { return x.MAC != nil && *x.MAC == m })
		if k >= 0 {
			r = append(r, e.Interfaces[k])
		} else {
			r = append(r, Interfaz{ID: ids.Nuevo(), MAC: &m, ModoIP: "dhcp"})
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
func (e *Equipo) ponerInterfaces(l []InterfazNueva) error {
	macs := make([]string, len(l))
	for i, x := range l {
		macs[i] = x.MAC
	}
	if err := e.ponerMACs(macs); err != nil {
		return err
	}
	for _, x := range l {
		i := &e.Interfaces[slices.IndexFunc(e.Interfaces, func(y Interfaz) bool { return y.MAC != nil && *y.MAC == x.MAC })]
		if x.ModoIP != nil {
			if !slices.Contains([]string{"fija", "reserva", "dhcp", "ninguna"}, *x.ModoIP) {
				return fallo.Invalido("modoIp", "Modo de IP desconocido").T("error.equipo.modo_ip")
			}
			i.ModoIP = *x.ModoIP
			if (i.ModoIP == "dhcp" || i.ModoIP == "ninguna") && !x.PoneIP {
				i.IPEsperada = nil
			}
		}
		if x.PoneIP {
			i.IPEsperada = x.IP
		}
		if err := i.validarIP(); err != nil {
			return err
		}
	}
	return nil
}

// validarIP: el modo, y la IP esperada con «fija» o «reserva» y solo con ellas. La deja en su forma corta.
func (i *Interfaz) validarIP() error {
	if !slices.Contains([]string{"fija", "reserva", "dhcp", "ninguna"}, i.ModoIP) {
		return fallo.Invalido("modoIp", "Modo de IP desconocido").T("error.equipo.modo_ip")
	}
	fijo := i.ModoIP == "fija" || i.ModoIP == "reserva"
	if fijo != (i.IPEsperada != nil) {
		return fallo.Invalido("ipEsperada", "La IP esperada va con «fija» o «reserva», y solo con ellas").T("error.equipo.ip_esperada")
	}
	if i.IPEsperada != nil {
		a, err := netip.ParseAddr(*i.IPEsperada)
		if err != nil || !a.Is4() || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() {
			return fallo.Invalido("ipEsperada", "IP inválida").T("error.equipo.ip_invalida")
		}
		t := a.String()
		i.IPEsperada = &t
	}
	return nil
}

func (e *Equipo) ponerFlujos(fl []Flujo) error {
	if len(fl) > 16 {
		return fallo.Invalido("flujos", "Hasta 16 flujos por equipo").T("error.equipo.flujos", "n", 16)
	}
	secreto := "falta"
	if len(e.Flujos) > 0 {
		secreto = e.Flujos[0].Secreto // la contraseña es del equipo, no del canal
	}
	r := []Flujo{}
	for i, f := range fl {
		if f.Ruta != nil && RutaConClave(*f.Ruta) {
			return fallo.Invalido("flujos", "La ruta lleva usuario o contraseña: van en el secreto de la cámara").T("error.equipo.ruta_clave")
		}
		if generico(f.Tipo) && (!flujoBien(f) || len(fl) > 1) { // una cámara onvif o rtsp es un solo flujo
			return fallo.Invalido("flujos", "Flujo inválido: rtsp con su ruta, onvif sin ella; uno solo por cámara").T("error.equipo.flujo_generico")
		}
		if !flujoBien(f) {
			return fallo.Invalido("flujos", "Flujo inválido: tapo sin canal, o dahua con canal del 1 al 32").T("error.equipo.flujo")
		}
		if slices.ContainsFunc(fl[:i], func(o Flujo) bool { return o.Tipo == f.Tipo && igualPtr(o.Canal, f.Canal) }) {
			return fallo.Invalido("flujos", "Flujo repetido").T("error.equipo.flujo_repetido")
		}
		f.Secreto = secreto
		r = append(r, f)
	}
	e.Flujos = r
	return nil
}

func igualPtr[T comparable](a, b *T) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

func (l *Lugar) validar(pisos map[string]bool) error {
	if !pisos[l.Piso] {
		return fallo.Invalido("lugar", "Piso desconocido: %s", l.Piso).T("error.equipo.piso", "piso", l.Piso)
	}
	for _, v := range append([]float64{l.X, l.Y}, l.Etiqueta...) {
		if v < -100_000 || v > 100_000 || v != v {
			return fallo.Invalido("lugar", "Coordenada fuera de rango").T("error.equipo.coordenada")
		}
	}
	if len(l.Etiqueta) != 0 && len(l.Etiqueta) != 2 {
		return fallo.Invalido("lugar", "La etiqueta es [dx, dy]").T("error.equipo.etiqueta")
	}
	if l.Angulo != nil && (*l.Angulo < -360 || *l.Angulo > 360 || *l.Angulo != *l.Angulo) {
		return fallo.Invalido("lugar", "Ángulo fuera de rango").T("error.equipo.angulo")
	}
	return nil
}

func (v Vigilancia) validar() error {
	if !slices.Contains([]string{"ping", "tcp", "fuente", "ninguna"}, v.Tipo) {
		return fallo.Invalido("vigilancia", "Vigilancia desconocida: %s", v.Tipo).T("error.equipo.vigilancia", "tipo", v.Tipo)
	}
	if (v.Tipo == "tcp") != (v.Puerto != nil) || (v.Puerto != nil && (*v.Puerto < 1 || *v.Puerto > 65535)) {
		return fallo.Invalido("vigilancia", "El puerto va solo con tcp, del 1 al 65535").T("error.equipo.vigilancia_puerto")
	}
	return nil
}

func (r RolRed) validar() error {
	if r.AP != nil {
		if _, err := texto("ap", *r.AP, 40, true); err != nil {
			return err
		}
	}
	if r.Regla != nil && !slices.Contains(Reglas, *r.Regla) {
		return fallo.Invalido("regla", "Regla desconocida: %s", *r.Regla).T("error.equipo.regla", "regla", *r.Regla)
	}
	return nil
}

// MACs del equipo.
func (e *Equipo) MACs() (r []string) {
	for _, i := range e.Interfaces {
		if i.MAC != nil {
			r = append(r, *i.MAC)
		}
	}
	return r
}

// IPFija es la IP que debe tener (fija o reservada), si la hay.
func (e *Equipo) IPFija() string {
	for _, i := range e.Interfaces {
		if i.IPEsperada != nil && (i.ModoIP == "fija" || i.ModoIP == "reserva") {
			return *i.IPEsperada
		}
	}
	return ""
}

// Regla de estado que aplica.
func (e *Equipo) Regla() string {
	if e.RolRed.Regla != nil {
		return *e.RolRed.Regla
	}
	if e.Tipo == "computadora" && e.Vigilancia.Tipo == "fuente" { // el alta de la interfaz no pone regla
		return "computadora"
	}
	return "en_linea"
}

func validarRed(r Red) error {
	p, err := netip.ParsePrefix(r.Prefijo)
	d, err2 := netip.ParseAddr(r.DHCPDesde)
	if err != nil || err2 != nil || !p.Addr().Is4() || !p.Contains(d) || r.Hasta < 1 || r.Hasta > 254 {
		return fallo.Invalido("red", "Direcciones inválidas").T("error.inventario.red")
	}
	return nil
}
