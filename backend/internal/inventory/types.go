// Package inventory is the single source of truth about devices: what they are, where they are and how they connect. Identity is the MAC, not the IP.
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

// Stages of a device.
const (
	Approved = "approved"
	InUse    = "in_use"
	Retired  = "retired"
)

// Main is the diagram that always exists.
const Main = "main"

// Catalogs: closed lists, so the frontend has a drawing for each one.
var (
	Types = []string{"internet", "modem", "switch", "controller", "ap", "router", "camera", "dvr", "server", "computer", "laptop", "phone", "tablet",
		"tv", "speaker", "printer", "printer3d", "washer", "plug", "console", "iot", "other"}
	Icons = Types
	Rules = []string{"online", "internet", "switch", "cameras", "computer", "printer", "fixed"}
	// Personal: they go to the automatic group «Common devices» while they have no node; when enrolled they don't get one.
	Personal = []string{"phone", "tablet", "computer", "laptop"}
)

// Common: the fixed id of the automatic group «Common devices»; it is never stored.
const Common = "00000000-0000-4000-8000-00000000c0e5"

// Device is a piece of equipment.
type Device struct {
	ID            string      `json:"id"`
	Name          string      `json:"name"`
	Type          string      `json:"type"`
	Icon          string      `json:"icon"`
	Model         string      `json:"model"`
	Owner         string      `json:"owner"`
	Notes         string      `json:"notes"`
	Stage         string      `json:"stage"`
	PreviousStage string      `json:"previousStage,omitempty"`
	Interfaces    []Interface `json:"interfaces"`
	Location      *Location   `json:"location"`
	Monitoring    Monitoring  `json:"monitoring"`
	NetworkRole   NetworkRole `json:"networkRole"`
	Streams       []Stream    `json:"streams"`
	ToReplaces    *string     `json:"replaces"`
	Revision      int         `json:"revision"`
	Token
}

// Interface is a device's network interface.
type Interface struct {
	ID         string  `json:"id"`
	MAC        *string `json:"mac"`
	IPMode     string  `json:"ipMode"` // fixed | reservation | dhcp | none
	ExpectedIP *string `json:"expectedIp"`
}

// Location in real centimeters of the house.
type Location struct {
	Floor string    `json:"floor"`
	X     float64   `json:"x"`
	Y     float64   `json:"y"`
	Angle *float64  `json:"angle"`
	Label []float64 `json:"label"`
}

// Monitoring says how we know the device is fine.
type Monitoring struct {
	Type              string `json:"type"` // ping | tcp | source | none
	Port              *int   `json:"port"`
	Quality           bool   `json:"quality"`
	PurposeToTurnsoff bool   `json:"offOnPurpose"`
}

// NetworkRole is the device's role on the network.
type NetworkRole struct {
	SyslogSender bool    `json:"syslogSender"`
	Presence     bool    `json:"presence"`
	FixedPoint   bool    `json:"fixedPoint"`
	AP           *string `json:"ap"`   // the AP's name as the EWC calls it
	Rule         *string `json:"rule"` // its own status rule
}

// Stream of a camera. The core sets Secret, not whoever edits.
type Stream struct {
	Type    string  `json:"type"` // tapo | dahua | onvif | rtsp
	Channel *int    `json:"channel"`
	Secret  string  `json:"secret"`            // set | missing
	Path    *string `json:"path,omitempty"`    // rtsp: path and query on the camera
	Port    *int    `json:"port,omitempty"`    // rtsp: the RTSP port (554 without it); onvif: the service's port (80 without it)
	Profile *string `json:"profile,omitempty"` // onvif: the profile token (without it, the lowest resolution)
}

// RTSPPath: the path of an rtsp stream, without user or password (those go in the secret).
var RTSPPath = regexp.MustCompile(`^/[A-Za-z0-9._~!$&'()*+,;=:@/%?-]{0,200}$`)

