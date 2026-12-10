package reports

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/syslogd"
	"tonatiuh/backend/internal/texts"
)

const (
	mergeS     = 900 // outages less than 15 min apart are the same incident
	marginS    = 180 // how close to the outage everything else counts
	lightFixed = 3   // fixed devices leaving at once
)

// ConfigPattern is the notice that someone changed the configuration.
const ConfigPattern = "SYS-5-CONFIG_I"

// IncidentsPatterns are the syslog lines that are needed.
var IncidentsPatterns = []string{"LINK-3-UPDOWN", "SYS-5-RESTART", "isjoin", ConfigPattern}

var (
	syslogLink = regexp.MustCompile(`Interface GigabitEthernet(\S+), changed state to (up|down)`)
	outsideAp  = regexp.MustCompile(`AP Name: (\S+) .*Disjoin`)
	byConsole  = regexp.MustCompile(`Configured from \S+ by (\S+)(?: on \S+ \(([^)]+)\))?`)
	bySNMP     = regexp.MustCompile(`Configured from (\S+) by snmp`)
)

// Line is a line of the timeline.
type Line struct {
	TS           int64
	Text, Source string
	Texts        texts.Texts `json:"-"`
}

// Incident with its most likely cause (not a certainty).
type Incident struct {
	Start             int64
	End               *int64
	Cause, Title, Why string
	Timeline          []Line
	Texts             texts.Texts
}

// Action is an action run from Tonatiuh (audit log).
type Action struct {
	TS                int64
	Who, Action, Port string
}

// ConfigChange says who touched the configuration of the switch or the EWC.
type ConfigChange struct {
	When         time.Time
	Sender, Text string
	Who, Since   *string
}

// ConfigChanges returns the configuration changes, newest first.
func ConfigChanges(messages []syslogd.Message) []ConfigChange {
	r := []ConfigChange{}
	for _, m := range messages {
		if m.Cisco != ConfigPattern {
			continue
		}
		c := ConfigChange{When: m.When().UTC(), Sender: m.Device, Text: m.Text}
		if x := bySNMP.FindStringSubmatch(m.Text); x != nil {
			who := "snmp"
			c.Who, c.Since = &who, &x[1]
		} else if x := byConsole.FindStringSubmatch(m.Text); x != nil {
			c.Who = &x[1]
			if x[2] != "" {
				c.Since = &x[2]
			}
		}
		r = append(r, c)
	}
	slices.SortStableFunc(r, func(a, b ConfigChange) int { return b.When.Compare(a.When) })
	return r
}

type link struct {
	ts          int64
	port, state string
}

type trigger struct {
	ini    int64
	end    *int64
	typ    string // port | switch | fixed | ap_away | internet
	object string
	macs   map[string]bool
}

type group struct {
	ini int64
	end *int64
	d   []trigger
}

type ctxData struct {
	b       Base
	links   []link
	desc    map[string]string
	aps     map[string]string
	fixed   map[string]*inventory.Device
	actions []Action
	config  []ConfigChange
}

func readMessages(messages []syslogd.Message) (en []link, restarts []int64, outside []link) {
	for _, m := range messages {
		ts := m.When().Unix()
		fromSwitch := m.Device == reading.Main // messages from another switch are not the main one's, even if they say the same
		switch {
		case m.Cisco == "LINK-3-UPDOWN" && !fromSwitch, m.Cisco == "SYS-5-RESTART" && !fromSwitch:
		case m.Cisco == "LINK-3-UPDOWN":
			if x := syslogLink.FindStringSubmatch(m.Text); x != nil {
				state := "down"
				if x[2] == "up" {
					state = "up"
				}
				en = append(en, link{ts, "Gi" + x[1], state})
			}
		case m.Cisco == "SYS-5-RESTART":
			restarts = append(restarts, ts)
		default:
			if x := outsideAp.FindStringSubmatch(m.Text); x != nil {
				outside = append(outside, link{ts, x[1], ""})
			}
		}
	}
	return
}

