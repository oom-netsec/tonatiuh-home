// Package tplink lee los clientes del TP-Link del estudio (AXE75, firmware 1.10.5) por la API de su página web: entra, lee y sale. Solo
// lectura. Nunca entra «a la fuerza» (eso expulsa al dueño si está dentro), y tras un bloqueo por intentos no vuelve a tocarlo en 2 h.
package tplink

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/registro"
)

var (
	// ErrOcupado: hay otra sesión de administrador; no se expulsa, se reintenta en la siguiente vuelta.
	ErrOcupado = errors.New(lectura.TplinkOcupado)
	// ErrBloqueado: el TP-Link bloqueó la entrada por intentos (2 h); no se toca hasta que pase.
	ErrBloqueado = errors.New(lectura.TplinkBloqueado)
	// ErrContrasena: el aparato no aceptó usuario o contraseña; no se reintenta hasta que cambien (así nunca se llega al bloqueo).
	ErrContrasena = errors.New(lectura.TplinkContrasena)
	// ErrRechazo (1.18): un 403 al entrar; puede ser la contraseña o el protocolo. Tampoco se reintenta hasta que cambien los secretos.
	ErrRechazo = errors.New(lectura.TplinkRechazo)
	// ErrSesionPropia: la sesión de antes es de Tonatiuh (no salió, o el recolector murió dentro): no se abre otra hasta que caduque.
	ErrSesionPropia = errors.New(lectura.TplinkSesionPropia)

	errSaltada = errors.New("tplink: otra lectura tiene el candado")
)

// rechazo: un error que dice el aparato (su errorCode o success:false), no uno de la red.
type rechazo string

func (r rechazo) Error() string { return "tplink: " + string(r) }

const (
	bloqueo = 2 * time.Hour
	// shortcut: lo que tarda el aparato en caducar una sesión sin logout, supuesto; medirlo en el ensayo supervisado y ajustarlo.
	caducaSesion = 30 * time.Minute
	maxCuerpo    = 1 << 20
	usuario      = "admin" // la página lo pone fijo
)

// TPLink es el módulo: su página, la contraseña y cuándo deja de estar bloqueado.
type TPLink struct {
	URL        string // http://192.0.2.7 (por HTTPS solo da una página de «Filtered Content»)
	Usuario    string // vacío: «admin»
	Contrasena registro.Secreto
	Puerto     string // tplink.puerto: el del switch donde cuelga, si el núcleo no lo deduce
	H          *http.Client
	Ahora      func() time.Time
	Marca      string // archivo con lo que no debe olvidarse al reiniciar (bloqueo, contraseña mala, sesión sin cerrar); vacío: solo en memoria
	Log        *slog.Logger

	mu           sync.Mutex
	leida        bool                 // ya se leyó la marca
	m            marca                // lo que se recuerda
	rutaClientes string               // para las pruebas; vacía: la de siempre
	ssid         map[string]ssidLeido // la configuración Wi-Fi por banda, en memoria (1.19): trae la contraseña, se pide poco
	plazoSSID    time.Duration        // el de cada banda; cero: 10 s
	cert         []string             // la certificación que dijo en la última entrada (para -tplink-una-vez)
}

// ssidLeido: lo que se guardó de una banda (solo el SSID) y cuándo se pidió.
type ssidLeido struct {
	ssid   string
	ok     bool
	cuando time.Time
}

const (
	ssidCada      = 24 * time.Hour // la configuración Wi-Fi: al arrancar y luego una vez al día
	ssidReintento = time.Hour      // una banda que falló
)

func (t *TPLink) plazoBandas() time.Duration { return cmp.Or(t.plazoSSID, 10*time.Second) }

