package home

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
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/onvif"
	"tonatiuh/backend/internal/reading"
)

// Credencial de una cámara.
type Credential struct {
	User     string `json:"usuario"`
	Password string `json:"contrasena"`
}

// Almacen guarda las contraseñas de las cámaras: un archivo 600 por equipo. Se escriben una vez y no se vuelven a mostrar.
type Store struct{ Folder string }

// Poner guarda la de un equipo.
func (a Store) Set(device string, c Credential) error {
	if !ids.Valid(device) {
		return errors.New("equipo inválido")
	}
	if err := os.MkdirAll(a.Folder, 0o700); err != nil {
		return err
	}
	j, err := json.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(a.Folder, ".nuevo-")
	if err != nil {
		return err
	}
	_, err = f.Write(j)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), filepath.Join(a.Folder, device+".json"))
}

func (a Store) read(device string) (c Credential, err error) {
	if !ids.Valid(device) {
		return c, errors.New("equipo inválido")
	}
	d, err := os.ReadFile(filepath.Join(a.Folder, device+".json"))
	if err == nil {
		err = json.Unmarshal(d, &c)
	}
	return c, err
}

// credencial de una cámara; con SinSecreto, ninguna: la guardada era para otra dirección.
func (c *Cameras) credential(x reading.Camera) (Credential, error) {
	if x.NoSecret {
		return Credential{}, os.ErrNotExist
	}
	return c.Store.read(x.Device)
}

// Camaras mantiene los flujos de go2rtc según el inventario (en caliente, sin desplegar) y dice cuáles contestan.
type Cameras struct {
	API     string // http://127.0.0.1:1984
	Store   Store
	H       *http.Client
	Touch   func(ctx context.Context, ip string, port int) (time.Duration, error)
	sources map[string]string // equipo → rtsp de otro go2rtc que ya tiene esa cámara (convivencia)
	mu      sync.Mutex
	set     map[string]string // flujo → URL que ya tiene go2rtc

	muONVIF sync.Mutex
	onvif   map[string]*seenOnvif // flujo → lo último que dijo su cámara ONVIF
}

// onvifVisto: la URL de video que dio una cámara ONVIF, sin contraseña, y con qué datos se le preguntó.
type seenOnvif struct {
	keyName string // ip|puerto|perfil|credencial: si cambia, se vuelve a preguntar
	uri     string // vacía si falló
	when    time.Time
	version *reading.Version // por mandar con la siguiente lectura
}

const (
	currentOnvif = 6 * time.Hour // como las versiones del switch
	retryOnvif   = time.Minute   // una que falló se vuelve a preguntar en la siguiente lectura
)

// onvifTope: lo más que se espera a una cámara ONVIF; a todas a la vez, así una caída no frena a las demás.
var limitOnvif = 8 * time.Second

var validSource = regexp.MustCompile(`^rtsp://([0-9.]+:[0-9]+)/[A-Za-z0-9_.-]+$`)

// NuevasCamaras: api es «unix:/ruta/al/socket» o una URL http. fuentes (equipo → URL) son las cámaras que se piden a otro go2rtc de la LAN o de
// esta misma máquina en vez de abrirles otra conexión: sin credenciales, y el error no repite la URL por si las trae.
func NewCameras(api string, a Store, sources map[string]string, h *http.Client, touch func(context.Context, string, int) (time.Duration, error)) (*Cameras, error) {
	for e, u := range sources {
		m := validSource.FindStringSubmatch(u)
		if !ids.Valid(e) || m == nil {
			return nil, errors.New("fuentesCamaras: va id del equipo → rtsp://IP:puerto/flujo, sin usuario ni contraseña")
		}
		if d, err := netip.ParseAddrPort(m[1]); err != nil || d.Port() == 0 || !(d.Addr().IsPrivate() || d.Addr().IsLoopback()) {
			return nil, fmt.Errorf("fuentesCamaras: la de %s no es una IP privada con puerto", e)
		}
	}
	if s, is := strings.CutPrefix(api, "unix:"); is {
		h = &http.Client{Timeout: h.Timeout, Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", s)
		}}}
		api = "http://go2rtc"
	}
	return &Cameras{API: api, Store: a, H: h, Touch: touch, sources: sources}, nil
}

