// Package timeline joins what is known about configuration changes (backups, actions, syslog, inventory) into a single timeline. It only computes.
package timeline

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/texts"
)

const (
	beforeOf = 2 * time.Second  // a CONFIG_I over SNMP belongs to the action if it arrives from this long before it starts…
	afterOf  = 10 * time.Second // …up to this long after it ends
	inside   = time.Hour        // the notice comes on leaving «conf t»: one up to this much later may have changed something before
	same     = 5 * time.Minute  // consecutive entries by the same person: one session
	effectIn = 2 * time.Minute  // how long an effect takes to show on the port
	maxRows  = 40               // per change; the rest is seen by comparing
)

// Row of a comparison.
type Row struct {
	T      string
	A, B   *string
	NA, NB *int
}

// Block that changed between two backups.
type Block struct {
	Name string // the line that heads it; empty: general settings
	Rows []Row
}

// Action that was done. Plan: which run it was part of; empty if it was on its own.
type Action struct {
	ID, Action, Port, Before, After, Who, Since, Plan, Template string
	Start, End                                                  time.Time
	Failed                                                      bool // it didn't end well; it may have written
}

// Config is a notice from the device that someone changed it.
type Config struct {
	Device     string
	When       time.Time
	Who, Since *string
	SNMP       bool
}

// Backup with what changed since the previous one.
type Backup struct {
	Device, ID string
	Taken      time.Time
	Before     string    // id of the previous one; empty if it is the first
	Same       time.Time // until when it is known to have stayed like the previous one
	Blocks     []Block
}

// Seen: at that time the configuration was the same as the last backup.
type Seen struct {
	Device string
	When   time.Time
}

// Revision of the inventory.
type Revision struct {
	ID, Who, Summary string
	When             time.Time
}

// Effect on a port.
type Effect struct {
	N             int64
	Port, From, A string
	When          time.Time
}

// Sources of everything in the period, each one in time order.
type Sources struct {
	Actions   []Action
	Configs   []Config
	Backups   []Backup
	SeenAll   []Seen
	Revisions []Revision
	Effects   []Effect
	Others    []Change  // already built by whoever knows them
	Pi        []string  // where Tonatiuh writes from; empty: not known
	ReadSince time.Time // before this, the syslog hasn't been read yet
}

// Origin it came from.
type Origin struct {
	Type, Ref string
	When      time.Time
}

// Candidate when it may have been one of several.
type Candidate struct {
	Who, Since *string
	When       time.Time
}

// Unknown and why.
type Unknown struct {
	Field, Reason string
	T             texts.Text
}

// Linked by time and port.
type Linked struct {
	When             time.Time
	Type, Port, Text string
	T                texts.Text
}

// Change on the timeline.
type Change struct {
	ID, Device, Lane, Type, What, Port string
	DeviceID                           string // in the inventory; empty if it doesn't apply
	T                                  texts.Text
	When                               time.Time
	Until                              *time.Time
	Who, Since                         *string
	Origins                            []Origin
	Candidates                         []Candidate
	Same                               bool
	NoCheck                            bool // only the syslog says it
	Blocks                             []Block
	Cuts                               bool
	A, B                               string
	Unknown                            []Unknown
	Linked                             []Linked
	actions                            []Action
	session, end                       time.Time // the last entry, or when it ended
}

// Order on the timeline: one only known to be «between» goes where it was seen.
func (c Change) Order() time.Time {
	if c.Until != nil {
		return *c.Until
	}
	return c.When
}

func en(t, since, until time.Time) bool { return !t.Before(since) && !t.After(until) }

