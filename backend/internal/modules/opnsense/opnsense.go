// Package opnsense reads OPNsense over its REST API with a key: DHCP leases (Dnsmasq) and interfaces with their state, speed
// and rates, the WAN among them. Read only: it asks only Paths (GET), the two the guide's privileges allow («Status:
// Interfaces» and Dnsmasq, which also allows changing Dnsmasq: OPNsense has no lease-only privilege). The system is not
// covered by them: it stays unknown.
package opnsense

import (
	"context"
	"encoding/base64"
	"encoding/json"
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

// Paths is the closed list of what it asks (GET).
var Paths = []string{"/api/interfaces/overview/interfaces_info", "/api/dnsmasq/leases/search"}

type counters struct{ in, out, errors int64 }

// Reader of one firewall.
type Reader struct {
	c        *pinned.Client
	auth     map[string]string
	now      func() time.Time
	previous map[string]counters
	at       time.Time
}

// New: url is https://firewall; fingerprint, its certificate's; key and secret, the reader user's API key.
func New(url, fingerprint, key, secret string, now func() time.Time) (*Reader, error) {
	c, err := pinned.New(url, fingerprint, 5*time.Second, 4<<20)
	if err != nil {
		return nil, err
	}
	return &Reader{c: c, now: now, auth: map[string]string{"Authorization": "Basic " + base64.StdEncoding.EncodeToString([]byte(key+":"+secret))}}, nil
}

func (r *Reader) get(ctx context.Context, p string, into any) error {
	if !slices.Contains(Paths, p) {
		panic("opnsense: " + p + " is not in Paths")
	}
	b, err := r.c.Get(ctx, p, r.auth)
	switch {
	case err != nil && strings.Contains(err.Error(), "answered 401"):
		return fmt.Errorf("OPNsense didn't accept the API key or secret: %w", reading.ErrRefused)
	case err != nil && strings.Contains(err.Error(), "answered 403"):
		return fmt.Errorf("%s: the user lacks that privilege (see the guide)", p)
	case err != nil:
		return err
	}
	if err := json.Unmarshal(b, into); err != nil {
		return fmt.Errorf("%s: %w", p, err)
	}
	return nil
}

func ptr[T any](v T) *T { return &v }

// num of a JSON number or a string with one; 0 otherwise.
func num(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	}
	return 0
}

var media = regexp.MustCompile(`^(\d+)(G?)base`)

// mbps of a media line («1000baseT <full-duplex>», «10Gbase-T»); nil if it says none.
func mbps(s string) *int {
	m := media.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	n, _ := strconv.Atoi(m[1])
	if m[2] == "G" {
		n *= 1000
	}
	return &n
}

// Read once; either call failing fails the reading.
func (r *Reader) Read(ctx context.Context) (reading.NetworkData, error) {
	d := reading.NewNetworkData()
	var ifs struct {
		Rows []struct {
			Description string         `json:"description"`
			Identifier  string         `json:"identifier"`
			Device      string         `json:"device"`
			Status      string         `json:"status"`
			Enabled     *bool          `json:"enabled"`
			Media       string         `json:"media"`
			Statistics  map[string]any `json:"statistics"`
		} `json:"rows"`
	}
	var leases struct {
		Rows []struct {
			Address  string `json:"address"`
			HWAddr   string `json:"hwaddr"`
			Hostname string `json:"hostname"`
		} `json:"rows"`
	}
	if err := r.get(ctx, Paths[0], &ifs); err != nil {
		return d, err
	}
	if err := r.get(ctx, Paths[1], &leases); err != nil {
		return d, err
	}
	t := r.now()
	clients := map[string]reading.NetClient{}
	for _, l := range leases.Rows {
		m := reading.MAC(l.HWAddr) // hex digits checked (audit 0.4, C9)
		if m == "" {
			d.DroppedNoMac++
			continue
		}
		c := reading.NetClient{MAC: m, LeaseOnly: true}
		if l.Address != "" {
			c.IP = ptr(l.Address)
		}
		if h := strings.TrimSpace(l.Hostname); h != "" && h != "*" {
			c.Name = ptr(h)
		}
		clients[m] = c
	}
	for _, m := range slices.Sorted(maps.Keys(clients)) {
		d.Clients = append(d.Clients, clients[m])
	}
	now, secs := map[string]counters{}, t.Sub(r.at).Seconds()
	for _, i := range ifs.Rows {
		if i.Identifier == "" || strings.HasPrefix(i.Device, "lo") { // unassigned (enc0, pflog0) and the loopback are not interfaces of the network
			continue
		}
		name := i.Description
		if name == "" {
			name = i.Identifier
		}
		x := reading.NetInterface{Name: name} // what it does not say stays null, not «down» or 0 (audit 0.4, C20)
		switch {
		case i.Enabled != nil && !*i.Enabled:
			x.State = ptr("off")
		case i.Status == "up":
			x.State, x.Mbps = ptr("up"), mbps(i.Media)
		case i.Status != "":
			x.State = ptr("down")
		}
		_, rx := i.Statistics["bytes received"]
		_, tx := i.Statistics["bytes transmitted"]
		if x.State != nil && *x.State == "up" && rx && tx {
			s := i.Statistics
			c := counters{num(s["bytes received"]), num(s["bytes transmitted"]), num(s["input errors"]) + num(s["output errors"])}
			now[i.Device] = c
			if a, there := r.previous[i.Device]; there && secs > 0 {
				if y := (counters{c.in - a.in, c.out - a.out, c.errors - a.errors}); y.in >= 0 && y.out >= 0 && y.errors >= 0 {
					x.InBps, x.OutBps, x.Errors = ptr(int64(float64(y.in)*8/secs+.5)), ptr(int64(float64(y.out)*8/secs+.5)), ptr(y.errors)
				}
			}
		}
		if i.Identifier == "wan" {
			d.WAN = &reading.NetWAN{State: x.State, InBps: x.InBps, OutBps: x.OutBps}
			if x.State != nil && *x.State == "off" {
				d.WAN.State = ptr("down")
			}
		}
		d.Interfaces = append(d.Interfaces, x)
	}
	r.previous, r.at = now, t
	return d, nil
}
