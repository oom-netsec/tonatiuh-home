// Package reading is the vocabulary between the collector and the core: what is read from each source and what the core asks for in return.
// Rule (ADR 0007): each datum names the screen or rule that uses it; without that, it isn't read.
package reading

import (
	"encoding/json"
	"math"
	"net/netip"
	"time"
)

// Known sources. The core rejects any other.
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
	ObservedSet = "observed" // 0.1: what the discovery service sees
	Cameras     = "cameras"
	Syslog      = "syslog"
	Bambu       = "bambu"
	Agents      = "agents" //
	Tplink      = "tplink" //
)

// Batch is one reading from a source. With Error, Data is empty: «didn't answer» is never confused with «there is nothing».
type Batch struct {
	Source string          `json:"source"`
	When   time.Time       `json:"when"`
	EveryS int             `json:"intervalS"`
	Error  string          `json:"error,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`
}

// WithData: it carries a reading. A batch with data and also an error is a half-useful reading; with only an error it is not an empty reading.
func (l Batch) WithData() bool { return l.Error == "" || len(l.Data) > 0 && string(l.Data) != "null" }

// Orders is what the core answers to each batch: whom to watch and at what pace.
type Orders struct {
	Targets []Target     `json:"targets"`
	Senders []Sender     `json:"senders"`
	Cameras []Camera     `json:"cameras"`
	Live    bool         `json:"live"`             // someone is watching the live view: switch every 10 s and EWC every 30 s
	Agents  []OrderAgent `json:"agents,omitempty"` // the ones with a credential: anything from another user is not taken
}

// OrderAgent: which device each agent user belongs to.
type OrderAgent struct {
	User   string `json:"user"`
	Device string `json:"device"`
	// Since: when the core saw the host's acknowledgement that mosquitto applied the current credential (server time). The user
	// comes from the device, so a new enrollment has the same one: what arrived before this time doesn't count.
	Since time.Time `json:"since,omitzero"`
	// Pending: the host doesn't acknowledge the credential yet: whatever arrives from this user is dropped and counted.
	Pending bool `json:"pending,omitempty"`
}

// AgentData is the last thing a device's agent said (agents.yaml): Devices → Computers, health, record card.
type AgentData struct {
	User            string         `json:"user"`
	Device          string         `json:"device"`
	Read            time.Time      `json:"read"` // zero: it hasn't said anything since the collector started
	CPU             *float64       `json:"cpu"`
	RAM             *float64       `json:"ram"`
	OnH             *float64       `json:"uptimeH"`
	Disks           []Disk         `json:"disks"`
	Services        []AgentService `json:"services"`
	SO              string         `json:"os"`
	Patches         *int           `json:"patches"`
	ReviewedPatches *time.Time     `json:"patchesCheckedAt"`
	ClockSuspect    bool           `json:"clockSuspect"` // its clock differs from the server's by more than 10 min
	Dropped         int            `json:"dropped"`      // larger than 16 KB, unreadable or too early
}

// AgentService being watched, as the agent reported it.
type AgentService struct {
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// Target is a device watched with ping or TCP (Devices screens, diagram and front page).
type Target struct {
	Device string `json:"device"`
	IP     string `json:"ip"`
	Type   string `json:"type"` // ping | tcp
	Port   int    `json:"port,omitempty"`
}

// Sender is a device whose syslog is kept, in the folder Name.
type Sender struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
}

// Camera is a stream go2rtc must serve.
type Camera struct {
	Device  string `json:"device"`
	IP      string `json:"ip"`
	Type    string `json:"type"` // tapo | dahua | onvif | rtsp
	Channel int    `json:"channel"`
	Stream  string `json:"stream"`            // stream name in go2rtc
	Path    string `json:"path,omitempty"`    // rtsp
	Port    int    `json:"port,omitempty"`    // rtsp: the RTSP one; onvif: the service's; 0 = the usual one
	Profile string `json:"profile,omitempty"` // onvif; empty = the lowest resolution
	// NoSecret: the password is «missing» (the IP, the MAC or the stream changed without a PIN): the saved one is not used.
	NoSecret bool `json:"noSecret,omitempty"`
}

// WiFiData: the EWC's clients and APs (Wi-Fi screens, distance map, presence, record; health rules).
type WiFiData struct {
	Clients []Client `json:"clients"`
	APs     []AP     `json:"aps"`
	// what the controller and its APs say about themselves
	Versions []Version `json:"versions,omitempty"`
}