func pointer(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func noSyslog() texts.Text { return texts.T("timeline.reason.no_syslog") }
func notSays() texts.Text  { return texts.T("timeline.reason.not_stated") }
func several() texts.Text  { return texts.T("timeline.reason.several") }
func noBackup() texts.Text { return texts.T("timeline.reason.no_backup") }

var said = map[string]string{"timeline.reason.no_syslog": "There is no message from the switch about that change", "timeline.reason.not_stated": "The switch message does not say", "timeline.reason.several": "There were several in that period", "timeline.reason.no_backup": "There was no backup in between", "timeline.reason.not_tested": "That line does not prove who it was", "timeline.reason.not_read": "Older switch messages are still to be read: request it again"}

func (c *Change) unknown(field string, t texts.Text) {
	c.Unknown = append(c.Unknown, Unknown{field, said[t.Key], t})
}

// Join everything, newest to oldest.
func Join(f Sources) []Change {
	done := fromActions(f.Actions)
	var sessions []Change
	for _, x := range f.Configs {
		if x.SNMP && x.Since != nil && slices.Contains(f.Pi, *x.Since) && fromA(done, x) {
			continue
		}
		if n := len(sessions); n > 0 {
			u := &sessions[n-1]
			if u.Device == x.Device && equal(u.Candidates[0].Who, x.Who) && equal(u.Candidates[0].Since, x.Since) && x.When.Sub(u.session) < same {
				u.session = x.When
				u.Origins = append(u.Origins, Origin{"syslog", "SYS-5-CONFIG_I", x.When})
				continue
			}
		}
		s := Change{ID: fmt.Sprintf("s-%s-%d", x.Device, x.When.UnixNano()), Device: x.Device, Lane: "configuration", Type: "session", When: x.When, session: x.When, Candidates: []Candidate{{x.Who, x.Since, x.When}}, Origins: []Origin{{"syslog", "SYS-5-CONFIG_I", x.When}}}
		sessions = append(sessions, s)
	}
	var loose []Change
	for _, r := range f.Backups {
		loose = append(loose, spread(r, done, sessions, f.ReadSince)...)
	}
	for i := range sessions {
		closeSession(&sessions[i], f)
	}
	for i := range done {
		noLines(&done[i])
	}
	l := slices.Concat(done, sessions, loose)
	link(l, f)
	for _, r := range f.Revisions {
		l = append(l, Change{ID: "i-" + r.ID, Device: "switch", Lane: "others", Type: "inventory", When: r.When, What: r.Summary, T: texts.T("timeline.linked.inventory", "summary", r.Summary), Who: pointer(r.Who), Origins: []Origin{{"revision", r.ID, r.When}}})
	}
	for _, e := range f.Effects {
		t, x := e.text()
		l = append(l, Change{ID: "e-" + strconv.FormatInt(e.N, 10), Device: "switch", Lane: "others", Type: "effect", When: e.When, What: t, T: x, Port: e.Port, Origins: []Origin{{"event", strconv.FormatInt(e.N, 10), e.When}}})
	}
	l = append(l, f.Others...)
	for i := range l { // no authentication: until something read confirms it (the configuration seen, or a backup's lines)
		c := &l[i]
		c.NoCheck = len(c.Origins) > 0 && !c.Same && len(c.Blocks) == 0 && !slices.ContainsFunc(c.Origins, func(o Origin) bool { return o.Type != "syslog" })
	}
	slices.SortStableFunc(l, func(a, b Change) int { return cmp.Or(b.Order().Compare(a.Order()), cmp.Compare(b.ID, a.ID)) })
	return l
}

func equal(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// fromActions: each action is a change; those of one run of a plan, a single one. The cable test changes nothing.
func fromActions(as []Action) (l []Change) {
	plans := map[string]int{}
	for _, a := range as {
		if a.Action == "cable_test" {
			continue
		}
		f := Row{T: "change", A: pointer(a.Before), B: pointer(a.After)}
		rows := []Row{f}
		switch {
		case f.A == nil:
			f.T = "add"
		case f.B == nil:
			f.T = "remove"
		}
		rows[0] = f
		if a.Failed { // what it says it read may not be what was left
			rows = nil
		}
		if i, there := plans[a.Plan]; a.Plan != "" && there {
			l[i].end, l[i].actions = a.End, append(l[i].actions, a)
			l[i].Blocks[0].Rows = append(l[i].Blocks[0].Rows, rows...)
			l[i].Origins = append(l[i].Origins, Origin{"action", a.ID, a.End})
			continue
		}
		c := Change{ID: "a-" + a.ID, Device: "switch", Lane: "configuration", Type: "action", When: a.End, session: a.Start, end: a.End, Who: pointer(a.Who), Since: pointer(a.Since), Port: a.Port, Origins: []Origin{{"action", a.ID, a.End}}}
		switch {
		case a.Action == "save":
			c.Type, c.What, c.T = "saved", "The configuration was saved", texts.T("timeline.saved")
		case a.Plan != "":
			name, t := "For a PC", texts.T("template.pc.name")
			if a.Template == "ap" {
				name, t = "For an AP", texts.T("template.ap.name")
			}
			plans[a.Plan] = len(l)
			c.ID, c.Type, c.What, c.T = "p-"+a.Plan, "plan", name+" on "+a.Port, texts.T("timeline.plan", "template", t, "port", a.Port)
			c.Origins = append([]Origin{{"plan", a.Plan, a.End}}, c.Origins...)
			c.Blocks = []Block{{iface(a.Port), rows}}
		default:
			c.What, c.T = orders.Name(a.Action)+" on "+a.Port, texts.T("timeline.action", "action", a.Action, "port", a.Port)
			c.Blocks = []Block{{iface(a.Port), rows}}
			if a.Failed {
				c.What, c.T = c.What+", which did not end well", texts.T("timeline.action_failed", "action", a.Action, "port", a.Port)
				c.Blocks = nil
			}
		}
		c.actions = append(c.actions, a)
		l = append(l, c)
	}
	return l
}

func iface(port string) string {
	return "interface " + strings.Replace(port, "Gi", "GigabitEthernet", 1)
}

var interfaceShape = regexp.MustCompile(`^interface GigabitEthernet(\d+/\d+)$`)

func portOf(blk string) string {
	if m := interfaceShape.FindStringSubmatch(blk); m != nil {
		return "Gi" + m[1]
	}
	return ""
}

// fromA: a notice over SNMP at the time of an action is that action.
func fromA(l []Change, x Config) bool {
	for i := range l {
		if x.Device == l[i].Device && en(x.When, l[i].session.Add(-beforeOf), l[i].end.Add(afterOf)) {
			l[i].Origins = append(l[i].Origins, Origin{"syslog", "SYS-5-CONFIG_I", x.When})
			return true
		}
	}
	return false
}

// explains: is that line what the action left?
func (a Action) explains(f Row) bool {
	view := func(s *string) string {
		if s == nil {
			return ""
		}
		return strings.TrimSpace(*s)
	}
	x, y := view(f.A), view(f.B)
	something := func(p string) bool { return strings.HasPrefix(x, p) || strings.HasPrefix(y, p) }
	switch a.Action {
	case "description":
		return a.After == "" && y == "" && something("description ") || y == "description "+a.After
	case "vlan":
		return y == "switchport access vlan "+a.After || y == "" && a.After == "1" && something("switchport access vlan ")
	case "off":
		return y == "shutdown"
	case "on", "bounce":
		return x == "shutdown" && y == "" || y == "no shutdown"
	case "poe_off":
		return y == "power inline never"
	case "poe_on":
		return x == "power inline never" && y != x
	}
	return false
}

// spread what changed between two backups. An author only if what Tonatiuh did proves it and nobody else could have; what the syslog says are candidates.
func spread(r Backup, done, sessions []Change, readSince time.Time) (l []Change) {
	if r.Before == "" {
		return nil
	}
	var theirs []int
	for i, s := range sessions {
		if s.Device == r.Device && s.session.After(r.Same) && !s.When.After(r.Taken.Add(inside)) {
			theirs = append(theirs, i)
		}
	}
	complete := !r.Same.Before(readSince)
	for n, b := range r.Blocks {
		p := portOf(b.Name)
		var own []int // what Tonatiuh did or tried on that port
		for i, h := range done {
			if p != "" && r.Device == "switch" && h.Port == p && h.end.After(r.Same) && !h.session.After(r.Taken) {
				own = append(own, i)
			}
		}
		explains := explain(done, own, b)
		only := complete && explains && len(theirs) == 0
		if only && len(own) == 1 {
			h := &done[own[0]]
			h.A, h.B, h.Blocks = r.Before, r.ID, []Block{b}
			h.Origins = append(h.Origins, Origin{"backup", r.ID, r.Taken})
			continue
		}
		until := r.Taken
		c := Change{ID: fmt.Sprintf("r-%s-%s-%d-%s", r.Device, r.ID, n, clean(b.Name)), Device: r.Device, Lane: "configuration", Type: "lines", When: r.Same, Until: &until, Port: p, Blocks: []Block{b}, A: r.Before, B: r.ID, Origins: []Origin{{"backup", r.ID, r.Taken}}}
		what := nameOf(b)
		if only && sameWho(done, own) {
			c.Who = done[own[0]].Who
			c.What, c.T = fmt.Sprintf("%s changed, by %s", what, *c.Who), texts.T("timeline.change", "what", what, "who", *c.Who)
			for _, i := range own {
				c.Origins = append(c.Origins, done[i].Origins[0])
			}
			l = append(l, c)
			continue
		}
		for _, i := range theirs {
			c.Candidates = append(c.Candidates, sessions[i].Candidates...)
			c.Origins = append(c.Origins, sessions[i].Origins[0])
		}
		for _, i := range own {
			if h := done[i]; explains || doubtful(h, b) {
				c.Candidates = append(c.Candidates, Candidate{h.Who, h.Since, h.When})
				c.Origins = append(c.Origins, h.Origins[0])
			}
		}
		k := len(c.Candidates)
		c.What, c.T = fmt.Sprintf("%s changed; it may have been one of %d", what, k), texts.T("timeline.one_of", "what", what, "n", k)
		switch {
		case !complete, k == 0:
			c.What, c.T = what+" changed; it is not known who did it", texts.T("timeline.unknown", "what", what)
			if c.unknown("who", noSyslog()); !complete {
				c.Unknown = nil
				c.unknown("who", texts.T("timeline.reason.not_read"))
			}
		case k == 1:
			c.What = what + " changed; there is one candidate, unproven"
			c.unknown("who", texts.T("timeline.reason.not_tested"))
		default:
			c.unknown("who", several())
		}
		l = append(l, c)
	}
	return l
}

// class of what an action changes: of each class only the last one counts.
func (a Action) class() string {
	switch a.Action {
	case "off", "on", "bounce":
		return "port"
	case "poe_off", "poe_on", "poe_restart":
		return "poe"
	}
	return a.Action
}

// explain: is every line exactly what the last action of its class left, with none of them failed?
func explain(done []Change, which []int, b Block) bool {
	last := map[string]Action{}
	for _, i := range which {
		for _, a := range done[i].actions {
			if a.Failed {
				return false
			}
			if u, there := last[a.class()]; !there || !a.End.Before(u.End) {
				last[a.class()] = a
			}
		}
	}
	for _, f := range b.Rows {
		good := false
		for _, a := range last {
			good = good || a.explains(f)
		}
		if !good {
			return false
		}
	}
	return len(last) > 0
}

// doubtful: with sessions or failures in between, it may have been this one too. One no longer in effect that ended well, no.
func doubtful(h Change, b Block) bool {
	for _, a := range h.actions {
		if a.Failed {
			return true
		}
		if slices.ContainsFunc(b.Rows, a.explains) {
			return true
		}
	}
	return false
}

func sameWho(done []Change, which []int) bool {
	for _, i := range which {
		if done[i].Who == nil || !equal(done[i].Who, done[which[0]].Who) {
			return false
		}
	}
	return len(which) > 0
}

func nameOf(b Block) string {
	if p := portOf(b.Name); p != "" {
		return p
	}
	if b.Name != "" {
		return b.Name
	}
	for _, f := range b.Rows { // a general line: the line itself
		if x := cmp.Or(f.B, f.A); x != nil {
			return strings.TrimSpace(*x)
		}
	}
	return ""
}

var notServes = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func clean(s string) string {
	s = notServes.ReplaceAllString(s, "-")
	return s[:min(len(s), 60)]
}

// closeSession: someone left «conf t». Of what changed, the only claim is that it stayed the same, and only with the configuration seen before entering and after leaving.
func closeSession(s *Change, f Sources) {
	s.unknown("who", notSays())
	if s.Candidates[0].Who != nil {
		s.Unknown = nil
		s.unknown("who", texts.T("timeline.reason.not_tested"))
	}
	before, after, equal := false, time.Time{}, false
	for _, v := range f.SeenAll {
		if v.Device != s.Device {
			continue
		}
		before = before || !v.When.After(s.When.Add(-inside))
		if !v.When.Before(s.session) && (after.IsZero() || v.When.Before(after)) {
			after, equal = v.When, true
		}
	}
	for _, r := range f.Backups {
		if r.Device != s.Device {
			continue
		}
		before = before || !r.Taken.After(s.When.Add(-inside))
		if !r.Taken.Before(s.session) && (after.IsZero() || !after.Before(r.Taken)) {
			after, equal = r.Taken, false
		}
		if r.Before != "" && en(r.Taken, s.When.Add(-inside), s.session) { // something else was seen while they may have been inside
			before = false
		}
	}
	if s.Same = before && equal; s.Same {
		s.What, s.T = "It was touched and stayed the same, or was reverted", texts.T("timeline.same")
		return
	}
	if after.IsZero() {
		s.unknown("blocks", noBackup())
	} else {
		s.unknown("blocks", texts.T("timeline.reason.not_tested"))
	}
	s.What, s.T = "Someone touched the configuration", texts.T("timeline.session_by_someone")
}

// noLines: what an action left is known; the lines, only with a backup afterwards.
func noLines(c *Change) {
	if c.B == "" && c.Type != "saved" { // also when what came after doesn't prove it
		c.unknown("blocks", noBackup())
	}
}

func (e Effect) text() (string, texts.Text) {
	return fmt.Sprintf("%s: %s → %s", e.Port, e.From, e.A), texts.T("timeline.linked.port", "port", e.Port, "from", e.From, "to", e.A)
}

// link by time and port. It never counts as a configuration change.
func link(l []Change, f Sources) {
	for i := range l {
		c := &l[i]
		if c.Until != nil || c.Port == "" || c.Type == "saved" {
			continue
		}
		since, until := c.When, c.When
		if !c.session.IsZero() && c.session.Before(since) {
			since = c.session
		}
		if c.end.After(until) {
			until = c.end
		}
		for _, e := range f.Effects {
			if e.Port == c.Port && en(e.When, since.Add(-beforeOf), until.Add(effectIn)) {
				t, x := e.text()
				c.Linked = append(c.Linked, Linked{e.When, "effect", e.Port, t, x})
			}
		}
	}
	for i := range l {
		n := 0
		for j, b := range l[i].Blocks {
			if n += len(b.Rows); n > maxRows {
				l[i].Cuts = true
				b.Rows = b.Rows[:max(0, len(b.Rows)-(n-maxRows))]
				l[i].Blocks = append(slices.Clone(l[i].Blocks[:j]), b)
				if len(b.Rows) == 0 {
					l[i].Blocks = l[i].Blocks[:j]
				}
				break
			}
		}
	}
}

// Split the differences by block: the unindented line that heads them.
func Split(rows []Row, json bool) (l []Block) {
	level := func(s *string) (string, bool) { // its heading, if it is one
		if s == nil || *s == "" {
			return "", false
		}
		if json {
			if m := jsonShape.FindStringSubmatch(*s); m != nil {
				return m[1], true
			}
			return "", false
		}
		return *s, (*s)[0] != ' ' && (*s)[0] != '!'
	}
	var a, b string
	for _, f := range rows {
		x, toEnc := level(f.A)
		y, encB := level(f.B)
		if toEnc {
			a = x
		}
		if encB {
			b = y
		}
		if f.T == "same" {
			continue
		}
		name := b
		if f.B == nil {
			name = a
		}
		if (toEnc || encB) && !json && !strings.HasPrefix(name, "interface ") && !strings.HasPrefix(name, "line ") && !strings.HasPrefix(name, "router ") {
			name = "" // general
		}
		if n := len(l); n > 0 && l[n-1].Name == name {
			l[n-1].Rows = append(l[n-1].Rows, f)
			continue
		}
		l = append(l, Block{name, []Row{f}})
	}
	return l
}

var jsonShape = regexp.MustCompile(`^ {1,2}"([^"]+)"`)
