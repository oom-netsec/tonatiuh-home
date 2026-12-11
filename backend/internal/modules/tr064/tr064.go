// Package tr064 reads a router over TR-064 (Broadband Forum TR-064, as FRITZ!Box and some provider routers serve it): connected
// hosts, the WAN link and its traffic, and the device. Read only: it asks only the actions in Actions, each a Get; the control URLs
// come from the device's own /tr64desc.xml. Actions go behind HTTP Digest (MD5), as the specification says.
// Built from the public specification: no real responses recorded yet.
package tr064

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/pinned"
	"tonatiuh/backend/internal/reading"
)

const (
	deviceInfo = "urn:dslforum-org:service:DeviceInfo:1"
	hosts      = "urn:dslforum-org:service:Hosts:1"
	wan        = "urn:dslforum-org:service:WANCommonInterfaceConfig:1"
	maxHosts   = 512
)

// Actions is the closed list, by service.
var Actions = map[string][]string{deviceInfo: {"GetInfo"}, hosts: {"GetHostNumberOfEntries", "GetGenericHostEntry"},
	wan: {"GetCommonLinkProperties", "GetTotalBytesReceived", "GetTotalBytesSent"}}

// Allowed: «service#action» is in Actions.
func Allowed(soapAction string) bool {
	s, a, _ := strings.Cut(soapAction, "#")
	return slices.Contains(Actions[s], a)
}

// Reader of one device.
type Reader struct {
	c          *pinned.Client
	user, pass string
	now        func() time.Time
	control    map[string]string // service type → control URL
	digest     map[string]string // the last challenge
	nc         int
	previous   *[2]int64
	at         time.Time
}

// New: url is http://box:49000 or https://box:49443 (with its fingerprint).
func New(url, fingerprint, user, pass string, now func() time.Time) (*Reader, error) {
	c, err := pinned.New(url, fingerprint, 5*time.Second, 1<<20)
	if err != nil {
		return nil, err
	}
	return &Reader{c: c, user: user, pass: pass, now: now}, nil
}

// services reads the description once: which control URL each service has.
func (r *Reader) services(ctx context.Context) error {
	if r.control != nil {
		return nil
	}
	b, err := r.c.Get(ctx, "/tr64desc.xml")
	if err != nil {
		return fmt.Errorf("no TR-064 description (/tr64desc.xml): %w; it may be turned off", err)
	}
	m := map[string]string{}
	dec := reading.XMLDecoder(b)
	for {
		t, err := dec.Token()
		if err == io.EOF {
			break
		} else if err != nil {
			return fmt.Errorf("/tr64desc.xml: %w", err)
		}
		if s, ok := t.(xml.StartElement); ok && s.Name.Local == "service" {
			var x struct {
				Type    string `xml:"serviceType"`
				Control string `xml:"controlURL"`
			}
			if err := dec.DecodeElement(&x, &s); err == nil && strings.HasPrefix(x.Control, "/") {
				m[strings.TrimSpace(x.Type)] = strings.TrimSpace(x.Control)
			}
		}
	}
	for _, s := range []string{deviceInfo, hosts} {
		if m[s] == "" {
			return fmt.Errorf("the device has no %s", s)
		}
	}
	r.control = m
	return nil
}

var challenge = regexp.MustCompile(`(\w+)="?([^",]*)"?`)

func md(s string) string { h := md5.Sum([]byte(s)); return hex.EncodeToString(h[:]) }

func (r *Reader) authorization(uri string) string {
	if r.digest == nil {
		return ""
	}
	r.nc++
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	cnonce, nc := hex.EncodeToString(b), fmt.Sprintf("%08x", r.nc)
	ha1, ha2 := md(r.user+":"+r.digest["realm"]+":"+r.pass), md("POST:"+uri)
	resp := md(ha1 + ":" + r.digest["nonce"] + ":" + nc + ":" + cnonce + ":auth:" + ha2)
	return fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", algorithm=MD5, qop=auth, nc=%s, cnonce="%s", response="%s"`,
		r.user, r.digest["realm"], r.digest["nonce"], uri, nc, cnonce, resp)
}

// call one action; a 401 answers with a challenge, and it is tried once more with it.
func (r *Reader) call(ctx context.Context, service, action string, args map[string]string) (map[string]string, error) {
	if !Allowed(service + "#" + action) {
		panic("tr064: " + service + "#" + action + " is not in Actions")
	}
	uri := r.control[service]
	if uri == "" {
		return nil, fmt.Errorf("the device has no %s", service)
	}
	var a strings.Builder
	for _, k := range slices.Sorted(maps.Keys(args)) {
		fmt.Fprintf(&a, "<%s>%s</%s>", k, args[k], k)
	}
	body := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:%s xmlns:u="%s">%s</u:%s></s:Body></s:Envelope>`,
		action, service, a.String(), action)
	for try := 0; try < 2; try++ {
		h := map[string]string{"SoapAction": `"` + service + "#" + action + `"`}
		if z := r.authorization(uri); z != "" {
			h["Authorization"] = z
		}
		status, hdr, b, err := r.c.Exchange(ctx, "POST", uri, `text/xml; charset="utf-8"`, []byte(body), h)
		if err != nil {
			return nil, err
		}
		if status == 401 {
			if try == 1 || !strings.HasPrefix(hdr.Get("WWW-Authenticate"), "Digest ") {
				return nil, fmt.Errorf("the device didn't accept the user or password (TR-064): %w", reading.ErrRefused)
			}
			r.digest, r.nc = map[string]string{}, 0
			for _, m := range challenge.FindAllStringSubmatch(hdr.Get("WWW-Authenticate"), -1) {
				r.digest[m[1]] = m[2]
			}
			continue
		}
		if status != 200 {
			return nil, fmt.Errorf("%s#%s answered %d", service, action, status)
		}
		return leaves(b)
	}
	return nil, errors.New("unreachable")
}

