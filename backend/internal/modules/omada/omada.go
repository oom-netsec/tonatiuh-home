// Package omada reads a TP-Link Omada controller over its Open API with a client-credentials application on the Viewer role:
// clients with their AP or switch port, APs and switches, of every site the role sees. Read only: Allowed is the closed list
// (the token, and GET of sites, clients and devices). The Viewer role still keeps one write, «statics», its own statistics
// view: Tonatiuh never asks it.
package omada

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/pinned"
	"tonatiuh/backend/internal/reading"
)

var (
	idShape  = regexp.MustCompile(`^[0-9a-f]{16,64}$`)
	siteRest = regexp.MustCompile(`^/openapi/v1/[0-9a-f]{16,64}/(sites|sites/[A-Za-z0-9_-]{1,64}/(clients|devices))$`)
)

// Allowed: the token (POST) and GETs of sites, a site's clients and its devices.
func Allowed(method, rpath string) bool {
	return method == "POST" && rpath == "/openapi/authorize/token" || method == "GET" && siteRest.MatchString(rpath)
}

const pageSize, maxPages = 1000, 10

// Reader of one controller.
type Reader struct {
	c                *pinned.Client
	id, client, pass string
	token            string
}

// New: url is https://controller:8043; id, its omadacId; client and secret, the Open API application's.
func New(url, fingerprint, id, client, secret string) (*Reader, error) {
	if !idShape.MatchString(id) {
		return nil, errors.New("the controller ID (omadacId) is hex digits")
	}
	c, err := pinned.New(url, fingerprint, 5*time.Second, 8<<20)
	if err != nil {
		return nil, err
	}
	return &Reader{c: c, id: id, client: client, pass: secret}, nil
}

type answer struct {
	ErrorCode int             `json:"errorCode"`
	Msg       string          `json:"msg"`
	Result    json.RawMessage `json:"result"`
}

func (r *Reader) login(ctx context.Context) error {
	b, _ := json.Marshal(map[string]string{"omadacId": r.id, "client_id": r.client, "client_secret": r.pass})
	const p = "/openapi/authorize/token"
	body, err := r.c.Post(ctx, p+"?grant_type=client_credentials", "application/json", b, nil)
	if err != nil {
		return err
	}
	var a answer
	var t struct{ AccessToken string }
	if json.Unmarshal(body, &a) != nil || a.ErrorCode != 0 || json.Unmarshal(a.Result, &t) != nil || t.AccessToken == "" {
		return fmt.Errorf("Omada didn't accept the client ID or secret (Open API application): %w", reading.ErrRefused)
	}
	r.token = t.AccessToken
	return nil
}

