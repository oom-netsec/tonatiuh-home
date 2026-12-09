// Package lectura es el vocabulario entre el recolector y el núcleo: qué se lee de cada fuente y qué pide el núcleo a cambio.
// Regla (ADR 0007): cada dato nombra la pantalla o regla que lo usa; sin eso, no se lee.
package reading

import (
	"encoding/json"
	"math"
	"net/netip"
	"time"
)

// Fuentes conocidas. El núcleo rechaza cualquier otra.
const (
	Switch      = "switch"
	WiFi        = "ewc"
	Neighbors   = "vecinos"
	Probes      = "sondas"
	Internet    = "internet"
	Speed       = "velocidad"
	Usage       = "consumo"
	PC          = "computadora"
	Printer     = "impresora"
	Host        = "host"
	ObservedSet = "observados" // 0.1: lo que ve el descubridor
	Cameras     = "camaras"
	Syslog      = "syslog"
	Bambu       = "bambu"
	Agents      = "agentes" //
	Tplink      = "tplink"  //
)

// Lote es una lectura de una fuente. Con Error, Datos va vacío: nunca se confunde «no contestó» con «no hay nada».
type Batch struct {
	Source string          `json:"fuente"`
	When   time.Time       `json:"cuando"`
	EveryS int             `json:"cadaS"`
	Error  string          `json:"error,omitempty"`
	Data   json.RawMessage `json:"datos,omitempty"`
}

// ConDatos: trae lectura. Un lote con datos y además un error es una lectura que sirve a medias; solo con error no es una lectura vacía.
func (l Batch) WithData() bool { return l.Error == "" || len(l.Data) > 0 && string(l.Data) != "null" }

// Ordenes es lo que el núcleo contesta a cada lote: a quién vigilar y a qué ritmo.
type Orders struct {
	Targets []Target     `json:"objetivos"`
	Senders []Sender     `json:"emisores"`
	Cameras []Camera     `json:"camaras"`
	Live    bool         `json:"enVivo"`            // alguien mira la vista en vivo: switch cada 10 s y EWC cada 30 s
	Agents  []OrderAgent `json:"agentes,omitempty"` // los que tienen credencial: lo de otro usuario no se toma
}

// AgenteOrden: de qué equipo es cada usuario de agente.
type OrderAgent struct {
	User   string `json:"usuario"`
	Device string `json:"equipo"`
	// Desde: cuándo vio el núcleo el acuse del host de que mosquitto ya aplicó la credencial vigente (hora del servidor). El usuario
	// sale del equipo, así que una alta nueva tiene el mismo: lo que llegó antes de esta hora no cuenta.
	Since time.Time `json:"desde,omitzero"`
	// Pendiente: el host todavía no acusa la credencial: lo que llegue de este usuario se tira y se cuenta.
	Pending bool `json:"pendiente,omitempty"`
}

// DatosAgente es lo último que dijo el agente de un equipo (agentes.yaml): Equipos → Computadoras, salud, ficha.
type AgentData struct {
	User            string         `json:"usuario"`
	Device          string         `json:"equipo"`
	Read            time.Time      `json:"leido"` // cero: no ha dicho nada desde que arrancó el recolector
	CPU             *float64       `json:"cpu"`
	RAM             *float64       `json:"ram"`
	OnH             *float64       `json:"encendidoH"`
	Disks           []Disk         `json:"discos"`
	Services        []AgentService `json:"servicios"`
	OS              string         `json:"so"`
	Patches         *int           `json:"parches"`
	ReviewedPatches *time.Time     `json:"parchesRevisado"`
	ClockSuspect    bool           `json:"horaRara"`    // su hora difiere más de 10 min de la del servidor
	Dropped         int            `json:"descartados"` // de más de 16 KB, ilegibles o antes de tiempo
}

// ServicioAgente vigilado, como lo dijo.
type AgentService struct {
	Name   string `json:"nombre"`
	Active bool   `json:"activo"`
}

// Objetivo es un equipo que se vigila con ping o TCP (pantallas Equipos, diagrama y portada).
type Target struct {
	Device string `json:"equipo"`
	IP     string `json:"ip"`
	Type   string `json:"tipo"` // ping | tcp
	Port   int    `json:"puerto,omitempty"`
}

