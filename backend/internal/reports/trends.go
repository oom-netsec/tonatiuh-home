package reports

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/texts"
)

const (
	daysNow     = 7
	beforeDays  = series.RawDays - daysNow
	minBefore   = 14 // days back that are needed
	minWithData = 10 // and how many of them with data
	minNow      = 4
	enrollDays  = 21
	dayWithData = 3600 // s measured in the day
	minErrors   = 10.  // per day: fewer is noise
	minDiscards = 100.
	minDB       = 6.
	tMaxChanges = 10
)

// Measure of a span.
type Measure struct {
	Since   time.Time `json:"since"`
	Until   time.Time `json:"until"`
	Value   *float64  `json:"value"`
	Samples int       `json:"samples"`
	Days    int       `json:"days"`
}

// SeenChange is a change seen in the speed or the cable.
type SeenChange struct {
	When time.Time `json:"when"`
	From *string   `json:"from"`
	A    *string   `json:"to"`
}

// TSerial is where to see it.
type TSerial struct {
	Key   string `json:"key"`
	Hours int    `json:"hours"`
}

// Object of a trend.
type Object struct {
	Object string  `json:"object"`
	Port   *string `json:"port"`
	MAC    *string `json:"mac"`
	Device *string `json:"device"`
	Name   *string `json:"name"`
	What   string  `json:"what"`
}

// Trend of something, with its evidence. It never says something is going to fail.
type Trend struct {
	Object
	ID      string       `json:"id"`
	Rule    string       `json:"rule"`
	Unit    string       `json:"unit"`
	Verdict string       `json:"verdict"`
	Trust   string       `json:"trust"`
	Before  Measure      `json:"before"`
	Now     Measure      `json:"now"`
	Since   *time.Time   `json:"since"`
	Samples int          `json:"samples"`
	Changes []SeenChange `json:"changes"`
	Series  *TSerial     `json:"series"`
	Reason  string       `json:"reason"`
	CanBe   []string     `json:"possible"`
	Review  *string      `json:"review"`
	Texts   texts.Texts  `json:"texts,omitempty"`
}

// NoHistory is what there is no opinion on yet.
type NoHistory struct {
	Object
	Days    int         `json:"days"`
	Missing int         `json:"missing"`
	Reason  string      `json:"reason"`
	Texts   texts.Texts `json:"texts,omitempty"`
}

// Test is a cable test: its text, as the action left it.
type Test struct {
	Port, Text string
	When       time.Time
}

// DoneIn is an action done on a port.
type DoneIn struct {
	Port string
	TS   int64
}

// byDay: one value per 24 h day backward; nil: that day was not measured.
type byDay struct {
	v       [series.RawDays]*float64
	samples [series.RawDays]int
}

func (d byDay) segment(a, z int) (l []float64, samples int) {
	for i := a; i < z; i++ {
		if d.v[i] != nil {
			l = append(l, *d.v[i])
			samples += d.samples[i]
		}
	}
	return
}

// history: how many days back there are, how many with data, and how many are missing to give an opinion.
func (d byDay) history() (toward, withData, now, lacking int) {
	for i := range d.v {
		if d.v[i] == nil {
			continue
		}
		if i < daysNow {
			now++
		} else {
			withData++
			toward = i - daysNow + 1
		}
	}
	return toward, withData, now, max(0, minBefore-toward, minWithData-withData, minNow-now)
}

func (b Base) span(a, z int) (time.Time, time.Time) {
	h := b.Today.UTC()
	return h.AddDate(0, 0, -z), h.AddDate(0, 0, -a)
}

func (b Base) measurements(d byDay, f func([]float64) float64) (before, now Measure) {
	one := func(a, z int) (m Measure) {
		m.Since, m.Until = b.span(a, z)
		l, n := d.segment(a, z)
		m.Days, m.Samples = len(l), n
		if len(l) > 0 {
			v := round(f(l), 10)
			m.Value = &v
		}
		return m
	}
	return one(daysNow, series.RawDays), one(0, daysNow)
}

func average(l []float64) (s float64) {
	for _, x := range l {
		s += x
	}
	return s / float64(len(l))
}

