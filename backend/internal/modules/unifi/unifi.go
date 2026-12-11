// Package unifi reads a UniFi Network application (self-hosted controller) as a local «View Only» admin: clients with their AP or
// switch port, APs, switches and their ports. Read only: it logs in and asks only Requests (GET stat/*). A UniFi OS console (Cloud Key,
// Dream Machine, UniFi OS Server) logs in at /api/auth/login and serves the same application under /proxy/network: told apart by
// the classic login answering 404 there. Consoles are built from the public descriptions of that interface, not verified yet.
package unifi

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"time"

	"tonatiuh/backend/internal/pinned"
	"tonatiuh/backend/internal/reading"
)

// Requests is the closed list for the default site; another site has the same paths under its name.
var Requests = []string{"POST /api/login", "GET /api/s/default/stat/sysinfo", "GET /api/s/default/stat/sta", "GET /api/s/default/stat/device",
	"POST /api/auth/login", "GET /proxy/network/api/s/default/stat/sysinfo", "GET /proxy/network/api/s/default/stat/sta", "GET /proxy/network/api/s/default/stat/device"}

var siteShape = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Reader of one controller site.
type Reader struct {
	c          *pinned.Client
	site       string
	user, pass string
	logged     bool
	console    bool // a UniFi OS console: /api/auth/login and /proxy/network
}

// New: url is https://controller:8443; site, «default» if empty.
func New(url, fingerprint, site, user, pass string) (*Reader, error) {
	if site == "" {
		site = "default"
	}
	if !siteShape.MatchString(site) {
		return nil, fmt.Errorf("the site is a name (letters, digits, _ and -)")
	}
	c, err := pinned.New(url, fingerprint, 5*time.Second, 8<<20)
	if err != nil {
		return nil, err
	}
	return &Reader{c: c, site: site, user: user, pass: pass}, nil
}

type answer struct {
	Meta struct{ RC, Msg string } `json:"meta"`
	Data json.RawMessage          `json:"data"`
}

func (r *Reader) login(ctx context.Context) error {
	b, _ := json.Marshal(map[string]string{"username": r.user, "password": r.pass})
	var err error
	for try := 0; try < 2; try++ { // the login path that answers 404 is the other kind: classic ↔ UniFi OS console, decided anew each time
		p := "/api/login"
		if r.console {
			p = "/api/auth/login"
		}
		if _, err = r.c.Post(ctx, p, "application/json", b, nil); err == nil || !strings.Contains(err.Error(), "answered 404") {
			break
		}
		r.console = !r.console // after two 404s it is back where it was (VC2: never stuck on a single 404)
	}
	if err != nil {
		if strings.Contains(err.Error(), "answered 400") || strings.Contains(err.Error(), "answered 401") || r.console && strings.Contains(err.Error(), "answered 403") {
			return fmt.Errorf("UniFi didn't accept the user or password: %w", reading.ErrRefused)
		}
		return err
	}
	r.logged = true
	return nil
}

// stat GETs one stat path of the site; an expired session logs in again once.
func (r *Reader) stat(ctx context.Context, what string, into any) error {
	if !slices.Contains(Requests, "GET /api/s/default/stat/"+what) { // before anything leaves, the login too
		panic("unifi: stat/" + what + " is not in Requests")
	}
	for try := 0; ; try++ {
		if !r.logged {
			if err := r.login(ctx); err != nil {
				return err
			}
		}
		p := "/api/s/" + r.site + "/stat/" + what
		if r.console {
			p = "/proxy/network" + p
		}
		if !slices.Contains(Requests, "GET "+strings.Replace(p, "/s/"+r.site+"/", "/s/default/", 1)) {
			panic("unifi: " + p + " is not in Requests")
		}
		b, err := r.c.Get(ctx, p)
		var a answer
		_ = json.Unmarshal(b, &a)
		switch {
		case (a.Meta.Msg == "api.err.LoginRequired" || r.console && err != nil && strings.Contains(err.Error(), "answered 401")) && try == 0:
			r.logged = false
			continue
		case a.Meta.Msg == "api.err.NoPermission":
			return fmt.Errorf("%s: the user has no permission on site %s", p, r.site)
		case err != nil && strings.Contains(err.Error(), "answered 400"):
			return fmt.Errorf("%s: no site %s", p, r.site)
		case err != nil:
			return fmt.Errorf("%s: %w", p, err)
		case a.Meta.RC != "ok":
			return fmt.Errorf("%s: %s", p, reading.Said(a.Meta.Msg))
		}
		return json.Unmarshal(a.Data, into)
	}
}

