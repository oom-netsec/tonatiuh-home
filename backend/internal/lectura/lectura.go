// Package lectura es el vocabulario entre el recolector y el núcleo: qué se lee de cada fuente y qué pide el núcleo a cambio.
// Regla (ADR 0007): cada dato nombra la pantalla o regla que lo usa; sin eso, no se lee.
package lectura

import (
	"encoding/json"
	"math"
	"net/netip"
	"time"
)

// Fuentes conocidas. El núcleo rechaza cualquier otra.
const (
	Switch     = "switch"
	WiFi       = "ewc"
	Vecinos    = "vecinos"
	Sondas     = "sondas"
	Internet   = "internet"
	Velocidad  = "velocidad"
	Consumo    = "consumo"
	PC         = "computadora"
	Impresora  = "impresora"
	Host       = "host"
	Observados = "observados" // 0.1: lo que ve el descubridor
	Camaras    = "camaras"
	Syslog     = "syslog"
	Bambu      = "bambu"
	Agentes    = "agentes" //
	Tplink     = "tplink"  //
)

// Lote es una lectura de una fuente. Con Error, Datos va vacío: nunca se confunde «no contestó» con «no hay nada».
type Lote struct {
	Fuente string          `json:"fuente"`
	Cuando time.Time       `json:"cuando"`
	CadaS  int             `json:"cadaS"`
	Error  string          `json:"error,omitempty"`
	Datos  json.RawMessage `json:"datos,omitempty"`
}

// ConDatos: trae lectura. Un lote con datos y además un error es una lectura que sirve a medias; solo con error no es una lectura vacía.
func (l Lote) ConDatos() bool { return l.Error == "" || len(l.Datos) > 0 && string(l.Datos) != "null" }

// Ordenes es lo que el núcleo contesta a cada lote: a quién vigilar y a qué ritmo.
type Ordenes struct {
	Objetivos []Objetivo    `json:"objetivos"`
	Emisores  []Emisor      `json:"emisores"`
	Camaras   []Camara      `json:"camaras"`
	EnVivo    bool          `json:"enVivo"`            // alguien mira la vista en vivo: switch cada 10 s y EWC cada 30 s
	Agentes   []AgenteOrden `json:"agentes,omitempty"` // los que tienen credencial: lo de otro usuario no se toma
}

// AgenteOrden: de qué equipo es cada usuario de agente.
type AgenteOrden struct {
	Usuario string `json:"usuario"`
	Equipo  string `json:"equipo"`
	// Desde: cuándo vio el núcleo el acuse del host de que mosquitto ya aplicó la credencial vigente (hora del servidor). El usuario
	// sale del equipo, así que una alta nueva tiene el mismo: lo que llegó antes de esta hora no cuenta.
	Desde time.Time `json:"desde,omitzero"`
	// Pendiente: el host todavía no acusa la credencial: lo que llegue de este usuario se tira y se cuenta.
	Pendiente bool `json:"pendiente,omitempty"`
}

// DatosAgente es lo último que dijo el agente de un equipo (agentes.yaml): Equipos → Computadoras, salud, ficha.
type DatosAgente struct {
	Usuario         string           `json:"usuario"`
	Equipo          string           `json:"equipo"`
	Leido           time.Time        `json:"leido"` // cero: no ha dicho nada desde que arrancó el recolector
	CPU             *float64         `json:"cpu"`
	RAM             *float64         `json:"ram"`
	EncendidoH      *float64         `json:"encendidoH"`
	Discos          []Disco          `json:"discos"`
	Servicios       []ServicioAgente `json:"servicios"`
	SO              string           `json:"so"`
	Parches         *int             `json:"parches"`
	ParchesRevisado *time.Time       `json:"parchesRevisado"`
	HoraRara        bool             `json:"horaRara"`    // su hora difiere más de 10 min de la del servidor
	Descartados     int              `json:"descartados"` // de más de 16 KB, ilegibles o antes de tiempo
}

// ServicioAgente vigilado, como lo dijo.
type ServicioAgente struct {
	Nombre string `json:"nombre"`
	Activo bool   `json:"activo"`
}

// Objetivo es un equipo que se vigila con ping o TCP (pantallas Equipos, diagrama y portada).
type Objetivo struct {
	Equipo string `json:"equipo"`
	IP     string `json:"ip"`
	Tipo   string `json:"tipo"` // ping | tcp
	Puerto int    `json:"puerto,omitempty"`
}