func median(l []float64) float64 {
	l = slices.Sorted(slices.Values(l))
	if n := len(l); n%2 == 0 {
		return (l[n/2-1] + l[n/2]) / 2
	}
	return l[len(l)/2]
}

func number(v float64) string { return strconv.FormatFloat(round(v, 10), 'f', -1, 64) }

func (t *Trend) say(field string, said string, x texts.Text) string {
	t.Texts = t.Texts.Con(field, x)
	return said
}

func (t *Trend) can(said string, x texts.Text) {
	t.Texts = t.Texts.Con("possible."+strconv.Itoa(len(t.CanBe)), x)
	t.CanBe = append(t.CanBe, said)
}

// change: «went from» or «much the same».
func (t *Trend) change(verdict string) {
	t.Verdict = verdict
	a, z := number(*t.Before.Value), number(*t.Now.Value)
	if verdict == "stable" {
		t.Reason = t.say("reason", fmt.Sprintf("Much the same: %s and %s %s", a, z, t.Unit), texts.T("trend.stable", "before", a, "now", z, "unit", t.Unit))
		return
	}
	t.Reason = t.say("reason", fmt.Sprintf("It went from %s to %s %s", a, z, t.Unit), texts.T("trend.change", "before", a, "now", z, "unit", t.Unit))
}

func (t *Trend) reviewCable() {
	if t.Verdict == "degrades" {
		s := t.say("review", "Check the cable and connector, and try another port", texts.T("trend.review.cable"))
		t.Review = &s
	}
}

func newOne(o Object, key string) Trend {
	return Trend{Object: o, ID: o.What + " " + key, Trust: "medium", Changes: []SeenChange{}, CanBe: []string{}}
}

func noDays(o Object, n, lacking int) NoHistory {
	s := fmt.Sprintf("There are %d days with data; %d more needed", n, lacking)
	if n == 1 {
		s = fmt.Sprintf("There is 1 day with data; %d more needed", lacking)
	}
	return NoHistory{Object: o, Days: n, Missing: lacking, Reason: s, Texts: texts.Texts{"reason": texts.T("trend.no_history", "n", n, "missing", lacking)}}
}

// Trends of ports and fixed clients: the last 7 days against the ones before.
func (b Base) Trends(ctx context.Context, ports []reading.Port, inPort map[string]string, tests []Test, done []DoneIn) (r []Trend, sin []NoHistory, err error) {
	r, sin = []Trend{}, []NoHistory{}
	days, err := b.S.PortsDays(ctx, series.RawDays, b.now())
	if err != nil {
		return nil, nil, err
	}
	por := map[string][]series.PortDay{}
	for _, d := range days {
		por[d.Port] = append(por[d.Port], d)
	}
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: b.now() - series.RawDays*series.Day, Types: []string{"speed", "new_mac", "mac_moved"}, Ascending: true})
	if err != nil {
		return nil, nil, err
	}
	names := map[string]string{}
	for _, p := range ports {
		names[p.Port] = p.Description
	}
	object := func(p, what string) Object {
		return Object{Object: "port", Port: &p, Device: pointer(inPort[p]), Name: pointer(names[p]), What: what}
	}
	for _, p := range ports {
		if len(por[p.Port]) == 0 { // a port with nobody on it has nothing to give an opinion on
			continue
		}
		can := b.also(p.Port, ev, done)
		for _, c := range []struct {
			what, unit string
			minimum    float64
			v          func(series.PortDay) int64
		}{{what: "errors", unit: "errors/day", minimum: minErrors, v: func(d series.PortDay) int64 { return d.Errors }}, {what: "discards", unit: "packets/day", minimum: minDiscards, v: func(d series.PortDay) int64 { return d.Discards }}} {
			var d byDay
			for _, x := range por[p.Port] {
				if x.Seconds < dayWithData {
					continue
				}
				v := float64(c.v(x)) * series.Day / float64(x.Seconds)
				d.v[x.Ago], d.samples[x.Ago] = &v, x.Samples
			}
			o := object(p.Port, c.what)
			toward, n, now, lacking := d.history()
			if lacking > 0 {
				sin = append(sin, noDays(o, n+now, lacking))
				continue
			}
			t := newOne(o, p.Port)
			t.Unit = c.unit
			t.Before, t.Now = b.measurements(d, average)
			t.Rule = t.say("rule", fmt.Sprintf("The last 7 days against the %d before, per day", toward), texts.T("trend.rule.rate", "n", toward))
			a, z := *t.Before.Value, *t.Now.Value
			switch {
			case z >= max(2*a, a+c.minimum):
				t.change("degrades")
				t.Since = b.since(d, func(v float64) bool { return v >= max(2*a, a+c.minimum) })
			case a >= max(2*z, z+c.minimum):
				t.change("improvement")
			default:
				t.change("stable")
			}
			if c.what == "discards" {
				t.Series = &TSerial{"sw." + p.Port + ".discards", series.RawDays * 24}
			}
			t.closes(d, toward)
			if t.Verdict != "stable" {
				can(&t, true)
			}
			t.reviewCable()
			r = append(r, t)
		}
		t, s := b.speed(object(p.Port, "speed"), p, por[p.Port], ev)
		if s != nil {
			sin = append(sin, *s)
		} else if t != nil {
			if t.Verdict != "stable" {
				can(t, false)
			}
			t.reviewCable()
			r = append(r, *t)
		}
	}
	tc, sc := b.cable(object, tests)
	r, sin = append(r, tc...), append(sin, sc...)
	ts, ss, err := b.signals(ctx)
	if err != nil {
		return nil, nil, err
	}
	r, sin = append(r, ts...), append(sin, ss...)
	order := map[string]int{"degrades": 0, "improvement": 1, "stable": 2}
	slices.SortStableFunc(r, func(a, b Trend) int { return cmp.Compare(order[a.Verdict], order[b.Verdict]) })
	return r, sin, nil
}

