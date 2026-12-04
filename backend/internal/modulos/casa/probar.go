package casa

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

	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/onvif"
	"tonatiuh/backend/internal/registro"
	"tonatiuh/backend/internal/rtsp"
)

// TopeProbar: lo más que tarda una prueba, todo junto.
const TopeProbar = 10 * time.Second

// PuertosProbar: a los que se habla al probar, además del que venga en el pedido (contrato 1.13).
var PuertosProbar = []int{80, 443, 554, 8000, 8080}

// Prueba de una cámara antes de darla de alta. La contraseña no se guarda.
type Prueba struct {
	IP         string  `json:"ip"`
	Tipo       string  `json:"tipo"` // onvif | rtsp
	Puerto     int     `json:"puerto,omitempty"`
	Ruta       *string `json:"ruta,omitempty"`
	Perfil     *string `json:"perfil,omitempty"`
	Usuario    string  `json:"usuario"`
	Contrasena string  `json:"contrasena"` // texto, no registro.Secreto: tiene que llegar al recolector (ese se oculta al pasar a JSON)
}

// PerfilPrueba de una cámara ONVIF.
type PerfilPrueba struct {
	Token  string `json:"token"`
	Nombre string `json:"nombre"`
	Ancho  int    `json:"ancho"`
	Alto   int    `json:"alto"`
	Codec  string `json:"codec"`
}

// Resultado: Motivo es la clave de por qué no (camara.prueba.<motivo>); vacío si hay video.
type Resultado struct {
	OK         bool           `json:"ok"`
	Motivo     string         `json:"motivo"`
	Fabricante string         `json:"fabricante"`
	Modelo     string         `json:"modelo"`
	Version    string         `json:"version"`
	Serie      string         `json:"serie"`
	Perfiles   []PerfilPrueba `json:"perfiles"`
	Elegido    string         `json:"elegido"`
	Codec      string         `json:"codec"`
	Basica     bool           `json:"basica"` // pidió Basic: el usuario y la contraseña viajan sin cifrar por la LAN
}

// Probar lee una vez lo mismo que se leería después: solo a ip y solo a esos puertos. Nunca regresa la URL ni la contraseña.
func Probar(ctx context.Context, p Prueba, puertos []int) (r Resultado) {
	ctx, fin := context.WithTimeout(ctx, TopeProbar)
	defer fin()
	r = Resultado{Perfiles: []PerfilPrueba{}}
	defer func() { r.ocultar(p.Contrasena) }()
	ip, err := netip.ParseAddr(p.IP)
	if err != nil || !ip.Is4() || p.Usuario == "" || len(p.Usuario) > 64 || strings.ContainsAny(p.Usuario, "\"\\\r\n") || len(p.Contrasena) > 128 ||
		(p.Tipo != "onvif" && p.Tipo != "rtsp") || (p.Tipo == "rtsp" && (p.Ruta == nil || !inventario.RutaRTSP.MatchString(*p.Ruta) || inventario.RutaConClave(*p.Ruta))) {
		r.Motivo = "no_entiendo"
		return r
	}
	permitido := func(n int) bool { return slices.Contains(puertos, n) }
	var uri string
	if p.Tipo == "rtsp" {
		puerto := p.Puerto
		if puerto == 0 {
			puerto = 554
		}
		if !permitido(puerto) {
			r.Motivo = "otra_direccion"
			return r
		}
		uri = "rtsp://" + net.JoinHostPort(p.IP, strconv.Itoa(puerto)) + *p.Ruta
	} else {
		puerto := p.Puerto
		if puerto == 0 {
			puerto = 80
		}
		if !permitido(puerto) {
			r.Motivo = "otra_direccion"
			return r
		}
		c := &onvif.Cliente{IP: p.IP, Puerto: puerto, Usuario: p.Usuario, Contrasena: registro.Secreto(p.Contrasena), Ahora: time.Now, Puertos: puertos,
			H: &http.Client{Timeout: TopeProbar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
		if i, err := c.Info(ctx); err == nil {
			r.Fabricante, r.Modelo, r.Version, r.Serie = i.Fabricante, i.Modelo, i.Version, i.Serie
		} else {
			r.Motivo = motivo(err)
			return r
		}
		l, err := c.Perfiles(ctx)
		if err != nil {
			r.Motivo = motivo(err)
			return r
		}
		for _, x := range l {
			r.Perfiles = append(r.Perfiles, PerfilPrueba{x.Token, x.Nombre, x.Ancho, x.Alto, x.Codec})
		}
		elegido, ok := onvif.Elegir(l, p.Perfil)
		if !ok {
			r.Motivo = "sin_perfiles"
			return r
		}
		r.Elegido = elegido.Token
		if uri, err = c.URI(ctx, elegido.Token); err != nil {
			r.Motivo = motivo(err)
			return r
		}
		u, _ := url.Parse(uri)
		n, _ := strconv.Atoi(cmpPuerto(u))
		if !permitido(n) {
			r.Motivo = "otra_direccion"
			return r
		}
	}
	d, err := rtsp.Describir(ctx, uri, p.Usuario, p.Contrasena)
	r.Basica = d.Basica
	if err != nil {
		r.Motivo = motivo(err)
		return r
	}
	r.OK, r.Codec = true, d.Codec
	return r
}

func cmpPuerto(u *url.URL) string {
	if u.Port() != "" {
		return u.Port()
	}
	return map[string]string{"rtsp": "554", "rtsps": "322"}[u.Scheme]
}

// motivo: la clave de por qué no, sin nada de la cámara (ni su URL ni la contraseña).
func motivo(err error) string {
	switch {
	case errors.Is(err, onvif.ErrCredencial), errors.Is(err, rtsp.ErrCredencial):
		return "credencial"
	case errors.Is(err, onvif.ErrOtraDireccion):
		return "otra_direccion"
	case errors.Is(err, onvif.ErrSinPerfiles):
		return "sin_perfiles"
	case errors.Is(err, rtsp.ErrSinVideo):
		return "sin_video"
	case errors.Is(err, rtsp.ErrSoloBasic):
		return "basic_sin_cifrar"
	case errors.Is(err, onvif.ErrNoEntiendo), errors.Is(err, rtsp.ErrNoEntiendo):
		return "no_entiendo"
	}
	return "no_contesta"
}

// ocultar: lo que dijo la cámara y trae la contraseña (una hostil puede repetirla) no sale; se cambia por «‹oculto›».
func (r *Resultado) ocultar(clave string) {
	if clave == "" {
		return
	}
	trae := func(s string) bool { return s == clave || len(clave) >= 4 && strings.Contains(s, clave) }
	for _, x := range []*string{&r.Fabricante, &r.Modelo, &r.Version, &r.Serie, &r.Elegido, &r.Codec} {
		if trae(*x) {
			*x = "‹oculto›"
		}
	}
	for i := range r.Perfiles {
		for _, x := range []*string{&r.Perfiles[i].Token, &r.Perfiles[i].Nombre, &r.Perfiles[i].Codec} {
			if trae(*x) {
				*x = "‹oculto›"
			}
		}
	}
}