// Emisor es un equipo del que se guarda su syslog, en la carpeta Nombre.
type Emisor struct {
	IP     string `json:"ip"`
	Nombre string `json:"nombre"`
}

// Camara es un flujo que go2rtc debe servir.
type Camara struct {
	Equipo string `json:"equipo"`
	IP     string `json:"ip"`
	Tipo   string `json:"tipo"` // tapo | dahua | onvif | rtsp
	Canal  int    `json:"canal"`
	Flujo  string `json:"flujo"`            // nombre del flujo en go2rtc
	Ruta   string `json:"ruta,omitempty"`   // rtsp
	Puerto int    `json:"puerto,omitempty"` // rtsp: el de RTSP; onvif: el del servicio; 0 = el de siempre
	Perfil string `json:"perfil,omitempty"` // onvif; vacío = el de menor resolución
	// SinSecreto: la contraseña está en «falta» (cambió la IP, la MAC o el flujo sin PIN): la guardada no se usa.
	SinSecreto bool `json:"sinSecreto,omitempty"`
}

// DatosWiFi: clientes y APs del EWC (pantallas Wi-Fi, mapa de distancia, presencia, expediente; reglas de salud).
type DatosWiFi struct {
	Clientes []Cliente `json:"clientes"`
	APs      []AP      `json:"aps"`
	// lo que dicen de sí mismos el controlador y sus AP
	Versiones []Version `json:"versiones,omitempty"`
}

// SinSenal es el RSSI de un cliente del que el AP aún no da medición (el EWC no lo manda): de aquí para abajo no se calcula nada con él.
const SinSenal = -100

// Cliente es un equipo en el Wi-Fi Cisco.
type Cliente struct {
	MAC   string     `json:"mac"`
	IP    string     `json:"ip"`
	AP    string     `json:"ap"`
	SSID  string     `json:"ssid"`
	Banda string     `json:"banda"`
	Canal int        `json:"canal"`
	RSSI  int        `json:"rssi"`
	SNR   int        `json:"snr"`
	Mbps  int        `json:"mbps"`
	Desde *time.Time `json:"desde,omitempty"`
	// del controlador; vacíos si no los dice
	Protocolo     string `json:"protocolo,omitempty"` // 802.11ax, ac, n…
	Flujos        *int   `json:"flujos,omitempty"`    // espaciales
	VLAN          *int   `json:"vlan,omitempty"`
	Autenticacion string `json:"autenticacion,omitempty"` // WPA2-PSK, WPA3-SAE…
}

// ConSenal: el AP ya midió su señal.
func (c Cliente) ConSenal() bool { return c.RSSI > SinSenal }

// BandaSabida es la banda, o vacío si no se sabe: sin canal el EWC no la da (la de 6 GHz sale del tipo de radio).
func (c Cliente) BandaSabida() string {
	if c.Banda == "6 GHz" || (c.Canal > 0 || c.AP == APTplink) && (c.Banda == "2.4 GHz" || c.Banda == "5 GHz") { // el TP-Link la dice sin canal
		return c.Banda
	}
	return ""
}

// AP es un punto de acceso; MACRadio relaciona los avisos de dominio regulatorio con su radio (regla radio_apagada).
type AP struct {
	Nombre   string  `json:"nombre"`
	IP       string  `json:"ip"`
	MACRadio string  `json:"macRadio"`
	Modelo   string  `json:"modelo"`
	Radios   []Radio `json:"radios"`
}

// Radio de un AP.
type Radio struct {
	Banda      string `json:"banda"`
	Canal      *int   `json:"canal"`
	AnchoMHz   *int   `json:"anchoMhz"`
	Encendido  bool   `json:"encendido"`
	UsoCanal   *int   `json:"usoCanal"`
	Estaciones *int   `json:"estaciones"`
}

// Vecino es una red ajena que oye un AP (pantalla Vecinos, canal sugerido).
type Vecino struct {
	MAC   string `json:"mac"`
	SSID  string `json:"ssid"`
	RSSI  int    `json:"rssi"`
	AP    string `json:"ap"`
	Banda string `json:"banda"`
	Canal int    `json:"canal"`
}

