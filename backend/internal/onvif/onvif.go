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

	"tonatiuh/backend/internal/registro"
)

// Operaciones que se le piden, por servicio. Una prueba las compara con contrato/camaras.yaml.
var Operaciones = map[string][]string{
	"device": {"GetSystemDateAndTime", "GetDeviceInformation", "GetServices"},
	"media":  {"GetProfiles", "GetStreamUri"},
}

// Errores que se distinguen (para decir por qué en «probar»).
var (
	ErrCredencial    = errors.New("la cámara no aceptó el usuario o la contraseña")
	ErrOtraDireccion = errors.New("la cámara dio una dirección que no es la suya")
	ErrNoEntiendo    = errors.New("la cámara contestó algo que no se entiende")
	ErrSinPerfiles   = errors.New("la cámara no tiene perfiles de video")
)

const maxRespuesta = 1 << 20

// Cliente de una cámara. Solo habla con IP:Puerto (y con el servicio de medios si está en la misma IP).
type Cliente struct {
	IP         string
	Puerto     int // 0 = 80
	Usuario    string
	Contrasena registro.Secreto
	H          *http.Client
	Ahora      func() time.Time
	Puertos    []int // además del suyo: donde puede estar el servicio de medios y el video; nulo = 554 y 322 (RTSP y RTSPS)

	mu      sync.Mutex
	desfase *time.Duration // hora de la cámara menos la nuestra: el resumen WS-Security lleva la suya
	media   string
}

// Info de la cámara.
type Info struct{ Fabricante, Modelo, Version, Serie string }

// Perfil de video.
type Perfil struct {
	Token, Nombre, Codec string
	Ancho, Alto          int
}

func (c *Cliente) base() string {
	return "http://" + net.JoinHostPort(c.IP, strconv.Itoa(cmpOr(c.Puerto, 80)))
}

func cmpOr(a, b int) int {
	if a != 0 {
		return a
	}
	return b
}

// Info: fabricante, modelo, versión y serie.
func (c *Cliente) Info(ctx context.Context) (Info, error) {
	var r struct {
		X struct {
			Fabricante string `xml:"Manufacturer"`
			Modelo     string `xml:"Model"`
			Version    string `xml:"FirmwareVersion"`
			Serie      string `xml:"SerialNumber"`
		} `xml:"Body>GetDeviceInformationResponse"`
	}
	err := c.pedir(ctx, "device", c.base()+"/onvif/device_service", "GetDeviceInformation", `<tds:GetDeviceInformation/>`, &r)
	x := r.X
	return Info{limpio(x.Fabricante), limpio(x.Modelo), limpio(x.Version), limpio(x.Serie)}, err
}

// Perfiles de video.
func (c *Cliente) Perfiles(ctx context.Context) ([]Perfil, error) {
	m, err := c.servicioMedios(ctx)
	if err != nil {
		return nil, err
	}
	var r struct {
		L []struct {
			Token  string `xml:"token,attr"`
			Nombre string `xml:"Name"`
			Codec  string `xml:"VideoEncoderConfiguration>Encoding"`
			Ancho  int    `xml:"VideoEncoderConfiguration>Resolution>Width"`
			Alto   int    `xml:"VideoEncoderConfiguration>Resolution>Height"`
		} `xml:"Body>GetProfilesResponse>Profiles"`
	}
	if err := c.pedir(ctx, "media", m, "GetProfiles", `<trt:GetProfiles/>`, &r); err != nil {
		return nil, err
	}
	var l []Perfil
	for _, x := range r.L {
		if x.Token != "" {
			l = append(l, Perfil{limpio(x.Token), limpio(x.Nombre), limpio(x.Codec), x.Ancho, x.Alto})
		}
	}
	if len(l) == 0 {
		return nil, ErrSinPerfiles
	}
	return l, nil
}

