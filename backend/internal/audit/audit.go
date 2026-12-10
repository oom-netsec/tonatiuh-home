// Package audit checks a saved switch configuration against a closed list of rules. It does not touch devices.
package audit

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Rule is a rule and what checks it.
type Rule struct {
	ID, Severity, Title, Why, TitleKey, WhyKey string
	review                                     func(*config) response
}

// Rules, in order (contract/texts, audit.*).
var Rules = []Rule{
	{"S1", "high", "SNMP v1 or v2c community", "A community travels in clear text and anyone who hears it can use it.", "audit.s1.title", "audit.s1.why", s1},
	{"S2", "high", "SNMPv3 without encryption", "Without “priv”, requests and replies can be read.", "audit.s2.title", "audit.s2.why", s2},
	{"S3", "high", "SNMP write access without an access list", "Anyone on the network can try that credential.", "audit.s3.title", "audit.s3.why", s3},
	{"S4", "high", "The write view reaches an untouchable port or the whole device", "Whoever has the credential could cut the path to the server or to the internet.", "audit.s4.title", "audit.s4.why", s4},
	{"S5", "high", "Telnet access", "The password travels in clear text.", "audit.s5.title", "audit.s5.why", s5},
	{"S6", "high", "Remote access without an access list", "Any device in the house can try to sign in.", "audit.s6.title", "audit.s6.why", s6},
	{"S7", "medium", "Unencrypted web page", "The administration session travels in clear text.", "audit.s7.title", "audit.s7.why", s7},
	{"S8", "high", "Clear or reversible password", "With the configuration in hand, the password can be read.", "audit.s8.title", "audit.s8.why", s8},
	{"S9", "medium", "Password with an old hash", "Type 5 can be guessed very quickly by anyone with the configuration.", "audit.s9.title", "audit.s9.why", s9},
	{"S10", "high", "Sign-in without a user", "It is not known who signed in: everyone shares one password.", "audit.s10.title", "audit.s10.why", s10},
	{"S11", "medium", "A session that never closes on its own", "With exec-timeout 0 0, an open console stays open.", "audit.s11.title", "audit.s11.why", s11},
	{"S12", "medium", "SSH version 1 allowed", "It is vulnerable; version 2 should be set.", "audit.s12.title", "audit.s12.why", s12},
	{"S13", "medium", "Trunk with every VLAN", "A trunk without a list also carries the ones that are not needed.", "audit.s13.title", "audit.s13.why", withPorts(s13)},
	{"S14", "medium", "Trunk with native VLAN 1", "VLAN 1 crosses the trunk untagged.", "audit.s14.title", "audit.s14.why", withPorts(s14)},
	{"S15", "medium", "Port that negotiates trunking", "A device could ask to be a trunk and see other VLANs.", "audit.s15.title", "audit.s15.why", withPorts(s15)},
	{"S16", "low", "End device without portfast", "It takes half a minute to get network access when plugged in.", "audit.s16.title", "audit.s16.why", withPorts(s16)},
	{"S17", "high", "Portfast toward another network device", "A loop there would take longer to be stopped.", "audit.s17.title", "audit.s17.why", withPorts(s17)},
	{"S18", "medium", "Portfast without loop protection", "If someone plugs a switch into that port, it is not blocked.", "audit.s18.title", "audit.s18.why", withPorts(s18)},
	{"S19", "medium", "Unused port turned on", "Anyone who plugs in there joins the home network.", "audit.s19.title", "audit.s19.why", withPorts(s19)},
	{"S20", "low", "Port in use without a description, or one that does not match", "When it fails it is hard to know what is at the other end.", "audit.s20.title", "audit.s20.why", withPorts(s20)},
	{"S21", "medium", "No timestamps on messages or no network clock", "Messages cannot be lined up with everything else.", "audit.s21.title", "audit.s21.why", s21},
	{"S22", "medium", "Messages that do not reach the server", "Without them there are no incidents or timeline.", "audit.s22.title", "audit.s22.why", s22},
	{"S23", "low", "No command log", "For a change made on the console, only that it happened is known.", "audit.s23.title", "audit.s23.why", s23},
	{"S24", "medium", "What is running is not what is saved", "If the power goes out, whatever was not saved is lost.", "audit.s24.title", "audit.s24.why", s24},
}