func source(c reading.Camera, k Credential) string {
	u := url.URL{Scheme: "rtsp", User: url.UserPassword(k.User, k.Password), Host: c.IP + ":554"}
	if c.Type == "rtsp" { // Su ruta y su puerto (sin él, 554)
		u.Host = net.JoinHostPort(c.IP, strconv.Itoa(cmp.Or(c.Port, 554)))
		r, err := url.Parse(c.Path)
		if err != nil {
			return ""
		}
		u.Path, u.RawPath, u.RawQuery = r.Path, r.RawPath, r.RawQuery
		return u.String()
	}
	if c.Type == "dahua" {
		u.Path, u.RawQuery = "/cam/realmonitor", fmt.Sprintf("channel=%d&subtype=1", c.Channel)
	} else {
		u.Path = "/stream2"
	}
	return u.String()
}

type setStream struct {
	Producers []struct {
		Media []string `json:"medias"`
	} `json:"producers"`
}

// quiere dice qué flujos debe haber. Una cámara sin fuente ni contraseña no se pone. Las ONVIF se preguntan solo si preguntar (al leer,
// no en cada repaso), y solo si su URL es vieja o cambió algo; una que falla se queda sin flujo y no estorba.
func (c *Cameras) wants(ctx context.Context, or reading.Orders, ask bool) (map[string]string, error) {
	if ask {
		c.askAll(ctx, or)
	}
	r := map[string]string{}
	for _, x := range or.Cameras {
		if u := c.sources[x.Device]; u != "" && x.Type == "tapo" { // una fuente es una sola imagen: los canales de un DVR van directo
			r[x.Stream] = u
		} else if k, err := c.credential(x); err == nil && x.Type == "onvif" {
			if u := c.fromONVIF(x, k); u != "" {
				r[x.Stream] = u
			}
		} else if err == nil {
			if u := source(x, k); u != "" {
				r[x.Stream] = u
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("cámaras: contraseña ilegible")
		}
	}
	return r, nil
}

// cuadrar pone lo que falte y, si todo, cambia lo distinto y quita lo que sobre. Ni la lista ni poner un flujo abren conexión a la cámara.
func (c *Cameras) match(ctx context.Context, want map[string]string, all bool) (there map[string]setStream, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.ask(ctx, http.MethodGet, nil, &there); err != nil {
		return nil, err
	}
	if c.set == nil {
		c.set = map[string]string{}
	}
	for _, f := range slices.Sorted(maps.Keys(want)) {
		if _, is := there[f]; !is || (all && c.set[f] != want[f]) {
			if err := c.ask(ctx, http.MethodPut, url.Values{"name": {f}, "src": {want[f]}}, nil); err != nil {
				return nil, err
			}
			c.set[f] = want[f]
		}
	}
	if !all {
		return there, nil
	}
	for f := range c.set { // solo se quita lo que puso este módulo
		if _, continues := want[f]; !continues {
			if _, is := there[f]; is { // si go2rtc se reinició ya no lo tiene
				if err := c.ask(ctx, http.MethodDelete, url.Values{"src": {f}}, nil); err != nil {
					return nil, err
				}
			}
			delete(c.set, f)
		}
	}
	return there, nil
}

// Vigilar repone cada 15 s, también en sombra, lo que go2rtc perdió al reiniciarse. No entrega nada: de los fallos avisa Leer.
func (c *Cameras) Watch(ctx context.Context, orders func() reading.Orders, _ func(any, error)) error {
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			c.Restore(ctx, orders())
		}
	}
}

// Reponer pregunta la lista de flujos y pone los que falten; cambiar y quitar es de Leer.
func (c *Cameras) Restore(ctx context.Context, or reading.Orders) {
	if len(or.Cameras) == 0 {
		return
	}
	if want, err := c.wants(ctx, or, false); err == nil {
		cx, end := context.WithTimeout(ctx, 10*time.Second)
		defer end()
		_, _ = c.match(cx, want, false)
	}
}

// Leer cuadra los flujos y devuelve el estado de cada cámara.
func (c *Cameras) Read(ctx context.Context, or reading.Orders) (any, error) {
	want, err := c.wants(ctx, or, true)
	if err != nil {
		return nil, err
	}
	there, err := c.match(ctx, want, true)
	if err != nil {
		return nil, err
	}
	r := []reading.CameraData{}
	for _, x := range or.Cameras {
		// go2rtc se conecta solo si alguien mira: que la cámara viva se sabe tocando su puerto de video
		_, err := c.Touch(ctx, x.IP, videoPort(x, want[x.Stream]))
		d := reading.CameraData{Stream: x.Stream, OK: err == nil && want[x.Stream] != "", Version: c.versionONVIF(x.Stream)}
		for _, p := range there[x.Stream].Producers {
			for _, m := range p.Media { // «video, recvonly, H264»
				if t := strings.Split(m, ", "); len(t) == 3 && t[0] == "video" {
					d.Codec = strings.ToLower(t[2])
				}
			}
		}
		r = append(r, d)
	}
	return r, nil
}