// DatosSwitch: totales y puertos (pantallas Switch y Energía; reglas de salud e incidentes).
type DatosSwitch struct {
	Host        string              `json:"host,omitempty"` // su dirección: con ella se casa con el equipo del inventario
	Temperatura *float64            `json:"temperatura"`
	CPU         *float64            `json:"cpu"`
	PoEUsadoW   *float64            `json:"poeUsadoW"`
	PoEPresupW  *float64            `json:"poePresupuestoW"`
	EncendidoS  *int64              `json:"encendidoS"`
	STPCambios  *int64              `json:"stpCambios"`
	VLANs       []int               `json:"vlans"`
	Puertos     []Puerto            `json:"puertos"`
	ARP         map[string]string   `json:"arp"`           // MAC → IP, para saber la IP de lo que va por cable
	IPs         map[string][]string `json:"ips,omitempty"` // MAC → todas, si tiene varias
	Versiones   []Version           `json:"versiones,omitempty"`
}

// Puerto físico del switch. Las tasas salen de comparar con la lectura anterior; nulas si no se puede.
type Puerto struct {
	Puerto      string      `json:"puerto"`
	N           int         `json:"n"`
	IfIndex     int         `json:"ifIndex,omitempty"` // el del switch (para las vistas SNMP de la auditoría); 0 si no se sabe
	Descripcion string      `json:"descripcion"`
	Estado      string      `json:"estado"` // arriba | abajo | apagado
	Mbps        int         `json:"mbps"`
	Duplex      string      `json:"duplex"`
	VLAN        *int        `json:"vlan"`
	Troncal     bool        `json:"troncal"`
	EntradaBps  *int64      `json:"entradaBps"`
	SalidaBps   *int64      `json:"salidaBps"`
	Errores     *int64      `json:"errores"`
	Descartes   *int64      `json:"descartes"`
	Segundos    float64     `json:"segundos"`
	PoE         *PoE        `json:"poe"`
	Vecino      *VecinoCDP  `json:"vecino"`
	MACs        []MACPuerto `json:"macs"`
	CambioHaceS *int64      `json:"cambioHaceS"`
}

// PoE de un puerto.
type PoE struct {
	Estado string  `json:"estado"`
	Clase  int     `json:"clase"`
	Watts  float64 `json:"watts"`
}

// VecinoCDP es lo que anuncia el equipo del otro lado.
type VecinoCDP struct {
	Nombre     string `json:"nombre"`
	Puerto     string `json:"puerto"`
	Plataforma string `json:"plataforma"`
}

// MACPuerto es una MAC aprendida en un puerto.
type MACPuerto struct {
	MAC string `json:"mac"`
	IP  string `json:"ip"`
}

// Sonda es el resultado de vigilar un equipo: estado en pantallas y, con «calidad», latencia y pérdida.
type Sonda struct {
	Equipo     string   `json:"equipo"`
	OK         bool     `json:"ok"`
	LatenciaMs *float64 `json:"latenciaMs"`
	PerdidaPct float64  `json:"perdidaPct"`
}

// DatosInternet: internet y módem (portada, Proveedor, incidentes).
type DatosInternet struct {
	EnLinea    bool     `json:"enLinea"`
	Modem      bool     `json:"modem"`
	LatenciaMs *float64 `json:"latenciaMs"`
	PerdidaPct *float64 `json:"perdidaPct"` // de las últimas 10 lecturas
	// PerdidaRecientePct es la de las últimas 3: dice si la pérdida sigue.
	PerdidaRecientePct *float64 `json:"perdidaRecientePct,omitempty"`
}

// DatosVelocidad: cada 4 h (portada, Proveedor).
type DatosVelocidad struct {
	BajadaMbps float64 `json:"bajadaMbps"`
	SubidaMbps float64 `json:"subidaMbps"`
}

// DatosConsumo: lo que pasa por el módem, de sus contadores UPnP (portada).
type DatosConsumo struct {
	BajadaBps float64 `json:"bajadaBps"`
	SubidaBps float64 `json:"subidaBps"`
}

// DatosPC: una PC por MQTT (Equipos → Computadoras, gráfica de 24 h). La MAC dice qué equipo es.
type DatosPC struct {
	MAC        string    `json:"mac"`
	CPU        *float64  `json:"cpu"`
	RAM        *float64  `json:"ram"`
	Disco      *float64  `json:"disco"`
	EncendidoH *float64  `json:"encendidoH"`
	SSH        *bool     `json:"ssh"`
	Discos     []Disco   `json:"discos"`
	Leido      time.Time `json:"leido"` // cero: se escucha, pero no ha dicho nada
}

