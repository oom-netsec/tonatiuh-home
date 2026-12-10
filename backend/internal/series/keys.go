package series

import (
	"math"
	"regexp"
	"strings"

	"tonatiuh/backend/internal/reading"
)

// class describes a metric: unit, how much it can move before another row is worth it, and the longest it can take to arrive.
// Who uses it goes in the comment of each line (ADR 0007).
type class struct {
	pattern  *regexp.Regexp
	unit     string
	abs, rel float64 // absolute and relative tolerance: the larger one counts
	gapS     int64   // with no reading for this long, the segment is cut
}

const normalGap = 150

// The name of a port (as the switch gives it) and the key of a switch other than the main one.
const (
	portName = `[A-Za-z0-9][A-Za-z0-9./:-]{0,31}`
	keyName  = `[a-z][a-z0-9-]{0,23}`
)

// fromOtherSwitch: «sw-<key>.…» only with a key that can belong to another switch (neither switch nor ewc).
func fromOtherSwitch(k string) bool {
	c, _, _ := strings.Cut(strings.TrimPrefix(k, "sw-"), ".")
	return !strings.HasPrefix(k, "sw-") || reading.OtherSwitchKey(c)
}

var classes = []class{
	{regexp.MustCompile(`^ap\.[^.]+\.clients$`), "clients", 0, 0, normalGap},                          // statistics (daily maximum), charts
	{regexp.MustCompile(`^ap\.[^.]+\.[0-9.]+\.channel_utilization$`), "%", 2, 0, normalGap},           // health: channel_full
	{regexp.MustCompile(`^tplink\.measured$`), "0/1", 0, 0, TplinkGap},                                // when the TP-Link was measured (gaps of its clients in the profile)
	{regexp.MustCompile(`^net\.(internet|modem|provider_outage)$`), "0/1", 0, 0, normalGap},           // Provider, incidents
	{regexp.MustCompile(`^net\.latency$`), "ms", 1, .1, normalGap},                                    // Provider, home page
	{regexp.MustCompile(`^net\.loss$`), "%", 0, 0, normalGap},                                         // home page
	{regexp.MustCompile(`^net\.(download|upload)$`), "Mbit/s", 0, 0, 0},                               // Provider: each test is one point
	{regexp.MustCompile(`^net\.usage_(download|upload)$`), "bit/s", 1000, .1, normalGap},              // home page
	{regexp.MustCompile(`^sw\.temperature$`), "°C", 0, 0, normalGap},                                  // switch charts
	{regexp.MustCompile(`^sw\.cpu$`), "%", 2, 0, normalGap},                                           // switch charts
	{regexp.MustCompile(`^sw\.poe_w$`), "W", 1, 0, normalGap},                                         // switch charts
	{regexp.MustCompile(`^sw\.` + portName + `\.poe_used_w$`), "W", .3, 0, normalGap},                 // power and the UPS estimate
	{regexp.MustCompile(`^sw-` + keyName + `\.temperature$`), "°C", 0, 0, normalGap},                  // the other switches: same as the main one
	{regexp.MustCompile(`^sw-` + keyName + `\.cpu$`), "%", 2, 0, normalGap},                           //
	{regexp.MustCompile(`^sw-` + keyName + `\.poe_w$`), "W", 1, 0, normalGap},                         //
	{regexp.MustCompile(`^sw-` + keyName + `\.` + portName + `\.poe_used_w$`), "W", .3, 0, normalGap}, //
	{regexp.MustCompile(`^eq\.[0-9a-f-]+\.(latency|loss)$`), "ms or %", 1, .1, normalGap},             // devices with «quality»
	{regexp.MustCompile(`^net\.gateway\.(latency|loss)$`), "ms or %", 1, .1, normalGap},               // 0.2: the gateway, with no devices to watch
	{regexp.MustCompile(`^pc\.[a-z0-9-]+\.(cpu|ram)$`), "%", 2, 0, 600},                               // the computer's 24 h chart
	{regexp.MustCompile(`^host\.temperature$`), "°C", 1, 0, normalGap},                                // Operations → Host
	{regexp.MustCompile(`^host\.undervoltage$`), "0/1", 0, 0, normalGap},                              // Operations → Host
}

// They come from port_samples and samples, which are already saved: they take no extra space.
var (
	ratePort   = regexp.MustCompile(`^sw(?:-(` + keyName + `))?\.(` + portName + `)\.(in|out|discards)$`)
	wifiSignal = regexp.MustCompile(`^wifi\.((?:[0-9a-f]{2}:){5}[0-9a-f]{2})\.rssi$`)
)

func classOf(keyName string) (class, bool) {
	if !fromOtherSwitch(keyName) {
		return class{}, false
	}
	for _, c := range classes {
		if c.pattern.MatchString(keyName) {
			return c, true
		}
	}
	return class{}, false
}

// Unit of a key; false if the key doesn't exist.
func Unit(keyName string) (string, bool) {
	if m := ratePort.FindStringSubmatch(keyName); m != nil && fromOtherSwitch(keyName) {
		if m[3] == "discards" {
			return "packets/h", true
		}
		return "bit/s", true
	}
	if wifiSignal.MatchString(keyName) {
		return "dBm", true
	}
	c, there := classOf(keyName)
	if there && c.unit == "ms or %" {
		c.unit = "ms"
		if strings.HasSuffix(keyName, ".loss") {
			c.unit = "%"
		}
	}
	return c.unit, there
}

func (c class) equal(a, b float64) bool {
	return math.Abs(a-b) <= math.Max(c.abs, c.rel*math.Abs(a))
}