// Elegir el pedido, o si no se pide, el de menor resolución (el que pesa menos, como hoy el subtipo 1 de Dahua).
func Elegir(l []Perfil, pedido *string) (Perfil, bool) {
	if pedido != nil {
		i := slices.IndexFunc(l, func(p Perfil) bool { return p.Token == *pedido })
		if i < 0 {
			return Perfil{}, false
		}
		return l[i], true
	}
	if len(l) == 0 {
		return Perfil{}, false
	}
	return slices.MinFunc(l, func(a, b Perfil) int { return a.Ancho*a.Alto - b.Ancho*b.Alto }), true
}

// URI RTSP del perfil, sin usuario ni contraseña. Solo rtsp o rtsps, y solo a la IP de la cámara: si dice otra, se descarta.
func (c *Cliente) URI(ctx context.Context, token string) (string, error) {
	m, err := c.servicioMedios(ctx)
	if err != nil {
		return "", err
	}
	var r struct {
		URI string `xml:"Body>GetStreamUriResponse>MediaUri>Uri"`
	}
	cuerpo := `<trt:GetStreamUri><trt:StreamSetup><tt:Stream>RTP-Unicast</tt:Stream><tt:Transport><tt:Protocol>RTSP</tt:Protocol></tt:Transport></trt:StreamSetup><trt:ProfileToken>` + escapar(token) + `</trt:ProfileToken></trt:GetStreamUri>`
	if err := c.pedir(ctx, "media", m, "GetStreamUri", cuerpo, &r); err != nil {
		return "", err
	}
	u, err := url.Parse(strings.TrimSpace(r.URI))
	if err != nil || (u.Scheme != "rtsp" && u.Scheme != "rtsps") || u.User != nil || u.Hostname() != c.IP || u.Fragment != "" || u.RawFragment != "" ||
		strings.Contains(r.URI, "#") || !c.permitido(u, map[string]int{"rtsp": 554, "rtsps": 322}[u.Scheme]) {
		return "", ErrOtraDireccion
	}
	return u.String(), nil
}

// permitido: el puerto de u (o el de su esquema) es el de la cámara o uno de la lista.
func (c *Cliente) permitido(u *url.URL, siempre int) bool {
	p := siempre
	if u.Port() != "" {
		n, err := strconv.Atoi(u.Port())
		if err != nil {
			return false
		}
		p = n
	}
	l := c.Puertos
	if l == nil {
		l = []int{554, 322}
	}
	return p == cmpOr(c.Puerto, 80) || slices.Contains(l, p)
}

// servicioMedios: dónde está, según GetServices; tiene que ser la misma IP (el puerto puede ser otro).
func (c *Cliente) servicioMedios(ctx context.Context) (string, error) {
	c.mu.Lock()
	m := c.media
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
	if err := c.pedir(ctx, "device", c.base()+"/onvif/device_service", "GetServices", `<tds:GetServices><tds:IncludeCapability>false</tds:IncludeCapability></tds:GetServices>`, &r); err != nil {
		return "", err
	}
	for _, s := range r.L {
		if strings.TrimSpace(s.NS) != "http://www.onvif.org/ver10/media/wsdl" {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(s.XAddr))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Hostname() != c.IP || !c.permitido(u, map[string]int{"http": 80, "https": 443}[u.Scheme]) {
			return "", ErrOtraDireccion
		}
		c.mu.Lock()
		c.media = u.String()
		c.mu.Unlock()
		return u.String(), nil
	}
	return "", ErrSinPerfiles
}