// NoSignal is the RSSI of a client the AP hasn't measured yet (the EWC doesn't send it): from here down nothing is computed with it.
const NoSignal = -100

// Client is a device on the Cisco Wi-Fi.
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
	// from the controller; empty if it doesn't say
	Protocol       string `json:"protocol,omitempty"` // 802.11ax, ac, n…
	Streams        *int   `json:"streams,omitempty"`  // spatial
	VLAN           *int   `json:"vlan,omitempty"`
	Authentication string `json:"authentication,omitempty"` // WPA2-PSK, WPA3-SAE…
}

// WithSignal: the AP has measured its signal.
func (c Client) WithSignal() bool { return c.RSSI > NoSignal }

// KnownBand is the band, or empty if unknown: without a channel the EWC doesn't give it (6 GHz comes from the radio type).
func (c Client) KnownBand() string {
	if c.Band == "6 GHz" || (c.Channel > 0 || c.AP == APTplink) && (c.Band == "2.4 GHz" || c.Band == "5 GHz") { // the TP-Link gives it without a channel
		return c.Band
	}
	return ""
}

// AP is an access point; MACRadio ties regulatory domain notices to its radio (rule radio_off).
type AP struct {
	Name     string  `json:"name"`
	IP       string  `json:"ip"`
	MACRadio string  `json:"radioMac"`
	Model    string  `json:"model"`
	Radios   []Radio `json:"radios"`
}

// Radio of an AP.
type Radio struct {
	Band       string `json:"band"`
	Channel    *int   `json:"channel"`
	WidthMHz   *int   `json:"widthMhz"`
	On         bool   `json:"on"`
	ChannelUse *int   `json:"channelUtilization"`
	Stations   *int   `json:"stations"`
}

// Neighbor is a foreign network an AP hears (Neighbors screen, suggested channel).
type Neighbor struct {
	MAC     string `json:"mac"`
	SSID    string `json:"ssid"`
	RSSI    int    `json:"rssi"`
	AP      string `json:"ap"`
	Band    string `json:"band"`
	Channel int    `json:"channel"`
}

// SwitchData: totals and ports (Switch and Power screens; health rules and incidents).
type SwitchData struct {
	Host        string              `json:"host,omitempty"` // its address: it is matched to the inventory device by it
	Name        *string             `json:"name,omitempty"` // what it says about itself (snmp: sysName, sysDescr, the ENTITY chassis model)
	Description *string             `json:"description,omitempty"`
	Model       *string             `json:"model,omitempty"`
	Temperature *float64            `json:"temperature"`
	CPU         *float64            `json:"cpu"`
	PoEUsedW    *float64            `json:"poeUsedW"`
	PoEBudgetW  *float64            `json:"poeBudgetW"`
	OnS         *int64              `json:"uptimeS"`
	STPChanges  *int64              `json:"stpChanges"`
	VLANs       []int               `json:"vlans"`
	Ports       []Port              `json:"ports"`
	ARP         map[string]string   `json:"arp"`           // MAC → IP, to know the IP of what is on cable
	IPs         map[string][]string `json:"ips,omitempty"` // MAC → all of them, if it has several
	Versions    []Version           `json:"versions,omitempty"`
	// Unknowns: what it could not know or should be said about how it was read (snmp: counters32, poe, lldp, temperature, model,
	// bridge, clear_text, des_privacy…). Missing for cisco-ios.
	Unknowns []string `json:"unknowns,omitempty"`
}

// Port is a physical switch port. Rates come from comparing with the previous reading; null if that can't be done.
type Port struct {
	Port         string        `json:"port"`
	N            int           `json:"n"`
	IfIndex      int           `json:"ifIndex,omitempty"` // the switch's (for the audit's SNMP views); 0 if unknown
	Description  string        `json:"description"`
	State        string        `json:"state"` // up | down | off; empty: not known (an snmp switch without ifOperStatus)
	Mbps         int           `json:"mbps"`
	SpeedUnknown bool          `json:"speedUnknown,omitempty"` // up, but the switch does not give its speed: Mbps is not 0, it is not known
	Duplex       string        `json:"duplex"`
	VLAN         *int          `json:"vlan"`
	Trunk        bool          `json:"trunk"`
	InBps        *int64        `json:"inBps"`
	OutBps       *int64        `json:"outBps"`
	Errors       *int64        `json:"errors"`
	Discards     *int64        `json:"discards"`
	Seconds      float64       `json:"seconds"`
	PoE          *PoE          `json:"poe"`
	Neighbor     *PortNeighbor `json:"neighbor"`
	MACs         []MACPort     `json:"macs"`
	ChangeAgoS   *int64        `json:"changedAgoS"`
}

