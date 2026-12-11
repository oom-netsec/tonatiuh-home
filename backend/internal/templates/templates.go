// Package templates says what a template would do on a port and how it ended. It touches nothing: it gets what was read and answers.
package templates

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v4"

	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/texts"
)

//go:embed templates.yaml
var raw []byte // copy of contract/templates.yaml; generate.sh puts it here and CI compares it

// Line of a template.
type Line struct {
	ID         string `yaml:"id"`
	Line       string `yaml:"line"`
	Family     string `yaml:"family"`
	Via        string `yaml:"via"`
	Remove     string `yaml:"remove"`
	Silent     string `yaml:"silent"`
	Cuts       bool   `yaml:"cuts"`
	Unverified bool   `yaml:"unverified"`
}

// Template from the closed list.
type Template struct {
	Variables []string `yaml:"variables"`
	Lines     []Line   `yaml:"lines"`
}

type catalog struct {
	Forbidden []string `yaml:"forbidden"`
	Variables struct {
		Description struct {
			Max     int    `yaml:"max"`
			Pattern string `yaml:"pattern"`
		} `yaml:"description"`
		VLAN struct {
			Default int `yaml:"default"`
		} `yaml:"vlan"`
	} `yaml:"variables"`
	Waits struct {
		Link     int `yaml:"link"`
		Neighbor int `yaml:"neighbor"`
		WithPoE  int `yaml:"withPoe"`
	} `yaml:"waits"`
	Templates map[string]Template `yaml:"templates"`
}

// All is the whole catalog.
var All = func() (c catalog) {
	if err := yaml.Unmarshal(raw, &c); err != nil {
		panic(err) // it is built into the program: the test sees it first
	}
	return c
}()

// IDs in order.
var IDs = []string{"ap", "pc"}

var descriptionShape = regexp.MustCompile(All.Variables.Description.Pattern)

// ValidDescription according to the catalog.
func ValidDescription(d string) bool {
	return len(d) <= All.Variables.Description.Max && descriptionShape.MatchString(d)
}

// Values of the variables.
type Values struct {
	Description string
	VLAN        int
}

// Today is how the things Tonatiuh can change are now, read from the switch.
type Today struct {
	VLANs       []int // the ones that exist
	Description string
	VLAN        *int
	Off         bool
	PoE         bool // supplies power
	PoEOff      bool
}

// Config of a port: its own lines and the global ones.
type Config struct{ Block, General []string }

// States of a line in the simulation.
const (
	AlreadyIs    = "already_set"
	Changes      = "change"
	UnknownKnows = "unknown"
)

// Step is a resolved line.
type Step struct {
	ID      string  `json:"id"`
	Manual  bool    `json:"manual"`
	Command string  `json:"command"`
	Before  *string `json:"before"`
	State   string  `json:"state"`
	Reason  string  `json:"reason,omitempty"` // text key; empty if there is nothing to say
	Cuts    bool    `json:"cuts"`
	Doubt   bool    `json:"doubt"` // its text is from memory
	Remove  string  `json:"remove"`
	// what Tonatiuh does
	Action string  `json:"action,omitempty"`
	Value  *string `json:"value,omitempty"`
	Si     string  `json:"yes,omitempty"`
}

// Reasons a step can give.
const (
	Legacy = "port_plan.reason.inherited"
	NoPoE  = "action.not_applicable.no_poe"
)

var said = map[string]string{Legacy: "It may come from a global rule or from a template on the switch itself", NoPoE: "This port does not supply power"}

// Said returns a reason in plain text and by text key.
func Said(keyName string) (string, texts.Text) {
	switch keyName {
	case Legacy:
		return said[keyName], texts.T("port_plan.reason.inherited")
	case NoPoE:
		return said[keyName], texts.T("action.not_applicable.no_poe")
	}
	return "", texts.Text{}
}

// Name of a line, in plain text and by text key.
func Name(id string) (string, texts.Text) {
	switch id {
	case "description":
		return "Description", texts.T("template.line.description")
	case "mode":
		return "Access mode", texts.T("template.line.mode")
	case "vlan":
		return "VLAN", texts.T("template.line.vlan")
	case "negotiate":
		return "Do not negotiate trunking", texts.T("template.line.negotiate")
	case "poe":
		return "Power (PoE)", texts.T("template.line.poe")
	case "storm":
		return "Broadcast storm control", texts.T("template.line.storm")
	case "portfast":
		return "Network on connect (portfast)", texts.T("template.line.portfast")
	case "bpduguard":
		return "Loop protection (bpduguard)", texts.T("template.line.bpduguard")
	case "on":
		return "Turn the port on", texts.T("template.line.on")
	}
	return id, texts.Text{}
}

