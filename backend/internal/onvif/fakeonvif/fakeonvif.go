// Package fakeonvif is a fake ONVIF camera for tests: it answers the read-only operations, checks the WS-Security digest and
// notes every operation requested (so it shows nobody asks for another).
package fakeonvif

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

// Profile is a video profile.
type Profile struct {
	Token, Name, Codec string
	Width, Height      int
}

// Camera is the fake camera.
type Camera struct {
	User, Password string
	Profiles       []Profile
	URI            func(host, token string) string // what GetStreamUri answers; nil: rtsp://<host>:554/<token>
	Medium         string                          // where it says the media service is; empty: the same
	Info           [4]string                       // manufacturer, model, version, serial

	srv  *httptest.Server
	mu   sync.Mutex
	asks []string
}

// New camera listening on 127.0.0.1.
func New(t testing.TB, c *Camera) *Camera {
	c.srv = httptest.NewServer(http.HandlerFunc(c.serve))
	t.Cleanup(c.srv.Close)
	return c
}

// Dir: «127.0.0.1:port».
func (c *Camera) Dir() string { return strings.TrimPrefix(c.srv.URL, "http://") }

// Requested: the operations requested, in order.
func (c *Camera) Requested() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string{}, c.asks...)
}

var (
	operations = regexp.MustCompile(`<(?:\w+:)?Body[^>]*>\s*<(?:\w+:)?(\w+)`)
	field      = func(n string) *regexp.Regexp { return regexp.MustCompile(`<(?:\w+:)?` + n + `(?:\s[^>]*)?>([^<]*)<`) }
)

func (c *Camera) serve(w http.ResponseWriter, r *http.Request) {
	d, _ := io.ReadAll(r.Body)
	m := operations.FindSubmatch(d)
	if m == nil {
		http.Error(w, "not SOAP", 400)
		return
	}
	op := string(m[1])
	c.mu.Lock()
	c.asks = append(c.asks, op)
	c.mu.Unlock()
	w.Header().Set("Content-Type", "application/soap+xml")
	if op != "GetSystemDateAndTime" && !c.authentic(string(d)) {
		w.WriteHeader(400)
		fmt.Fprint(w, over(`<s:Fault><s:Code><s:Value>s:Sender</s:Value><s:Subcode><s:Value>ter:NotAuthorized</s:Value></s:Subcode></s:Code></s:Fault>`))
		return
	}
	host, _, _ := strings.Cut(c.Dir(), ":")
	switch op {
	case "GetSystemDateAndTime":
		fmt.Fprint(w, over(`<tds:GetSystemDateAndTimeResponse><tds:SystemDateAndTime><tt:UTCDateTime><tt:Time><tt:Hour>12</tt:Hour><tt:Minute>0</tt:Minute><tt:Second>0</tt:Second></tt:Time><tt:Date><tt:Year>2026</tt:Year><tt:Month>6</tt:Month><tt:Day>1</tt:Day></tt:Date></tt:UTCDateTime></tds:SystemDateAndTime></tds:GetSystemDateAndTimeResponse>`))
	case "GetDeviceInformation":
		fmt.Fprintf(w, over(`<tds:GetDeviceInformationResponse><tds:Manufacturer>%s</tds:Manufacturer><tds:Model>%s</tds:Model><tds:FirmwareVersion>%s</tds:FirmwareVersion><tds:SerialNumber>%s</tds:SerialNumber><tds:HardwareId>x</tds:HardwareId></tds:GetDeviceInformationResponse>`), esc(c.Info[0]), esc(c.Info[1]), esc(c.Info[2]), esc(c.Info[3]))
	case "GetServices":
		medium := c.Medium
		if medium == "" {
			medium = c.srv.URL + "/onvif/media_service"
		}
		fmt.Fprintf(w, over(`<tds:GetServicesResponse><tds:Service><tds:Namespace>http://www.onvif.org/ver10/device/wsdl</tds:Namespace><tds:XAddr>%s/onvif/device_service</tds:XAddr></tds:Service><tds:Service><tds:Namespace>http://www.onvif.org/ver10/media/wsdl</tds:Namespace><tds:XAddr>%s</tds:XAddr></tds:Service></tds:GetServicesResponse>`), c.srv.URL, esc(medium))
	case "GetProfiles":
		var b strings.Builder
		for _, p := range c.Profiles {
			fmt.Fprintf(&b, `<trt:Profiles token="%s"><tt:Name>%s</tt:Name><tt:VideoEncoderConfiguration><tt:Encoding>%s</tt:Encoding><tt:Resolution><tt:Width>%d</tt:Width><tt:Height>%d</tt:Height></tt:Resolution></tt:VideoEncoderConfiguration></trt:Profiles>`, esc(p.Token), esc(p.Name), esc(p.Codec), p.Width, p.Height)
		}
		fmt.Fprint(w, over(`<trt:GetProfilesResponse>`+b.String()+`</trt:GetProfilesResponse>`))
	case "GetStreamUri":
		token := ""
		if x := field("ProfileToken").FindSubmatch(d); x != nil {
			token = string(x[1])
		}
		u := fmt.Sprintf("rtsp://%s:554/%s", host, token)
		if c.URI != nil {
			u = c.URI(host, token)
		}
		fmt.Fprintf(w, over(`<trt:GetStreamUriResponse><trt:MediaUri><tt:Uri>%s</tt:Uri></trt:MediaUri></trt:GetStreamUriResponse>`), esc(u))
	default:
		w.WriteHeader(400)
		fmt.Fprint(w, over(`<s:Fault><s:Code><s:Value>s:Sender</s:Value></s:Code></s:Fault>`))
	}
}

// authentic: the UsernameToken with PasswordDigest = base64(sha1(nonce + created + password)).
func (c *Camera) authentic(d string) bool {
	u, dig, nonce, created := field("Username").FindStringSubmatch(d), field("Password").FindStringSubmatch(d), field("Nonce").FindStringSubmatch(d), field("Created").FindStringSubmatch(d)
	if u == nil || dig == nil || nonce == nil || created == nil || u[1] != c.User {
		return false
	}
	n, err := base64.StdEncoding.DecodeString(nonce[1])
	if err != nil {
		return false
	}
	h := sha1.Sum(append(append(n, created[1]...), c.Password...))
	return base64.StdEncoding.EncodeToString(h[:]) == dig[1]
}

func esc(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func over(body string) string {
	return `<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tds="http://www.onvif.org/ver10/device/wsdl" xmlns:trt="http://www.onvif.org/ver10/media/wsdl" xmlns:tt="http://www.onvif.org/ver10/schema" xmlns:ter="http://www.onvif.org/ver10/error"><s:Body>` + body + `</s:Body></s:Envelope>`
}