// Port is what is known of one besides its configuration.
type Port struct {
	Up          bool
	DownS       int64 // how long it has been without link; 0 if unknown
	Final       bool  // there is a single device, and it is not a network device
	FromNetwork bool  // there is another network device (not an AP)
	IsAP        bool
	Untouchable bool
}

// Data is a review's data. Nil Ports: what is connected is unknown.
type Data struct {
	Lines, Capped []string // the same ones, line by line; only the capped ones are shown
	Ports         map[string]Port
	Pi            []string // the addresses the server is reached by; empty if unknown
	// Protected: those of protected.json, with their switch ifIndex. What they block is what a write view must exclude.
	Protected map[string]Protected
}

// Protected is a port the house does not let be touched (or not entirely).
type Protected struct {
	IfIndex int      // the switch's; 0 if unknown (then nothing is required of it)
	N       int      // the port number (Gi0/N): its PoE index
	Blocks  []string // actions from actions.yaml
}

// Timeline is a configuration line, capped.
type Timeline struct {
	N    int
	Text string
}

// Finding is a finding of a rule that does not pass.
type Finding struct {
	ID, Object, Port, Block string
	Lines                   []Timeline
	Missing                 bool
	Command                 []string
	Template                string
	Fingerprint             string // of the real lines: if they change, it is another finding
	raw                     []string
}

// Result is a rule's result: without findings and without a reason, it passes.
type Result struct {
	Rule
	Findings []Finding
	Reason   string // key of why it is unknown
}

// Why it is unknown.
const (
	Factory       = "audit.reason.factory"
	TwoBackups    = "audit.reason.two_backups"
	UnknownSees   = "audit.reason.not_visible"
	NotRecognized = "audit.reason.not_recognized"
)

type line struct {
	n int // from 0
	t string
}

type blk struct {
	line
	inside []line
}

type config struct {
	d      Data
	blocks []blk
}

type response struct {
	h      []Finding
	reason string
}

func split(d Data) *config {
	c := &config{d: d}
	end := "" // of a banner: what it says inside is not configuration
	for i, l := range d.Lines {
		l = strings.TrimRight(l, " \t")
		if end != "" {
			if strings.Contains(l, end) {
				end = ""
			}
			continue
		}
		if m := warning.FindStringSubmatch(l); m != nil {
			end = m[1]
			if !strings.HasPrefix(end, "^") {
				_, n := utf8.DecodeRuneInString(end)
				end = end[:n]
			}
			if strings.Contains(l[strings.Index(l, m[1])+len(end):], end) { // opens and closes on the same line
				end = ""
			}
			continue
		}
		switch {
		case strings.TrimSpace(l) == "" || strings.HasPrefix(l, "!"):
		case l[0] == ' ' && len(c.blocks) > 0:
			b := &c.blocks[len(c.blocks)-1]
			b.inside = append(b.inside, line{i, strings.TrimSpace(l)})
		default:
			c.blocks = append(c.blocks, blk{line: line{i, strings.TrimSpace(l)}})
		}
	}
	return c
}

// Review checks every rule.
func Review(d Data) []Result {
	c := split(d)
	var r []Result
	for _, x := range Rules {
		a := x.review(c)
		if len(a.h) > maxFindings {
			a.h = a.h[:maxFindings]
		}
		for i := range a.h {
			h := &a.h[i]
			h.ID = idOf(x.ID, h.Object)
			if slices.ContainsFunc(a.h[:i], func(o Finding) bool { return o.ID == h.ID }) { // same object, another line
				h.ID = h.ID[:min(len(h.ID), 50)] + "_" + cuts(append([]string{h.Block}, h.raw...)...)
			}
			for n := 2; slices.ContainsFunc(a.h[:i], func(o Finding) bool { return o.ID == h.ID }); n++ { // even when repeated whole
				h.ID = h.ID[:min(len(h.ID), 58)] + "_" + strconv.Itoa(n)
			}
			h.Fingerprint = fingerprint(append(append([]string{h.ID, h.Block}, h.raw...), h.Command...)...)
			if len(h.Lines) > maxLines {
				h.Lines = h.Lines[:maxLines]
			}
		}
		if len(a.h) > 0 {
			a.reason = ""
		}
		r = append(r, Result{x, a.h, a.reason})
	}
	return r
}

