package casa

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/onvif"
	"tonatiuh/backend/internal/registro"
)

// Credencial de una cámara.
type Credencial struct {
	Usuario    string `json:"usuario"`
	Contrasena string `json:"contrasena"`
}

// Almacen guarda las contraseñas de las cámaras: un archivo 600 por equipo. Se escriben una vez y no se vuelven a mostrar.
type Almacen struct{ Carpeta string }

// Poner guarda la de un equipo.
func (a Almacen) Poner(equipo string, c Credencial) error {
	if !ids.Valido(equipo) {
		return errors.New("equipo inválido")
	}
	if err := os.MkdirAll(a.Carpeta, 0o700); err != nil {
		return err
	}
	j, err := json.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(a.Carpeta, ".nuevo-")
	if err != nil {
		return err
	}
	_, err = f.Write(j)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), filepath.Join(a.Carpeta, equipo+".json"))
}

func (a Almacen) leer(equipo string) (c Credencial, err error) {
	if !ids.Valido(equipo) {
		return c, errors.New("equipo inválido")
	}
	d, err := os.ReadFile(filepath.Join(a.Carpeta, equipo+".json"))
	if err == nil {
		err = json.Unmarshal(d, &c)
	}
	return c, err
}

// credencial de una cámara; con SinSecreto (1.16), ninguna: la guardada era para otra dirección.
func (c *Camaras) credencial(x lectura.Camara) (Credencial, error) {
	if x.SinSecreto {
		return Credencial{}, os.ErrNotExist
	}
	return c.Almacen.leer(x.Equipo)
}

// Camaras mantiene los flujos de go2rtc según el inventario (en caliente, sin desplegar) y dice cuáles contestan.
type Camaras struct {
	API     string // http://127.0.0.1:1984
	Almacen Almacen
	H       *http.Client
	Tocar   func(ctx context.Context, ip string, puerto int) (time.Duration, error)
	fuentes map[string]string // equipo → rtsp de otro go2rtc que ya tiene esa cámara (convivencia)
	mu      sync.Mutex
	puestas map[string]string // flujo → URL que ya tiene go2rtc

	muONVIF sync.Mutex
	onvif   map[string]*onvifVisto // flujo → lo último que dijo su cámara ONVIF (1.13)
}

// onvifVisto: la URL de video que dio una cámara ONVIF, sin contraseña, y con qué datos se le preguntó.
type onvifVisto struct {
	clave   string // ip|puerto|perfil|credencial: si cambia, se vuelve a preguntar
	uri     string // vacía si falló
	cuando  time.Time
	version *lectura.Version // por mandar con la siguiente lectura
}

const (
	onvifVigente   = 6 * time.Hour // como las versiones del switch
	onvifReintento = time.Minute   // una que falló se vuelve a preguntar en la siguiente lectura
)

// onvifTope: lo más que se espera a una cámara ONVIF; a todas a la vez, así una caída no frena a las demás.
var onvifTope = 8 * time.Second

var fuenteValida = regexp.MustCompile(`^rtsp://([0-9.]+:[0-9]+)/[A-Za-z0-9_.-]+$`)

// NuevasCamaras: api es «unix:/ruta/al/socket» o una URL http. fuentes (equipo → URL) son las cámaras que se piden a otro go2rtc de la LAN o de
// esta misma máquina en vez de abrirles otra conexión: sin credenciales, y el error no repite la URL por si las trae.
func NuevasCamaras(api string, a Almacen, fuentes map[string]string, h *http.Client, tocar func(context.Context, string, int) (time.Duration, error)) (*Camaras, error) {
	for e, u := range fuentes {
		m := fuenteValida.FindStringSubmatch(u)
		if !ids.Valido(e) || m == nil {
			return nil, errors.New("fuentesCamaras: va id del equipo → rtsp://IP:puerto/flujo, sin usuario ni contraseña")
		}
		if d, err := netip.ParseAddrPort(m[1]); err != nil || d.Port() == 0 || !(d.Addr().IsPrivate() || d.Addr().IsLoopback()) {
			return nil, fmt.Errorf("fuentesCamaras: la de %s no es una IP privada con puerto", e)
		}
	}
	if s, es := strings.CutPrefix(api, "unix:"); es {
		h = &http.Client{Timeout: h.Timeout, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", s)
		}}}
		api = "http://go2rtc"
	}
	return &Camaras{API: api, Almacen: a, H: h, Tocar: tocar, fuentes: fuentes}, nil
}

func fuente(c lectura.Camara, k Credencial) string {
	u := url.URL{Scheme: "rtsp", User: url.UserPassword(k.Usuario, k.Contrasena), Host: c.IP + ":554"}
	if c.Tipo == "rtsp" { // 1.13: su ruta y su puerto (sin él, 554)
		u.Host = net.JoinHostPort(c.IP, strconv.Itoa(cmp.Or(c.Puerto, 554)))
		r, err := url.Parse(c.Ruta)
		if err != nil {
			return ""
		}
		u.Path, u.RawPath, u.RawQuery = r.Path, r.RawPath, r.RawQuery
		return u.String()
	}
	if c.Tipo == "dahua" {
		u.Path, u.RawQuery = "/cam/realmonitor", fmt.Sprintf("channel=%d&subtype=1", c.Canal)
	} else {
		u.Path = "/stream2"
	}
	return u.String()
}