func (c *Cameras) ask(ctx context.Context, method string, q url.Values, destination any) error {
	u := c.API + "/api/streams"
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	p, err := http.NewRequestWithContext(ctx, method, u, nil)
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
	if destination == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(destination); err != nil {
		return errors.New("go2rtc: respuesta ilegible")
	}
	return nil
}

// puertoVideo: el de su URL (rtsp u onvif), o el 554 de siempre.
func videoPort(x reading.Camera, u string) int {
	if x.Type == "rtsp" && x.Port != 0 {
		return x.Port
	}
	if p, err := url.Parse(u); err == nil && x.Type == "onvif" && p.Port() != "" {
		if n, err := strconv.Atoi(p.Port()); err == nil {
			return n
		}
	}
	return 554
}

// claveONVIF: con qué se le preguntó; si cambia, se vuelve a preguntar.
func onvifKey(x reading.Camera, k Credential) string {
	h := sha256.Sum256([]byte(k.User + "\x00" + k.Password))
	return strings.Join([]string{x.IP, strconv.Itoa(x.Port), x.Profile, hex.EncodeToString(h[:8])}, "|")
}

// preguntarTodas: a las ONVIF cuya URL es vieja o cambió, a la vez; cada una con su tope.
func (c *Cameras) askAll(ctx context.Context, or reading.Orders) {
	var wg sync.WaitGroup
	now := time.Now()
	for _, x := range or.Cameras {
		if x.Type != "onvif" {
			continue
		}
		k, err := c.credential(x)
		if err != nil {
			continue
		}
		keyName := onvifKey(x, k)
		c.muONVIF.Lock()
		if c.onvif == nil {
			c.onvif = map[string]*seenOnvif{}
		}
		v := c.onvif[x.Stream]
		current := v != nil && v.keyName == keyName && (v.uri != "" && now.Sub(v.when) < currentOnvif || v.uri == "" && now.Sub(v.when) < retryOnvif)
		c.muONVIF.Unlock()
		if current {
			continue
		}
		wg.Go(func() {
			v := c.askONVIF(ctx, x, k, keyName)
			c.muONVIF.Lock()
			c.onvif[x.Stream] = v
			c.muONVIF.Unlock()
		})
	}
	wg.Wait()
}

// deONVIF: la URL de video de una cámara ONVIF, con su contraseña; vacía si no se sabe o se le preguntó con otros datos.
func (c *Cameras) fromONVIF(x reading.Camera, k Credential) string {
	c.muONVIF.Lock()
	v := c.onvif[x.Stream]
	c.muONVIF.Unlock()
	if v == nil || v.keyName != onvifKey(x, k) || v.uri == "" {
		return ""
	}
	u, err := url.Parse(v.uri)
	if err != nil {
		return ""
	}
	u.User = url.UserPassword(k.User, k.Password)
	return u.String()
}

func (c *Cameras) askONVIF(ctx context.Context, x reading.Camera, k Credential, keyName string) *seenOnvif {
	ctx, end := context.WithTimeout(ctx, limitOnvif)
	defer end()
	cl := &onvif.Client{IP: x.IP, Port: x.Port, User: k.User, Password: logging.Secret(k.Password), Now: time.Now, Ports: TestPorts, // los mismos que al probar
		H: &http.Client{Timeout: limitOnvif, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	v := &seenOnvif{keyName: keyName, when: time.Now()}
	l, err := cl.Profiles(ctx)
	if err != nil {
		return v
	}
	var req *string
	if x.Profile != "" {
		req = &x.Profile
	}
	p, ok := onvif.Choose(l, req)
	if !ok {
		return v
	}
	if v.uri, err = cl.URI(ctx, p.Token); err != nil {
		v.uri = ""
		return v
	}
	if i, err := cl.Info(ctx); err == nil {
		x := reading.Version{IP: x.IP, Model: reading.FromDevice(i.Model), Version: reading.FromDevice(i.Version), Serial: reading.FromDevice(i.Serial), Source: reading.ByONVIF, Read: time.Now().UTC()}
		if !x.Empty() {
			v.version = &x
		}
	}
	return v
}

// versionONVIF: la que dijo su cámara la última vez que se le preguntó, una sola vez.
func (c *Cameras) versionONVIF(stream string) *reading.Version {
	c.muONVIF.Lock()
	defer c.muONVIF.Unlock()
	v := c.onvif[stream]
	if v == nil || v.version == nil {
		return nil
	}
	r := v.version
	v.version = nil
	return r
}
