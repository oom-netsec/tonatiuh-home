// Package openwrt reads OpenWrt (and GL.iNet) over ubus (rpcd's HTTP JSON-RPC): DHCP leases, Wi-Fi clients with their signal,
// interfaces and the system. Read only: it asks only the calls in Calls, which is what the read-only ACL of the guide allows.
package openwrt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/pinned"
	"tonatiuh/backend/internal/reading"
)

// Calls is the closed list of ubus calls ("object method"); a test compares it with what the simulator was asked.
var Calls = []string{"session login", "system board", "system info", "luci-rpc getDHCPLeases", "luci-rpc getNetworkDevices", "network.interface dump",
	"iwinfo devices", "iwinfo info", "iwinfo assoclist"}

const noSession = "00000000000000000000000000000000"

type counters struct{ in, out, errors int64 }

// Reader of one router.
type Reader struct {
	c          *pinned.Client
	user, pass string
	now        func() time.Time
	session    string
	id         atomic.Int64
	previous   map[string]counters
	at         time.Time
}

// New: url is http(s)://router (rpcd's /ubus under it); fingerprint, for https.
func New(url, fingerprint, user, pass string, now func() time.Time) (*Reader, error) {
	c, err := pinned.New(url, fingerprint, 5*time.Second, 2<<20)
	if err != nil {
		return nil, err
	}
	return &Reader{c: c, user: user, pass: pass, now: now}, nil
}

var errExpired = errors.New("session expired")