func fingerprint(l ...string) string {
	s := sha256.Sum256([]byte(strings.Join(l, "\n")))
	return hex.EncodeToString(s[:])
}

func cuts(l ...string) string { return fingerprint(l...)[:8] }

// idOf returns a finding's id: the rule and its object. If the object does not fit as it is, with its fingerprint: two objects never share an id.
func idOf(rule, object string) string {
	if object == "" {
		return rule
	}
	t := strings.NewReplacer("/", "-", " ", "_").Replace(object)
	if simple.MatchString(object) && len(t) <= 48 {
		return rule + "." + t
	}
	t = shape.ReplaceAllString(t, "_")
	return rule + "." + t[:min(len(t), 48)] + "_" + cuts(object)
}

var simple = regexp.MustCompile(`^(?:(?:Fa|Gi|Te|Tw|Fi|Twe|Fo|Hu|Et)\d+(?:/\d+){1,2}|Po\d+|[A-Za-z0-9 -]+)$`)

const (
	maxFindings = 64 // per rule: an odd configuration fills neither memory nor the screen
	maxLines    = 32 // per finding
)

var warning = regexp.MustCompile(`^(?:banner \S+|menu \S+ title) (\^.|\S+)`)

var shape = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

var weight = map[string]float64{"high": 10, "medium": 4, "low": 1}

// Account counts what was reviewed. What is unknown and what is silenced do not count. Nil note: nothing to grade.
func Account(l []Result, silenced func(Finding) bool) (reviewed, pass int, note *int) {
	var good, all float64
	for _, r := range l {
		if r.Reason != "" {
			continue
		}
		reviewed++
		live := slices.ContainsFunc(r.Findings, func(h Finding) bool { return !silenced(h) })
		if len(r.Findings) == 0 {
			pass++
			good += weight[r.Severity]
		} else if !live {
			continue
		}
		all += weight[r.Severity]
	}
	if all > 0 {
		n := int(math.Round(100 * good / all))
		note = &n
	}
	return reviewed, pass, note
}

// ── what the rules use ─────────────────────────────────────────────────────

func (c *config) timeline(r line) Timeline {
	t := r.t
	if r.n < len(c.d.Capped) {
		t = c.d.Capped[r.n]
	}
	return Timeline{r.n + 1, t}
}

func (c *config) lines(l []line) (r []Timeline) {
	for _, x := range l {
		r = append(r, c.timeline(x))
	}
	return r
}

func raw(l []line) (r []string) {
	for _, x := range l {
		r = append(r, x.t)
	}
	return r
}

// globals returns the global lines that match the pattern.
func (c *config) globals(p *regexp.Regexp) (r []line) {
	for _, b := range c.blocks {
		if p.MatchString(b.t) {
			r = append(r, b.line)
		}
	}
	return r
}

func (c *config) there(prefix string) bool {
	return slices.ContainsFunc(c.blocks, func(b blk) bool { return b.t == prefix || strings.HasPrefix(b.t, prefix+" ") })
}

// what returns the blocks that start like this.
func (c *config) what(prefix string) (r []blk) {
	for _, b := range c.blocks {
		if strings.HasPrefix(b.t, prefix) {
			r = append(r, b)
		}
	}
	return r
}

func (b blk) con(p *regexp.Regexp) (r []line) {
	for _, x := range b.inside {
		if p.MatchString(x.t) {
			r = append(r, x)
		}
	}
	return r
}

func (b blk) says(t string) bool {
	return slices.ContainsFunc(b.inside, func(x line) bool { return x.t == t || strings.HasPrefix(x.t, t+" ") })
}