// marca: lo que se guarda en Marca. Nunca la contraseña: de la mala, solo una huella con sal.
type marca struct {
	Hasta    time.Time `json:"bloqueadoHasta,omitzero"`  // «exceeded max attempts»
	Mala     string    `json:"contrasenaMala,omitempty"` // sal:huella de usuario y contraseña que el aparato no aceptó
	SinSalir time.Time `json:"sinSalirHasta,omitzero"`   // el logout falló: hasta cuándo sigue viva esa sesión en el aparato
	Dentro   time.Time `json:"dentroDesde,omitzero"`     // se pone antes de entrar y se quita al salir: si queda, el proceso murió dentro
	MalaPor  string    `json:"malaPor,omitempty"`        // «rechazo» si fue un 403 (1.18); si no, la contraseña
	Cert     []string  `json:"certificacion,omitempty"`  // la que dijo el aparato cuando se marcó la mala: de ella sale el esquema
}

// sesion: lo de una entrada.
type sesion struct {
	t         *TPLink
	stok      string
	hash      string
	seq       int
	llave, iv string
	cookies   []*http.Cookie
	modo      modo
}

// modo (1.18): lo que la certificación del aparato activa en su página. Sin una conocida, todo falso: lo de 1.17.
type modo struct {
	sha256     bool // 2_login_SHA256: el hash de usuario y contraseña es SHA-256, no MD5
	oaep       bool // 13_rsa_pad_with_pkcs1_oaep: la firma del login va en RSA-OAEP (SHA-1); la contraseña sigue en PKCS#1 v1.5
	reemplazar bool // 12_replace_hash: después del login, h es el SHA-256 de la data cifrada de cada petición
}

// RutaConfig: la página sin login que dice la certificación (1.18), la que contestó el aparato; el simulador lleva la misma.
const RutaConfig = "/device_config?form=config"

// modoDe la certificación que da device_config (las cadenas del CertificationEnum del firmware): RG, SG_L1_S2 o CE_RED → SHA-256;
// SG_L1_S2 → también OAEP y replace_hash. Las demás (EU CE, US FCC…) no cambian nada.
func modoDe(cert []string) modo {
	var m modo
	for _, c := range cert {
		switch c {
		case "SG CLS L1 STAGE2":
			m = modo{sha256: true, oaep: true, reemplazar: true}
		case "IMDA TS RG-SEC", "EU CE RED":
			m.sha256 = true
		}
	}
	return m
}

// hashLogin de usuario y contraseña, en hex.
func hashLogin(u, pw string, m modo) string {
	if m.sha256 {
		h := sha256.Sum256([]byte(u + pw))
		return hex.EncodeToString(h[:])
	}
	h := md5.Sum([]byte(u + pw))
	return hex.EncodeToString(h[:])
}

// cadena que se firma: en el login con la llave AES; después, con replace_hash y stok, h es el SHA-256 de la data cifrada.
func (s *sesion) cadena(datos string, conLlave bool) string {
	h := s.hash
	if !conLlave && s.modo.reemplazar && s.stok != "" {
		x := sha256.Sum256([]byte(datos))
		h = hex.EncodeToString(x[:])
	}
	c := "h=" + h + "&s=" + strconv.Itoa(s.seq+len(datos))
	if conLlave {
		c = "k=" + s.llave + "&i=" + s.iv + "&" + c
	}
	return c
}

// firmarTrozo del login con la llave de form=auth: OAEP (SHA-1, MGF1-SHA1, sin etiqueta, como node-rsa) o PKCS#1 v1.5; en hex.
func firmarTrozo(k *llave, trozo string, oaep bool) (string, error) {
	if !oaep {
		return cifrarRSA(k, trozo)
	}
	if !k.e.IsInt64() || k.n.BitLen() < 1024 {
		return "", errors.New("tplink: llave que no sirve para OAEP")
	}
	c, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, &rsa.PublicKey{N: k.n, E: int(k.e.Int64())}, []byte(trozo), nil)
	if err != nil {
		return "", errors.New("tplink: trozo de más para su llave")
	}
	tam := (k.n.BitLen() + 7) / 8
	return hex.EncodeToString(append(make([]byte, tam-len(c)), c...)), nil
}

// contesto: el aparato respondió con un estado HTTP que no es 200.
type contesto int