func (t *Trend) closes(d byDay, toward int) {
	t.Samples = t.Before.Samples + t.Now.Samples
	if toward >= enrollDays && t.Now.Days == daysNow {
		t.Trust = "high"
	}
}

// since returns from which of the recent days it shows.
func (b Base) since(d byDay, se func(float64) bool) *time.Time {
	for i := daysNow - 1; i >= 0; i-- {
		if d.v[i] != nil && se(*d.v[i]) {
			t, _ := b.span(i, i+1)
			return &t
		}
	}
	return nil
}

// also: what was seen on the port in these 7 days that could also explain it.
func (b Base) also(port string, ev []series.SavedEvent, done []DoneIn) func(t *Trend, speed bool) {
	cut := b.now() - daysNow*series.Day
	var device, spd bool
	for _, e := range ev {
		if e.TS < cut {
			continue
		}
		spd = spd || e.Type == "speed" && e.Object == port
		device = device || e.Type != "speed" && (text(e.From) == port || text(e.A) == port)
	}
	action := slices.ContainsFunc(done, func(h DoneIn) bool { return h.Port == port && h.TS >= cut })
	return func(t *Trend, speed bool) {
		if device {
			t.can("The connected device changed", texts.T("trend.maybe.device"))
		}
		if spd && speed {
			t.can("The link speed changed", texts.T("trend.maybe.speed"))
		}
		if action {
			t.can("An action was run on that port", texts.T("trend.maybe.action"))
		}
	}
}

