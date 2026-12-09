package home

import (
	"context"
	"errors"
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

// TopeProbar: lo más que tarda una prueba, todo junto.
const TestLimit = 10 * time.Second

// PuertosProbar: a los que se habla al probar, además del que venga en el pedido.
var TestPorts = []int{80, 443, 554, 8000, 8080}

// Prueba de una cámara antes de darla de alta. La contraseña no se guarda.
type Test struct {
	IP       string  `json:"ip"`
	Type     string  `json:"tipo"` // onvif | rtsp
	Port     int     `json:"puerto,omitempty"`
	Path     *string `json:"ruta,omitempty"`
	Profile  *string `json:"perfil,omitempty"`
	User     string  `json:"usuario"`
	Password string  `json:"contrasena"` // texto, no registro.Secreto: tiene que llegar al recolector (ese se oculta al pasar a JSON)
}

// PerfilPrueba de una cámara ONVIF.
type TestProfile struct {
	Token  string `json:"token"`
	Name   string `json:"nombre"`
	Width  int    `json:"ancho"`
	Height int    `json:"alto"`
	Codec  string `json:"codec"`
}

// Resultado: Motivo es la clave de por qué no (camara.prueba.<motivo>); vacío si hay video.
type Result struct {
	OK       bool          `json:"ok"`
	Reason   string        `json:"motivo"`
	Vendor   string        `json:"fabricante"`
	Model    string        `json:"modelo"`
	Version  string        `json:"version"`
	Serial   string        `json:"serie"`
	Profiles []TestProfile `json:"perfiles"`
	Chosen   string        `json:"elegido"`
	Codec    string        `json:"codec"`
	Basic    bool          `json:"basica"` // pidió Basic: el usuario y la contraseña viajan sin cifrar por la LAN
}

// Probar lee una vez lo mismo que se leería después: solo a ip y solo a esos puertos. Nunca regresa la URL ni la contraseña.
func RunTest(ctx context.Context, p Test, ports []int) (r Result) {
	ctx, end := context.WithTimeout(ctx, TestLimit)
	defer end()
	r = Result{Profiles: []TestProfile{}}
	defer func() { r.hide(p.Password) }()
	ip, err := netip.ParseAddr(p.IP)
	if err != nil || !ip.Is4() || p.User == "" || len(p.User) > 64 || strings.ContainsAny(p.User, "\"\\\r\n") || len(p.Password) > 128 ||
		(p.Type != "onvif" && p.Type != "rtsp") || (p.Type == "rtsp" && (p.Path == nil || !inventory.RTSPPath.MatchString(*p.Path) || inventory.PathWithKey(*p.Path))) {
		r.Reason = "no_entiendo"
		return r
	}
	allowed := func(n int) bool { return slices.Contains(ports, n) }
	var uri string
	if p.Type == "rtsp" {
		port := p.Port
		if port == 0 {
			port = 554
		}
		if !allowed(port) {
			r.Reason = "otra_direccion"
			return r
		}
		uri = "rtsp://" + net.JoinHostPort(p.IP, strconv.Itoa(port)) + *p.Path
	} else {
		port := p.Port
		if port == 0 {
			port = 80
		}
		if !allowed(port) {
			r.Reason = "otra_direccion"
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
			r.Reason = "sin_perfiles"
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
			r.Reason = "otra_direccion"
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

func portCmp(u *url.URL) string {
	if u.Port() != "" {
		return u.Port()
	}
	return map[string]string{"rtsp": "554", "rtsps": "322"}[u.Scheme]
}

// motivo: la clave de por qué no, sin nada de la cámara (ni su URL ni la contraseña).
func reason(err error) string {
	switch {
	case errors.Is(err, onvif.ErrCredential), errors.Is(err, rtsp.ErrCredential):
		return "credencial"
	case errors.Is(err, onvif.ErrOtherAddress):
		return "otra_direccion"
	case errors.Is(err, onvif.ErrNoProfiles):
		return "sin_perfiles"
	case errors.Is(err, rtsp.ErrNoVideo):
		return "sin_video"
	case errors.Is(err, rtsp.ErrBasicOnly):
		return "basic_sin_cifrar"
	case errors.Is(err, onvif.ErrNotUnderstood), errors.Is(err, rtsp.ErrNotUnderstood):
		return "no_entiendo"
	}
	return "no_contesta"
}

// ocultar: lo que dijo la cámara y trae la contraseña (una hostil puede repetirla) no sale; se cambia por «‹oculto›».
func (r *Result) hide(keyName string) {
	if keyName == "" {
		return
	}
	fetches := func(s string) bool { return s == keyName || len(keyName) >= 4 && strings.Contains(s, keyName) }
	for _, x := range []*string{&r.Vendor, &r.Model, &r.Version, &r.Serial, &r.Chosen, &r.Codec} {
		if fetches(*x) {
			*x = "‹oculto›"
		}
	}
	for i := range r.Profiles {
		for _, x := range []*string{&r.Profiles[i].Token, &r.Profiles[i].Name, &r.Profiles[i].Codec} {
			if fetches(*x) {
				*x = "‹oculto›"
			}
		}
	}
}