// Emisor es un equipo del que se guarda su syslog, en la carpeta Nombre.
type Sender struct {
	IP   string `json:"ip"`
	Name string `json:"nombre"`
}

// Camara es un flujo que go2rtc debe servir.
type Camera struct {
	Device  string `json:"equipo"`
	IP      string `json:"ip"`
	Type    string `json:"tipo"` // tapo | dahua | onvif | rtsp
	Channel int    `json:"canal"`
	Stream  string `json:"flujo"`            // nombre del flujo en go2rtc
	Path    string `json:"ruta,omitempty"`   // rtsp
	Port    int    `json:"puerto,omitempty"` // rtsp: el de RTSP; onvif: el del servicio; 0 = el de siempre
	Profile string `json:"perfil,omitempty"` // onvif; vacío = el de menor resolución
	// SinSecreto: la contraseña está en «falta» (cambió la IP, la MAC o el flujo sin PIN): la guardada no se usa.
	NoSecret bool `json:"sinSecreto,omitempty"`
}

// DatosWiFi: clientes y APs del EWC (pantallas Wi-Fi, mapa de distancia, presencia, expediente; reglas de salud).
type WiFiData struct {
	Clients []Client `json:"clientes"`
	APs     []AP     `json:"aps"`
	// lo que dicen de sí mismos el controlador y sus AP
	Versions []Version `json:"versiones,omitempty"`
}

// SinSenal es el RSSI de un cliente del que el AP aún no da medición (el EWC no lo manda): de aquí para abajo no se calcula nada con él.
const NoSignal = -100

// Cliente es un equipo en el Wi-Fi Cisco.
type Client struct {
	MAC     string     `json:"mac"`
	IP      string     `json:"ip"`
	AP      string     `json:"ap"`
	SSID    string     `json:"ssid"`
	Band    string     `json:"banda"`
	Channel int        `json:"canal"`
	RSSI    int        `json:"rssi"`
	SNR     int        `json:"snr"`
	Mbps    int        `json:"mbps"`
	Since   *time.Time `json:"desde,omitempty"`
	// del controlador; vacíos si no los dice
	Protocol       string `json:"protocolo,omitempty"` // 802.11ax, ac, n…
	Streams        *int   `json:"flujos,omitempty"`    // espaciales
	VLAN           *int   `json:"vlan,omitempty"`
	Authentication string `json:"autenticacion,omitempty"` // WPA2-PSK, WPA3-SAE…
}

// ConSenal: el AP ya midió su señal.
func (c Client) WithSignal() bool { return c.RSSI > NoSignal }

// BandaSabida es la banda, o vacío si no se sabe: sin canal el EWC no la da (la de 6 GHz sale del tipo de radio).
func (c Client) KnownBand() string {
	if c.Band == "6 GHz" || (c.Channel > 0 || c.AP == APTplink) && (c.Band == "2.4 GHz" || c.Band == "5 GHz") { // el TP-Link la dice sin canal
		return c.Band
	}
	return ""
}

// AP es un punto de acceso; MACRadio relaciona los avisos de dominio regulatorio con su radio (regla radio_apagada).
type AP struct {
	Name     string  `json:"nombre"`
	IP       string  `json:"ip"`
	MACRadio string  `json:"macRadio"`
	Model    string  `json:"modelo"`
	Radios   []Radio `json:"radios"`
}

// Radio de un AP.
type Radio struct {
	Band       string `json:"banda"`
	Channel    *int   `json:"canal"`
	WidthMHz   *int   `json:"anchoMhz"`
	On         bool   `json:"encendido"`
	ChannelUse *int   `json:"usoCanal"`
	Stations   *int   `json:"estaciones"`
}

// Vecino es una red ajena que oye un AP (pantalla Vecinos, canal sugerido).
type Neighbor struct {
	MAC     string `json:"mac"`
	SSID    string `json:"ssid"`
	RSSI    int    `json:"rssi"`
	AP      string `json:"ap"`
	Band    string `json:"banda"`
	Channel int    `json:"canal"`
}