// Incidents of the last days, newest first. Exact seconds come from the syslog; polling covers what the syslog did not bring.
func (b Base) Incidents(ctx context.Context, days int, ports []reading.Port, messages []syslogd.Message, actions []Action) ([]Incident, error) {
	since := b.now() - int64(days)*series.Day
	c := ctxData{b: b, desc: map[string]string{}, aps: map[string]string{}, fixed: b.Inv.Fixed(), actions: actions, config: ConfigChanges(messages)}
	for _, p := range ports {
		if c.desc[p.Port] = p.Description; p.Description == "" {
			c.desc[p.Port] = p.Port
		}
		if p.Neighbor != nil {
			c.aps[p.Port] = p.Neighbor.Name
		}
	}
	var restarts []int64
	var outside []link
	c.links, restarts, outside = readMessages(messages)
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: since, Until: b.now(), Types: []string{"port"}, Ascending: true})
	if err != nil {
		return nil, err
	}
	for _, e := range ev {
		de, a := text(e.From), text(e.A)
		if !(de == "up" && a == "down" || de == "down" && a == "up") {
			continue
		}
		if !slices.ContainsFunc(c.links, func(x link) bool {
			return x.port == e.Object && x.state == a && x.ts-e.TS <= 120 && e.TS-x.ts <= 120
		}) {
			c.links = append(c.links, link{e.TS, e.Object, a})
		}
	}
	slices.SortStableFunc(c.links, func(x, y link) int { return int(x.ts - y.ts) })
	d, err := c.triggers(ctx, since, restarts, outside)
	if err != nil {
		return nil, err
	}
	groups := groupBy(d)
	r := []Incident{}
	for _, g := range slices.Backward(groups) {
		i, err := c.incident(ctx, g)
		if err != nil {
			return nil, err
		}
		r = append(r, i)
	}
	return r, nil
}

// groupBy groups triggers into incidents: within mergeS of the group's end or, if the group has not ended, of its last start
// (one without an end does not swallow what comes hours later).
func groupBy(d []trigger) []group {
	var groups []group
	last := int64(0)
	for _, x := range d {
		if n := len(groups); n > 0 && (groups[n-1].end == nil && x.ini-last <= mergeS || groups[n-1].end != nil && x.ini-*groups[n-1].end <= mergeS) {
			g := &groups[n-1]
			g.d = append(g.d, x)
			if g.end == nil || x.end == nil {
				g.end = nil
			} else if *x.end > *g.end {
				g.end = x.end
			}
			last = max(last, x.ini)
			continue
		}
		groups = append(groups, group{x.ini, x.end, []trigger{x}})
		last = x.ini
	}
	return groups
}

func (c ctxData) triggers(ctx context.Context, since int64, restarts []int64, outside []link) ([]trigger, error) {
	var d []trigger
	equal := func(t int64) *int64 { return &t }
	for _, e := range c.links {
		if e.state != "down" {
			continue
		}
		x := trigger{ini: e.ts, typ: "port", object: e.port}
		for _, s := range c.links {
			if s.port == e.port && s.state == "up" && s.ts >= e.ts {
				x.end = equal(s.ts)
				break
			}
		}
		d = append(d, x)
	}
	for _, ts := range restarts {
		d = append(d, trigger{ini: ts, end: equal(ts), typ: "switch"})
	}
	ev, err := c.b.S.Events(ctx, series.EventsFilter{Since: since, Until: c.b.now(), Types: []string{"disconnected"}, Ascending: true})
	if err != nil {
		return nil, err
	}
	var bulk []trigger // several fixed devices leave at once
	for _, e := range ev {
		if c.fixed[e.Object] == nil {
			continue
		}
		if n := len(bulk); n > 0 && e.TS-bulk[n-1].ini <= marginS {
			bulk[n-1].macs[e.Object] = true
		} else {
			bulk = append(bulk, trigger{ini: e.TS, end: equal(e.TS), typ: "fixed", macs: map[string]bool{e.Object: true}})
		}
	}
	for _, m := range bulk {
		if len(m.macs) >= lightFixed {
			d = append(d, m)
		}
	}
	for _, f := range outside {
		d = append(d, trigger{ini: f.ts, end: equal(f.ts), typ: "ap_away", object: f.port})
	}
	tr, err := c.b.S.Metric(ctx, "net.provider_outage", since, c.b.now()+1)
	if err != nil {
		return nil, err
	}
	for i, t := range tr { // 2 or more readings in a row without internet and with the modem answering
		if t.V != 1 || t.Until == t.Since {
			continue
		}
		x := trigger{ini: t.Since, typ: "internet"}
		if i+1 < len(tr) {
			x.end = equal(tr[i+1].Since)
		} else if c.b.now()-t.Until > 300 { // it stopped being measured: unknown whether it goes on
			x.end = equal(t.Until)
		}
		d = append(d, x)
	}
	d = slices.DeleteFunc(d, func(x trigger) bool { return x.ini < since })
	slices.SortStableFunc(d, func(x, y trigger) int { return int(x.ini - y.ini) })
	return d, nil
}