// PathWithKey: the path's query carries a user or password (they go in the camera's secret, never in the inventory).
func PathWithKey(rpath string) bool {
	_, q, _ := strings.Cut(rpath, "?")
	for _, pair := range strings.FieldsFunc(q, func(r rune) bool { return r == '&' || r == ';' }) {
		k, _, _ := strings.Cut(pair, "=")
		// query keys as a camera or its owner may write them, Spanish ones included: an external format, never renamed
		if k, err := url.QueryUnescape(k); err == nil && slices.Contains([]string{"user", "usuario", "username", "pass", "pwd", "password", "passwd", "contrasena", "clave", "secret"}, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

// generic: onvif or rtsp.
func generic(typ string) bool { return typ == "onvif" || typ == "rtsp" }

// okStream: what each type needs, and nothing that isn't its own.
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

// End of a link.
type End struct {
	Device string  `json:"device"`
	Port   *string `json:"port"`
}

// Link between two devices.
type Link struct {
	ID     string `json:"id"`
	A      End    `json:"a"`
	B      End    `json:"b"`
	Type   string `json:"type"` // cable | wifi | logical
	Origin string `json:"origin"`
}

// Node of a diagram.
type Node struct {
	Device string  `json:"device"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Group  *string `json:"group"`
}

// Group of a diagram.
type Group struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Color  string  `json:"color"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Diagram is a view: where each node goes.
type Diagram struct {
	ID       string  `json:"id"`
	Title    string  `json:"title"`
	Revision int     `json:"revision"`
	Nodes    []Node  `json:"nodes"`
	Groups   []Group `json:"groups"`
}

// Floor of the house. Walls: each one is a line [x1, y1, x2, y2, …].
type Floor struct {
	ID           string      `json:"id"`
	Title        string      `json:"title"`
	HeightCm     int         `json:"heightCm"`
	Walls        [][]float64 `json:"wallSegments"`
	Rooms        []Room      `json:"rooms"`
	Drawing      Drawing     `json:"drawing"`
	WidthCm      *int        `json:"widthCm,omitempty"` // 0.2: the measurements that stretch the background image; null on a floor from before
	BackgroundCm *int        `json:"depthCm,omitempty"`
	Background   *Background `json:"background,omitempty"` // what is known about its background image; the server keeps the file
}

// Background: a floor's background image, already sanitized.
type Background struct {
	Type    string    `json:"type"`
	Bytes   int       `json:"bytes"`
	Width   *int      `json:"width"`
	Height  *int      `json:"height"`
	Changed time.Time `json:"changed"`
}

// Room with its real outline (Points) and how it is drawn on the printable plan.
type Room struct {
	Name     string      `json:"name"`
	X        float64     `json:"x"`
	Y        float64     `json:"y"`
	Width    float64     `json:"width"`
	Depth    float64     `json:"depth"`
	Points   [][]float64 `json:"points,omitempty"`
	Color    string      `json:"color,omitempty"`
	Note     string      `json:"note,omitempty"`
	Style    string      `json:"style,omitempty"` // punteado | pergola (stored values)
	Label    []float64   `json:"label,omitempty"`
	Vertical bool        `json:"vertical,omitempty"`
	Lying    []float64   `json:"lying,omitempty"` // where the name goes in the landscape version
}

// Drawing is what the printable plan carries besides the rooms.
type Drawing struct {
	Stairs     [][]float64 `json:"stairs,omitempty"`
	NameStairs string      `json:"stairsName,omitempty"`
	Entrance   [][]float64 `json:"entrance,omitempty"`
}

// Network holds the home's addresses.
type Network struct {
	Prefix    string `json:"prefix"`    // 192.0.2.0/24
	DHCPSince string `json:"dhcpStart"` // the first one the modem hands out
	Until     int    `json:"until"`     // from the previous app: it no longer limits anything
}

// New holds the fields that can be set; nil = no change.
type New struct {
	Name, Type                string
	Icon, Model, Owner, Notes *string
	MACs                      *[]string
	Interfaces                *[]NewInterface // if present, it wins over MACs
	Location                  *Location
	Monitoring                *Monitoring
	NetworkRole               *NetworkRole
	Streams                   *[]Stream
	Token                     NewToken
	KeepSecret                bool // The caller already checked the PIN; without it, changing an IP, MAC or stream leaves the password «missing»
}

// NewInterface is what can be said about an interface. IPSets tells «null IP» apart from «no change».
type NewInterface struct {
	MAC    string
	IPMode *string
	IP     *string
	IPSets bool
}

func text(field, t string, max int, required bool) (string, error) {
	t = strings.TrimSpace(t)
	if !utf8.ValidString(t) || utf8.RuneCountInString(t) > max || (required && t == "") {
		return "", fault.Invalid(field, "%s: up to %d characters", field, max).T("error.device.until", "field", field, "n", max)
	}
	for _, r := range t {
		if unicode.IsControl(r) && (r != '\n' || field != "notes") {
			return "", fault.Invalid(field, "%s: no control characters", field).T("error.device.control", "field", field)
		}
	}
	return t, nil
}

func (n New) apply(e *Device, floors map[string]bool) (err error) {
	if e.Name, err = text("name", n.Name, 40, true); err != nil {
		return err
	}
	if !slices.Contains(Types, n.Type) {
		return fault.Invalid("type", "Unknown type: %s", n.Type).T("error.device.type", "type", n.Type)
	}
	e.Type = n.Type
	for _, c := range []struct {
		v           *string
		field       string
		max         int
		destination *string
	}{{v: n.Icon, field: "icon", max: 40, destination: &e.Icon}, {v: n.Model, field: "model", max: 60, destination: &e.Model}, {v: n.Owner, field: "owner", max: 40, destination: &e.Owner}, {v: n.Notes, field: "notes", max: 2000, destination: &e.Notes}} {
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
		return fault.Invalid("icon", "Unknown icon: %s", e.Icon).T("error.device.icon", "icon", e.Icon)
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
		return fault.Invalid("macs", "Up to 16 interfaces per device").T("error.device.interfaces", "n", 16)
	}
	var r []Interface
	for i, m := range macs {
		if !reading.ValidMAC(m) || slices.Contains(macs[:i], m) {
			return fault.Invalid("macs", "Invalid or duplicate MAC: %s", m).T("error.device.invalid_or_duplicate_mac", "mac", m)
		}
		k := slices.IndexFunc(e.Interfaces, func(x Interface) bool { return x.MAC != nil && *x.MAC == m })
		if k >= 0 {
			r = append(r, e.Interfaces[k])
		} else {
			r = append(r, Interface{ID: ids.New(), MAC: &m, IPMode: "dhcp"})
		}
	}
	for k, i := range e.Interfaces { // those without a MAC (e.g. IP only) keep their place: the device's IP comes from the first one with an IP
		if i.MAC == nil {
			r = slices.Insert(r, min(k, len(r)), i)
		}
	}
	e.Interfaces = r
	return nil
}

// setInterfaces replaces the whole set; a MAC that was already there keeps whatever is not sent.
func (e *Device) setInterfaces(l []NewInterface) error {
	macs := make([]string, len(l))
	for i, x := range l {
		macs[i] = x.MAC
	}
	if err := e.setMACs(macs); err != nil {
		return err
	}
	for _, x := range l {
		i := &e.Interfaces[slices.IndexFunc(e.Interfaces, func(y Interface) bool { return y.MAC != nil && *y.MAC == x.MAC })]
		if x.IPMode != nil {
			if !slices.Contains([]string{"fixed", "reservation", "dhcp", "none"}, *x.IPMode) {
				return fault.Invalid("ipMode", "Unknown IP mode").T("error.device.ip_mode")
			}
			i.IPMode = *x.IPMode
			if (i.IPMode == "dhcp" || i.IPMode == "none") && !x.IPSets {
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

// validateIP: the mode, and the expected IP with «fixed» or «reservation» and only with them. It leaves the IP in its short form.
func (i *Interface) validateIP() error {
	if !slices.Contains([]string{"fixed", "reservation", "dhcp", "none"}, i.IPMode) {
		return fault.Invalid("ipMode", "Unknown IP mode").T("error.device.ip_mode")
	}
	fixed := i.IPMode == "fixed" || i.IPMode == "reservation"
	if fixed != (i.ExpectedIP != nil) {
		return fault.Invalid("expectedIp", "An expected IP goes with “static” or “reserved”, and only with them").T("error.device.expected_ip")
	}
	if i.ExpectedIP != nil {
		a, err := netip.ParseAddr(*i.ExpectedIP)
		if err != nil || !a.Is4() || a.IsLoopback() || a.IsUnspecified() || a.IsMulticast() {
			return fault.Invalid("expectedIp", "Invalid IP").T("error.device.invalid_ip")
		}
		t := a.String()
		i.ExpectedIP = &t
	}
	return nil
}

func (e *Device) setStreams(fl []Stream) error {
	if len(fl) > 16 {
		return fault.Invalid("streams", "Up to 16 streams per device").T("error.device.streams", "n", 16)
	}
	secret := "missing"
	if len(e.Streams) > 0 {
		secret = e.Streams[0].Secret // the password belongs to the device, not to the channel
	}
	r := []Stream{}
	for i, f := range fl {
		if f.Path != nil && PathWithKey(*f.Path) {
			return fault.Invalid("streams", "The path carries a user or password: those go in the camera secret").T("error.device.path_with_secret")
		}
		if generic(f.Type) && (!okStream(f) || len(fl) > 1) { // an onvif or rtsp camera is a single stream
			return fault.Invalid("streams", "Invalid stream: rtsp with its path, onvif without one; only one per camera").T("error.device.generic_stream")
		}
		if !okStream(f) {
			return fault.Invalid("streams", "Invalid stream: Tapo takes no channel, Dahua takes one from 1 to 32").T("error.device.stream")
		}
		if slices.ContainsFunc(fl[:i], func(o Stream) bool { return o.Type == f.Type && ptrSame(o.Channel, f.Channel) }) {
			return fault.Invalid("streams", "Duplicate stream").T("error.device.duplicate_stream")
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
		return fault.Invalid("location", "Unknown floor: %s", l.Floor).T("error.device.floor", "floor", l.Floor)
	}
	for _, v := range append([]float64{l.X, l.Y}, l.Label...) {
		if v < -100_000 || v > 100_000 || v != v {
			return fault.Invalid("location", "Coordinate out of range").T("error.device.coordinate")
		}
	}
	if len(l.Label) != 0 && len(l.Label) != 2 {
		return fault.Invalid("location", "The label is [dx, dy]").T("error.device.label")
	}
	if l.Angle != nil && (*l.Angle < -360 || *l.Angle > 360 || *l.Angle != *l.Angle) {
		return fault.Invalid("location", "Angle out of range").T("error.device.angle")
	}
	return nil
}

func (v Monitoring) validate() error {
	if !slices.Contains([]string{"ping", "tcp", "source", "none"}, v.Type) {
		return fault.Invalid("monitoring", "Unknown monitoring type: %s", v.Type).T("error.device.monitoring", "type", v.Type)
	}
	if (v.Type == "tcp") != (v.Port != nil) || (v.Port != nil && (*v.Port < 1 || *v.Port > 65535)) {
		return fault.Invalid("monitoring", "A port only goes with TCP, from 1 to 65535").T("error.device.monitoring_port")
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
		return fault.Invalid("rule", "Unknown rule: %s", *r.Rule).T("error.device.rule", "rule", *r.Rule)
	}
	return nil
}

// MACs of the device.
func (e *Device) MACs() (r []string) {
	for _, i := range e.Interfaces {
		if i.MAC != nil {
			r = append(r, *i.MAC)
		}
	}
	return r
}

// FixedIP is the IP the device must have (fixed or reserved), if any.
func (e *Device) FixedIP() string {
	for _, i := range e.Interfaces {
		if i.ExpectedIP != nil && (i.IPMode == "fixed" || i.IPMode == "reservation") {
			return *i.ExpectedIP
		}
	}
	return ""
}

// Rule is the status rule that applies.
func (e *Device) Rule() string {
	if e.NetworkRole.Rule != nil {
		return *e.NetworkRole.Rule
	}
	if e.Type == "computer" && e.Monitoring.Type == "source" { // enrolling the interface sets no rule
		return "computer"
	}
	return "online"
}

func validateNetwork(r Network) error {
	p, err := netip.ParsePrefix(r.Prefix)
	d, err2 := netip.ParseAddr(r.DHCPSince)
	if err != nil || err2 != nil || !p.Addr().Is4() || !p.Contains(d) || r.Until < 1 || r.Until > 254 {
		return fault.Invalid("network", "Invalid addresses").T("error.inventory.network")
	}
	return nil
}
