package reports

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"

	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/syslogd"
	"tonatiuh/backend/internal/texts"
)

const (
	minOutages     = 2    // in 7 days: a single one may be someone unplugging the cable
	discardsPerMin = 1000 // in 24 h
	maxChannelUse  = 50   // % average over 24 h
	badSignal      = -75  // dBm average over 24 h
	minConnected   = 30 * 60
	fixedJumps     = 3 // in 24 h: a device that does not move
	otherJumps     = 15
	reconnections  = 10
)

// DomainPattern is what is searched for in the syslog to explain a radio that is off.
const DomainPattern = "regulatory domain"

var domain = regexp.MustCompile(`AP: (\S+) : country code \((\w+)\) and regulatory domain \((\S+)\) mismatch`)

// Finding is a health finding.
type Finding struct {
	Level, Rule, Object string
	Device, Port        *string
	What, Review        string
	Texts               texts.Texts
}

var portShape = regexp.MustCompile(`^Gi\d+/\d+$`)

var order = map[string]int{"problem": 0, "review": 1, "info": 2}

// Reason is why a radio is off.
type Reason struct {
	Said string
	Text texts.Text
}

// OffReasons returns radios turned off for their regulatory domain, by radio MAC without separators.
func OffReasons(messages []syslogd.Message) map[string]Reason {
	r := map[string]Reason{}
	for _, m := range messages {
		if x := domain.FindStringSubmatch(m.Text); x != nil {
			r[strings.ReplaceAll(x[1], ".", "")] = Reason{fmt.Sprintf("the AP's country (%s) and regulatory domain (%s) don't match", x[2], x[3]), texts.T("radio.domain", "country", x[2], "domain", x[3])}
		}
	}
	return r
}

// Health applies simple rules to what is already stored. Problems first.
func (b Base) Health(ctx context.Context, ports []reading.Port, aps []reading.AP, clients []reading.Client, messages []syslogd.Message) ([]Finding, error) {
	r := []Finding{}
	records := func(level, rule, object string, device *string, what, review string, tq, tr texts.Text) {
		h := Finding{Level: level, Rule: rule, Object: object, Device: device, What: what, Review: review, Texts: texts.Texts{"what": tq, "review": tr}}
		if portShape.MatchString(object) {
			h.Port = &object
		}
		r = append(r, h)
	}
	for _, p := range ports {
		if p.State == "up" {
			if p.Mbps > 0 && p.Mbps < 1000 {
				records("review", "slow_port", p.Port, nil, fmt.Sprintf("Linked at %d Mb/s on a 1 Gb/s port", p.Mbps), "The cable (all 4 pairs), the connectors, or whether the device tops out at that speed", texts.T("finding.slow_port.what", "mbps", p.Mbps), texts.T("finding.slow_port.review"))
			}
			if p.Duplex == "half" {
				records("problem", "half_duplex", p.Port, nil, "Running in half duplex", "Set speed and duplex to auto on both ends", texts.T("finding.half_duplex.what"), texts.T("finding.half_duplex.review"))
			}
		}
		if p.PoE != nil && (p.PoE.State == "failure" || p.PoE.State == "other_fault") {
			records("problem", "poe_failure", p.Port, nil, "The switch reports a PoE fault", "The cable and the device it powers", texts.T("finding.poe_failure.what"), texts.T("finding.poe_failure.review"))
		}
	}
	day := b.now() - series.Day
	if t := b.S.MACsLimit(); t > day { // the new-device detector keeps working, but evicts old entries
		records("review", "mac_limit", "Switch", nil, fmt.Sprintf("Reached the limit of %d tracked MACs: new ones come in and the ones seen longest ago drop out", series.MaxMACs),
			"A MAC flood on an edge port, or a device that keeps changing its MAC", texts.T("finding.mac_limit.what", "n", series.MaxMACs), texts.T("finding.mac_limit.review"))
	}
	sums, err := b.S.PortsSum(ctx, day, b.now()+1)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(sums, func(x, y series.PortSum) int { return strings.Compare(x.Port, y.Port) })
	for _, x := range sums {
		if x.Errors > 0 {
			records("problem", "errors", x.Port, nil, fmt.Sprintf("%d input errors in 24 h", x.Errors), "Cable or connector; interference", texts.T("finding.errors.what", "n", x.Errors), texts.T("finding.errors.review"))
		}
		if x.Discards >= discardsPerMin {
			records("review", "discards", x.Port, nil, fmt.Sprintf("%d output drops in 24 h", x.Discards), "Bursts toward a device slower than the network", texts.T("finding.discards.what", "n", x.Discards), texts.T("finding.discards.review"))
		}
	}
	if err := b.outagesHealth(ctx, records); err != nil {
		return nil, err
	}
	if err := b.radiosHealth(ctx, aps, OffReasons(messages), records); err != nil {
		return nil, err
	}
	if err := b.clientsHealth(ctx, clients, records); err != nil {
		return nil, err
	}
	slices.SortStableFunc(r, func(x, y Finding) int { return order[x.Level] - order[y.Level] })
	return r, nil
}

type recorder func(level, rule, object string, device *string, what, review string, tq, tr texts.Text)