type flujoPuesto struct {
	Productores []struct {
		Medios []string `json:"medias"`
	} `json:"producers"`
}

// quiere dice qué flujos debe haber. Una cámara sin fuente ni contraseña no se pone. Las ONVIF se preguntan solo si preguntar (al leer,
// no en cada repaso), y solo si su URL es vieja o cambió algo; una que falla se queda sin flujo y no estorba.
func (c *Camaras) quiere(ctx context.Context, o lectura.Ordenes, preguntar bool) (map[string]string, error) {
	if preguntar {
		c.preguntarTodas(ctx, o)
	}
	r := map[string]string{}
	for _, x := range o.Camaras {
		if u := c.fuentes[x.Equipo]; u != "" && x.Tipo == "tapo" { // una fuente es una sola imagen: los canales de un DVR van directo
			r[x.Flujo] = u
		} else if k, err := c.credencial(x); err == nil && x.Tipo == "onvif" {
			if u := c.deONVIF(x, k); u != "" {
				r[x.Flujo] = u
			}
		} else if err == nil {
			if u := fuente(x, k); u != "" {
				r[x.Flujo] = u
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("cámaras: contraseña ilegible")
		}
	}
	return r, nil
}

// cuadrar pone lo que falte y, si todo, cambia lo distinto y quita lo que sobre. Ni la lista ni poner un flujo abren conexión a la cámara.
func (c *Camaras) cuadrar(ctx context.Context, quiero map[string]string, todo bool) (hay map[string]flujoPuesto, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.pedir(ctx, http.MethodGet, nil, &hay); err != nil {
		return nil, err
	}
	if c.puestas == nil {
		c.puestas = map[string]string{}
	}
	for _, f := range slices.Sorted(maps.Keys(quiero)) {
		if _, esta := hay[f]; !esta || (todo && c.puestas[f] != quiero[f]) {
			if err := c.pedir(ctx, http.MethodPut, url.Values{"name": {f}, "src": {quiero[f]}}, nil); err != nil {
				return nil, err
			}
			c.puestas[f] = quiero[f]
		}
	}
	if !todo {
		return hay, nil
	}
	for f := range c.puestas { // solo se quita lo que puso este módulo
		if _, sigue := quiero[f]; !sigue {
			if _, esta := hay[f]; esta { // si go2rtc se reinició ya no lo tiene
				if err := c.pedir(ctx, http.MethodDelete, url.Values{"src": {f}}, nil); err != nil {
					return nil, err
				}
			}
			delete(c.puestas, f)
		}
	}
	return hay, nil
}

// Vigilar repone cada 15 s, también en sombra, lo que go2rtc perdió al reiniciarse. No entrega nada: de los fallos avisa Leer.
func (c *Camaras) Vigilar(ctx context.Context, ordenes func() lectura.Ordenes, _ func(any, error)) error {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			c.Reponer(ctx, ordenes())
		}
	}
}

// Reponer pregunta la lista de flujos y pone los que falten; cambiar y quitar es de Leer.
func (c *Camaras) Reponer(ctx context.Context, o lectura.Ordenes) {
	if len(o.Camaras) == 0 {
		return
	}
	if quiero, err := c.quiere(ctx, o, false); err == nil {
		cx, fin := context.WithTimeout(ctx, 10*time.Second)
		defer fin()
		_, _ = c.cuadrar(cx, quiero, false)
	}
}

// Leer cuadra los flujos y devuelve el estado de cada cámara.
func (c *Camaras) Leer(ctx context.Context, o lectura.Ordenes) (any, error) {
	quiero, err := c.quiere(ctx, o, true)
	if err != nil {
		return nil, err
	}
	hay, err := c.cuadrar(ctx, quiero, true)
	if err != nil {
		return nil, err
	}
	r := []lectura.DatosCamara{}
	for _, x := range o.Camaras {
		// go2rtc se conecta solo si alguien mira: que la cámara viva se sabe tocando su puerto de video
		_, err := c.Tocar(ctx, x.IP, puertoVideo(x, quiero[x.Flujo]))
		d := lectura.DatosCamara{Flujo: x.Flujo, OK: err == nil && quiero[x.Flujo] != "", Version: c.versionONVIF(x.Flujo)}
		for _, p := range hay[x.Flujo].Productores {
			for _, m := range p.Medios { // «video, recvonly, H264»
				if t := strings.Split(m, ", "); len(t) == 3 && t[0] == "video" {
					d.Codec = strings.ToLower(t[2])
				}
			}
		}
		r = append(r, d)
	}
	return r, nil
}