func (c contesto) Error() string { return fmt.Sprintf("tplink: contestó %d", int(c)) }

// Leer entra, lee los clientes y sale, también si la lectura falla. Si no pudo salir, lo leído vale y se registra.
// Si -tplink-una-vez tiene el candado, esta vuelta se salta sin tocar el aparato ni mandar lote.
func (t *TPLink) Leer(ctx context.Context, _ lectura.Ordenes) (any, error) {
	d, _, err := t.leer(ctx, false) // el logout fallido ya quedó registrado
	if errors.Is(err, errSaltada) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return d, nil
}

// UnaVez (recolector -tplink-una-vez): entra, lee y sale una vez, y dice cuántos clientes vio y si cerró la sesión. Nada más.
func (t *TPLink) UnaVez(ctx context.Context, w io.Writer) error {
	d, errSalir, err := t.leer(ctx, true)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "certificación: %s\n", cmp.Or(strings.Join(t.cert, ", "), "ninguna")) // 1.20: no es secreta; dice qué esquema se usó
	cerro := "sí"
	if errSalir != nil {
		cerro = "no"
	}
	fmt.Fprintf(w, "clientes: %d\nsesión cerrada: %s\n", len(d.Clientes), cerro)
	return errSalir
}

func (t *TPLink) leer(ctx context.Context, esperar bool) (d lectura.DatosTplink, errSalir, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Marca != "" { // la marca es de los dos procesos (-tplink-una-vez y el recolector): uno a la vez
		soltar, err := tomar(ctx, t.Marca+".candado", esperar)
		if err != nil {
			return d, nil, err
		}
		defer soltar()
		t.leida = false // el otro proceso pudo cambiarla
	}
	if !t.leida && t.Marca != "" { // un reinicio nunca intenta entrar en medio de un bloqueo (eso lo alargaría)
		if b, err := os.ReadFile(t.Marca); err == nil {
			t.m = marca{}
			if json.Unmarshal(b, &t.m) != nil { // la de antes: solo el «hasta» del bloqueo
				t.m.Hasta, _ = time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
			}
			if !t.m.Dentro.IsZero() { // murió dentro: esa sesión es nuestra y sigue viva hasta que caduque
				t.m.SinSalir, t.m.Dentro = maxT(t.m.SinSalir, t.m.Dentro.Add(caducaSesion)), time.Time{}
			}
		}
		t.leida = true
	}
	ahora := t.Ahora()
	switch {
	case ahora.Before(t.m.Hasta):
		return d, nil, ErrBloqueado
	case t.m.Mala != "" && t.m.Mala == huella(t.m.Mala, t.usuario(), t.Contrasena.Valor(), esquema(t.m.Cert)) && !t.otroEsquema(ctx):
		if t.m.MalaPor == "rechazo" {
			return d, nil, ErrRechazo
		}
		return d, nil, ErrContrasena
	case ahora.Before(t.m.SinSalir): // nuestra sesión de antes sigue abierta: no se abre otra
		return d, nil, ErrSesionPropia
	}
	t.m.Dentro = ahora
	t.guardar()
	s, cert, err := t.entrar(ctx)
	t.cert = cert
	if err != nil { // no entró: que el siguiente arranque no crea que murió dentro
		t.m.Dentro = time.Time{}
		t.guardar()
	}
	switch {
	case errors.Is(err, ErrBloqueado):
		t.m.Hasta = ahora.Add(bloqueo)
		t.guardar()
	case errors.Is(err, ErrContrasena), errors.Is(err, ErrRechazo):
		t.m.Mala, t.m.Cert, t.m.MalaPor = huella("", t.usuario(), t.Contrasena.Valor(), esquema(cert)), cert, ""
		if errors.Is(err, ErrRechazo) {
			t.m.MalaPor = "rechazo"
		}
		t.guardar()
	case err == nil && t.m.Mala != "":
		t.m.Mala, t.m.Cert, t.m.MalaPor = "", nil, ""
		t.guardar()
	}
	if err != nil {
		return d, nil, err
	}
	d, err = s.clientes(ctx)
	_, errSalir = s.pedir(context.WithoutCancel(ctx), "/admin/system?form=logout", "operation=write", false)
	t.m.Dentro = time.Time{}
	if errSalir != nil {
		t.m.SinSalir = ahora.Add(caducaSesion)
	}
	t.guardar()
	if errSalir != nil {
		if t.Log != nil {
			t.Log.Warn("tplink: no cerró la sesión; no abre otra hasta que el aparato la caduque", "error", errSalir, "hasta", t.m.SinSalir)
		}
	}
	if err != nil {
		return d, errSalir, err
	}
	if u, err := url.Parse(t.URL); err == nil {
		d.IP = u.Hostname()
	}
	d.Puerto = t.Puerto
	return d, errSalir, nil
}