// hora de la cámara (sin contraseña): el resumen WS-Security se calcula con ella.
func (c *Cliente) hora(ctx context.Context) (time.Time, error) {
	c.mu.Lock()
	d := c.desfase
	c.mu.Unlock()
	if d != nil {
		return c.Ahora().Add(*d), nil
	}
	var r struct {
		T struct {
			Hora    int `xml:"Time>Hour"`
			Minuto  int `xml:"Time>Minute"`
			Segundo int `xml:"Time>Second"`
			Anio    int `xml:"Date>Year"`
			Mes     int `xml:"Date>Month"`
			Dia     int `xml:"Date>Day"`
		} `xml:"Body>GetSystemDateAndTimeResponse>SystemDateAndTime>UTCDateTime"`
	}
	x := time.Duration(0)
	if err := c.pedir(ctx, "device", c.base()+"/onvif/device_service", "GetSystemDateAndTime", `<tds:GetSystemDateAndTime/>`, &r); err == nil && r.T.Anio > 2000 {
		x = time.Date(r.T.Anio, time.Month(r.T.Mes), r.T.Dia, r.T.Hora, r.T.Minuto, r.T.Segundo, 0, time.UTC).Sub(c.Ahora())
	} else if err != nil && !errors.Is(err, ErrNoEntiendo) {
		return time.Time{}, err
	}
	c.mu.Lock()
	c.desfase = &x
	c.mu.Unlock()
	return c.Ahora().Add(x), nil
}

// pedir una operación de la lista. Todo lo demás es un error de programación.
func (c *Cliente) pedir(ctx context.Context, servicio, destino, op, cuerpo string, r any) error {
	if !slices.Contains(Operaciones[servicio], op) {
		panic("onvif: " + servicio + "/" + op + " no está en camaras.yaml")
	}
	seguridad := ""
	if op != "GetSystemDateAndTime" {
		t, err := c.hora(ctx)
		if err != nil {
			return err
		}
		nonce := make([]byte, 16)
		_, _ = rand.Read(nonce)
		creado := t.UTC().Format("2006-01-02T15:04:05Z")
		h := sha1.Sum(append(append(slices.Clone(nonce), creado...), c.Contrasena.Valor()...))
		seguridad = `<s:Header><wsse:Security s:mustUnderstand="1" xmlns:wsse="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-secext-1.0.xsd" xmlns:wsu="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-wssecurity-utility-1.0.xsd"><wsse:UsernameToken><wsse:Username>` +
			escapar(c.Usuario) + `</wsse:Username><wsse:Password Type="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-username-token-profile-1.0#PasswordDigest">` +
			base64.StdEncoding.EncodeToString(h[:]) + `</wsse:Password><wsse:Nonce EncodingType="http://docs.oasis-open.org/wss/2004/01/oasis-200401-wss-soap-message-security-1.0#Base64Binary">` +
			base64.StdEncoding.EncodeToString(nonce) + `</wsse:Nonce><wsu:Created>` + creado + `</wsu:Created></wsse:UsernameToken></wsse:Security></s:Header>`
	}
	sobre := `<?xml version="1.0" encoding="UTF-8"?><s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:tds="http://www.onvif.org/ver10/device/wsdl" xmlns:trt="http://www.onvif.org/ver10/media/wsdl" xmlns:tt="http://www.onvif.org/ver10/schema">` +
		seguridad + `<s:Body>` + cuerpo + `</s:Body></s:Envelope>`
	q, err := http.NewRequestWithContext(ctx, http.MethodPost, destino, strings.NewReader(sobre))
	if err != nil {
		return ErrNoEntiendo
	}
	q.Header.Set("Content-Type", `application/soap+xml; charset=utf-8`)
	w, err := c.H.Do(q)
	if err != nil {
		return fmt.Errorf("la cámara no contesta: %w", sinURL(err))
	}
	defer w.Body.Close()
	d, err := io.ReadAll(io.LimitReader(w.Body, maxRespuesta+1))
	if err != nil || len(d) > maxRespuesta {
		return ErrNoEntiendo
	}
	if w.StatusCode == http.StatusUnauthorized || bytes.Contains(d, []byte("NotAuthorized")) {
		return ErrCredencial
	}
	if w.StatusCode != http.StatusOK || xml.Unmarshal(d, r) != nil {
		return ErrNoEntiendo
	}
	return nil
}

// sinURL: un error de red sin la URL (no lleva contraseña, pero tampoco hace falta repetirla).
func sinURL(err error) error {
	var u *url.Error
	if errors.As(err, &u) {
		return u.Err
	}
	return err
}

func escapar(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// limpio: lo que dice la cámara, sin controles y acotado.
func limpio(s string) string {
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