// Disco de una computadora.
type Disco struct {
	Nombre string   `json:"nombre"`
	Pct    *float64 `json:"pct"`
}

// DatosImpresora: HP por IPP (Equipos → Impresora).
type DatosImpresora struct {
	IP        string    `json:"ip"`
	Estado    string    `json:"estado"`
	Tintas    []Tinta   `json:"tintas"`
	Versiones []Version `json:"versiones,omitempty"`
}

// Tinta de la impresora; -1 no existe: sin dato es nulo.
type Tinta struct {
	Color      string `json:"color"`
	Porcentaje *int   `json:"porcentaje"`
}

// DatosBambu: impresora 3D por la nube (Equipos → Impresora 3D, pared). Estado ya en español.
type DatosBambu struct {
	EnLinea    bool         `json:"enLinea"`
	Estado     string       `json:"estado"`
	Avance     *float64     `json:"avance"`
	Capa       *int         `json:"capa"`
	Capas      *int         `json:"capas"`
	RestanteS  *int         `json:"restanteS"`
	Termina    *time.Time   `json:"termina"`
	Tarea      *string      `json:"tarea"`
	Portada    bool         `json:"portada"`
	Boquilla   *Temperatura `json:"boquilla"`
	Cama       *Temperatura `json:"cama"`
	Luz        *bool        `json:"luz"`
	AMS        []Bandeja    `json:"ams"`
	HumedadAMS *int         `json:"humedadAms"`
	Errores    []string     `json:"errores"`
	Leido      *time.Time   `json:"leido"`
}

// Temperatura medida y pedida.
type Temperatura struct {
	Actual   float64 `json:"actual"`
	Objetivo float64 `json:"objetivo"`
}

// Bandeja del AMS; desde 1.
type Bandeja struct {
	Bandeja  int    `json:"bandeja"`
	Material string `json:"material"`
	Color    string `json:"color"`
	Activa   bool   `json:"activa"`
}

// DatosHost (Operación → Host): la máquina donde corre Tonatiuh. Voltaje y freno solo en una Raspberry Pi, y solo lo que su kernel publica; nulos, no se saben.
type DatosHost struct {
	EsRaspberry    bool      `json:"esRaspberry"`
	Temperatura    *float64  `json:"temperatura"`
	BajoVoltaje    *bool     `json:"bajoVoltajeAhora,omitempty"`
	BajoVoltajeArr *bool     `json:"bajoVoltajeDesdeArranque,omitempty"`
	Frenada        *bool     `json:"frenadaAhora,omitempty"`
	FrenadaArr     *bool     `json:"frenadaDesdeArranque,omitempty"`
	DiscoLibreGb   float64   `json:"discoLibreGb"`
	DiscoPct       float64   `json:"discoPct"`
	RAMPct         float64   `json:"ramPct"`
	Carga          float64   `json:"carga"`
	EncendidoH     float64   `json:"encendidoH"`
	Versiones      []Version `json:"versiones,omitempty"`
}

// DatosCamara es el estado de un flujo en go2rtc (pantalla Cámaras).
type DatosCamara struct {
	Flujo   string   `json:"flujo"`
	OK      bool     `json:"ok"`
	Codec   string   `json:"codec"`
	Version *Version `json:"version,omitempty"` // la que dijo por ONVIF, cuando se le pregunta
}

// Lo que dice la fuente tplink cuando no lee: el texto mismo de su clave (tplink.ocupado, tplink.bloqueado, tplink.contrasena), sin nada secreto.
const (
	TplinkOcupado      = "Hay otra sesión de administrador abierta en el TP-Link: no se expulsa; se reintenta en la siguiente vuelta"
	TplinkBloqueado    = "El TP-Link bloqueó la entrada por demasiados intentos (2 h): no se reintenta hasta que pase"
	TplinkContrasena   = "El TP-Link no aceptó el usuario o la contraseña: no se reintenta hasta que cambien los secretos"
	TplinkSesionPropia = "La sesión anterior de Tonatiuh en el TP-Link no se cerró: no se abre otra hasta que el aparato la caduque"
	TplinkRechazo      = "El TP-Link rechazó la entrada (la contraseña o el protocolo): no se reintenta hasta que cambien los secretos"
)