// TemplateName in plain text and by text key.
func TemplateName(id string) (string, texts.Text) {
	if id == "ap" {
		return "For an AP", texts.T("template.ap.name")
	}
	return "For a PC", texts.T("template.pc.name")
}

// poeMode: of the «power inline» family, only these are the mode; consumption, police or port are something else and may coexist.
var poeMode = regexp.MustCompile(`^power inline (?:(?:auto|static)(?: max \d+)?|never)$`)

var portShape = regexp.MustCompile(`^Gi(\d+/\d+)$`)

// Block of a port («Gi0/5») in the switch configuration. False if it is not there.
func Block(lines []string, port string) ([]string, bool) {
	m := portShape.FindStringSubmatch(port)
	if m == nil {
		return nil, false
	}
	r, inside := []string{}, false
	for _, l := range lines {
		switch {
		case l == "interface GigabitEthernet"+m[1]:
			inside = true
		case inside && strings.HasPrefix(l, " "):
			r = append(r, l)
		case inside:
			return r, true
		}
	}
	return r, inside
}

// known: the only lines a port may have for a template to be applied to it.
var known = regexp.MustCompile(`^(?:` + strings.Join([]string{
	`description .+`, `(?:no )?shutdown`, `switchport access vlan \d+`, `switchport mode access`, `switchport nonegotiate`,
	`power inline (?:(?:auto|static)(?: max \d+)?|never|consumption \d+|police(?: action (?:log|errdisable))?|port priority (?:high|low))`,
	`storm-control (?:broadcast|multicast|unicast) level (?:(?:bps|pps) )?\d+(?:\.\d+)?[kmg]?(?: \d+(?:\.\d+)?[kmg]?)?`, `storm-control action (?:shutdown|trap)`,
	`spanning-tree portfast(?: edge| disable)?`, `spanning-tree bpduguard (?:enable|disable)`, `spanning-tree link-type (?:point-to-point|shared)`,
	`(?:no )?cdp enable`, `(?:no )?lldp (?:transmit|receive)`, `load-interval \d+`}, "|") + `)$`)

// Unknown: the first line of the port that is not in the list; empty if all are.
func Unknown(blk []string) string {
	for _, l := range blk {
		if t := strings.TrimSpace(l); t != "" && t != "!" && !known.MatchString(t) {
			return l
		}
	}
	return ""
}

// fromFamily: the line that holds that place today; the exact one if present.
func fromFamily(blk []string, family, exact string) *string {
	var r *string
	for _, l := range blk {
		l = strings.TrimSpace(l)
		if l == exact {
			return &l
		}
		if r == nil && (l == family || strings.HasPrefix(l, family+" ")) && (family != "power inline" || poeMode.MatchString(l)) {
			r = &l
		}
	}
	return r
}

// legacy: not written on the port, but may apply from elsewhere.
func legacy(c Config, id string) bool {
	for _, l := range c.General {
		bpdu := strings.Contains(l, "bpduguard")
		if strings.HasPrefix(l, "spanning-tree portfast ") && strings.HasSuffix(l, " default") && (id == "portfast" && !bpdu && !strings.Contains(l, "bpdufilter") || id == "bpduguard" && bpdu) {
			return true
		}
	}
	return false
}

// Simulate a template. What Tonatiuh changes is compared with what was read from the switch; the rest, with the configuration.
func Simulate(id string, v Values, c Config, h Today) []Step {
	var r []Step
	for _, x := range All.Templates[id].Lines {
		command := strings.NewReplacer("{description}", v.Description, "{vlan}", strconv.Itoa(v.VLAN)).Replace(x.Line)
		p := Step{ID: x.ID, Command: command, State: Changes, Cuts: x.Cuts, Doubt: x.Unverified, Remove: x.Remove, Manual: x.Via == "copy"}
		if !p.Manual {
			p.Action = x.Via
			fromTonatiuh(&p, v, c, h, x)
		} else {
			p.Before = fromFamily(c.Block, x.Family, command)
			switch {
			case p.Before != nil && *p.Before == command:
				p.State = AlreadyIs
			case p.Before == nil && legacy(c, x.ID):
				p.State, p.Reason = UnknownKnows, Legacy
			}
		}
		r = append(r, p)
	}
	return r
}