func maxT(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// tomar el candado (flock) de la marca. Sin esperar: si otro lo tiene, errSaltada. Esperando: lo intenta hasta que venza ctx.
func tomar(ctx context.Context, ruta string, esperar bool) (func(), error) {
	f, err := os.OpenFile(ruta, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || !esperar {
			f.Close()
			if errors.Is(err, syscall.EWOULDBLOCK) {
				return nil, errSaltada
			}
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, errors.Join(errSaltada, ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// otroEsquema (1.21): con la marca puesta, si device_config contestó bien y su certificación pide otro esquema que el de la marca:
// entonces se intenta una vez con el nuevo. Un 404, un rechazo o un fallo no cuentan como cambio (si el aparato alterna, no se gastan
// intentos).
func (t *TPLink) otroEsquema(ctx context.Context) bool {
	cert, dicha, err := (&sesion{t: t}).certificacion(ctx)
	return err == nil && dicha && esquema(cert) != esquema(t.m.Cert)
}

func (t *TPLink) usuario() string { return cmp.Or(t.Usuario, usuario) }

// guardar la marca; si no se puede, queda en memoria.
func (t *TPLink) guardar() {
	if t.Marca == "" {
		return
	}
	if b, err := json.Marshal(t.m); err == nil {
		_ = os.WriteFile(t.Marca, append(b, '\n'), 0o600)
	}
}

// huella de usuario y contraseña con la sal de antes (de «sal:huella»), o con una nueva si no hay.
// versionEsquema: súbela si cambia cómo se entra con una misma certificación; así una contraseña marcada como mala con el esquema de
// antes se intenta una vez con el nuevo.
const versionEsquema = "1.18"

// esquema con que se entra con esa certificación: la versión y el modo.
func esquema(cert []string) string {
	m, n := modoDe(cert), "1.17"
	switch {
	case m.oaep:
		n = "sg"
	case m.sha256:
		n = "sha256"
	}
	return versionEsquema + "/" + n
}

// huella de usuario, contraseña y esquema, con la sal de antes (de «sal:huella»), o con una nueva si no hay.
func huella(antes, u, pw, esq string) string {
	sal, _, _ := strings.Cut(antes, ":")
	if sal == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		sal = hex.EncodeToString(b)
	}
	h := sha256.Sum256([]byte(sal + "\x00" + u + "\x00" + pw + "\x00" + esq))
	return sal + ":" + hex.EncodeToString(h[:])
}

// entrar: la certificación, las llaves y el login. Devuelve también la certificación que dijo el aparato.
func (t *TPLink) entrar(ctx context.Context) (*sesion, []string, error) {
	s := &sesion{t: t}
	cert, _, err := s.certificacion(ctx)
	if err != nil {
		return nil, nil, err
	}
	s.modo = modoDe(cert)
	r, err := s.login(ctx)
	return r, cert, err
}

// certificacion que dice device_config, sin sesión (no es un intento de entrar); dicha es que contestó bien. Si no la tiene (404,
// success:false), nula y no dicha: el esquema de 1.17. Si falla de paso (red, plazo, 5xx), un error: esa vuelta no entra.
func (s *sesion) certificacion(ctx context.Context) (cert []string, dicha bool, err error) {
	var c struct {
		Certification []string `json:"certification"`
	}
	var no rechazo
	var st contesto
	switch err := s.claro(ctx, RutaConfig, &c); {
	case err == nil:
		return c.Certification, true, nil
	case errors.As(err, &st) && st == http.StatusNotFound, errors.As(err, &no):
		return nil, false, nil
	default:
		return nil, false, fmt.Errorf("tplink: no dijo su certificación; se reintenta en la siguiente vuelta: %w", err)
	}
}

func (s *sesion) login(ctx context.Context) (*sesion, error) {
	t := s.t
	var k struct {
		Password []string `json:"password"`
	}
	if err := s.claro(ctx, "/login?form=keys", &k); err != nil || len(k.Password) != 2 {
		return nil, errors.Join(errors.New("tplink: no dio su llave"), err)
	}
	var a struct {
		Key []string `json:"key"`
		Seq int      `json:"seq"`
	}
	if err := s.claro(ctx, "/login?form=auth", &a); err != nil || len(a.Key) != 2 {
		return nil, errors.Join(errors.New("tplink: no dio la llave de la firma"), err)
	}
	clave, err := publica(k.Password)
	if err != nil {
		return nil, err
	}
	firma, err := publica(a.Key)
	if err != nil {
		return nil, err
	}
	s.hash, s.seq, s.llave, s.iv = hashLogin(t.usuario(), t.Contrasena.Valor(), s.modo), a.Seq, digitos(), digitos()
	pw, err := cifrarRSA(clave, t.Contrasena.Valor())
	if err != nil {
		return nil, err
	}
	var r struct {
		Stok string `json:"stok"`
	}
	cuerpo := "password=" + pw + "&operation=login&confirm=false" // nunca true: expulsaría a quien esté dentro
	if err := s.cifrado(ctx, "/login?form=login", cuerpo, firma, &r); err != nil {
		var no rechazo
		var c contesto
		switch {
		case errors.As(err, &c) && c == http.StatusForbidden: // 1.18: contraseña o protocolo; no se reintenta
			return nil, ErrRechazo
		case errors.As(err, &no): // cualquier otro «no» del aparato al entrar: como contraseña mala, para no llegar al bloqueo
			return nil, ErrContrasena
		}
		return nil, err
	}
	if r.Stok == "" {
		return nil, errors.New("tplink: entró sin stok")
	}
	s.stok = r.Stok
	return s, nil
}

// clientes de su lista de equipos, como los enseña su página: sin los desconectados ni los sin IP.
func (s *sesion) clientes(ctx context.Context) (lectura.DatosTplink, error) {
	ruta := s.t.rutaClientes
	if ruta == "" {
		ruta = "/admin/smart_network?form=game_accelerator"
	}
	var l []struct {
		MAC           string `json:"mac"`
		IP            string `json:"ip"`
		DeviceName    string `json:"deviceName"`
		DeviceTag     string `json:"deviceTag"`
		IsGuest       bool   `json:"isGuest"`
		Online        *bool  `json:"online"`
		DownloadSpeed any    `json:"downloadSpeed"` // bytes por segundo
		UploadSpeed   any    `json:"uploadSpeed"`
		TxRate        any    `json:"txrate"`     // kbps (1.19)
		OnlineTime    any    `json:"onlineTime"` // segundos
	}
	if err := s.cifrado(ctx, ruta, "operation=loadDevice", nil, &l); err != nil {
		return lectura.DatosTplink{}, err
	}
	d := lectura.DatosTplink{Clientes: []lectura.ClienteTplink{}}
	var forms []string // el formulario Wi-Fi de cada cliente, en su orden
	for _, x := range l {
		mac := lectura.MAC(strings.ReplaceAll(x.MAC, "-", ":"))
		if mac == "" || x.DeviceTag == "offline" || x.Online != nil && !*x.Online || x.IP == "" || x.IP == "0.0.0.0" {
			continue
		}
		c := lectura.ClienteTplink{MAC: mac, IP: x.IP, Nombre: lectura.DeEquipo(x.DeviceName), Invitado: x.IsGuest}
		if n, ok := entero(x.DownloadSpeed); ok && n >= 0 {
			c.BajadaBps = new(n * 8)
		}
		if n, ok := entero(x.UploadSpeed); ok && n >= 0 {
			c.SubidaBps = new(n * 8)
		}
		if n, ok := entero(x.TxRate); ok && n >= 50 { // menos saldría «0.0 Mb/s»: sin dato
			c.Mbps = new(math.Round(float64(n)/100) / 10) // kbps → Mbps con un decimal, como su página
		}
		if n, ok := entero(x.OnlineTime); ok && n > 0 {
			c.ConectadoS = new(n)
		}
		switch t := x.DeviceTag; {
		case t == "wired":
			c.Cableado = true
		case strings.HasPrefix(t, "2.4G"):
			c.Banda = "2.4 GHz"
		case strings.HasPrefix(t, "5G"):
			c.Banda = "5 GHz"
		case strings.HasPrefix(t, "6G"):
			c.Banda = "6 GHz"
		}
		d.Clientes = append(d.Clientes, c)
		forms = append(forms, formWifi(x.DeviceTag))
	}
	var pedir []string
	for _, f := range forms {
		if f != "" && !slices.Contains(pedir, f) {
			pedir = append(pedir, f)
		}
	}
	ssid := s.ssids(ctx, pedir) // una vez por vuelta, solo las bandas que se usan
	for i, f := range forms {
		d.Clientes[i].SSID = ssid[f]
	}
	return d, nil
}

// entero como lo lee su página (parseInt): un número, o una cadena que empieza con cifras (con signo). Lo demás: no hay.
func entero(v any) (int64, bool) {
	switch x := v.(type) {
	case float64:
		return int64(x), true
	case string:
		x = strings.TrimSpace(x)
		i := 0
		if i < len(x) && (x[i] == '-' || x[i] == '+') {
			i++
		}
		j := i
		for j < len(x) && x[j] >= '0' && x[j] <= '9' {
			j++
		}
		if j == i {
			return 0, false
		}
		n, err := strconv.ParseInt(x[:j], 10, 64)
		return n, err == nil
	}
	return 0, false
}

// formWifi: el formulario de su configuración Wi-Fi para la etiqueta de un cliente; vacío si no es inalámbrico.
func formWifi(tag string) string {
	switch {
	case strings.HasPrefix(tag, "2.4G"):
		return "wireless_2g"
	case strings.HasPrefix(tag, "5G_2"), strings.HasPrefix(tag, "5G2"):
		return "wireless_5g_2"
	case strings.HasPrefix(tag, "5G"):
		return "wireless_5g"
	case strings.HasPrefix(tag, "6G"):
		return "wireless_6g"
	}
	return ""
}

// ssids de las bandas pedidas, de su configuración Wi-Fi (1.19), con lo guardado en memoria: cada banda se pide al arrancar y luego una
// vez al día (o a la hora si falló). Esas respuestas traen la contraseña del Wi-Fi: se decodifican en una estructura que solo tiene
// ssid y enable, y nada más se guarda; un error solo dice qué banda. Cada banda con su plazo. Apagada o que falle: sin SSID.
func (s *sesion) ssids(ctx context.Context, forms []string) map[string]string {
	t, ahora := s.t, s.t.Ahora()
	if t.ssid == nil {
		t.ssid = map[string]ssidLeido{}
	}
	r := map[string]string{}
	for _, f := range forms {
		if x, hay := t.ssid[f]; hay && (x.ok && ahora.Sub(x.cuando) < ssidCada || !x.ok && ahora.Sub(x.cuando) < ssidReintento) {
			r[f] = x.ssid
			continue
		}
		var w struct {
			SSID   string `json:"ssid"`
			Enable any    `json:"enable"`
		}
		cx, fin := context.WithTimeout(ctx, t.plazoBandas())
		err := s.cifrado(cx, "/admin/wireless?form="+f, "operation=read", nil, &w)
		fin()
		x := ssidLeido{ok: err == nil, cuando: ahora}
		if e, _ := w.Enable.(string); err == nil && (w.Enable == true || e == "on" || e == "1" || e == "true") {
			x.ssid = lectura.DeEquipo(w.SSID)
		}
		if err != nil && t.Log != nil {
			t.Log.Debug("tplink: sin el SSID de una banda", "banda", f) // sin el error: puede traer lo que dijo el aparato
		}
		t.ssid[f], r[f] = x, x.ssid
	}
	return r
}

// claro: una petición sin cifrar (las dos llaves de antes de entrar).
func (s *sesion) claro(ctx context.Context, ruta string, destino any) error {
	r, err := s.post(ctx, ruta, "operation=read")
	if err != nil {
		return err
	}
	var x struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(r, &x); err != nil {
		return errors.New("tplink: respuesta que no se entiende")
	}
	if err := codigo(r); err != nil {
		return err
	}
	return json.Unmarshal(x.Data, destino)
}

// cifrado: el cuerpo en AES y firmado; con firma (el login) la firma va con RSA y lleva la llave AES. La respuesta, descifrada.
func (s *sesion) cifrado(ctx context.Context, ruta, cuerpo string, firma *llave, destino any) error {
	r, err := s.pedir(ctx, ruta, cuerpo, firma != nil, firma)
	if err != nil {
		return err
	}
	var x struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(r, &x); err != nil {
		return errors.New("tplink: respuesta que no se entiende")
	}
	if destino == nil {
		return nil
	}
	return json.Unmarshal(x.Data, destino)
}

// pedir: cifra, firma, manda y descifra. Devuelve el JSON descifrado; un errorCode es un error.
func (s *sesion) pedir(ctx context.Context, ruta, cuerpo string, conLlave bool, firma ...*llave) ([]byte, error) {
	datos, err := s.cifrarAES([]byte(cuerpo))
	if err != nil {
		return nil, err
	}
	cadena := s.cadena(datos, conLlave)
	var sign strings.Builder
	for i := 0; i < len(cadena); i += 53 {
		trozo := cadena[i:min(i+53, len(cadena))]
		if conLlave {
			c, err := firmarTrozo(firma[0], trozo, s.modo.oaep)
			if err != nil {
				return nil, err
			}
			sign.WriteString(c)
			continue
		}
		m := hmac.New(sha256.New, []byte("k="+s.llave+"&i="+s.iv))
		m.Write([]byte(trozo))
		sign.WriteString(hex.EncodeToString(m.Sum(nil)))
	}
	r, err := s.post(ctx, ruta, "sign="+sign.String()+"&data="+url.QueryEscape(datos))
	if err != nil {
		return nil, err
	}
	var x struct {
		Data string `json:"data"`
	}
	if err := codigo(r); err != nil { // uno sin cifrar (p. ej. la sesión ya no vale)
		return nil, err
	}
	if json.Unmarshal(r, &x) != nil || x.Data == "" {
		return nil, errors.New("tplink: respuesta que no se entiende")
	}
	claro, err := s.descifrarAES(x.Data)
	if err != nil {
		return nil, errors.New("tplink: respuesta que no se descifra")
	}
	return claro, codigo(claro)
}

func (s *sesion) post(ctx context.Context, ruta, cuerpo string) ([]byte, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.t.URL, "/")+"/cgi-bin/luci/;stok="+s.stok+ruta, strings.NewReader(cuerpo))
	if err != nil {
		return nil, err
	}
	q.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	q.Header.Set("Referer", strings.TrimRight(s.t.URL, "/")+"/webpages/index.html")
	for _, c := range s.cookies {
		q.AddCookie(c)
	}
	r, err := s.t.H.Do(q)
	if err != nil {
		return nil, errors.New("tplink: no contesta")
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, contesto(r.StatusCode)
	}
	s.cookies = append(s.cookies, r.Cookies()...)
	d, err := io.ReadAll(io.LimitReader(r.Body, maxCuerpo+1))
	if err != nil || len(d) > maxCuerpo {
		return nil, errors.New("tplink: respuesta de más")
	}
	return d, nil
}

// codigo: el error que dice el aparato, con cualquiera de sus nombres.
func codigo(d []byte) error {
	var x map[string]any
	if json.Unmarshal(d, &x) != nil {
		return nil
	}
	for _, k := range []string{"errorCode", "errorcode", "error_code", "error"} {
		c, _ := x[k].(string)
		switch {
		case c == "" || c == "0":
			continue
		case c == "user conflict":
			return ErrOcupado
		case c == "exceeded max attempts" || c == "00000089" || c == "multiple login": // 1.18: varios a la vez, el aparato se cierra 2 h
			return ErrBloqueado
		case c == "login failed":
			return ErrContrasena
		}
		return rechazo(fmt.Sprintf("%.40s", c))
	}
	if ok, hay := x["success"].(bool); hay && !ok {
		return rechazo("no lo hizo")
	}
	return nil
}

// digitos: 16 cifras decimales al azar, como su página arma la llave y el iv de AES.
func digitos() string {
	var b strings.Builder
	for range 16 {
		n, _ := rand.Int(rand.Reader, big.NewInt(10))
		b.WriteString(n.String())
	}
	return b.String()
}

func (s *sesion) cifrarAES(p []byte) (string, error) {
	b, err := aes.NewCipher([]byte(s.llave))
	if err != nil {
		return "", err
	}
	n := aes.BlockSize - len(p)%aes.BlockSize
	p = append(bytes.Clone(p), bytes.Repeat([]byte{byte(n)}, n)...)
	cipher.NewCBCEncrypter(b, []byte(s.iv)).CryptBlocks(p, p)
	return base64.StdEncoding.EncodeToString(p), nil
}

func (s *sesion) descifrarAES(d string) ([]byte, error) {
	c, err := base64.StdEncoding.DecodeString(d)
	if err != nil || len(c) == 0 || len(c)%aes.BlockSize != 0 {
		return nil, errors.New("aes")
	}
	b, err := aes.NewCipher([]byte(s.llave))
	if err != nil {
		return nil, err
	}
	cipher.NewCBCDecrypter(b, []byte(s.iv)).CryptBlocks(c, c)
	n := int(c[len(c)-1])
	if n == 0 || n > aes.BlockSize || n > len(c) {
		return nil, errors.New("relleno")
	}
	return c[:len(c)-n], nil
}

// llave RSA pública como la da su página: módulo y exponente en hex.
type llave struct{ n, e *big.Int }

func publica(x []string) (*llave, error) {
	n, ok1 := new(big.Int).SetString(x[0], 16)
	e, ok2 := new(big.Int).SetString(x[1], 16)
	if !ok1 || !ok2 || n.BitLen() < 256 || n.BitLen() > 4096 || e.Sign() <= 0 {
		return nil, errors.New("tplink: llave que no se entiende")
	}
	return &llave{n, e}, nil
}

// cifrarRSA: PKCS#1 v1.5 a mano (crypto/rsa no acepta llaves de 512 bits, que son las del aparato), en hex.
func cifrarRSA(k *llave, m string) (string, error) {
	tam := (k.n.BitLen() + 7) / 8
	if len(m) > tam-11 {
		return "", errors.New("tplink: trozo de más para su llave")
	}
	b := make([]byte, tam)
	b[1] = 2
	relleno := b[2 : tam-len(m)-1]
	for i := range relleno {
		for relleno[i] == 0 {
			if _, err := rand.Read(relleno[i : i+1]); err != nil {
				return "", err
			}
		}
	}
	copy(b[tam-len(m):], m)
	c := new(big.Int).Exp(new(big.Int).SetBytes(b), k.e, k.n).Bytes()
	return hex.EncodeToString(append(make([]byte, tam-len(c)), c...)), nil
}
