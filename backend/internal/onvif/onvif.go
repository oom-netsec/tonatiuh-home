// Package onvif lee una cámara ONVIF (Profile S): sus datos, sus perfiles y la URL RTSP de uno. Solo las operaciones de
// contrato/camaras.yaml, todas de lectura: no sabe armar otra. Ninguna mueve, configura ni toca usuarios de la cámara.
package onvif

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/logging"
)

// Operaciones que se le piden, por servicio. Una prueba las compara con contrato/camaras.yaml.
var Operations = map[string][]string{
	"device": {"GetSystemDateAndTime", "GetDeviceInformation", "GetServices"},
	"medium": {"GetProfiles", "GetStreamUri"},
}

// Errores que se distinguen (para decir por qué en «probar»).
var (
	ErrCredential    = errors.New("la cámara no aceptó el usuario o la contraseña")
	ErrOtherAddress  = errors.New("la cámara dio una dirección que no es la suya")
	ErrNotUnderstood = errors.New("la cámara contestó algo que no se entiende")
	ErrNoProfiles    = errors.New("la cámara no tiene perfiles de video")
)

const maxResponse = 1 << 20

// Cliente de una cámara. Solo habla con IP:Puerto (y con el servicio de medios si está en la misma IP).
type Client struct {
	IP       string
	Port     int // 0 = 80
	User     string
	Password logging.Secret
	H        *http.Client
	Now      func() time.Time
	Ports    []int // además del suyo: donde puede estar el servicio de medios y el video; nulo = 554 y 322 (RTSP y RTSPS)

	mu     sync.Mutex
	skew   *time.Duration // hora de la cámara menos la nuestra: el resumen WS-Security lleva la suya
	medium string
}

// Info de la cámara.
type Info struct{ Vendor, Model, Version, Serial string }

// Perfil de video.
type Profile struct {
	Token, Name, Codec string
	Width, Height      int
}

func (c *Client) base() string {
	return "http://" + net.JoinHostPort(c.IP, strconv.Itoa(orCmp(c.Port, 80)))
}

func orCmp(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}

// Info: fabricante, modelo, versión y serie.
func (c *Client) Info(ctx context.Context) (Info, error) {
	var r struct {
		X struct {
			Vendor  string `xml:"Manufacturer"`
			Model   string `xml:"Model"`
			Version string `xml:"FirmwareVersion"`
			Serial  string `xml:"SerialNumber"`
		} `xml:"Body>GetDeviceInformationResponse"`
	}
	err := c.ask(ctx, "device", c.base()+"/onvif/device_service", "GetDeviceInformation", `<tds:GetDeviceInformation/>`, &r)
	x := r.X
	return Info{clean(x.Vendor), clean(x.Model), clean(x.Version), clean(x.Serial)}, err
}

// Perfiles de video.
func (c *Client) Profiles(ctx context.Context) ([]Profile, error) {
	m, err := c.mediaService(ctx)
	if err != nil {
		return nil, err
	}
	var r struct {
		L []struct {
			Token  string `xml:"token,attr"`
			Name   string `xml:"Name"`
			Codec  string `xml:"VideoEncoderConfiguration>Encoding"`
			Width  int    `xml:"VideoEncoderConfiguration>Resolution>Width"`
			Height int    `xml:"VideoEncoderConfiguration>Resolution>Height"`
		} `xml:"Body>GetProfilesResponse>Profiles"`
	}
	if err := c.ask(ctx, "medium", m, "GetProfiles", `<trt:GetProfiles/>`, &r); err != nil {
		return nil, err
	}
	var l []Profile
	for _, x := range r.L {
		if x.Token != "" {
			l = append(l, Profile{clean(x.Token), clean(x.Name), clean(x.Codec), x.Width, x.Height})
		}
	}
	if len(l) == 0 {
		return nil, ErrNoProfiles
	}
	return l, nil
}