func (c *Camaras) pedir(ctx context.Context, metodo string, q url.Values, destino any) error {
	u := c.API + "/api/streams"
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	p, err := http.NewRequestWithContext(ctx, metodo, u, nil)
	if err != nil {
		return errors.New("go2rtc: petición inválida") // la URL lleva la contraseña: nunca en el error
	}
	r, err := c.H.Do(p)
	if err != nil {
		return errors.New("go2rtc no contesta")
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return fmt.Errorf("go2rtc: respondió %d", r.StatusCode)
	}
	if destino == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(destino); err != nil {
		return errors.New("go2rtc: respuesta ilegible")
	}
	return nil
}

// puertoVideo: el de su URL (rtsp u onvif), o el 554 de siempre.
func puertoVideo(x lectura.Camara, u string) int {
	if x.Tipo == "rtsp" && x.Puerto != 0 {
		return x.Puerto
	}
	if p, err := url.Parse(u); err == nil && x.Tipo == "onvif" && p.Port() != "" {
		if n, err := strconv.Atoi(p.Port()); err == nil {
			return n
		}
	}
	return 554
}

// claveONVIF: con qué se le preguntó; si cambia, se vuelve a preguntar.
func claveONVIF(x lectura.Camara, k Credencial) string {
	h := sha256.Sum256([]byte(k.Usuario + "\x00" + k.Contrasena))
	return strings.Join([]string{x.IP, strconv.Itoa(x.Puerto), x.Perfil, hex.EncodeToString(h[:8])}, "|")
}

// preguntarTodas: a las ONVIF cuya URL es vieja o cambió, a la vez; cada una con su tope.
func (c *Camaras) preguntarTodas(ctx context.Context, o lectura.Ordenes) {
	var wg sync.WaitGroup
	ahora := time.Now()
	for _, x := range o.Camaras {
		if x.Tipo != "onvif" {
			continue
		}
		k, err := c.credencial(x)
		if err != nil {
			continue
		}
		clave := claveONVIF(x, k)
		c.muONVIF.Lock()
		if c.onvif == nil {
			c.onvif = map[string]*onvifVisto{}
		}
		v := c.onvif[x.Flujo]
		vigente := v != nil && v.clave == clave && (v.uri != "" && ahora.Sub(v.cuando) < onvifVigente || v.uri == "" && ahora.Sub(v.cuando) < onvifReintento)
		c.muONVIF.Unlock()
		if vigente {
			continue
		}
		wg.Go(func() {
			v := c.preguntarONVIF(ctx, x, k, clave)
			c.muONVIF.Lock()
			c.onvif[x.Flujo] = v
			c.muONVIF.Unlock()
		})
	}
	wg.Wait()
}

// deONVIF: la URL de video de una cámara ONVIF, con su contraseña; vacía si no se sabe o se le preguntó con otros datos.
func (c *Camaras) deONVIF(x lectura.Camara, k Credencial) string {
	c.muONVIF.Lock()
	v := c.onvif[x.Flujo]
	c.muONVIF.Unlock()
	if v == nil || v.clave != claveONVIF(x, k) || v.uri == "" {
		return ""
	}
	u, err := url.Parse(v.uri)
	if err != nil {
		return ""
	}
	u.User = url.UserPassword(k.Usuario, k.Contrasena)
	return u.String()
}

func (c *Camaras) preguntarONVIF(ctx context.Context, x lectura.Camara, k Credencial, clave string) *onvifVisto {
	ctx, fin := context.WithTimeout(ctx, onvifTope)
	defer fin()
	cl := &onvif.Cliente{IP: x.IP, Puerto: x.Puerto, Usuario: k.Usuario, Contrasena: registro.Secreto(k.Contrasena), Ahora: time.Now, Puertos: PuertosProbar, // los mismos que al probar
		H: &http.Client{Timeout: onvifTope, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	v := &onvifVisto{clave: clave, cuando: time.Now()}
	l, err := cl.Perfiles(ctx)
	if err != nil {
		return v
	}
	var pedido *string
	if x.Perfil != "" {
		pedido = &x.Perfil
	}
	p, ok := onvif.Elegir(l, pedido)
	if !ok {
		return v
	}
	if v.uri, err = cl.URI(ctx, p.Token); err != nil {
		v.uri = ""
		return v
	}
	if i, err := cl.Info(ctx); err == nil {
		x := lectura.Version{IP: x.IP, Modelo: lectura.DeEquipo(i.Modelo), Version: lectura.DeEquipo(i.Version), Serie: lectura.DeEquipo(i.Serie), Fuente: lectura.PorONVIF, Leido: time.Now().UTC()}
		if !x.Vacia() {
			v.version = &x
		}
	}
	return v
}

// versionONVIF: la que dijo su cámara la última vez que se le preguntó, una sola vez.
func (c *Camaras) versionONVIF(flujo string) *lectura.Version {
	c.muONVIF.Lock()
	defer c.muONVIF.Unlock()
	v := c.onvif[flujo]
	if v == nil || v.version == nil {
		return nil
	}
	r := v.version
	v.version = nil
	return r
}