// APTplink: el «AP» de los clientes del TP-Link; ViaTplink: dónde se vio uno de ellos (lugar.tplink).
const (
	APTplink  = "TP-Link"
	ViaTplink = "vía TP-Link"
)

// Cliente: uno del TP-Link como un cliente Wi-Fi, para la historia: su AP es «TP-Link», sin señal ni canal. leido es
// cuándo se leyó (con él sale «desde»). Falso si no es Wi-Fi (por cable al TP-Link).
func (c ClienteTplink) Cliente(leido time.Time) (Cliente, bool) {
	if c.Cableado {
		return Cliente{}, false
	}
	r := Cliente{MAC: c.MAC, IP: c.IP, AP: APTplink, SSID: c.SSID, Banda: c.Banda, RSSI: SinSenal}
	if c.Mbps != nil {
		r.Mbps = int(math.Ceil(*c.Mbps)) // en la historia, entero: menos de 1 Mb/s no es «sin dato»
	}
	if c.ConectadoS != nil {
		r.Desde = new(leido.Add(-time.Duration(*c.ConectadoS) * time.Second).UTC())
	}
	return r, true
}

// DatosTplink: los clientes del TP-Link. Sin los desconectados ni los sin IP; este firmware no da la señal.
type DatosTplink struct {
	Clientes []ClienteTplink `json:"clientes"`
	IP       string          `json:"ip"`               // la de tplink.url: con ella el núcleo deduce el puerto del switch donde cuelga
	Puerto   string          `json:"puerto,omitempty"` // tplink.puerto, por si no se deduce
}

// ClienteTplink: lo que dice el TP-Link de un cliente.
type ClienteTplink struct {
	MAC       string `json:"mac"`
	IP        string `json:"ip"`
	Nombre    string `json:"nombre"`
	Banda     string `json:"banda"` // «2.4 GHz», «5 GHz», «6 GHz»; vacía si va por cable o no se entiende
	Cableado  bool   `json:"cableado"`
	Invitado  bool   `json:"invitado"`
	BajadaBps *int64 `json:"bajadaBps"` // bits por segundo (su downloadSpeed viene en bytes)
	SubidaBps *int64 `json:"subidaBps"`
	// nulos o vacíos si no los da
	Mbps       *float64 `json:"mbps,omitempty"`       // su txrate (kbps) / 1000, con un decimal
	ConectadoS *int64   `json:"conectadoS,omitempty"` // su onlineTime: segundos conectado hasta la lectura
	SSID       string   `json:"ssid,omitempty"`       // el de su banda, de su configuración Wi-Fi
}

// DatosSyslog cuenta lo recibido (Ajustes → Fuentes).
type DatosSyslog struct {
	Guardados   int64 `json:"guardados"`
	Descartados int64 `json:"descartados"`
	Ajenos      int64 `json:"ajenos,omitempty"` // 0.3: from addresses that aren't inventory emitters (not stored)
	// ConfigTopado: la última vez (unix) que se descartó un CONFIG_I por pasar de su tope por minuto; 0 si nunca
	ConfigTopado int64 `json:"configTopado,omitempty"`
}

// IPDeAparato: lo que no puede ser la IP de un aparato de la casa no lo es (la que se inventa sin DHCP, multidifusión…).
func IPDeAparato(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && a.Is4() && !a.IsUnspecified() && !a.IsLoopback() && !a.IsLinkLocalUnicast() && !a.IsMulticast() && a != netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

// Observado (0.1): lo que vio el descubridor en la red de la casa, con el nombre que el aparato dijo de sí (mDNS), si lo dijo.
type Observado struct {
	IP     string `json:"ip"`
	MAC    string `json:"mac"`
	Nombre string `json:"nombre,omitempty"`
}

// DatosObservados: una vuelta del descubridor.
type DatosObservados struct {
	Equipos []Observado `json:"equipos"`
	Red     string      `json:"red,omitempty"`    // 0.2: la subred de la ruta por defecto; sin red importada, la de la casa
	Puerta  string      `json:"puerta,omitempty"` // 0.2: su puerta de enlace; sin equipos que vigilar, la mide sondas
}

// SondaPuerta: el «equipo» de la sonda de la puerta de enlace, cuando el inventario no tiene equipos que vigilar.
const SondaPuerta = "puerta-de-enlace"