// Elegir el pedido, o si no se pide, el de menor resolución (el que pesa menos, como hoy el subtipo 1 de Dahua).
func Choose(l []Profile, req *string) (Profile, bool) {
	if req != nil {
		i := slices.IndexFunc(l, func(p Profile) bool { return p.Token == *req })
		if i < 0 {
			return Profile{}, false
		}
		return l[i], true
	}
	if len(l) == 0 {
		return Profile{}, false
	}
	return slices.MinFunc(l, func(a, b Profile) int { return a.Width*a.Height - b.Width*b.Height }), true
}

// URI RTSP del perfil, sin usuario ni contraseña. Solo rtsp o rtsps, y solo a la IP de la cámara: si dice otra, se descarta.
func (c *Client) URI(ctx context.Context, token string) (string, error) {
	m, err := c.mediaService(ctx)
	if err != nil {
		return "", err
	}
	var r struct {
		URI string `xml:"Body>GetStreamUriResponse>MediaUri>Uri"`
	}
	body := `<trt:GetStreamUri><trt:StreamSetup><tt:Stream>RTP-Unicast</tt:Stream><tt:Transport><tt:Protocol>RTSP</tt:Protocol></tt:Transport></trt:StreamSetup><trt:ProfileToken>` + escape(token) + `</trt:ProfileToken></trt:GetStreamUri>`
	if err := c.ask(ctx, "medium", m, "GetStreamUri", body, &r); err != nil {
		return "", err
	}
	u, err := url.Parse(strings.TrimSpace(r.URI))
	if err != nil || (u.Scheme != "rtsp" && u.Scheme != "rtsps") || u.User != nil || u.Hostname() != c.IP || u.Fragment != "" || u.RawFragment != "" ||
		strings.Contains(r.URI, "#") || !c.allowed(u, map[string]int{"rtsp": 554, "rtsps": 322}[u.Scheme]) {
		return "", ErrOtherAddress
	}
	return u.String(), nil
}

// permitido: el puerto de u (o el de su esquema) es el de la cámara o uno de la lista.
func (c *Client) allowed(u *url.URL, always int) bool {
	p := always
	if u.Port() != "" {
		n, err := strconv.Atoi(u.Port())
		if err != nil {
			return false
		}
		p = n
	}
	l := c.Ports
	if l == nil {
		l = []int{554, 322}
	}
	return p == orCmp(c.Port, 80) || slices.Contains(l, p)
}

// servicioMedios: dónde está, según GetServices; tiene que ser la misma IP (el puerto puede ser otro).
func (c *Client) mediaService(ctx context.Context) (string, error) {
	c.mu.Lock()
	m := c.medium
	c.mu.Unlock()
	if m != "" {
		return m, nil
	}
	var r struct {
		L []struct {
			NS    string `xml:"Namespace"`
			XAddr string `xml:"XAddr"`
		} `xml:"Body>GetServicesResponse>Service"`
	}
	if err := c.ask(ctx, "device", c.base()+"/onvif/device_service", "GetServices", `<tds:GetServices><tds:IncludeCapability>false</tds:IncludeCapability></tds:GetServices>`, &r); err != nil {
		return "", err
	}
	for _, s := range r.L {
		if strings.TrimSpace(s.NS) != "http://www.onvif.org/ver10/media/wsdl" {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(s.XAddr))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() != c.IP || !c.allowed(u, map[string]int{"http": 80, "https": 443}[u.Scheme]) {
			return "", ErrOtherAddress
		}
		c.mu.Lock()
		c.medium = u.String()
		c.mu.Unlock()
		return u.String(), nil
	}
	return "", ErrNoProfiles
}