// leaves: the action's response arguments, by name.
func leaves(b []byte) (map[string]string, error) {
	r, dec, last := map[string]string{}, reading.XMLDecoder(b), ""
	for {
		t, err := dec.Token()
		if err == io.EOF {
			return r, nil
		} else if err != nil {
			return nil, err
		}
		switch x := t.(type) {
		case xml.StartElement:
			last = x.Name.Local
		case xml.CharData:
			if strings.HasPrefix(last, "New") {
				r[last] += string(x)
			}
		case xml.EndElement:
			last = ""
		}
	}
}

func ptr[T any](v T) *T { return &v }

func text(s string) *string {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return &s
}

// Read once.
func (r *Reader) Read(ctx context.Context) (reading.NetworkData, error) {
	d := reading.NewNetworkData()
	if err := r.services(ctx); err != nil {
		return d, err
	}
	info, err := r.call(ctx, deviceInfo, "GetInfo", nil)
	if err != nil {
		return d, err
	}
	d.System = reading.NetSystem{Model: text(info["NewModelName"]), Version: text(info["NewSoftwareVersion"])} // the serial number is not kept
	if n, err := strconv.ParseInt(info["NewUpTime"], 10, 64); err == nil {
		d.System.UptimeS = &n
	}
	c, err := r.call(ctx, hosts, "GetHostNumberOfEntries", nil)
	if err != nil {
		return d, err
	}
	n, err := strconv.Atoi(c["NewHostNumberOfEntries"])
	if err != nil || n < 0 { // not «0 clients»: it did not say (audit 0.4, C16)
		return d, errors.New("the device did not say how many hosts it has (GetHostNumberOfEntries)")
	}
	if n > maxHosts {
		return d, fmt.Errorf("the device lists %d hosts, more than %d", n, maxHosts)
	}
	clients := map[string]reading.NetClient{}
	for i := range n {
		if ctx.Err() != nil { // one call per host: past the reading's time, what was read goes, and says it is partial (audit 0.4, C17)
			for _, m := range slices.Sorted(maps.Keys(clients)) {
				d.Clients = append(d.Clients, clients[m])
			}
			return d, fmt.Errorf("only %d of %d hosts read in time", i, n)
		}
		e, err := r.call(ctx, hosts, "GetGenericHostEntry", map[string]string{"NewIndex": strconv.Itoa(i)})
		if err != nil {
			return d, err
		}
		if e["NewActive"] != "1" { // a host it remembers, not one connected now
			continue
		}
		m := reading.MAC(e["NewMACAddress"]) // hex digits checked (audit 0.4, C9)
		if m == "" {
			d.DroppedNoMac++
			continue
		}
		x := reading.NetClient{MAC: m, IP: text(e["NewIPAddress"]), Name: text(e["NewHostName"])}
		switch e["NewInterfaceType"] {
		case "Ethernet":
			x.Wired = ptr(true)
		case "802.11":
			x.Wired = ptr(false)
		}
		clients[m] = x
	}
	for _, m := range slices.Sorted(maps.Keys(clients)) {
		d.Clients = append(d.Clients, clients[m])
	}
	if r.control[wan] != "" {
		l, err := r.call(ctx, wan, "GetCommonLinkProperties", nil)
		if err != nil {
			return d, err
		}
		w := &reading.NetWAN{} // a link status it does not give is not known, not «down» (C16)
		switch l["NewPhysicalLinkStatus"] {
		case "Up":
			w.State = ptr("up")
		case "Down":
			w.State = ptr("down")
		}
		in, err1 := r.call(ctx, wan, "GetTotalBytesReceived", nil)
		out, err2 := r.call(ctx, wan, "GetTotalBytesSent", nil)
		if err := errors.Join(err1, err2); err != nil {
			return d, err
		}
		i, e1 := strconv.ParseInt(in["NewTotalBytesReceived"], 10, 64)
		o, e2 := strconv.ParseInt(out["NewTotalBytesSent"], 10, 64)
		t := r.now()
		if e1 != nil || e2 != nil { // a counter it did not give: no rate now, and none from 0 on the next poll (C16)
			r.previous, d.WAN = nil, w
			return d, nil
		}
		if p, secs := r.previous, t.Sub(r.at).Seconds(); p != nil && secs > 0 && i >= p[0] && o >= p[1] { // 32-bit counters: a wrap gives no rate
			w.InBps, w.OutBps = ptr(int64(float64(i-p[0])*8/secs+.5)), ptr(int64(float64(o-p[1])*8/secs+.5))
		}
		r.previous, r.at, d.WAN = &[2]int64{i, o}, t, w
	}
	return d, nil
}