// DatosSwitch: totales y puertos (pantallas Switch y Energía; reglas de salud e incidentes).
type SwitchData struct {
	Host        string              `json:"host,omitempty"` // su dirección: con ella se casa con el equipo del inventario
	Temperature *float64            `json:"temperatura"`
	CPU         *float64            `json:"cpu"`
	PoEUsedW    *float64            `json:"poeUsadoW"`
	PoEBudgetW  *float64            `json:"poePresupuestoW"`
	OnS         *int64              `json:"encendidoS"`
	STPChanges  *int64              `json:"stpCambios"`
	VLANs       []int               `json:"vlans"`
	Ports       []Port              `json:"puertos"`
	ARP         map[string]string   `json:"arp"`           // MAC → IP, para saber la IP de lo que va por cable
	IPs         map[string][]string `json:"ips,omitempty"` // MAC → todas, si tiene varias
	Versions    []Version           `json:"versiones,omitempty"`
}

// Puerto físico del switch. Las tasas salen de comparar con la lectura anterior; nulas si no se puede.
type Port struct {
	Port        string       `json:"puerto"`
	N           int          `json:"n"`
	IfIndex     int          `json:"ifIndex,omitempty"` // el del switch (para las vistas SNMP de la auditoría); 0 si no se sabe
	Description string       `json:"descripcion"`
	State       string       `json:"estado"` // arriba | abajo | apagado
	Mbps        int          `json:"mbps"`
	Duplex      string       `json:"duplex"`
	VLAN        *int         `json:"vlan"`
	Trunk       bool         `json:"troncal"`
	InBps       *int64       `json:"entradaBps"`
	OutBps      *int64       `json:"salidaBps"`
	Errors      *int64       `json:"errores"`
	Discards    *int64       `json:"descartes"`
	Seconds     float64      `json:"segundos"`
	PoE         *PoE         `json:"poe"`
	Neighbor    *CDPNeighbor `json:"vecino"`
	MACs        []MACPort    `json:"macs"`
	ChangeAgoS  *int64       `json:"cambioHaceS"`
}

// PoE de un puerto.
type PoE struct {
	State string  `json:"estado"`
	Class int     `json:"clase"`
	Watts float64 `json:"watts"`
}

// VecinoCDP es lo que anuncia el equipo del otro lado.
type CDPNeighbor struct {
	Name     string `json:"nombre"`
	Port     string `json:"puerto"`
	Platform string `json:"plataforma"`
}

// MACPuerto es una MAC aprendida en un puerto.
type MACPort struct {
	MAC string `json:"mac"`
	IP  string `json:"ip"`
}

// Sonda es el resultado de vigilar un equipo: estado en pantallas y, con «calidad», latencia y pérdida.
type Probe struct {
	Device    string   `json:"equipo"`
	OK        bool     `json:"ok"`
	LatencyMs *float64 `json:"latenciaMs"`
	LossPct   float64  `json:"perdidaPct"`
}

// DatosInternet: internet y módem (portada, Proveedor, incidentes).
type InternetData struct {
	Online    bool     `json:"enLinea"`
	Modem     bool     `json:"modem"`
	LatencyMs *float64 `json:"latenciaMs"`
	LossPct   *float64 `json:"perdidaPct"` // de las últimas 10 lecturas
	// PerdidaRecientePct es la de las últimas 3: dice si la pérdida sigue.
	RecentLossPct *float64 `json:"perdidaRecientePct,omitempty"`
}

// DatosVelocidad: cada 4 h (portada, Proveedor).
type SpeedData struct {
	DownloadMbps float64 `json:"bajadaMbps"`
	UploadMbps   float64 `json:"subidaMbps"`
}

// DatosConsumo: lo que pasa por el módem, de sus contadores UPnP (portada).
type UsageData struct {
	DownloadBps float64 `json:"bajadaBps"`
	UploadBps   float64 `json:"subidaBps"`
}

// DatosPC: una PC por MQTT (Equipos → Computadoras, gráfica de 24 h). La MAC dice qué equipo es.
type PCData struct {
	MAC   string    `json:"mac"`
	CPU   *float64  `json:"cpu"`
	RAM   *float64  `json:"ram"`
	Disk  *float64  `json:"disco"`
	OnH   *float64  `json:"encendidoH"`
	SSH   *bool     `json:"ssh"`
	Disks []Disk    `json:"discos"`
	Read  time.Time `json:"leido"` // cero: se escucha, pero no ha dicho nada
}

