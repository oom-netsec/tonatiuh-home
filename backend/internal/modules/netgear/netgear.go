// Package netgear reads Netgear home routers (Nighthawk, Orbi) over their SOAP service (/soap/server_sa/): the attached devices
// and the model. Read only: after its login it asks only Actions. It has no read-only user: the admin password is used, and only
// to read. Which models and firmware answer changes with each one. Built from the public descriptions of this interface: no real
// responses recorded yet.
package netgear

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/pinned"
	"tonatiuh/backend/internal/reading"
)

const (
	login  = "urn:NETGEAR-ROUTER:service:DeviceConfig:1#SOAPLogin"
	info   = "urn:NETGEAR-ROUTER:service:DeviceInfo:1#GetInfo"
	attach = "urn:NETGEAR-ROUTER:service:DeviceInfo:1#GetAttachDevice"
	path   = "/soap/server_sa/"
)

// Actions is the closed list.
var Actions = []string{login, info, attach}

// entry: where each attached device begins in GetAttachDevice's answer.
var entry = regexp.MustCompile(`@\d+;`)

// Allowed: that SOAP action is in Actions.
func Allowed(a string) bool { return slices.Contains(Actions, a) }

// Reader of one router.
type Reader struct {
	c          *pinned.Client
	user, pass string
	logged     bool
}

// New: url is http://router:5000 (or :80, or https with its fingerprint); user, «admin» if empty.
func New(url, fingerprint, user, pass string) (*Reader, error) {
	if user == "" {
		user = "admin"
	}
	c, err := pinned.New(url, fingerprint, 5*time.Second, 1<<20)
	if err != nil {
		return nil, err
	}
	return &Reader{c: c, user: user, pass: pass}, nil
}

var errSession = errors.New("session")

func (r *Reader) soap(ctx context.Context, action, args string) (map[string]string, error) {
	if !Allowed(action) {
		panic("netgear: " + action + " is not in Actions")
	}
	service, name, _ := strings.Cut(action, "#")
	body := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?><SOAP-ENV:Envelope xmlns:SOAP-ENV="http://schemas.xmlsoap.org/soap/envelope/"><SOAP-ENV:Header><SessionID>A7D88AE69687E58D9A00</SessionID></SOAP-ENV:Header><SOAP-ENV:Body><M1:%s xmlns:M1="%s">%s</M1:%s></SOAP-ENV:Body></SOAP-ENV:Envelope>`,
		name, service, args, name)
	b, err := r.c.Post(ctx, path, `text/xml; charset="utf-8"`, []byte(body), map[string]string{"SOAPAction": `"` + action + `"`})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	m, last, dec := map[string]string{}, "", xml.NewDecoder(bytes.NewReader(b))
	for {
		t, err := dec.Token()
		if err == io.EOF {
			break
		} else if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		switch x := t.(type) {
		case xml.StartElement:
			last = x.Name.Local
		case xml.CharData:
			if last != "" {
				m[last] += string(x)
			}
		case xml.EndElement:
			last = ""
		}
	}
	switch code := strings.TrimSpace(m["ResponseCode"]); code {
	case "000", "0":
		return m, nil
	case "401":
		return nil, errSession
	default:
		return nil, fmt.Errorf("%s answered %s: this model or firmware may not have it", name, code)
	}
}

// call logs in if needed, and once more if the session is gone.
func (r *Reader) call(ctx context.Context, action string) (map[string]string, error) {
	for try := 0; try < 2; try++ {
		if !r.logged {
			var a bytes.Buffer
			fmt.Fprint(&a, "<Username>")
			_ = xml.EscapeText(&a, []byte(r.user))
			fmt.Fprint(&a, "</Username><Password>")
			_ = xml.EscapeText(&a, []byte(r.pass))
			fmt.Fprint(&a, "</Password>")
			if _, err := r.soap(ctx, login, a.String()); errors.Is(err, errSession) {
				return nil, fmt.Errorf("the Netgear router didn't accept the user or password: %w", reading.ErrRefused)
			} else if err != nil {
				return nil, err
			}
			r.logged = true
		}
		m, err := r.soap(ctx, action, "")
		if errors.Is(err, errSession) && try == 0 {
			r.logged = false
			continue
		}
		return m, err
	}
	return nil, errors.New("the Netgear router keeps dropping the session")
}

func ptr[T any](v T) *T { return &v }

func text(s string) *string {
	s = strings.TrimSpace(html.UnescapeString(s))
	if s == "" || strings.EqualFold(s, "<unknown>") || s == "--" {
		return nil
	}
	return &s
}

// Read once.
func (r *Reader) Read(ctx context.Context) (reading.NetworkData, error) {
	d := reading.NewNetworkData()
	i, err := r.call(ctx, info)
	if err != nil {
		return d, err
	}
	d.System = reading.NetSystem{Model: text(i["ModelName"]), Version: text(i["Firmwareversion"])} // the serial number is not kept
	a, err := r.call(ctx, attach)
	if err != nil {
		return d, err
	}
	// «N@1;ip;name;mac;wired|wireless[;link rate;signal %…]@2;…»: the first part is the count. Split on «@<n>;», not on every «@»: a
	// device name may hold one (audit 0.4, C18)
	parts := entry.Split(a["NewAttachDevice"], -1)
	clients := map[string]reading.NetClient{}
	for _, p := range parts[min(1, len(parts)):] {
		f := strings.Split(p, ";")
		m := ""
		if len(f) >= 3 {
			m = reading.MAC(f[2]) // hex digits checked (audit 0.4, C9)
		}
		if m == "" {
			d.DroppedNoMac++
			continue
		}
		c := reading.NetClient{MAC: m, IP: text(f[0]), Name: text(f[1])}
		if len(f) > 3 {
			switch strings.ToLower(strings.TrimSpace(f[3])) {
			case "wired":
				c.Wired = ptr(true)
			case "wireless":
				c.Wired = ptr(false)
			}
		}
		clients[m] = c
	}
	for _, m := range slices.Sorted(maps.Keys(clients)) {
		d.Clients = append(d.Clients, clients[m])
	}
	return d, nil
}
