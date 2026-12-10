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
	Neighbors   = "neighbors"
	Probes      = "probes"
	Internet    = "internet"
	Speed       = "speedtest"
	Usage       = "usage"
	PC          = "computer"
	Printer     = "printer"
	Host        = "host"
	ObservedSet = "observed" // 0.1: lo que ve el descubridor
	Cameras     = "cameras"
	Syslog      = "syslog"
	Bambu       = "bambu"
	Agents      = "agents" //
	Tplink      = "tplink" //
)

// Lote es una lectura de una fuente. Con Error, Datos va vacío: nunca se confunde «no contestó» con «no hay nada».
type Batch struct {
	Source string          `json:"source"`
	When   time.Time       `json:"when"`
	EveryS int             `json:"intervalS"`
	Error  string          `json:"error,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
}

// ConDatos: trae lectura. Un lote con datos y además un error es una lectura que sirve a medias; solo con error no es una lectura vacía.
func (l Batch) WithData() bool { return l.Error == "" || len(l.Data) > 0 && string(l.Data) != "null" }

// Ordenes es lo que el núcleo contesta a cada lote: a quién vigilar y a qué ritmo.
type Orders struct {
	Targets []Target     `json:"targets"`
	Senders []Sender     `json:"senders"`
	Cameras []Camera     `json:"cameras"`
	Live    bool         `json:"live"`             // alguien mira la vista en vivo: switch cada 10 s y EWC cada 30 s
	Agents  []OrderAgent `json:"agents,omitempty"` // los que tienen credencial: lo de otro usuario no se toma
}

// AgenteOrden: de qué equipo es cada usuario de agente.
type OrderAgent struct {
	User   string `json:"user"`
	Device string `json:"device"`
	// Desde: cuándo vio el núcleo el acuse del host de que mosquitto ya aplicó la credencial vigente (hora del servidor). El usuario
	// sale del equipo, así que una alta nueva tiene el mismo: lo que llegó antes de esta hora no cuenta.
	Since time.Time `json:"since,omitzero"`
	// Pendiente: el host todavía no acusa la credencial: lo que llegue de este usuario se tira y se cuenta.
	Pending bool `json:"pending,omitempty"`
}

// DatosAgente es lo último que dijo el agente de un equipo (agentes.yaml): Equipos → Computadoras, salud, ficha.
type AgentData struct {
	User            string         `json:"user"`
	Device          string         `json:"device"`
	Read            time.Time      `json:"read"` // cero: no ha dicho nada desde que arrancó el recolector
	CPU             *float64       `json:"cpu"`
	RAM             *float64       `json:"ram"`
	OnH             *float64       `json:"uptimeH"`
	Disks           []Disk         `json:"disks"`
	Services        []AgentService `json:"services"`
	SO              string         `json:"os"`
	Patches         *int           `json:"patches"`
	ReviewedPatches *time.Time     `json:"patchesCheckedAt"`
	ClockSuspect    bool           `json:"clockSuspect"` // su hora difiere más de 10 min de la del servidor
	Dropped         int            `json:"dropped"`      // de más de 16 KB, ilegibles o antes de tiempo
}

// ServicioAgente vigilado, como lo dijo.
type AgentService struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// Objetivo es un equipo que se vigila con ping o TCP (pantallas Equipos, diagrama y portada).
type Target struct {
	Device string `json:"device"`
	IP     string `json:"ip"`
	Type   string `json:"type"` // ping | tcp
	Port   int    `json:"port,omitempty"`
}

// Emisor es un equipo del que se guarda su syslog, en la carpeta Nombre.
type Sender struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
}

// Camara es un flujo que go2rtc debe servir.
type Camera struct {
	Device  string `json:"device"`
	IP      string `json:"ip"`
	Type    string `json:"type"` // tapo | dahua | onvif | rtsp
	Channel int    `json:"channel"`
	Stream  string `json:"stream"`            // nombre del flujo en go2rtc
	Path    string `json:"path,omitempty"`    // rtsp
	Port    int    `json:"port,omitempty"`    // rtsp: el de RTSP; onvif: el del servicio; 0 = el de siempre
	Profile string `json:"profile,omitempty"` // onvif; vacío = el de menor resolución
	// SinSecreto: la contraseña está en «falta» (cambió la IP, la MAC o el flujo sin PIN): la guardada no se usa.
	NoSecret bool `json:"noSecret,omitempty"`
}

// DatosWiFi: clientes y APs del EWC (pantallas Wi-Fi, mapa de distancia, presencia, expediente; reglas de salud).
type WiFiData struct {
	Clients []Client `json:"clients"`
	APs     []AP     `json:"aps"`
	// lo que dicen de sí mismos el controlador y sus AP
	Versions []Version `json:"versions,omitempty"`
}

// SinSenal es el RSSI de un cliente del que el AP aún no da medición (el EWC no lo manda): de aquí para abajo no se calcula nada con él.
const NoSignal = -100

// Cliente es un equipo en el Wi-Fi Cisco.
type Client struct {
	MAC     string     `json:"mac"`
	IP      string     `json:"ip"`
	AP      string     `json:"ap"`
	SSID    string     `json:"ssid"`
	Band    string     `json:"band"`
	Channel int        `json:"channel"`
	RSSI    int        `json:"rssi"`
	SNR     int        `json:"snr"`
	Mbps    int        `json:"mbps"`
	Since   *time.Time `json:"since,omitempty"`
	// del controlador; vacíos si no los dice
	Protocol       string `json:"protocol,omitempty"` // 802.11ax, ac, n…
	Streams        *int   `json:"streams,omitempty"`  // espaciales
	VLAN           *int   `json:"vlan,omitempty"`
	Authentication string `json:"authentication,omitempty"` // WPA2-PSK, WPA3-SAE…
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
	Name     string  `json:"name"`
	IP       string  `json:"ip"`
	MACRadio string  `json:"radioMac"`
	Model    string  `json:"model"`
	Radios   []Radio `json:"radios"`
}

// Radio de un AP.
type Radio struct {
	Band       string `json:"band"`
	Channel    *int   `json:"channel"`
	WidthMHz   *int   `json:"widthMhz"`
	On         bool   `json:"on"`
	ChannelUse *int   `json:"channelUtilization"`
	Stations   *int   `json:"stations"`
}

// Vecino es una red ajena que oye un AP (pantalla Vecinos, canal sugerido).
type Neighbor struct {
	MAC     string `json:"mac"`
	SSID    string `json:"ssid"`
	RSSI    int    `json:"rssi"`
	AP      string `json:"ap"`
	Band    string `json:"band"`
	Channel int    `json:"channel"`
}

// DatosSwitch: totales y puertos (pantallas Switch y Energía; reglas de salud e incidentes).
type SwitchData struct {
	Host        string              `json:"host,omitempty"` // su dirección: con ella se casa con el equipo del inventario
	Temperature *float64            `json:"temperature"`
	CPU         *float64            `json:"cpu"`
	PoEUsedW    *float64            `json:"poeUsedW"`
	PoEBudgetW  *float64            `json:"poeBudgetW"`
	OnS         *int64              `json:"uptimeS"`
	STPChanges  *int64              `json:"stpChanges"`
	VLANs       []int               `json:"vlans"`
	Ports       []Port              `json:"ports"`
	ARP         map[string]string   `json:"arp"`           // MAC → IP, para saber la IP de lo que va por cable
	IPs         map[string][]string `json:"ips,omitempty"` // MAC → todas, si tiene varias
	Versions    []Version           `json:"versions,omitempty"`
}

// Puerto físico del switch. Las tasas salen de comparar con la lectura anterior; nulas si no se puede.
type Port struct {
	Port        string       `json:"port"`
	N           int          `json:"n"`
	IfIndex     int          `json:"ifIndex,omitempty"` // el del switch (para las vistas SNMP de la auditoría); 0 si no se sabe
	Description string       `json:"description"`
	State       string       `json:"state"` // arriba | abajo | apagado
	Mbps        int          `json:"mbps"`
	Duplex      string       `json:"duplex"`
	VLAN        *int         `json:"vlan"`
	Trunk       bool         `json:"trunk"`
	InBps       *int64       `json:"inBps"`
	OutBps      *int64       `json:"outBps"`
	Errors      *int64       `json:"errors"`
	Discards    *int64       `json:"discards"`
	Seconds     float64      `json:"seconds"`
	PoE         *PoE         `json:"poe"`
	Neighbor    *CDPNeighbor `json:"neighbor"`
	MACs        []MACPort    `json:"macs"`
	ChangeAgoS  *int64       `json:"changedAgoS"`
}

// PoE de un puerto.
type PoE struct {
	State string  `json:"state"`
	Class int     `json:"class"`
	Watts float64 `json:"watts"`
}

// VecinoCDP es lo que anuncia el equipo del otro lado.
type CDPNeighbor struct {
	Name     string `json:"name"`
	Port     string `json:"port"`
	Platform string `json:"platform"`
}

// MACPuerto es una MAC aprendida en un puerto.
type MACPort struct {
	MAC string `json:"mac"`
	IP  string `json:"ip"`
}

// Sonda es el resultado de vigilar un equipo: estado en pantallas y, con «calidad», latencia y pérdida.
type Probe struct {
	Device    string   `json:"device"`
	OK        bool     `json:"ok"`
	LatencyMs *float64 `json:"latencyMs"`
	LossPct   float64  `json:"lossPct"`
}

// DatosInternet: internet y módem (portada, Proveedor, incidentes).
type InternetData struct {
	Online    bool     `json:"online"`
	Modem     bool     `json:"modem"`
	LatencyMs *float64 `json:"latencyMs"`
	LossPct   *float64 `json:"lossPct"` // de las últimas 10 lecturas
	// PerdidaRecientePct es la de las últimas 3: dice si la pérdida sigue.
	RecentLossPct *float64 `json:"recentLossPct,omitempty"`
}

// DatosVelocidad: cada 4 h (portada, Proveedor).
type SpeedData struct {
	DownloadMbps float64 `json:"downloadMbps"`
	UploadMbps   float64 `json:"uploadMbps"`
}

// DatosConsumo: lo que pasa por el módem, de sus contadores UPnP (portada).
type UsageData struct {
	DownloadBps float64 `json:"downloadBps"`
	UploadBps   float64 `json:"uploadBps"`
}

// DatosPC: una PC por MQTT (Equipos → Computadoras, gráfica de 24 h). La MAC dice qué equipo es.
type PCData struct {
	MAC   string    `json:"mac"`
	CPU   *float64  `json:"cpu"`
	RAM   *float64  `json:"ram"`
	Disk  *float64  `json:"disk"`
	OnH   *float64  `json:"uptimeH"`
	SSH   *bool     `json:"ssh"`
	Disks []Disk    `json:"disks"`
	Read  time.Time `json:"read"` // cero: se escucha, pero no ha dicho nada
}

// Disco de una computadora.
type Disk struct {
	Name string   `json:"name"`
	Pct  *float64 `json:"pct"`
}

// DatosImpresora: HP por IPP (Equipos → Impresora).
type PrinterData struct {
	IP       string    `json:"ip"`
	State    string    `json:"state"`
	Inks     []Ink     `json:"inks"`
	Versions []Version `json:"versions,omitempty"`
}

// Tinta de la impresora; -1 no existe: sin dato es nulo.
type Ink struct {
	Color      string `json:"color"`
	Percentage *int   `json:"percentage"`
}

// DatosBambu: impresora 3D por la nube (Equipos → Impresora 3D, pared). Estado ya en español.
type BambuData struct {
	Online      bool         `json:"online"`
	State       string       `json:"state"`
	Progress    *float64     `json:"progress"`
	Layer       *int         `json:"layer"`
	Layers      *int         `json:"layers"`
	RemainingS  *int         `json:"remainingS"`
	Ends        *time.Time   `json:"ends"`
	Task        *string      `json:"task"`
	Cover       bool         `json:"cover"`
	Nozzle      *Temperature `json:"nozzle"`
	Bed         *Temperature `json:"bed"`
	Light       *bool        `json:"light"`
	AMS         []Tray       `json:"ams"`
	AMSHumidity *int         `json:"amsHumidity"`
	Errors      []string     `json:"errors"`
	Read        *time.Time   `json:"read"`
}

// Temperatura medida y pedida.
type Temperature struct {
	Current float64 `json:"current"`
	Target  float64 `json:"target"`
}

// Bandeja del AMS; desde 1.
type Tray struct {
	Tray     int    `json:"tray"`
	Material string `json:"material"`
	Color    string `json:"color"`
	Active   bool   `json:"active"`
}

// DatosHost (Operación → Host): la máquina donde corre Tonatiuh. Voltaje y freno solo en una Raspberry Pi, y solo lo que su kernel publica; nulos, no se saben.
type HostData struct {
	IsRaspberry           bool      `json:"isRaspberryPi"`
	Temperature           *float64  `json:"temperature"`
	Undervoltage          *bool     `json:"undervoltageNow,omitempty"`
	UndervoltageSinceBoot *bool     `json:"undervoltageSinceBoot,omitempty"`
	Throttled             *bool     `json:"throttledNow,omitempty"`
	ThrottledSinceBoot    *bool     `json:"throttledSinceBoot,omitempty"`
	FreeDiskGb            float64   `json:"diskFreeGb"`
	DiskPct               float64   `json:"diskPct"`
	RAMPct                float64   `json:"ramPct"`
	Load                  float64   `json:"load"`
	OnH                   float64   `json:"uptimeH"`
	Versions              []Version `json:"versions,omitempty"`
}

// DatosCamara es el estado de un flujo en go2rtc (pantalla Cámaras).
type CameraData struct {
	Stream  string   `json:"stream"`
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
	Clients []TplinkClient `json:"clients"`
	IP      string         `json:"ip"`             // la de tplink.url: con ella el núcleo deduce el puerto del switch donde cuelga
	Port    string         `json:"port,omitempty"` // tplink.puerto, por si no se deduce
}

// ClienteTplink: lo que dice el TP-Link de un cliente.
type TplinkClient struct {
	MAC         string `json:"mac"`
	IP          string `json:"ip"`
	Name        string `json:"name"`
	Band        string `json:"band"` // «2.4 GHz», «5 GHz», «6 GHz»; vacía si va por cable o no se entiende
	Wired       bool   `json:"wired"`
	Guest       bool   `json:"guest"`
	DownloadBps *int64 `json:"downloadBps"` // bits por segundo (su downloadSpeed viene en bytes)
	UploadBps   *int64 `json:"uploadBps"`
	// nulos o vacíos si no los da
	Mbps       *float64 `json:"mbps,omitempty"`       // su txrate (kbps) / 1000, con un decimal
	ConnectedS *int64   `json:"connectedS,omitempty"` // su onlineTime: segundos conectado hasta la lectura
	SSID       string   `json:"ssid,omitempty"`       // el de su banda, de su configuración Wi-Fi
}

// DatosSyslog cuenta lo recibido (Ajustes → Fuentes).
type SyslogData struct {
	Saved   int64 `json:"saved"`
	Dropped int64 `json:"dropped"`
	Foreign int64 `json:"foreign,omitempty"` // 0.3: from addresses that aren't inventory emitters (not stored)
	// ConfigTopado: la última vez (unix) que se descartó un CONFIG_I por pasar de su tope por minuto; 0 si nunca
	ConfigCapped int64 `json:"configCapped,omitempty"`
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
	Name string `json:"name,omitempty"`
}

// DatosObservados: una vuelta del descubridor.
type ObservedData struct {
	Devices []Observed `json:"devices"`
	Network string     `json:"network,omitempty"` // 0.2: la subred de la ruta por defecto; sin red importada, la de la casa
	Gateway string     `json:"gateway,omitempty"` // 0.2: su puerta de enlace; sin equipos que vigilar, la mide sondas
}

// SondaPuerta: el «equipo» de la sonda de la puerta de enlace, cuando el inventario no tiene equipos que vigilar.
const GatewayProbe = "default-gateway"