// en: in a block, the failing lines, or the block itself if something is missing.
func (c *config) en(b blk, object, port string, l []line, command ...string) Finding {
	h := Finding{Object: object, Port: port, Block: b.t, Lines: c.lines(l), Missing: len(l) == 0, Command: []string{}, raw: raw(l)}
	if len(command) > 0 {
		h.Command = append([]string{b.t}, command...)
	}
	return h
}

// general: without a block.
func (c *config) general(object string, l []line, command ...string) Finding {
	return Finding{Object: object, Lines: c.lines(l), Missing: len(l) == 0, Command: append([]string{}, command...), raw: raw(l)}
}

// free: text a person wrote; it configures nothing.
var free = regexp.MustCompile(`^(?:description|remark|\d+ remark|name|title|hostname|alias|banner|snmp-server (?:contact|location|chassis-id)) `)

// all returns every line that configures something, each with its block.
func (c *config) all() (r []assigned) {
	for _, b := range c.blocks {
		if !free.MatchString(b.t) {
			r = append(r, assigned{b, b.line, true})
		}
		for _, x := range b.inside {
			if !free.MatchString(x.t) {
				r = append(r, assigned{b, x, false})
			}
		}
	}
	return r
}

type assigned struct {
	b       blk
	r       line
	general bool
}

// physical: an IOS switch port, by its full or abbreviated name, with or without the stack member (Gi1/0/1). Audit 0.3 D1: only
// GigabitEthernetN/N used to be recognized, and the port rules said «passes» on any other switch.
var physical = regexp.MustCompile(`^interface (FastEthernet|GigabitEthernet|TenGigabitEthernet|TwoGigabitEthernet|FiveGigabitEthernet|TwentyFiveGigE|` +
	`FortyGigabitEthernet|HundredGigE|Ethernet|Fa|Gi|Te|Tw|Fi|Twe|Fo|Hu|Et)(\d+(?:/\d+){1,2})$`)

// short: the abbreviation IOS uses for each port type (the one the switch reading uses too).
var short = map[string]string{"FastEthernet": "Fa", "GigabitEthernet": "Gi", "TenGigabitEthernet": "Te", "TwoGigabitEthernet": "Tw",
	"FiveGigabitEthernet": "Fi", "TwentyFiveGigE": "Twe", "FortyGigabitEthernet": "Fo", "HundredGigE": "Hu", "Ethernet": "Et"}

var added = regexp.MustCompile(`^interface Port-channel(\d+)$`)

// virtual: interfaces that are not switch ports (management, routing, app hosting); the port rules don't look at them.
var virtual = regexp.MustCompile(`^interface (Vlan|Loopback|Tunnel|Null|BDI|Dialer|Virtual-|NVI|Bluetooth|AppGigabitEthernet|Async|Group-Async)`)

// unknown: interfaces that look like ports but whose name isn't recognized. With any of them, the port rules can't say «passes».
func (c *config) unknown() (r []string) {
	for _, b := range c.blocks {
		if strings.HasPrefix(b.t, "interface ") && !physical.MatchString(b.t) && !added.MatchString(b.t) && !virtual.MatchString(b.t) {
			r = append(r, b.t)
		}
	}
	return r
}

// withPorts: a port rule that, with unrecognized interfaces and nothing found, says «unknown» instead of «passes».
func withPorts(f func(*config) response) func(*config) response {
	return func(c *config) response {
		r := f(c)
		if len(r.h) == 0 && len(c.unknown()) > 0 {
			r.reason = NotRecognized
		}
		return r
	}
}

type iface struct {
	blk
	port string
}

func (c *config) interfaces() (r []iface) {
	for _, b := range c.blocks {
		if m := added.FindStringSubmatch(b.t); m != nil {
			r = append(r, iface{b, "Po" + m[1]})
		}
		if m := physical.FindStringSubmatch(b.t); m != nil {
			r = append(r, iface{b, cmp.Or(short[m[1]], m[1]) + m[2]})
		}
	}
	return r
}

func (i iface) trunk() bool { return i.says("switchport mode trunk") }