// Disco de una computadora.
type Disk struct {
	Name string   `json:"nombre"`
	Pct  *float64 `json:"pct"`
}

// DatosImpresora: HP por IPP (Equipos → Impresora).
type PrinterData struct {
	IP       string    `json:"ip"`
	State    string    `json:"estado"`
	Inks     []Ink     `json:"tintas"`
	Versions []Version `json:"versiones,omitempty"`
}

// Tinta de la impresora; -1 no existe: sin dato es nulo.
type Ink struct {
	Color      string `json:"color"`
	Percentage *int   `json:"porcentaje"`
}

// DatosBambu: impresora 3D por la nube (Equipos → Impresora 3D, pared). Estado ya en español.
type BambuData struct {
	Online      bool         `json:"enLinea"`
	State       string       `json:"estado"`
	Progress    *float64     `json:"avance"`
	Layer       *int         `json:"capa"`
	Layers      *int         `json:"capas"`
	RemainingS  *int         `json:"restanteS"`
	Ends        *time.Time   `json:"termina"`
	Task        *string      `json:"tarea"`
	Cover       bool         `json:"portada"`
	Nozzle      *Temperature `json:"boquilla"`
	Bed         *Temperature `json:"cama"`
	Light       *bool        `json:"luz"`
	AMS         []Tray       `json:"ams"`
	AMSHumidity *int         `json:"humedadAms"`
	Errors      []string     `json:"errores"`
	Read        *time.Time   `json:"leido"`
}

// Temperatura medida y pedida.
type Temperature struct {
	Current float64 `json:"actual"`
	Target  float64 `json:"objetivo"`
}

// Bandeja del AMS; desde 1.
type Tray struct {
	Tray     int    `json:"bandeja"`
	Material string `json:"material"`
	Color    string `json:"color"`
	Active   bool   `json:"activa"`
}

// DatosHost (Operación → Host): la máquina donde corre Tonatiuh. Voltaje y freno solo en una Raspberry Pi, y solo lo que su kernel publica; nulos, no se saben.
type HostData struct {
	IsRaspberry           bool      `json:"esRaspberry"`
	Temperature           *float64  `json:"temperatura"`
	Undervoltage          *bool     `json:"bajoVoltajeAhora,omitempty"`
	UndervoltageSinceBoot *bool     `json:"bajoVoltajeDesdeArranque,omitempty"`
	Throttled             *bool     `json:"frenadaAhora,omitempty"`
	ThrottledSinceBoot    *bool     `json:"frenadaDesdeArranque,omitempty"`
	FreeDiskGb            float64   `json:"discoLibreGb"`
	DiskPct               float64   `json:"discoPct"`
	RAMPct                float64   `json:"ramPct"`
	Load                  float64   `json:"carga"`
	OnH                   float64   `json:"encendidoH"`
	Versions              []Version `json:"versiones,omitempty"`
}

// DatosCamara es el estado de un flujo en go2rtc (pantalla Cámaras).
type CameraData struct {
	Stream  string   `json:"flujo"`
	OK      bool     `json:"ok"`
	Codec   string   `json:"codec"`
	Version *Version `json:"version,omitempty"` // la que dijo por ONVIF, cuando se le pregunta
}

// Lo que dice la fuente tplink cuando no lee: el texto mismo de su clave (tplink.ocupado, tplink.bloqueado, tplink.contrasena), sin nada secreto.
const (
	TplinkBusy       = "Hay otra sesión de administrador abierta en el TP-Link: no se expulsa; se reintenta en la siguiente vuelta"
	TplinkBlocked    = "El TP-Link bloqueó la entrada por demasiados intentos (2 h): no se reintenta hasta que pase"
	TplinkPassword   = "El TP-Link no aceptó el usuario o la contraseña: no se reintenta hasta que cambien los secretos"
	TplinkOwnSession = "La sesión anterior de Tonatiuh en el TP-Link no se cerró: no se abre otra hasta que el aparato la caduque"
	TplinkRejection  = "El TP-Link rechazó la entrada (la contraseña o el protocolo): no se reintenta hasta que cambien los secretos"
)