func ptr[T any](v T) *T { return &v }

func text(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

func mac(s string) string { return reading.MAC(s) } // hex digits checked: one bad MAC never costs the batch (audit 0.4, C9)

var radios = map[string]string{"ng": "2.4 GHz", "na": "5 GHz", "6e": "6 GHz"}

// Read once; any stat failing fails the reading.
func (r *Reader) Read(ctx context.Context) (reading.NetworkData, error) {
	d := reading.NewNetworkData()
	var sys []struct {
		Version, Hostname, Name string
		Uptime                  *int64
	}
	var sta []struct {
		MAC      string `json:"mac"`
		IP       string `json:"ip"`
		Hostname string `json:"hostname"`
		Name     string `json:"name"`
		Wired    *bool  `json:"is_wired"`
		APMAC    string `json:"ap_mac"`
		SwMAC    string `json:"sw_mac"`
		SwPort   int    `json:"sw_port"`
		Radio    string `json:"radio"`
		Signal   int    `json:"signal"`
	}
	var devs []struct {
		MAC, Name, Model, Type string
		NumSta                 *int `json:"num_sta"`
		Ports                  []struct {
			Idx   int    `json:"port_idx"`
			Name  string `json:"name"`
			Up    *bool  `json:"up"` // nil: it did not say (audit 0.4, C20)
			Speed int    `json:"speed"`
			PoE   *bool  `json:"poe_enable"`
		} `json:"port_table"`
	}
	for _, c := range []struct {
		w string
		v any
	}{{"sysinfo", &sys}, {"sta", &sta}, {"device", &devs}} {
		if err := r.stat(ctx, c.w, c.v); err != nil {
			return d, err
		}
	}
	if len(sys) > 0 {
		v := text(sys[0].Version)
		if v != nil {
			v = ptr("UniFi Network " + *v)
		}
		d.System = reading.NetSystem{Name: text(cmpOr(sys[0].Name, sys[0].Hostname)), Version: v, UptimeS: sys[0].Uptime} // its name; hostname is often Ubiquiti's placeholder
	}
	names := map[string]string{}
	for _, x := range devs {
		m := mac(x.MAC)
		if m == "" {
			continue
		}
		names[m] = x.Name
		if names[m] == "" {
			names[m] = m
		}
		switch x.Type {
		case "uap":
			d.APs = append(d.APs, reading.NetAP{MAC: m, Name: text(x.Name), Model: text(x.Model), Clients: x.NumSta})
		case "usw":
			s := reading.NetSwitch{MAC: m, Name: text(x.Name), Model: text(x.Model), Ports: []reading.NetSwitchPort{}}
			for _, p := range x.Ports {
				q := reading.NetSwitchPort{Port: cmpOr(p.Name, fmt.Sprint("Port ", p.Idx)), PoE: p.PoE}
				if p.Up != nil && !*p.Up {
					q.State = ptr("down")
				}
				if p.Up != nil && *p.Up {
					q.State = ptr("up")
					if p.Speed > 0 {
						q.Mbps = ptr(p.Speed)
					}
				}
				s.Ports = append(s.Ports, q)
			}
			d.Switches = append(d.Switches, s)
		}
	}
	for _, x := range sta {
		m := mac(x.MAC)
		if m == "" {
			d.DroppedNoMac++
			continue
		}
		c := reading.NetClient{MAC: m, IP: text(x.IP), Name: text(cmpOr(x.Name, x.Hostname)), Wired: x.Wired}
		if x.Wired != nil && *x.Wired {
			if n, ok := names[mac(x.SwMAC)]; ok && x.SwPort > 0 {
				c.Port = ptr(fmt.Sprint(n, " ", x.SwPort))
			}
		} else {
			if n, ok := names[mac(x.APMAC)]; ok {
				c.AP = ptr(n)
			}
			if b, ok := radios[x.Radio]; ok {
				c.Band = ptr(b)
			}
			if x.Signal < 0 {
				c.RSSI = ptr(x.Signal)
			}
		}
		d.Clients = append(d.Clients, c)
	}
	slices.SortFunc(d.Clients, func(a, b reading.NetClient) int { return strings.Compare(a.MAC, b.MAC) })
	return d, nil
}

func cmpOr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
