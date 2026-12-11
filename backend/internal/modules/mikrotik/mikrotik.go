// Package mikrotik reads RouterOS 7 over its REST API (GET only): DHCP leases, Wi-Fi clients (wifi package, legacy wireless and
// CAPsMAN), interfaces with rates and the system. Read only: a group with read, api and rest-api (without api, REST answers 500), and it asks only Paths.
package mikrotik

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/pinned"
	"tonatiuh/backend/internal/reading"
)

// Paths is the closed list of what it asks (GET); the Wi-Fi ones may be missing (that package is not installed) and are skipped.
var Paths = []string{"/rest/system/identity", "/rest/system/resource", "/rest/ip/dhcp-server/lease", "/rest/interface",
	"/rest/interface/wifi/registration-table", "/rest/interface/wireless/registration-table", "/rest/caps-man/registration-table"}

var wifiPaths = Paths[4:]

type counters struct{ in, out, errors int64 }

// Reader of one router.
type Reader struct {
	c        *pinned.Client
	auth     map[string]string
	now      func() time.Time
	previous map[string]counters
	at       time.Time
}

// New: url is https://router (www-ssl) or http:// (www); fingerprint, for https.
func New(url, fingerprint, user, pass string, now func() time.Time) (*Reader, error) {
	c, err := pinned.New(url, fingerprint, 5*time.Second, 2<<20)
	if err != nil {
		return nil, err
	}
	return &Reader{c: c, now: now, auth: map[string]string{"Authorization": "Basic " + basic(user, pass)}}, nil
}

var errMissing = errors.New("not there")