// hora de la cámara (sin contraseña): el resumen WS-Security se calcula con ella.
func (c *Client) hour(ctx context.Context) (time.Time, error) {
	c.mu.Lock()
	d := c.skew
	c.mu.Unlock()
	if d != nil {
		return c.Now().Add(*d), nil
	}
	var r struct {
		T struct {
			Hour   int `xml:"Time>Hour"`
			Minute int `xml:"Time>Minute"`
			Second int `xml:"Time>Second"`
			Year   int `xml:"Date>Year"`
			Month  int `xml:"Date>Month"`
			Day    int `xml:"Date>Day"`
		} `xml:"Body>GetSystemDateAndTimeResponse>SystemDateAndTime>UTCDateTime"`
	}
	x := time.Duration(0)
	if err := c.ask(ctx, "device", c.base()+"/onvif/device_service", "GetSystemDateAndTime", `<tds:GetSystemDateAndTime/>`, &r); err == nil && r.T.Year > 2000 {
		x = time.Date(r.T.Year, time.Month(r.T.Month), r.T.Day, r.T.Hour, r.T.Minute, r.T.Second, 0, time.UTC).Sub(c.Now())
	} else if err != nil && !errors.Is(err, ErrNotUnderstood) {
		return time.Time{}, err
	}
	c.mu.Lock()
	c.skew = &x
	c.mu.Unlock()
	return c.Now().Add(x), nil
}

// pedir una operación de la lista. Todo lo demás es un error de programación.
func (c *Client) ask(ctx context.Context, service, destination, op, body string, r any) error {
	if !slices.Contains(Operations[service], op) {
		panic("onvif: " + service + "/" + op + " no está en camaras.yaml")
	}
	security := ""
	if op != "GetSystemDateAndTime" {
		t, err := c.hour(ctx)
		if err != nil {
			return err
		}
		nonce := make([]byte, 16)
		_, _ = rand.Read(nonce)
		created := t.UTC().Format("2006-01-02T15:04:05Z")
		h := sha1.Sum(append(append(slices.Clone(nonce), created...), c.Password.Value()...))
		security = `<s:Header><wsse:Security s:mustUnderstand="1" xmlns:wsse="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd" xmlns:wsu="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd"><wsse:UsernameToken><wsse:Username>` +
			escape(c.User) + `</wsse:Username><wsse:Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">` +
			base64.StdEncoding.EncodeToString(h[:]) + `</wsse:Password><wsse:Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">` +
			base64.StdEncoding.EncodeToString(nonce) + `</wsse:Nonce><wsu:Created>` + created + `</wsu:Created></wsse:UsernameToken></wsse:Security></s:Header>`
	}
	over := `<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tds="http://www.onvif.org/ver10/device/wsdl" xmlns:trt="http://www.onvif.org/ver10/media/wsdl" xmlns:tt="http://www.onvif.org/ver10/schema">` +
		security + `<s:Body>` + body + `</s:Body></s:Envelope>`
	q, err := http.NewRequestWithContext(ctx, http.MethodPost, destination, strings.NewReader(over))
	if err != nil {
		return ErrNotUnderstood
	}
	q.Header.Set("Content-Type", `application/soap+xml; charset=utf-8`)
	w, err := c.H.Do(q)
	if err != nil {
		return fmt.Errorf("la cámara no contesta: %w", noURL(err))
	}
	defer w.Body.Close()
	d, err := io.ReadAll(io.LimitReader(w.Body, maxResponse+1))
	if err != nil || len(d) > maxResponse {
		return ErrNotUnderstood
	}
	if w.StatusCode == http.StatusUnauthorized || bytes.Contains(d, []byte("NotAuthorized")) {
		return ErrCredential
	}
	if w.StatusCode != http.StatusOK || xml.Unmarshal(d, r) != nil {
		return ErrNotUnderstood
	}
	return nil
}

// sinURL: un error de red sin la URL (no lleva contraseña, pero tampoco hace falta repetirla).
func noURL(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// limpio: lo que dice la cámara, sin controles y acotado.
func clean(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, strings.TrimSpace(s))
	if r := []rune(s); len(r) > 100 { // por runas: nunca se parte un carácter
		s = string(r[:100])
	}
	return s
}