// call one ubus method; its result's data (the second element).
func (r *Reader) call(ctx context.Context, sid, object, method string, args any, into any) error {
	if !slices.Contains(Calls, object+" "+method) {
		panic("openwrt: " + object + " " + method + " is not in Calls")
	}
	if args == nil {
		args = map[string]any{}
	}
	q, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": r.id.Add(1), "method": "call", "params": []any{sid, object, method, args}})
	b, err := r.c.Post(ctx, "/ubus", "application/json", q, nil)
	if err != nil {
		return err
	}
	var a struct {
		Result []json.RawMessage `json:"result"`
		Error  *struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(b, &a); err != nil {
		return fmt.Errorf("%s %s: not JSON-RPC", object, method)
	}
	if a.Error != nil {
		if a.Error.Code == -32002 { // access denied: an expired session, or a call the ACL does not allow
			return errExpired
		}
		return fmt.Errorf("%s %s: %s", object, method, reading.Said(a.Error.Message))
	}
	var code int
	if len(a.Result) == 0 || json.Unmarshal(a.Result[0], &code) != nil {
		return fmt.Errorf("%s %s: no result", object, method)
	}
	if code == 6 && object == "session" && method == "login" { // UBUS_STATUS_PERMISSION_DENIED: the user or password
		return errLogin
	}
	if code != 0 {
		return fmt.Errorf("%s %s: ubus status %d", object, method, code)
	}
	if into == nil || len(a.Result) < 2 {
		return nil
	}
	return json.Unmarshal(a.Result[1], into)
}

// maxRadios: the most radio names a reading asks about.
const maxRadios = 16

var errLogin = fmt.Errorf("OpenWrt didn't accept the user or password (rpcd login): %w", reading.ErrRefused)

func (r *Reader) login(ctx context.Context) error {
	var s struct {
		Session string `json:"ubus_rpc_session"`
	}
	err := r.call(ctx, noSession, "session", "login", map[string]string{"username": r.user, "password": r.pass}, &s)
	switch {
	case errors.Is(err, errLogin) || errors.Is(err, errExpired) || err == nil && s.Session == "":
		return errLogin
	case err != nil: // not the password: a fingerprint to pin, a timeout, a wrong address… said as it is (audit 0.4, C4)
		return err
	}
	r.session = s.Session
	return nil
}

// get: a call with the session; an expired one logs in again once, and access still denied means the ACL lacks that call.
func (r *Reader) get(ctx context.Context, object, method string, args, into any) error {
	if r.session == "" {
		if err := r.login(ctx); err != nil {
			return err
		}
	}
	err := r.call(ctx, r.session, object, method, args, into)
	if errors.Is(err, errExpired) {
		if err = r.login(ctx); err != nil {
			return err
		}
		if err = r.call(ctx, r.session, object, method, args, into); errors.Is(err, errExpired) {
			return fmt.Errorf("%s %s: access denied; install the read-only ACL from the guide", object, method)
		}
	}
	return err
}

func ptr[T any](v T) *T { return &v }

func text(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

// mac in lowercase with colons; "" if it is not one.
func mac(s string) string { return reading.MAC(s) } // hex digits checked: one bad MAC never costs the batch (audit 0.4, C9)

func band(mhz int) *string {
	switch {
	case mhz >= 2400 && mhz < 2500:
		return ptr("2.4 GHz")
	case mhz >= 5150 && mhz < 5925:
		return ptr("5 GHz")
	case mhz >= 5925 && mhz < 7125:
		return ptr("6 GHz")
	}
	return nil
}

// Read once. Any call that fails fails the reading: half a router is not a router with fewer clients.
func (r *Reader) Read(ctx context.Context) (reading.NetworkData, error) {
	d := reading.NewNetworkData()
	var board struct {
		Hostname, Model string
		Release         struct{ Distribution, Version string }
	}
	var info struct{ Uptime *int64 }
	var leases struct {
		Leases []struct{ Hostname, Ipaddr, Macaddr string } `json:"dhcp_leases"`
	}
	var ifaces struct {
		Interface []struct {
			Interface string `json:"interface"`
			Up        *bool  `json:"up"` // nil: it did not say (not «down», audit 0.4 C20)
			L3        string `json:"l3_device"`
			Device    string `json:"device"`
		} `json:"interface"`
	}
	var devs map[string]struct {
		Up    bool `json:"up"`
		Stats *struct {
			Rx  int64 `json:"rx_bytes"`
			Tx  int64 `json:"tx_bytes"`
			RxE int64 `json:"rx_errors"`
			TxE int64 `json:"tx_errors"`
		} `json:"stats"`
		Link *struct {
			Speed int `json:"speed"`
		} `json:"link"`
	}
	var radios struct{ Devices []string }
	for _, c := range []struct {
		o, m string
		v    any
	}{{"system", "board", &board}, {"system", "info", &info}, {"luci-rpc", "getDHCPLeases", &leases}, {"network.interface", "dump", &ifaces},
		{"luci-rpc", "getNetworkDevices", &devs}, {"iwinfo", "devices", &radios}} {
		if err := r.get(ctx, c.o, c.m, nil, c.v); err != nil {
			return d, err
		}
	}
	t := r.now()
	d.System = reading.NetSystem{Name: text(board.Hostname), Model: text(board.Model), Version: text(strings.TrimSpace(board.Release.Distribution + " " + board.Release.Version)), UptimeS: info.Uptime}

	clients := map[string]*reading.NetClient{}
	for _, l := range leases.Leases {
		m := mac(l.Macaddr)
		if m == "" {
			d.DroppedNoMac++
			continue
		}
		clients[m] = &reading.NetClient{MAC: m, IP: text(l.Ipaddr), Name: text(l.Hostname), LeaseOnly: true}
	}
	if len(radios.Devices) > maxRadios { // two calls per radio name it lists: a list this long is not radios (audit 0.4, C22)
		return d, fmt.Errorf("the router lists %d radios, more than %d", len(radios.Devices), maxRadios)
	}
	for _, dev := range radios.Devices {
		var ri struct{ Frequency int }
		var assoc struct {
			Results []struct {
				MAC    string `json:"mac"`
				Signal int    `json:"signal"`
			} `json:"results"`
		}
		if err := r.get(ctx, "iwinfo", "info", map[string]string{"device": dev}, &ri); err != nil {
			return d, err
		}
		if err := r.get(ctx, "iwinfo", "assoclist", map[string]string{"device": dev}, &assoc); err != nil {
			return d, err
		}
		for _, a := range assoc.Results {
			m := mac(a.MAC)
			if m == "" {
				d.DroppedNoMac++
				continue
			}
			c := clients[m]
			if c == nil {
				c = &reading.NetClient{MAC: m}
				clients[m] = c
			}
			c.LeaseOnly, c.Wired, c.AP, c.Band = false, ptr(false), ptr(dev), band(ri.Frequency)
			if a.Signal < 0 {
				c.RSSI = ptr(a.Signal)
			}
		}
	}
	for _, m := range slices.Sorted(maps.Keys(clients)) {
		d.Clients = append(d.Clients, *clients[m])
	}

	now, seconds := map[string]counters{}, t.Sub(r.at).Seconds()
	for _, i := range ifaces.Interface {
		dev := i.L3
		if dev == "" {
			dev = i.Device
		}
		if i.Interface == "loopback" || dev == "lo" {
			continue
		}
		x := reading.NetInterface{Name: i.Interface}
		up := i.Up != nil && *i.Up
		if i.Up != nil {
			x.State = ptr(map[bool]string{true: "up", false: "down"}[up])
		}
		if s, ok := devs[dev]; ok && up {
			if s.Link != nil && s.Link.Speed > 0 {
				x.Mbps = ptr(s.Link.Speed)
			}
			if s.Stats != nil {
				c := counters{s.Stats.Rx, s.Stats.Tx, s.Stats.RxE + s.Stats.TxE}
				now[i.Interface] = c
				if a, there := r.previous[i.Interface]; there && seconds > 0 {
					if y := (counters{c.in - a.in, c.out - a.out, c.errors - a.errors}); y.in >= 0 && y.out >= 0 && y.errors >= 0 { // a reset: no rate this time
						x.InBps, x.OutBps, x.Errors = ptr(int64(float64(y.in)*8/seconds+.5)), ptr(int64(float64(y.out)*8/seconds+.5)), ptr(y.errors)
					}
				}
			}
		}
		d.Interfaces = append(d.Interfaces, x)
	}
	r.previous, r.at = now, t
	return d, nil
}