func (c ctxData) name(p string) string {
	if d, there := c.desc[p]; there && d != p {
		return d + " (" + p + ")"
	}
	return p
}

// ports a text talks about, with their description if they have one.
func (c ctxData) ports(l ...string) []texts.Port {
	r := make([]texts.Port, len(l))
	for i, p := range l {
		r[i].Port = p
		if d, there := c.desc[p]; there && d != p {
			r[i].Description = &d
		}
	}
	return r
}

func (c ctxData) names(l []string) string {
	r := make([]string, len(l))
	for i, p := range l {
		r[i] = c.name(p)
	}
	return strings.Join(r, ", ")
}

func (c ctxData) incident(ctx context.Context, g group) (Incident, error) {
	end := c.b.now()
	if g.end != nil {
		end = *g.end
	}
	a, z := g.ini-marginS, end+marginS
	var down, flaps, outside []string
	outages, types, gone := 0, map[string]bool{}, map[string]bool{}
	for _, x := range g.d {
		types[x.typ] = true
		switch x.typ {
		case "port":
			outages++
			if !slices.Contains(down, x.object) {
				down = append(down, x.object)
			}
		case "fixed":
			for m := range x.macs {
				gone[m] = true
			}
		case "ap_away":
			outside = append(outside, x.object)
		}
	}
	for _, e := range c.links {
		if a <= e.ts && e.ts <= z && e.state == "up" && !slices.Contains(down, e.port) {
			flaps = append(flaps, e.port)
		}
	}
	slices.Sort(flaps)
	flaps = slices.Compact(flaps)
	var changes []Action
	for _, x := range c.actions {
		if a <= x.TS && x.TS <= z && slices.Contains(down, x.Port) && slices.Contains([]string{"off", "bounce", "poe_off", "poe_restart", "cable_test"}, x.Action) {
			changes = append(changes, x)
		}
	}
	apOnly := len(down) > 0 && !slices.ContainsFunc(down, func(p string) bool { return c.aps[p] == "" })
	times := ""
	if outages > 1 {
		times = fmt.Sprintf(" %d times", outages)
	}
	r := Incident{Start: g.ini, End: g.end, Timeline: []Line{}}
	var tt, tp texts.Text
	switch {
	case types["switch"]:
		r.Cause, r.Title, r.Why = "switch", "The switch restarted", "The switch reported that it booted again."
		tt, tp = texts.T("incident.switch.title"), texts.T("incident.switch.why")
	case len(changes) > 0:
		r.Cause, r.Title = "change", "Change made from Tonatiuh on "+c.name(changes[0].Port)
		tt, tp = texts.T("incident.change.title", "port", c.ports(changes[0].Port)), texts.T("incident.change.why", "action", changes[0].Action)
		r.Why = "The audit log shows “" + orders.Name(changes[0].Action) + "” on that port at that time."
	case apOnly:
		n := make([]string, len(down))
		for i, p := range down {
			n[i] = c.aps[p]
		}
		r.Cause, r.Title, r.Why = "ap", "AP "+strings.Join(n, ", ")+" went down"+times, "Only the AP's port went down: it's the AP, its PoE or its cable."
		tt, tp = texts.T("incident.ap.title", "aps", n, "n", outages), texts.T("incident.ap.why")
	case len(gone) > 0 && len(down) > 0:
		r.Cause, r.Title = "light", "Likely power outage"
		tt, tp = texts.T("incident.light.title"), texts.T("incident.light.why", "down", c.ports(down...), "n", len(gone))
		r.Why = fmt.Sprintf("%s went down and, at the same time, %d fixed devices dropped off the Wi-Fi.", c.names(down), len(gone))
	case len(down) == 1:
		r.Cause, r.Title = "port", "Only "+c.name(down[0])+" went down"+strings.Replace(times, " ", ", ", 1)
		tt, tp = texts.T("incident.port.title", "port", c.ports(down[0]), "n", outages), texts.T("incident.port.why")
		r.Why = "The rest of the network stayed up. Most likely that device restarted or lost power, or its cable is failing."
	case len(down) > 0:
		r.Cause, r.Title = "several", c.names(down)+" went down"
		tt, tp = texts.T("incident.several.title", "ports", c.ports(down...)), texts.T("incident.several.why")
		r.Why = "Several ports, but the fixed Wi-Fi devices stayed up: it's those devices' power or their cables."
	case len(gone) > 0:
		r.Cause, r.Title = "fixed", fmt.Sprintf("%d fixed devices dropped off the Wi-Fi at once", len(gone))
		tt, tp = texts.T("incident.fixed.title", "n", len(gone)), texts.T("incident.fixed.why")
		r.Why = "No port went down: a partial power outage, or a Wi-Fi problem."
	case types["internet"]:
		r.Cause, r.Title, r.Why = "internet", "No internet", "The modem responded but the internet didn't: most likely Proveedor."
		tt, tp = texts.T("incident.internet.title"), texts.T("incident.internet.why")
	default:
		slices.Sort(outside)
		outside = slices.Compact(outside)
		r.Cause, r.Title = "ap_away", "AP "+strings.Join(outside, ", ")+" disconnected from the EWC"
		tt, tp = texts.T("incident.ap_away.title", "aps", outside), texts.T("incident.ap_away.why")
		r.Why = "Its port stayed up: the AP restarted or lost contact with the controller."
	}
	if len(flaps) > 0 && len(down) > 0 {
		r.Why += " Then " + c.names(flaps) + " flapped."
		r.Texts = texts.Texts{"title": tt, "why.0": tp, "why.1": texts.T("incident.flaps", "ports", c.ports(flaps...))}
	} else {
		r.Texts = texts.Texts{"title": tt, "why": tp}
	}
	return r, c.timeline(ctx, &r, g, a, z, changes)
}

