package home

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/onvif"
	"tonatiuh/backend/internal/rtsp"
)

// TestLimit: the most a test takes, all together.
const TestLimit = 10 * time.Second

// TestPorts: the ports spoken to while testing, besides the one in the request.
var TestPorts = []int{80, 443, 554, 8000, 8080}

// Test of a camera before adding it. The password is not saved.
type Test struct {
	IP       string  `json:"ip"`
	Type     string  `json:"type"`              // onvif | rtsp | tapo | dahua
	Channel  int     `json:"channel,omitempty"` // dahua: 1 to 32 (1 if missing)
	Port     int     `json:"port,omitempty"`
	Path     *string `json:"path,omitempty"`
	Profile  *string `json:"profile,omitempty"`
	User     string  `json:"user"`
	Password string  `json:"password"` // text, not logging.Secret: it has to reach the collector (that type is hidden when marshalled to JSON)
}

// TestProfile of an ONVIF camera.
type TestProfile struct {
	Token  string `json:"token"`
	Name   string `json:"name"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Codec  string `json:"codec"`
}

// Result: Reason is the key for why not (camera.test.<reason>); empty if there is video.
type Result struct {
	OK       bool          `json:"ok"`
	Reason   string        `json:"reason"`
	Vendor   string        `json:"vendor"`
	Model    string        `json:"model"`
	Version  string        `json:"version"`
	Serial   string        `json:"serial"`
	Profiles []TestProfile `json:"profiles"`
	Chosen   string        `json:"chosen"`
	Codec    string        `json:"codec"`
	Basic    bool          `json:"basic"` // it asked for Basic: the user and password travel unencrypted over the LAN
}

// RunTest reads once what would be read later: only to ip and only to those ports. It never returns the URL or the password.
func RunTest(ctx context.Context, p Test, ports []int) (r Result) {
	ctx, end := context.WithTimeout(ctx, TestLimit)
	defer end()
	r = Result{Profiles: []TestProfile{}}
	defer func() { r.hide(p.Password) }()
	ip, err := netip.ParseAddr(p.IP)
	if err != nil || !ip.Is4() || p.User == "" || len(p.User) > 64 || strings.ContainsAny(p.User, "\"\\\r\n") || len(p.Password) > 128 ||
		!slices.Contains([]string{"onvif", "rtsp", "tapo", "dahua"}, p.Type) || p.Channel < 0 || p.Channel > 32 ||
		(p.Type == "rtsp" && (p.Path == nil || !inventory.RTSPPath.MatchString(*p.Path) || inventory.PathWithKey(*p.Path))) {
		r.Reason = "not_understood"
		return r
	}
	allowed := func(n int) bool { return slices.Contains(ports, n) }
	var uri string
	if p.Type != "onvif" {
		port := p.Port
		if port == 0 {
			port = 554
		}
		if !allowed(port) {
			r.Reason = "other_address"
			return r
		}
		path := testPath(p.Type, p.Channel)
		if p.Type == "rtsp" {
			path = *p.Path
		}
		uri = "rtsp://" + net.JoinHostPort(p.IP, strconv.Itoa(port)) + path
	} else {
		port := p.Port
		if port == 0 {
			port = 80
		}
		if !allowed(port) {
			r.Reason = "other_address"
			return r
		}
		c := &onvif.Client{IP: p.IP, Port: port, User: p.User, Password: logging.Secret(p.Password), Now: time.Now, Ports: ports,
			H: &http.Client{Timeout: TestLimit, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
		if i, err := c.Info(ctx); err == nil {
			r.Vendor, r.Model, r.Version, r.Serial = i.Vendor, i.Model, i.Version, i.Serial
		} else {
			r.Reason = reason(err)
			return r
		}
		l, err := c.Profiles(ctx)
		if err != nil {
			r.Reason = reason(err)
			return r
		}
		for _, x := range l {
			r.Profiles = append(r.Profiles, TestProfile{x.Token, x.Name, x.Width, x.Height, x.Codec})
		}
		chosen, ok := onvif.Choose(l, p.Profile)
		if !ok {
			r.Reason = "no_profiles"
			return r
		}
		r.Chosen = chosen.Token
		if uri, err = c.URI(ctx, chosen.Token); err != nil {
			r.Reason = reason(err)
			return r
		}
		u, _ := url.Parse(uri)
		n, _ := strconv.Atoi(portCmp(u))
		if !allowed(n) {
			r.Reason = "other_address"
			return r
		}
	}
	d, err := rtsp.Describe(ctx, uri, p.User, p.Password)
	r.Basic = d.Basic
	if err != nil {
		r.Reason = reason(err)
		return r
	}
	r.OK, r.Codec = true, d.Codec
	return r
}

// testPath: the stream a tapo or dahua camera gets (as source does).
func testPath(kind string, channel int) string {
	if kind == "dahua" {
		return fmt.Sprintf("/cam/realmonitor?channel=%d&subtype=1", max(channel, 1))
	}
	return "/stream2"
}

func portCmp(u *url.URL) string {
	if u.Port() != "" {
		return u.Port()
	}
	return map[string]string{"rtsp": "554", "rtsps": "322"}[u.Scheme]
}

// reason: the key for why not, with nothing from the camera (neither its URL nor the password).
func reason(err error) string {
	switch {
	case errors.Is(err, onvif.ErrCredential), errors.Is(err, rtsp.ErrCredential):
		return "credential"
	case errors.Is(err, onvif.ErrOtherAddress):
		return "other_address"
	case errors.Is(err, onvif.ErrNoProfiles):
		return "no_profiles"
	case errors.Is(err, rtsp.ErrNoVideo):
		return "no_video"
	case errors.Is(err, rtsp.ErrBasicOnly):
		return "basic_unencrypted"
	case errors.Is(err, onvif.ErrNotUnderstood), errors.Is(err, rtsp.ErrNotUnderstood):
		return "not_understood"
	}
	return "not_answering"
}

// hide: what the camera said that carries the password (a hostile one may repeat it) doesn't go out; it is replaced with «‹hidden›».
func (r *Result) hide(keyName string) {
	if keyName == "" {
		return
	}
	fetches := func(s string) bool { return s == keyName || len(keyName) >= 4 && strings.Contains(s, keyName) }
	for _, x := range []*string{&r.Vendor, &r.Model, &r.Version, &r.Serial, &r.Chosen, &r.Codec} {
		if fetches(*x) {
			*x = "‹hidden›"
		}
	}
	for i := range r.Profiles {
		for _, x := range []*string{&r.Profiles[i].Token, &r.Profiles[i].Name, &r.Profiles[i].Codec} {
			if fetches(*x) {
				*x = "‹hidden›"
			}
		}
	}
}