// get one page; an expired token is asked for again once.
func (r *Reader) get(ctx context.Context, rpath string, page int, into any) (total int, err error) {
	if !Allowed("GET", rpath) { // a siteId the controller gave that is not one (audit 0.4, C3): an error, never a request or a panic
		return 0, fmt.Errorf("omada: %s is not in the list of what it asks", reading.Said(rpath))
	}
	q := url.Values{"page": {fmt.Sprint(page)}, "pageSize": {fmt.Sprint(pageSize)}}
	for try := 0; ; try++ {
		if r.token == "" {
			if err := r.login(ctx); err != nil {
				return 0, err
			}
		}
		b, err := r.c.Get(ctx, rpath+"?"+q.Encode(), map[string]string{"Authorization": "AccessToken=" + r.token})
		if err != nil {
			return 0, fmt.Errorf("%s: %w", rpath, err)
		}
		var a answer
		if err := json.Unmarshal(b, &a); err != nil {
			return 0, fmt.Errorf("%s: %w", rpath, err)
		}
		switch {
		case (a.ErrorCode == -44112 || a.ErrorCode == -44113) && try == 0: // expired or invalid token
			r.token = ""
			continue
		case a.ErrorCode == -1007:
			return 0, fmt.Errorf("%s: the application's role has no permission there", rpath)
		case a.ErrorCode != 0:
			return 0, fmt.Errorf("%s: %d %s", rpath, a.ErrorCode, reading.Said(a.Msg))
		}
		var p struct {
			TotalRows int             `json:"totalRows"`
			Data      json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(a.Result, &p); err != nil {
			return 0, err
		}
		return p.TotalRows, json.Unmarshal(p.Data, into)
	}
}

// all pages of a list, up to maxPages.
func all[T any](ctx context.Context, r *Reader, rpath string) ([]T, error) {
	var l []T
	for page := 1; page <= maxPages; page++ {
		var x []T
		total, err := r.get(ctx, rpath, page, &x)
		if err != nil {
			return nil, err
		}
		l = append(l, x...)
		if len(x) == 0 || len(l) >= total {
			return l, nil
		}
	}
	return nil, fmt.Errorf("%s: more than %d rows", rpath, pageSize*maxPages)
}

func ptr[T any](v T) *T { return &v }

func text(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

// mac of Omada's «00-00-5E-00-53-21».
func mac(s string) string { return reading.MAC(s) } // hex digits checked: one bad MAC never costs the batch (audit 0.4, C9)

var radios = map[int]string{0: "2.4 GHz", 1: "5 GHz", 2: "5 GHz", 3: "6 GHz"}

// Read once, every site.
func (r *Reader) Read(ctx context.Context) (reading.NetworkData, error) {
	d := reading.NewNetworkData()
	base := "/openapi/v1/" + r.id + "/sites"
	sites, err := all[struct {
		SiteID string `json:"siteId"`
	}](ctx, r, base)
	if err != nil {
		return d, err
	}
	clients := map[string]reading.NetClient{}
	for _, s := range sites {
		type client struct {
			MAC        string `json:"mac"`
			IP         string `json:"ip"`
			Name       string `json:"name"`
			HostName   string `json:"hostName"`
			Wireless   *bool  `json:"wireless"`
			APName     string `json:"apName"`
			RadioID    *int   `json:"radioId"`
			RSSI       int    `json:"rssi"`
			SwitchName string `json:"switchName"`
			Port       int    `json:"port"`
		}
		cs, err := all[client](ctx, r, base+"/"+s.SiteID+"/clients")
		if err != nil {
			return d, err
		}
		for _, x := range cs {
			m := mac(x.MAC)
			if m == "" {
				d.DroppedNoMac++
				continue
			}
			c := reading.NetClient{MAC: m, IP: text(x.IP), Name: text(x.Name)}
			if c.Name == nil {
				c.Name = text(x.HostName)
			}
			if x.Wireless != nil {
				c.Wired = ptr(!*x.Wireless)
				if *x.Wireless {
					c.AP = text(x.APName)
					if x.RadioID != nil {
						if b, ok := radios[*x.RadioID]; ok {
							c.Band = ptr(b)
						}
					}
					if x.RSSI < 0 {
						c.RSSI = ptr(x.RSSI)
					}
				} else if x.SwitchName != "" && x.Port > 0 {
					c.Port = ptr(fmt.Sprint(x.SwitchName, " ", x.Port))
				}
			}
			clients[m] = c
		}
		type device struct {
			MAC, Name, Model, Type string
			ClientNum              *int `json:"clientNum"`
		}
		ds, err := all[device](ctx, r, base+"/"+s.SiteID+"/devices")
		if err != nil {
			return d, err
		}
		for _, x := range ds {
			m := mac(x.MAC)
			if m == "" {
				continue
			}
			switch x.Type {
			case "ap":
				d.APs = append(d.APs, reading.NetAP{MAC: m, Name: text(x.Name), Model: text(x.Model), Clients: x.ClientNum})
			case "switch":
				d.Switches = append(d.Switches, reading.NetSwitch{MAC: m, Name: text(x.Name), Model: text(x.Model)}) // ports: not read (null), not «none» (audit 0.4, C20)
			case "gateway":
				d.Gateways = append(d.Gateways, reading.NetGateway{MAC: m, Name: text(x.Name), Model: text(x.Model)})
			}
		}
	}
	for _, m := range slices.Sorted(maps.Keys(clients)) {
		d.Clients = append(d.Clients, clients[m])
	}
	return d, nil
}