func (b Base) outagesHealth(ctx context.Context, records recorder) error {
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: b.now() - 7*series.Day, Types: []string{"port"}, Ascending: true})
	if err != nil {
		return err
	}
	n, ports := map[string]int{}, []string{}
	for _, e := range ev {
		if text(e.From) == "up" && text(e.A) == "down" {
			if n[e.Object]++; n[e.Object] == 1 {
				ports = append(ports, e.Object)
			}
		}
	}
	slices.Sort(ports)
	for _, p := range ports {
		if n[p] >= minOutages {
			records("problem", "outages", p, nil, fmt.Sprintf("Went down %d times in 7 days", n[p]), "A loose cable, or the device at the other end is restarting or losing power", texts.T("finding.outages.what", "n", n[p]), texts.T("finding.outages.review"))
		}
	}
	return nil
}

func text(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func (b Base) radiosHealth(ctx context.Context, aps []reading.AP, reasons map[string]Reason, records recorder) error {
	use, err := b.S.Averages(ctx, "ap.*.channel_utilization", b.now()-series.Day)
	if err != nil {
		return err
	}
	for _, a := range aps {
		reason, hasReason := reasons[strings.ReplaceAll(a.MACRadio, ":", "")]
		for _, rad := range a.Radios {
			object := "AP " + a.Name + " · " + rad.Band
			v, there := use["ap."+strings.ReplaceAll(a.Name, ".", "-")+"."+strings.TrimSuffix(rad.Band, " GHz")+".channel_utilization"]
			device := idOf(b.Inv.FromAP(a.Name))
			switch {
			case !rad.On && hasReason:
				records("review", "radio_off", object, device, "The radio is off, and the EWC reported: "+reason.Said, "The AP is from another regulatory domain: check whether its country code applies; if not, a different model is needed", texts.T("finding.radio_off.reason_what", "reason", reason.Text), texts.T("finding.radio_off.reason_review"))
			case !rad.On:
				records("review", "radio_off", object, device, "The radio is off", "Whether you turned it off on purpose; if not, the radio's status in the EWC", texts.T("finding.radio_off.what"), texts.T("finding.radio_off.review"))
			case there && v >= maxChannelUse:
				est, channel := "?", "?"
				if rad.Stations != nil {
					est = fmt.Sprint(*rad.Stations)
				}
				if rad.Channel != nil {
					channel = fmt.Sprint(*rad.Channel)
				}
				pct := int(math.RoundToEven(v))
				tq := texts.T("finding.channel_full.no_data_what", "pct", pct)
				if rad.Channel != nil && rad.Stations != nil {
					tq = texts.T("finding.channel_full.what", "channel", *rad.Channel, "pct", pct, "n", *rad.Stations)
				}
				records("review", "channel_full", object, device, fmt.Sprintf("Channel %s is %.0f %% busy (24 h average), with %s devices on it now", channel, v, est), "Neighbors or devices on that channel; try another one", tq, texts.T("finding.channel_full.review"))
			}
		}
	}
	return nil
}

func (b Base) clientsHealth(ctx context.Context, clients []reading.Client, records recorder) error {
	de := func(mac string) *string { return idOf(b.Inv.FromMAC(mac)) }
	other, err := b.S.InFastBand(ctx, b.now()-7*series.Day)
	if err != nil {
		return err
	}
	for _, c := range clients {
		if c.KnownBand() == "2.4 GHz" && other[c.MAC] {
			records("info", "stuck_24", c.MAC, de(c.MAC), fmt.Sprintf("On 2.4 GHz (SSID %s), though it used a faster band this week", c.SSID), "Which network it joins on its own", texts.T("finding.stuck_24.what", "ssid", c.SSID), texts.T("finding.stuck_24.review"))
		}
	}
	signals, err := b.S.Signals(ctx, b.now()-series.Day)
	if err != nil {
		return err
	}
	for _, x := range signals {
		if x.Seconds >= minConnected && x.Avg < badSignal {
			records("review", "bad_signal", x.MAC, de(x.MAC), fmt.Sprintf("Average signal of %.0f dBm over 24 h", math.RoundToEven(x.Avg)), "Where it sits, or the nearest AP's coverage", texts.T("finding.bad_signal.what", "dbm", int(math.RoundToEven(x.Avg))), texts.T("finding.bad_signal.review"))
		}
	}
	ev, err := b.S.Events(ctx, series.EventsFilter{Since: b.now() - series.Day, Types: []string{"roaming", "disconnected"}})
	if err != nil {
		return err
	}
	jumps, exits := map[string]int{}, map[string]int{}
	var macs []string
	for _, e := range ev {
		if jumps[e.Object]+exits[e.Object] == 0 {
			macs = append(macs, e.Object)
		}
		if e.Type == "roaming" {
			jumps[e.Object]++
		} else {
			exits[e.Object]++
		}
	}
	fixed := b.Inv.Fixed()
	slices.Sort(macs)
	for _, m := range macs {
		limit, suffix := otherJumps, ""
		if fixed[m] != nil {
			limit, suffix = fixedJumps, ", and it's a fixed device"
		}
		tq := texts.T("finding.hops.what", "n", jumps[m])
		if suffix != "" {
			tq = texts.T("finding.hops.fixed_what", "n", jumps[m])
		}
		if jumps[m] >= limit {
			records("review", "hops", m, de(m), fmt.Sprintf("Roamed between APs %d times in 24 h%s", jumps[m], suffix), "It's halfway between two APs", tq, texts.T("finding.hops.review"))
		}
		if exits[m] >= reconnections {
			records("review", "reconnections", m, de(m), fmt.Sprintf("Disconnected %d times in 24 h", exits[m]), "The device's power saving (normal for some) or a Wi-Fi problem", texts.T("finding.reconnections.what", "n", exits[m]), texts.T("finding.reconnections.review"))
		}
	}
	return nil
}