func fromTonatiuh(p *Step, v Values, c Config, h Today, x Line) {
	si := func(b bool) {
		if b {
			p.State = AlreadyIs
		}
	}
	set := func(t string) { p.Before = &t }
	// manual: SNMP could not put it back as it was; it is pasted, with the inverse the configuration gives
	manual := func(remove string) {
		p.Manual, p.Action, p.Value, p.Si, p.Remove = true, "", nil, "", remove
	}
	written := fromFamily(c.Block, x.Family, p.Command)
	switch x.Via {
	case "description":
		p.Value, p.Si = &v.Description, h.Description
		if h.Description != "" {
			set("description " + h.Description)
		}
		si(h.Description == v.Description)
		// SNMP cuts it at 64 and writes only ASCII: one that does not fit cannot be restored
		if p.State == Changes && h.Description != "" && (!ValidDescription(h.Description) || len(h.Description) >= All.Variables.Description.Max && (written == nil || *written != "description "+h.Description)) {
			manual("no description")
			if written != nil {
				p.Before = written
			}
		}
	case "vlan":
		n := strconv.Itoa(v.VLAN)
		p.Value = &n
		if h.VLAN != nil {
			p.Si = strconv.Itoa(*h.VLAN)
			set("switchport access vlan " + p.Si)
			si(*h.VLAN == v.VLAN)
			if p.State == Changes && !slices.Contains(h.VLANs, *h.VLAN) { // the previous one no longer exists: the switch would not allow setting it
				manual("no switchport access vlan")
			}
		} else {
			p.Before = fromFamily(c.Block, x.Family, p.Command)
			p.Si = "1"
			if p.Before != nil {
				p.Si = strings.TrimSpace(strings.TrimPrefix(*p.Before, x.Family))
			}
			si(p.Si == n)
		}
	case "poe_off":
		p.Si = "on"
		switch {
		case !h.PoE:
			p.State, p.Reason = AlreadyIs, NoPoE
		case h.PoEOff:
			set(p.Command)
			p.State = AlreadyIs
		default:
			if written != nil && *written != p.Command {
				p.Before = written
				if *written != "power inline auto" { // turning it on via SNMP does not restore «static» or its limit
					manual("no power inline")
				}
			}
		}
	case "on":
		p.Si = "off"
		if h.Off {
			set("shutdown")
		}
		si(!h.Off)
	}
}

func iface(port string) string {
	return "interface " + strings.Replace(port, "Gi", "GigabitEthernet", 1)
}

func wrap(port string, l []string) []string {
	if len(l) == 0 {
		return []string{}
	}
	return append(append([]string{"configure terminal", iface(port)}, l...), "end")
}

// Copy what is left to paste, and what puts it back as it was.
func Copy(port string, ps []Step) (copy, reverse []string) {
	for _, p := range ps {
		if !p.Manual || p.State == AlreadyIs {
			continue
		}
		copy = append(copy, p.Command)
		round := p.Remove
		if p.Before != nil {
			round = *p.Before
		}
		reverse = append(reverse, round)
	}
	return wrap(port, copy), wrap(port, reverse)
}

// Fingerprint of what was approved, with what is behind it and what is expected.
func Fingerprint(port, template string, ps []Step, v *orders.Neighbor, cuts bool, waitS int) string {
	j, err := json.Marshal([]any{port, template, ps, v, cuts, waitS})
	if err != nil {
		panic(err) // only strings and booleans
	}
	s := sha256.Sum256(j)
	return hex.EncodeToString(s[:])
}

// Check a line in the configuration read: how it ended and, if something else, what was read.
func Check(template string, p Step, c Config) (result string, wasRead *string) {
	var x Line
	for _, y := range All.Templates[template].Lines {
		if y.ID == p.ID {
			x = y
		}
	}
	l := fromFamily(c.Block, x.Family, p.Command)
	switch {
	case l != nil && *l == p.Command, l == nil && x.Silent != "" && x.Silent == p.Command, p.Reason == NoPoE:
		return orders.Remained, nil
	case l == nil && p.ID == "description" && p.Command == "description ":
		return orders.Remained, nil
	case x.Via == "on":
		return orders.Pending, l
	case l == nil && legacy(c, p.ID):
		return UnknownKnows, nil
	case l == nil:
		return "missing", nil
	}
	return "different", l
}