// speed: the speed the link held longest, before and now.
// shortcut: a change that happened with the link down between two readings leaves no event, so it counts from the last one seen; store the speed per day if needed.
func (b Base) speed(o Object, p reading.Port, days []series.PortDay, ev []series.SavedEvent) (*Trend, *NoHistory) {
	if p.State != "up" || p.Mbps <= 0 {
		return nil, nil
	}
	var d byDay
	for _, x := range days {
		if v := 1.; x.Seconds >= dayWithData {
			d.v[x.Ago], d.samples[x.Ago] = &v, x.Samples
		}
	}
	toward, n, now, lacking := d.history()
	if lacking > 0 {
		s := noDays(o, n+now, lacking)
		return nil, &s
	}
	t := newOne(o, p.Port)
	seg := [2]map[int]int64{{}, {}} // now, before
	cut, end, current := b.now()-daysNow*series.Day, b.now(), p.Mbps
	sum := func(ini int64, v int) {
		if v > 0 { // no link, no speed
			seg[0][v] += max(0, end-max(ini, cut))
			seg[1][v] += max(0, min(end, cut)-ini)
		}
		end = ini
	}
	for _, e := range slices.Backward(ev) {
		if e.Type != "speed" || e.Object != p.Port {
			continue
		}
		sum(e.TS, current)
		current, _ = strconv.Atoi(text(e.From))
		if len(t.Changes) < tMaxChanges {
			t.Changes = append(t.Changes, SeenChange{time.Unix(e.TS, 0).UTC(), e.From, e.A})
		}
	}
	sum(b.now()-int64(daysNow+toward)*series.Day, current)
	if len(seg[1]) == 0 {
		seg[1] = seg[0]
	}
	more := func(m map[int]int64) *float64 {
		best, v := int64(-1), 0
		for k, s := range m {
			if s > best || s == best && k > v {
				best, v = s, k
			}
		}
		x := float64(v)
		return &x
	}
	t.Unit = "Mb/s"
	t.Before, t.Now = b.measurements(d, average)
	t.Before.Value, t.Now.Value = more(seg[1]), more(seg[0])
	t.Rule = t.say("rule", "The speed it held longest, before and now", texts.T("trend.rule.speed"))
	a, z := *t.Before.Value, *t.Now.Value
	switch {
	case a == z:
		t.change("stable")
	default:
		t.Verdict = "degrades"
		if z > a {
			t.Verdict = "improvement"
		}
		m := fmt.Sprintf("From %s to %s Mb/s; %d changes", number(a), number(z), len(t.Changes))
		if len(t.Changes) == 1 {
			m = fmt.Sprintf("From %s to %s Mb/s; 1 change", number(a), number(z))
		}
		t.Reason = t.say("reason", m, texts.T("trend.speed", "from", number(a), "to", number(z), "n", len(t.Changes)))
		t.Since = &t.Changes[0].When
	}
	t.closes(d, toward)
	return &t, nil
}

var cablePair = regexp.MustCompile(`^(?:pair|par) (\S+) (.+?)(?: \(\d+ [^)]*\)| (?:at|a) \d+ .*)?$`) // «par … a N m»: tests stored by 0.3

// pairs of a test: pair → state. The text format is the executor's ("par <pins> <state>…").
func pairs(text string) map[string]string {
	r := map[string]string{}
	for _, x := range strings.Split(text, " · ") {
		if m := cablePair.FindStringSubmatch(x); m != nil {
			r[m[1]] = m[2]
		}
	}
	return r
}

// cable: the last two tests of each port, pair by pair.
func (b Base) cable(object func(p, what string) Object, tests []Test) (r []Trend, sin []NoHistory) {
	por, order := map[string][]Test{}, []string{}
	for _, p := range tests {
		if len(pairs(p.Text)) == 0 {
			continue
		}
		if por[p.Port] == nil {
			order = append(order, p.Port)
		}
		por[p.Port] = append(por[p.Port], p)
	}
	slices.Sort(order)
	for _, p := range order {
		l, o := por[p], object(p, "cable")
		if len(l) < 2 {
			sin = append(sin, NoHistory{Object: o, Days: 1, Missing: 1, Reason: "There is 1 cable test; two are needed", Texts: texts.Texts{"reason": texts.T("trend.no_tests", "n", 1)}})
			continue
		}
		t := newOne(o, p)
		worst, best := false, false
		for i := len(l) - 1; i > 0 && len(t.Changes) < tMaxChanges; i-- {
			if l[i].Text != l[i-1].Text {
				t.Changes = append(t.Changes, SeenChange{l[i].When, &l[i-1].Text, &l[i].Text})
			}
		}
		x, y := l[len(l)-2], l[len(l)-1]
		a, z := pairs(x.Text), pairs(y.Text)
		good := func(m map[string]string) *float64 {
			n := 0.
			for _, e := range m {
				if e == "ok" {
					n++
				}
			}
			return &n
		}
		for k, e := range z {
			worst = worst || a[k] == "ok" && e != "ok" && bad(e)
			best = best || bad(a[k]) && e == "ok"
		}
		t.Unit = "pairs"
		t.Before = Measure{x.When, x.When, good(a), 1, 1}
		t.Now = Measure{y.When, y.When, good(z), 1, 1}
		t.Samples = 2
		t.Rule = t.say("rule", "The last two cable tests, pair by pair", texts.T("trend.rule.cable"))
		switch {
		case worst:
			t.Verdict, t.Since = "degrades", &y.When
			t.Reason = t.say("reason", "A cable test came out worse than the previous one", texts.T("trend.cable"))
		case best:
			t.change("improvement")
		default:
			t.change("stable")
		}
		t.reviewCable()
		r = append(r, t)
	}
	return r, sin
}