func (c ctxData) timeline(ctx context.Context, r *Incident, g group, a, z int64, changes []Action) error {
	set := func(ts int64, t, f string, x texts.Text) {
		r.Timeline = append(r.Timeline, Line{ts, t, f, texts.Texts{"text": x}})
	}
	for _, e := range c.links {
		if a <= e.ts && e.ts <= z {
			x := texts.T("incident.timeline.link_up", "port", c.ports(e.port))
			if e.state == "down" {
				x = texts.T("incident.timeline.link_down", "port", c.ports(e.port))
			}
			set(e.ts, c.name(e.port)+" "+e.state, "switch", x)
		}
	}
	for _, x := range g.d {
		switch x.typ {
		case "switch":
			set(x.ini, "The switch booted", "switch", texts.T("incident.timeline.switch"))
		case "ap_away":
			set(x.ini, "AP "+x.object+" left the EWC", "ewc", texts.T("incident.timeline.ap_away", "ap", x.object))
		case "internet":
			set(x.ini, "No internet; the modem responds", "internet", texts.T("incident.timeline.internet"))
		}
	}
	ev, err := c.b.S.Events(ctx, series.EventsFilter{Since: a, Until: z, Types: []string{"connected", "disconnected"}, Ascending: true})
	if err != nil {
		return err
	}
	for _, e := range ev {
		if f := c.fixed[e.Object]; f != nil {
			what, x := "came back", texts.T("incident.timeline.came_back", "device", f.Name)
			if e.Type == "disconnected" {
				what, x = "left", texts.T("incident.timeline.went_away", "device", f.Name)
			}
			set(e.TS, f.Name+" "+what, "wifi", x)
		}
	}
	for _, m := range c.config {
		if t := m.When.Unix(); a <= t && t <= z {
			who, since, x := "someone", "", texts.T("incident.timeline.config_by_someone", "sender", m.Sender)
			if m.Who != nil {
				who, x = *m.Who, texts.T("incident.timeline.config", "who", *m.Who, "sender", m.Sender)
			}
			if m.Since != nil {
				since = " from " + *m.Since
				x = texts.T("incident.timeline.config_since", "who", who, "sender", m.Sender, "since", *m.Since)
			}
			set(t, who+" changed "+m.Sender+"'s configuration"+since, "syslog", x)
		}
	}
	for _, x := range changes {
		set(x.TS, x.Who+": "+orders.Name(x.Action)+" "+x.Port, "auditLog", texts.T("incident.timeline.action", "who", x.Who, "action", x.Action, "port", x.Port))
	}
	slices.SortStableFunc(r.Timeline, func(x, y Line) int { return int(x.TS - y.TS) })
	return nil
}