// PoE of a port.
type PoE struct {
	State string   `json:"state"`
	Class *int     `json:"class"` // null: the switch does not say (snmp without the class column)
	Watts *float64 `json:"watts"` // null: not known (POWER-ETHERNET has no per-port power)
}

// PortNeighbor is what the device on the other side announces, by CDP or LLDP.
type PortNeighbor struct {
	Via      string `json:"via"` // cdp | lldp; a reading saved before 0.4 has none, and it was CDP
	Name     string `json:"name"`
	Port     string `json:"port"`
	Platform string `json:"platform"`
}

// MACPort is a MAC learned on a port.
type MACPort struct {
	MAC string `json:"mac"`
	IP  string `json:"ip"`
}

// Probe is the result of watching a device: state on screens and, with «quality», latency and loss.
type Probe struct {
	Device    string   `json:"device"`
	OK        bool     `json:"ok"`
	LatencyMs *float64 `json:"latencyMs"`
	LossPct   float64  `json:"lossPct"`
}

// InternetData: internet and modem (front page, Provider, incidents).
type InternetData struct {
	Online    bool     `json:"online"`
	Modem     bool     `json:"modem"`
	LatencyMs *float64 `json:"latencyMs"`
	LossPct   *float64 `json:"lossPct"` // over the last 10 readings
	// RecentLossPct is over the last 3: it says whether the loss goes on.
	RecentLossPct *float64 `json:"recentLossPct,omitempty"`
}

// SpeedData: every 4 h (front page, Provider).
type SpeedData struct {
	DownloadMbps float64 `json:"downloadMbps"`
	UploadMbps   float64 `json:"uploadMbps"`
}

// UsageData: what goes through the modem, from its UPnP counters (front page).
type UsageData struct {
	DownloadBps float64 `json:"downloadBps"`
	UploadBps   float64 `json:"uploadBps"`
}

// PCData: a PC over MQTT (Devices → Computers, 24 h chart). The MAC says which device it is.
type PCData struct {
	MAC   string    `json:"mac"`
	CPU   *float64  `json:"cpu"`
	RAM   *float64  `json:"ram"`
	Disk  *float64  `json:"disk"`
	OnH   *float64  `json:"uptimeH"`
	SSH   *bool     `json:"ssh"`
	Disks []Disk    `json:"disks"`
	Read  time.Time `json:"read"` // zero: it is listened to, but hasn't said anything
}

// Disk of a computer.
type Disk struct {
	Name string   `json:"name"`
	Pct  *float64 `json:"pct"`
}

// PrinterData: HP over IPP (Devices → Printer).
type PrinterData struct {
	IP       string    `json:"ip"`
	State    string    `json:"state"`
	Inks     []Ink     `json:"inks"`
	Versions []Version `json:"versions,omitempty"`
}

// Ink of the printer; -1 doesn't exist: without data it is null.
type Ink struct {
	Color      string `json:"color"`
	Percentage *int   `json:"percentage"`
}

// BambuData: 3D printer via the cloud (Devices → 3D printer, wall). State already translated.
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

// Temperature measured and requested.
type Temperature struct {
	Current float64 `json:"current"`
	Target  float64 `json:"target"`
}

// Tray of the AMS; from 1.
type Tray struct {
	Tray     int    `json:"tray"`
	Material string `json:"material"`
	Color    string `json:"color"`
	Active   bool   `json:"active"`
}

// HostData (Operations → Host): the machine Tonatiuh runs on. Voltage and throttling only on a Raspberry Pi, and only what its kernel publishes; null means unknown.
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

// CameraData is the state of a stream in go2rtc (Cameras screen).
type CameraData struct {
	Stream  string   `json:"stream"`
	OK      bool     `json:"ok"`
	Codec   string   `json:"codec"`
	Version *Version `json:"version,omitempty"` // the one it reported over ONVIF, when asked
}

// What the tplink source says when it doesn't read: the very text of its key (tplink.busy, tplink.blocked, tplink.password), nothing secret.
const (
	TplinkBusy       = "Another administrator session is open on the TP-Link: it isn't kicked out; retrying next round"
	TplinkBlocked    = "The TP-Link blocked logins after too many attempts (2 h): not retrying until it's over"
	TplinkPassword   = "The TP-Link didn't accept the username or password: not retrying until the secrets change"
	TplinkOwnSession = "Tonatiuh's previous TP-Link session wasn't closed: not opening another until the device expires it"
	TplinkRejection  = "The TP-Link refused the login (password or protocol): not retrying until the secrets change"
)