// bad: the test saw a fault; unmeasurable or unterminated say nothing about the cable.
func bad(state string) bool {
	return slices.Contains([]string{"open", "shorted", "impedance_mismatch", "broken", "abierto", "en corto", "impedancia mala", "roto"}, state) // and 0.3's
}

// signals of the fixed Wi-Fi clients.
func (b Base) signals(ctx context.Context) (r []Trend, sin []NoHistory, err error) {
	fixed := b.Inv.Fixed()
	macs := []string{}
	for m := range fixed {
		macs = append(macs, m)
	}
	slices.Sort(macs)
	for _, mac := range macs {
		tr, err := b.S.FromClient(ctx, mac, b.now()-series.RawDays*series.Day, b.now())
		if err != nil {
			return nil, nil, err
		}
		type weight struct {
			v   float64
			seg int64
		}
		var l [series.RawDays][]weight
		where := [2]map[string]int64{{}, {}} // now, before: AP
		channel := [2]map[string]int64{{}, {}}
		var d byDay
		for _, t := range tr {
			if !t.WithSignal() {
				continue
			}
			for i := range l {
				end := b.now() - int64(i)*series.Day
				if s := t.Seconds(end-series.Day, end); s > 0 {
					l[i] = append(l[i], weight{float64(t.RSSI), s})
					d.samples[i] += int(max(1, s/series.EveryReading))
					k := 0
					if i >= daysNow {
						k = 1
					}
					where[k][t.AP] += s
					channel[k][t.Band+" "+strconv.Itoa(t.Channel)] += s
				}
			}
		}
		some := false
		for i := range l {
			total := int64(0)
			for _, x := range l[i] {
				total += x.seg
			}
			if total < dayWithData {
				continue
			}
			slices.SortFunc(l[i], func(a, b weight) int { return cmp.Compare(a.v, b.v) })
			half := int64(0)
			for _, x := range l[i] {
				if half += x.seg; 2*half >= total {
					d.v[i], some = &x.v, true
					break
				}
			}
		}
		if !some { // it is on cable, or not around
			continue
		}
		e := fixed[mac]
		o := Object{Object: "client", MAC: &mac, Device: &e.ID, Name: &e.Name, What: "signal"}
		toward, n, now, lacking := d.history()
		if lacking > 0 {
			sin = append(sin, noDays(o, n+now, lacking))
			continue
		}
		t := newOne(o, mac)
		t.Unit = "dBm"
		t.Before, t.Now = b.measurements(d, median)
		t.Rule = t.say("rule", "The median signal of the last 7 days against the one before", texts.T("trend.rule.signal"))
		a, z := *t.Before.Value, *t.Now.Value
		switch {
		case z <= a-minDB:
			t.change("degrades")
			t.Since = b.since(d, func(v float64) bool { return v <= a-minDB })
			s := t.say("review", "See whether the device or the AP moved, or the channel changed", texts.T("trend.review.signal"))
			t.Review = &s
		case z >= a+minDB:
			t.change("improvement")
		default:
			t.change("stable")
		}
		if t.Verdict != "stable" {
			if x, y := tooMany(where[1]), tooMany(where[0]); x != y {
				t.can(fmt.Sprintf("It changed AP: from %s to %s", x, y), texts.T("trend.maybe.ap", "from", x, "to", y))
			}
			if tooMany(channel[1]) != tooMany(channel[0]) {
				t.can("The channel or band changed", texts.T("trend.maybe.channel"))
			}
		}
		t.Series = &TSerial{"wifi." + mac + ".rssi", series.RawDays * 24}
		t.closes(d, toward)
		r = append(r, t)
	}
	return r, sin, nil
}

func tooMany(m map[string]int64) (k string) {
	n := int64(math.MinInt64)
	for x, s := range m {
		if s > n || s == n && x < k {
			k, n = x, s
		}
	}
	return k
}