// APTplink: el «AP» de los clientes del TP-Link; ViaTplink: dónde se vio uno de ellos (lugar.tplink).
const (
	APTplink  = "TP-Link"
	ViaTplink = "vía TP-Link"
)

// Cliente: uno del TP-Link como un cliente Wi-Fi, para la historia: su AP es «TP-Link», sin señal ni canal. leido es
// cuándo se leyó (con él sale «desde»). Falso si no es Wi-Fi (por cable al TP-Link).
func (c TplinkClient) Client(wasRead time.Time) (Client, bool) {
	if c.Wired {
		return Client{}, false
	}
	r := Client{MAC: c.MAC, IP: c.IP, AP: APTplink, SSID: c.SSID, Band: c.Band, RSSI: NoSignal}
	if c.Mbps != nil {
		r.Mbps = int(math.Ceil(*c.Mbps)) // en la historia, entero: menos de 1 Mb/s no es «sin dato»
	}
	if c.ConnectedS != nil {
		r.Since = new(wasRead.Add(-time.Duration(*c.ConnectedS) * time.Second).UTC())
	}
	return r, true
}

// DatosTplink: los clientes del TP-Link. Sin los desconectados ni los sin IP; este firmware no da la señal.
type TplinkData struct {
	Clients []TplinkClient `json:"clientes"`
	IP      string         `json:"ip"`               // la de tplink.url: con ella el núcleo deduce el puerto del switch donde cuelga
	Port    string         `json:"puerto,omitempty"` // tplink.puerto, por si no se deduce
}

// ClienteTplink: lo que dice el TP-Link de un cliente.
type TplinkClient struct {
	MAC         string `json:"mac"`
	IP          string `json:"ip"`
	Name        string `json:"nombre"`
	Band        string `json:"banda"` // «2.4 GHz», «5 GHz», «6 GHz»; vacía si va por cable o no se entiende
	Wired       bool   `json:"cableado"`
	Guest       bool   `json:"invitado"`
	DownloadBps *int64 `json:"bajadaBps"` // bits por segundo (su downloadSpeed viene en bytes)
	UploadBps   *int64 `json:"subidaBps"`
	// nulos o vacíos si no los da
	Mbps       *float64 `json:"mbps,omitempty"`       // su txrate (kbps) / 1000, con un decimal
	ConnectedS *int64   `json:"conectadoS,omitempty"` // su onlineTime: segundos conectado hasta la lectura
	SSID       string   `json:"ssid,omitempty"`       // el de su banda, de su configuración Wi-Fi
}

// DatosSyslog cuenta lo recibido (Ajustes → Fuentes).
type SyslogData struct {
	Saved   int64 `json:"guardados"`
	Dropped int64 `json:"descartados"`
	Foreign int64 `json:"ajenos,omitempty"` // 0.3: from addresses that aren't inventory emitters (not stored)
	// ConfigTopado: la última vez (unix) que se descartó un CONFIG_I por pasar de su tope por minuto; 0 si nunca
	ConfigCapped int64 `json:"configTopado,omitempty"`
}

// IPDeAparato: lo que no puede ser la IP de un aparato de la casa no lo es (la que se inventa sin DHCP, multidifusión…).
func DeviceIP(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && a.Is4() && !a.IsUnspecified() && !a.IsLoopback() && !a.IsLinkLocalUnicast() && !a.IsMulticast() && a != netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

// Observado (0.1): lo que vio el descubridor en la red de la casa, con el nombre que el aparato dijo de sí (mDNS), si lo dijo.
type Observed struct {
	IP   string `json:"ip"`
	MAC  string `json:"mac"`
	Name string `json:"nombre,omitempty"`
}

// DatosObservados: una vuelta del descubridor.
type ObservedData struct {
	Devices []Observed `json:"equipos"`
	Network string     `json:"red,omitempty"`    // 0.2: la subred de la ruta por defecto; sin red importada, la de la casa
	Gateway string     `json:"puerta,omitempty"` // 0.2: su puerta de enlace; sin equipos que vigilar, la mide sondas
}

// SondaPuerta: el «equipo» de la sonda de la puerta de enlace, cuando el inventario no tiene equipos que vigilar.
const GatewayProbe = "puerta-de-enlace"