// APTplink: the «AP» of the TP-Link's clients; ViaTplink: where one of them was seen (location.tplink). ViaTplink is stored in the
// series (seen location) and compared, so it keeps its 0.3 value.
const (
	APTplink  = "TP-Link"
	ViaTplink = "via the TP-Link"
)

// Client: a TP-Link client as a Wi-Fi client, for the history: its AP is «TP-Link», with no signal or channel. wasRead is
// when it was read (it gives «since»). False if it isn't Wi-Fi (wired to the TP-Link).
func (c TplinkClient) Client(wasRead time.Time) (Client, bool) {
	if c.Wired {
		return Client{}, false
	}
	r := Client{MAC: c.MAC, IP: c.IP, AP: APTplink, SSID: c.SSID, Band: c.Band, RSSI: NoSignal}
	if c.Mbps != nil {
		r.Mbps = int(math.Ceil(*c.Mbps)) // whole number in the history: under 1 Mb/s is not «no data»
	}
	if c.ConnectedS != nil {
		r.Since = new(wasRead.Add(-time.Duration(*c.ConnectedS) * time.Second).UTC())
	}
	return r, true
}

// TplinkData: the TP-Link's clients. Without the disconnected ones or those without an IP; this firmware doesn't give the signal.
type TplinkData struct {
	Clients []TplinkClient `json:"clients"`
	IP      string         `json:"ip"`             // the one in tplink.url: with it the core works out the switch port it hangs from
	Port    string         `json:"port,omitempty"` // tplink.port, in case it can't be worked out
}

// TplinkClient: what the TP-Link says about a client.
type TplinkClient struct {
	MAC         string `json:"mac"`
	IP          string `json:"ip"`
	Name        string `json:"name"`
	Band        string `json:"band"` // «2.4 GHz», «5 GHz», «6 GHz»; empty if wired or not understood
	Wired       bool   `json:"wired"`
	Guest       bool   `json:"guest"`
	DownloadBps *int64 `json:"downloadBps"` // bits per second (its downloadSpeed comes in bytes)
	UploadBps   *int64 `json:"uploadBps"`
	// null or empty if it doesn't give them
	Mbps       *float64 `json:"mbps,omitempty"`       // its txrate (kbps) / 1000, with one decimal
	ConnectedS *int64   `json:"connectedS,omitempty"` // its onlineTime: seconds connected up to the reading
	SSID       string   `json:"ssid,omitempty"`       // the one for its band, from its Wi-Fi configuration
}

// SyslogData counts what was received (Settings → Sources).
type SyslogData struct {
	Saved   int64 `json:"saved"`
	Dropped int64 `json:"dropped"`
	Foreign int64 `json:"foreign,omitempty"` // 0.3: from addresses that aren't inventory emitters (not stored)
	// ConfigCapped: the last time (unix) a CONFIG_I was dropped for exceeding its per-minute limit; 0 if never
	ConfigCapped int64 `json:"configCapped,omitempty"`
}

// DeviceIP: what can't be the IP of a device in the house isn't one (the made-up one without DHCP, multicast…).
func DeviceIP(ip string) bool {
	a, err := netip.ParseAddr(ip)
	return err == nil && a.Is4() && !a.IsUnspecified() && !a.IsLoopback() && !a.IsLinkLocalUnicast() && !a.IsMulticast() && a != netip.AddrFrom4([4]byte{255, 255, 255, 255})
}

// Observed (0.1): what the discovery service saw on the home network, with the name the device gave itself (mDNS), if it did.
type Observed struct {
	IP   string `json:"ip"`
	MAC  string `json:"mac"`
	Name string `json:"name,omitempty"`
}

// ObservedData: one round of the discovery service.
type ObservedData struct {
	Devices []Observed `json:"devices"`
	Network string     `json:"network,omitempty"` // 0.2: the subnet of the default route; without an imported network, the home one
	Gateway string     `json:"gateway,omitempty"` // 0.2: its gateway; with no devices to watch, probes measures it
}

// GatewayProbe: the «device» of the gateway probe, when the inventory has no devices to watch.
const GatewayProbe = "default-gateway"