func (r *Reader) get(ctx context.Context, p string, into any) error {
	if !slices.Contains(Paths, p) {
		panic("mikrotik: " + p + " is not in Paths")
	}
	b, err := r.c.Get(ctx, p, r.auth)
	if err != nil {
		switch {
		case strings.Contains(err.Error(), "answered 401"):
			return fmt.Errorf("RouterOS didn't accept the user or password: %w", reading.ErrRefused)
		case strings.Contains(err.Error(), "answered 400") || strings.Contains(err.Error(), "answered 404"):
			return fmt.Errorf("%s: %w", p, errMissing)
		case strings.Contains(err.Error(), "answered 500"): // what RouterOS 7.25.3 answers a user whose group lacks api (lab)
			return fmt.Errorf("%s answered 500: the user's group needs read, api and rest-api", p)
		}
		return err
	}
	if err := json.Unmarshal(b, into); err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

func text(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

func mac(s string) string { return reading.MAC(s) } // hex digits checked: one bad MAC never costs the batch (audit 0.4, C9)

var uptime = regexp.MustCompile(`(\d+)([wdhms])`)

// seconds of a RouterOS duration («1w2d3h4m5s»); nil if it is not one.
func seconds(s string) *int64 {
	m := uptime.FindAllStringSubmatch(s, -1)
	if len(m) == 0 {
		return nil
	}
	unit := map[string]int64{"w": 604800, "d": 86400, "h": 3600, "m": 60, "s": 1}
	var r int64
	for _, x := range m {
		n, _ := strconv.ParseInt(x[1], 10, 64)
		r += n * unit[x[2]]
	}
	return &r
}

// band of RouterOS's own («5ghz-ax», «2ghz-n», «6ghz-ax»).
func band(s string) *string {
	switch {
	case strings.HasPrefix(s, "2ghz"):
		return ptr("2.4 GHz")
	case strings.HasPrefix(s, "5ghz"):
		return ptr("5 GHz")
	case strings.HasPrefix(s, "6ghz"):
		return ptr("6 GHz")
	}
	return nil
}

// signal of «-58» or «-58@6Mbps».
func signal(s string) *int {
	s, _, _ = strings.Cut(s, "@")
	if n, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && n < 0 {
		return &n
	}
	return nil
}

func num(s string) int64 { n, _ := strconv.ParseInt(s, 10, 64); return n }

// Read once. What it needs failing fails the reading; a Wi-Fi package that is not there is not a failure.
func (r *Reader) Read(ctx context.Context) (reading.NetworkData, error) {
	d := reading.NewNetworkData()
	var id struct{ Name string }
	var res struct {
		Uptime  string `json:"uptime"`
		Version string `json:"version"`
		Board   string `json:"board-name"`
	}
	var leases []struct {
		Address string `json:"address"`
		MAC     string `json:"mac-address"`
		Host    string `json:"host-name"`
		Status  string `json:"status"`
	}
	var ifaces []map[string]string
	for _, c := range []struct {
		p string
		v any
	}{{Paths[0], &id}, {Paths[1], &res}, {Paths[2], &leases}, {Paths[3], &ifaces}} {
		if err := r.get(ctx, c.p, c.v); err != nil {
			return d, err
		}
	}
	t := r.now()
	v := text(res.Version)
	if v != nil {
		v = ptr("RouterOS " + *v)
	}
	d.System = reading.NetSystem{Name: text(id.Name), Model: text(res.Board), Version: v, UptimeS: seconds(res.Uptime)}

	clients := map[string]*reading.NetClient{}
	for _, l := range leases {
		if l.Status != "bound" { // waiting or offered: no client now
			continue
		}
		m := mac(l.MAC)
		if m == "" {
			d.DroppedNoMac++
			continue
		}
		clients[m] = &reading.NetClient{MAC: m, IP: text(l.Address), Name: text(l.Host), LeaseOnly: true}
	}
	for _, p := range wifiPaths {
		var reg []map[string]string
		if err := r.get(ctx, p, &reg); errors.Is(err, errMissing) {
			continue
		} else if err != nil {
			return d, err
		}
		for _, x := range reg {
			m := mac(x["mac-address"])
			if m == "" {
				d.DroppedNoMac++
				continue
			}
			c := clients[m]
			if c == nil {
				c = &reading.NetClient{MAC: m}
				clients[m] = c
			}
			c.LeaseOnly, c.Wired, c.AP, c.Band = false, ptr(false), text(x["interface"]), band(x["band"])
			for _, k := range []string{"signal", "rx-signal", "signal-strength"} { // wifi, CAPsMAN, legacy wireless
				if s := signal(x[k]); s != nil {
					c.RSSI = s
					break
				}
			}
		}
	}
	for _, m := range slices.Sorted(maps.Keys(clients)) {
		d.Clients = append(d.Clients, *clients[m])
	}

	now, secs := map[string]counters{}, t.Sub(r.at).Seconds()
	for _, i := range ifaces {
		if i["type"] == "loopback" || i["name"] == "" {
			continue
		}
		x := reading.NetInterface{Name: i["name"]} // what it does not say stays null, not «down» or 0 (audit 0.4, C20)
		switch {
		case i["disabled"] == "true":
			x.State = ptr("off")
		case i["running"] == "true":
			x.State = ptr("up")
		case i["running"] == "false":
			x.State = ptr("down")
		}
		_, rx := i["rx-byte"]
		_, tx := i["tx-byte"]
		if !rx || !tx {
			d.Interfaces = append(d.Interfaces, x)
			continue
		}
		c := counters{num(i["rx-byte"]), num(i["tx-byte"]), num(i["rx-error"]) + num(i["tx-error"])}
		now[x.Name] = c
		if a, there := r.previous[x.Name]; there && secs > 0 && x.State != nil && *x.State == "up" {
			if y := (counters{c.in - a.in, c.out - a.out, c.errors - a.errors}); y.in >= 0 && y.out >= 0 && y.errors >= 0 {
				x.InBps, x.OutBps, x.Errors = ptr(int64(float64(y.in)*8/secs+.5)), ptr(int64(float64(y.out)*8/secs+.5)), ptr(y.errors)
			}
		}
		d.Interfaces = append(d.Interfaces, x)
	}
	r.previous, r.at = now, t
	return d, nil
}

func basic(user, pass string) string {
	return base64.StdEncoding.EncodeToString([]byte(user + ":" + pass))
}
