// Package tplink lee los clientes del TP-Link (Archer AXE75) por la API de su página web: entra, lee y sale. Solo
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

	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/reading"
)

var (
	// ErrOcupado: hay otra sesión de administrador; no se expulsa, se reintenta en la siguiente vuelta.
	ErrBusy = errors.New(reading.TplinkBusy)
	// ErrBloqueado: el TP-Link bloqueó la entrada por intentos (2 h); no se toca hasta que pase.
	ErrBlocked = errors.New(reading.TplinkBlocked)
	// ErrContrasena: el aparato no aceptó usuario o contraseña; no se reintenta hasta que cambien (así nunca se llega al bloqueo).
	ErrPassword = errors.New(reading.TplinkPassword)
	// ErrRechazo: un 403 al entrar; puede ser la contraseña o el protocolo. Tampoco se reintenta hasta que cambien los secretos.
	ErrRejection = errors.New(reading.TplinkRejection)
	// ErrSesionPropia: la sesión de antes es de Tonatiuh (no salió, o el recolector murió dentro): no se abre otra hasta que caduque.
	ErrOwnSession = errors.New(reading.TplinkOwnSession)

	errSkipped = errors.New("tplink: otra lectura tiene el candado")
)

// rechazo: un error que dice el aparato (su errorCode o success:false), no uno de la red.
type rejection string

func (r rejection) Error() string { return "tplink: " + string(r) }

const (
	block = 2 * time.Hour
	// shortcut: lo que tarda el aparato en caducar una sesión sin logout, supuesto; medirlo en el ensayo supervisado y ajustarlo.
	sessionExpires = 30 * time.Minute
	maxBody        = 1 << 20
	user           = "admin" // la página lo pone fijo
)

// TPLink es el módulo: su página, la contraseña y cuándo deja de estar bloqueado.
type TPLink struct {
	URL      string // http://192.0.2.7 (por HTTPS solo da una página de «Filtered Content»)
	User     string // vacío: «admin»
	Password logging.Secret
	Port     string // tplink.puerto: el del switch donde cuelga, si el núcleo no lo deduce
	H        *http.Client
	Now      func() time.Time
	Brand    string // archivo con lo que no debe olvidarse al reiniciar (bloqueo, contraseña mala, sesión sin cerrar); vacío: solo en memoria
	Log      *slog.Logger

	mu           sync.Mutex
	readItem     bool                // ya se leyó la marca
	m            brand               // lo que se recuerda
	clientsPath  string              // para las pruebas; vacía: la de siempre
	ssid         map[string]readSsid // la configuración Wi-Fi por banda, en memoria: trae la contraseña, se pide poco
	ssidDeadline time.Duration       // el de cada banda; cero: 10 s
	cert         []string            // la certificación que dijo en la última entrada (para -tplink-una-vez)
}

// ssidLeido: lo que se guardó de una banda (solo el SSID) y cuándo se pidió.
type readSsid struct {
	ssid string
	ok   bool
	when time.Time
}

const (
	everySsid = 24 * time.Hour // la configuración Wi-Fi: al arrancar y luego una vez al día
	retrySsid = time.Hour      // una banda que falló
)

func (t *TPLink) bandsDeadline() time.Duration { return cmp.Or(t.ssidDeadline, 10*time.Second) }

// marca: lo que se guarda en Marca. Nunca la contraseña: de la mala, solo una huella con sal.
type brand struct {
	Until    time.Time `json:"bloqueadoHasta,omitzero"`  // «exceeded max attempts»
	Bad      string    `json:"contrasenaMala,omitempty"` // sal:huella de usuario y contraseña que el aparato no aceptó
	NoLogout time.Time `json:"sinSalirHasta,omitzero"`   // el logout falló: hasta cuándo sigue viva esa sesión en el aparato
	Inside   time.Time `json:"dentroDesde,omitzero"`     // se pone antes de entrar y se quita al salir: si queda, el proceso murió dentro
	BadBy    string    `json:"malaPor,omitempty"`        // «rechazo» si fue un 403; si no, la contraseña
	Cert     []string  `json:"certificacion,omitempty"`  // la que dijo el aparato cuando se marcó la mala: de ella sale el esquema
}

// sesion: lo de una entrada.
type session struct {
	t       *TPLink
	stok    string
	hash    string
	seq     int
	key, iv string
	cookies []*http.Cookie
	mode    mode
}

// modo: lo que la certificación del aparato activa en su página. Sin una conocida, todo falso: lo de 1.17.
type mode struct {
	sha256  bool // 2_login_SHA256: el hash de usuario y contraseña es SHA-256, no MD5
	oaep    bool // 13_rsa_pad_with_pkcs1_oaep: la firma del login va en RSA-OAEP (SHA-1); la contraseña sigue en PKCS#1 v1.5
	replace bool // 12_replace_hash: después del login, h es el SHA-256 de la data cifrada de cada petición
}

// RutaConfig: la página sin login que dice la certificación, la que contestó el aparato; el simulador lleva la misma.
const ConfigPath = "/device_config?form=config"

// modoDe la certificación que da device_config (las cadenas del CertificationEnum del firmware): RG, SG_L1_S2 o CE_RED → SHA-256;
// SG_L1_S2 → también OAEP y replace_hash. Las demás (EU CE, US FCC…) no cambian nada.
func modeOf(cert []string) mode {
	var m mode
	for _, c := range cert {
		switch c {
		case "SG CLS L1 STAGE2":
			m = mode{sha256: true, oaep: true, replace: true}
		case "IMDA TS RG-SEC", "EU CE RED":
			m.sha256 = true
		}
	}
	return m
}

// hashLogin de usuario y contraseña, en hex.
func hashLogin(u, pw string, m mode) string {
	if m.sha256 {
		h := sha256.Sum256([]byte(u + pw))
		return hex.EncodeToString(h[:])
	}
	h := md5.Sum([]byte(u + pw))
	return hex.EncodeToString(h[:])
}

// cadena que se firma: en el login con la llave AES; después, con replace_hash y stok, h es el SHA-256 de la data cifrada.
func (s *session) str(data string, withKey bool) string {
	h := s.hash
	if !withKey && s.mode.replace && s.stok != "" {
		x := sha256.Sum256([]byte(data))
		h = hex.EncodeToString(x[:])
	}
	c := "h=" + h + "&s=" + strconv.Itoa(s.seq+len(data))
	if withKey {
		c = "k=" + s.key + "&i=" + s.iv + "&" + c
	}
	return c
}

// firmarTrozo del login con la llave de form=auth: OAEP (SHA-1, MGF1-SHA1, sin etiqueta, como node-rsa) o PKCS#1 v1.5; en hex.
func signChunk(k *key, chunk string, oaep bool) (string, error) {
	if !oaep {
		return encryptRSA(k, chunk)
	}
	if !k.e.IsInt64() || k.n.BitLen() < 1024 {
		return "", errors.New("tplink: llave que no sirve para OAEP")
	}
	c, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, &rsa.PublicKey{N: k.n, E: int(k.e.Int64())}, []byte(chunk), nil)
	if err != nil {
		return "", errors.New("tplink: trozo de más para su llave")
	}
	size := (k.n.BitLen() + 7) / 8
	return hex.EncodeToString(append(make([]byte, size-len(c)), c...)), nil
}

// contesto: el aparato respondió con un estado HTTP que no es 200.
type answered int

func (c answered) Error() string { return fmt.Sprintf("tplink: contestó %d", int(c)) }

// Leer entra, lee los clientes y sale, también si la lectura falla. Si no pudo salir, lo leído vale y se registra.
// Si -tplink-una-vez tiene el candado, esta vuelta se salta sin tocar el aparato ni mandar lote.
func (t *TPLink) Read(ctx context.Context, _ reading.Orders) (any, error) {
	d, _, err := t.read(ctx, false) // el logout fallido ya quedó registrado
	if errors.Is(err, errSkipped) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return d, nil
}

// UnaVez (recolector -tplink-una-vez): entra, lee y sale una vez, y dice cuántos clientes vio y si cerró la sesión. Nada más.
func (t *TPLink) Once(ctx context.Context, w io.Writer) error {
	d, errLogout, err := t.read(ctx, true)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "certificación: %s\n", cmp.Or(strings.Join(t.cert, ", "), "ninguna")) // No es secreta; dice qué esquema se usó
	closed := "sí"
	if errLogout != nil {
		closed = "no"
	}
	fmt.Fprintf(w, "clientes: %d\nsesión cerrada: %s\n", len(d.Clients), closed)
	return errLogout
}

func (t *TPLink) read(ctx context.Context, wait bool) (d reading.TplinkData, errLogout, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Brand != "" { // la marca es de los dos procesos (-tplink-una-vez y el recolector): uno a la vez
		release, err := take(ctx, t.Brand+".candado", wait)
		if err != nil {
			return d, nil, err
		}
		defer release()
		t.readItem = false // el otro proceso pudo cambiarla
	}
	if !t.readItem && t.Brand != "" { // un reinicio nunca intenta entrar en medio de un bloqueo (eso lo alargaría)
		if b, err := os.ReadFile(t.Brand); err == nil {
			t.m = brand{}
			if json.Unmarshal(b, &t.m) != nil { // la de antes: solo el «hasta» del bloqueo
				t.m.Until, _ = time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
			}
			if !t.m.Inside.IsZero() { // murió dentro: esa sesión es nuestra y sigue viva hasta que caduque
				t.m.NoLogout, t.m.Inside = maxT(t.m.NoLogout, t.m.Inside.Add(sessionExpires)), time.Time{}
			}
		}
		t.readItem = true
	}
	now := t.Now()
	switch {
	case now.Before(t.m.Until):
		return d, nil, ErrBlocked
	case t.m.Bad != "" && t.m.Bad == fingerprint(t.m.Bad, t.user(), t.Password.Value(), schema(t.m.Cert)) && !t.otherSchema(ctx):
		if t.m.BadBy == "rechazo" {
			return d, nil, ErrRejection
		}
		return d, nil, ErrPassword
	case now.Before(t.m.NoLogout): // nuestra sesión de antes sigue abierta: no se abre otra
		return d, nil, ErrOwnSession
	}
	t.m.Inside = now
	t.save()
	s, cert, err := t.login(ctx)
	t.cert = cert
	if err != nil { // no entró: que el siguiente arranque no crea que murió dentro
		t.m.Inside = time.Time{}
		t.save()
	}
	switch {
	case errors.Is(err, ErrBlocked):
		t.m.Until = now.Add(block)
		t.save()
	case errors.Is(err, ErrPassword), errors.Is(err, ErrRejection):
		t.m.Bad, t.m.Cert, t.m.BadBy = fingerprint("", t.user(), t.Password.Value(), schema(cert)), cert, ""
		if errors.Is(err, ErrRejection) {
			t.m.BadBy = "rechazo"
		}
		t.save()
	case err == nil && t.m.Bad != "":
		t.m.Bad, t.m.Cert, t.m.BadBy = "", nil, ""
		t.save()
	}
	if err != nil {
		return d, nil, err
	}
	d, err = s.clients(ctx)
	_, errLogout = s.ask(context.WithoutCancel(ctx), "/admin/system?form=logout", "operation=write", false)
	t.m.Inside = time.Time{}
	if errLogout != nil {
		t.m.NoLogout = now.Add(sessionExpires)
	}
	t.save()
	if errLogout != nil {
		if t.Log != nil {
			t.Log.Warn("tplink: no cerró la sesión; no abre otra hasta que el aparato la caduque", "error", errLogout, "hasta", t.m.NoLogout)
		}
	}
	if err != nil {
		return d, errLogout, err
	}
	if u, err := url.Parse(t.URL); err == nil {
		d.IP = u.Hostname()
	}
	d.Port = t.Port
	return d, errLogout, nil
}

func maxT(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// tomar el candado (flock) de la marca. Sin esperar: si otro lo tiene, errSaltada. Esperando: lo intenta hasta que venza ctx.
func take(ctx context.Context, rpath string, wait bool) (func(), error) {
	f, err := os.OpenFile(rpath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN); f.Close() }, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || !wait {
			f.Close()
			if errors.Is(err, syscall.EWOULDBLOCK) {
				return nil, errSkipped
			}
			return nil, err
		}
		select {
		case <-ctx.Done():
			f.Close()
			return nil, errors.Join(errSkipped, ctx.Err())
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// otroEsquema: con la marca puesta, si device_config contestó bien y su certificación pide otro esquema que el de la marca:
// entonces se intenta una vez con el nuevo. Un 404, un rechazo o un fallo no cuentan como cambio (si el aparato alterna, no se gastan
// intentos).
func (t *TPLink) otherSchema(ctx context.Context) bool {
	cert, said, err := (&session{t: t}).certification(ctx)
	return err == nil && said && schema(cert) != schema(t.m.Cert)
}

func (t *TPLink) user() string { return cmp.Or(t.User, user) }

// guardar la marca; si no se puede, queda en memoria.
func (t *TPLink) save() {
	if t.Brand == "" {
		return
	}
	if b, err := json.Marshal(t.m); err == nil {
		_ = os.WriteFile(t.Brand, append(b, '\n'), 0o600)
	}
}

// huella de usuario y contraseña con la sal de antes (de «sal:huella»), o con una nueva si no hay.
// versionEsquema: súbela si cambia cómo se entra con una misma certificación; así una contraseña marcada como mala con el esquema de
// antes se intenta una vez con el nuevo.
const schemaVersion = "1.18"

// esquema con que se entra con esa certificación: la versión y el modo.
func schema(cert []string) string {
	m, n := modeOf(cert), "1.17"
	switch {
	case m.oaep:
		n = "sg"
	case m.sha256:
		n = "sha256"
	}
	return schemaVersion + "/" + n
}

// huella de usuario, contraseña y esquema, con la sal de antes (de «sal:huella»), o con una nueva si no hay.
func fingerprint(before, u, pw, corner string) string {
	out, _, _ := strings.Cut(before, ":")
	if out == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		out = hex.EncodeToString(b)
	}
	h := sha256.Sum256([]byte(out + "\x00" + u + "\x00" + pw + "\x00" + corner))
	return out + ":" + hex.EncodeToString(h[:])
}

// entrar: la certificación, las llaves y el login. Devuelve también la certificación que dijo el aparato.
func (t *TPLink) login(ctx context.Context) (*session, []string, error) {
	s := &session{t: t}
	cert, _, err := s.certification(ctx)
	if err != nil {
		return nil, nil, err
	}
	s.mode = modeOf(cert)
	r, err := s.login(ctx)
	return r, cert, err
}

// certificacion que dice device_config, sin sesión (no es un intento de entrar); dicha es que contestó bien. Si no la tiene (404,
// success:false), nula y no dicha: el esquema de 1.17. Si falla de paso (red, plazo, 5xx), un error: esa vuelta no entra.
func (s *session) certification(ctx context.Context) (cert []string, said bool, err error) {
	var c struct {
		Certification []string `json:"certification"`
	}
	var not rejection
	var st answered
	switch err := s.clear(ctx, ConfigPath, &c); {
	case err == nil:
		return c.Certification, true, nil
	case errors.As(err, &st) && st == http.StatusNotFound, errors.As(err, &not):
		return nil, false, nil
	default:
		return nil, false, fmt.Errorf("tplink: no dijo su certificación; se reintenta en la siguiente vuelta: %w", err)
	}
}

func (s *session) login(ctx context.Context) (*session, error) {
	t := s.t
	var k struct {
		Password []string `json:"password"`
	}
	if err := s.clear(ctx, "/login?form=keys", &k); err != nil || len(k.Password) != 2 {
		return nil, errors.Join(errors.New("tplink: no dio su llave"), err)
	}
	var a struct {
		Key []string `json:"key"`
		Seq int      `json:"seq"`
	}
	if err := s.clear(ctx, "/login?form=auth", &a); err != nil || len(a.Key) != 2 {
		return nil, errors.Join(errors.New("tplink: no dio la llave de la firma"), err)
	}
	keyName, err := publishes(k.Password)
	if err != nil {
		return nil, err
	}
	signing, err := publishes(a.Key)
	if err != nil {
		return nil, err
	}
	s.hash, s.seq, s.key, s.iv = hashLogin(t.user(), t.Password.Value(), s.mode), a.Seq, digits(), digits()
	pw, err := encryptRSA(keyName, t.Password.Value())
	if err != nil {
		return nil, err
	}
	var r struct {
		Stok string `json:"stok"`
	}
	body := "password=" + pw + "&operation=login&confirm=false" // nunca true: expulsaría a quien esté dentro
	if err := s.encrypted(ctx, "/login?form=login", body, signing, &r); err != nil {
		var not rejection
		var c answered
		switch {
		case errors.As(err, &c) && c == http.StatusForbidden: // Contraseña o protocolo; no se reintenta
			return nil, ErrRejection
		case errors.As(err, &not): // cualquier otro «no» del aparato al entrar: como contraseña mala, para no llegar al bloqueo
			return nil, ErrPassword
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
func (s *session) clients(ctx context.Context) (reading.TplinkData, error) {
	rpath := s.t.clientsPath
	if rpath == "" {
		rpath = "/admin/smart_network?form=game_accelerator"
	}
	var l []struct {
		Mac           string `json:"mac"`
		Ip            string `json:"ip"`
		DeviceName    string `json:"deviceName"`
		DeviceTag     string `json:"deviceTag"`
		IsGuest       bool   `json:"isGuest"`
		Online        *bool  `json:"online"`
		DownloadSpeed any    `json:"downloadSpeed"` // bytes por segundo
		UploadSpeed   any    `json:"uploadSpeed"`
		TxRate        any    `json:"txrate"`     // kbps
		OnlineTime    any    `json:"onlineTime"` // segundos
	}
	if err := s.encrypted(ctx, rpath, "operation=loadDevice", nil, &l); err != nil {
		return reading.TplinkData{}, err
	}
	d := reading.TplinkData{Clients: []reading.TplinkClient{}}
	var forms []string // el formulario Wi-Fi de cada cliente, en su orden
	for _, x := range l {
		mac := reading.MAC(strings.ReplaceAll(x.Mac, "-", ":"))
		if mac == "" || x.DeviceTag == "offline" || x.Online != nil && !*x.Online || x.Ip == "" || x.Ip == "0.0.0.0" {
			continue
		}
		c := reading.TplinkClient{MAC: mac, IP: x.Ip, Name: reading.FromDevice(x.DeviceName), Guest: x.IsGuest}
		if n, ok := integer(x.DownloadSpeed); ok && n >= 0 {
			c.DownloadBps = new(n * 8)
		}
		if n, ok := integer(x.UploadSpeed); ok && n >= 0 {
			c.UploadBps = new(n * 8)
		}
		if n, ok := integer(x.TxRate); ok && n >= 50 { // menos saldría «0.0 Mb/s»: sin dato
			c.Mbps = new(math.Round(float64(n)/100) / 10) // kbps → Mbps con un decimal, como su página
		}
		if n, ok := integer(x.OnlineTime); ok && n > 0 {
			c.ConnectedS = new(n)
		}
		switch t := x.DeviceTag; {
		case t == "wired":
			c.Wired = true
		case strings.HasPrefix(t, "2.4G"):
			c.Band = "2.4 GHz"
		case strings.HasPrefix(t, "5G"):
			c.Band = "5 GHz"
		case strings.HasPrefix(t, "6G"):
			c.Band = "6 GHz"
		}
		d.Clients = append(d.Clients, c)
		forms = append(forms, formWifi(x.DeviceTag))
	}
	var ask []string
	for _, f := range forms {
		if f != "" && !slices.Contains(ask, f) {
			ask = append(ask, f)
		}
	}
	ssid := s.ssids(ctx, ask) // una vez por vuelta, solo las bandas que se usan
	for i, f := range forms {
		d.Clients[i].SSID = ssid[f]
	}
	return d, nil
}

// entero como lo lee su página (parseInt): un número, o una cadena que empieza con cifras (con signo). Lo demás: no hay.
func integer(v any) (int64, bool) {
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

// ssids de las bandas pedidas, de su configuración Wi-Fi, con lo guardado en memoria: cada banda se pide al arrancar y luego una
// vez al día (o a la hora si falló). Esas respuestas traen la contraseña del Wi-Fi: se decodifican en una estructura que solo tiene
// ssid y enable, y nada más se guarda; un error solo dice qué banda. Cada banda con su plazo. Apagada o que falle: sin SSID.
func (s *session) ssids(ctx context.Context, forms []string) map[string]string {
	t, now := s.t, s.t.Now()
	if t.ssid == nil {
		t.ssid = map[string]readSsid{}
	}
	r := map[string]string{}
	for _, f := range forms {
		if x, there := t.ssid[f]; there && (x.ok && now.Sub(x.when) < everySsid || !x.ok && now.Sub(x.when) < retrySsid) {
			r[f] = x.ssid
			continue
		}
		var w struct {
			Ssid   string `json:"ssid"`
			Enable any    `json:"enable"`
		}
		cx, end := context.WithTimeout(ctx, t.bandsDeadline())
		err := s.encrypted(cx, "/admin/wireless?form="+f, "operation=read", nil, &w)
		end()
		x := readSsid{ok: err == nil, when: now}
		if e, _ := w.Enable.(string); err == nil && (w.Enable == true || e == "on" || e == "1" || e == "true") {
			x.ssid = reading.FromDevice(w.Ssid)
		}
		if err != nil && t.Log != nil {
			t.Log.Debug("tplink: sin el SSID de una banda", "banda", f) // sin el error: puede traer lo que dijo el aparato
		}
		t.ssid[f], r[f] = x, x.ssid
	}
	return r
}

// claro: una petición sin cifrar (las dos llaves de antes de entrar).
func (s *session) clear(ctx context.Context, rpath string, destination any) error {
	r, err := s.post(ctx, rpath, "operation=read")
	if err != nil {
		return err
	}
	var x struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(r, &x); err != nil {
		return errors.New("tplink: respuesta que no se entiende")
	}
	if err := code(r); err != nil {
		return err
	}
	return json.Unmarshal(x.Data, destination)
}

// cifrado: el cuerpo en AES y firmado; con firma (el login) la firma va con RSA y lleva la llave AES. La respuesta, descifrada.
func (s *session) encrypted(ctx context.Context, rpath, body string, signing *key, destination any) error {
	r, err := s.ask(ctx, rpath, body, signing != nil, signing)
	if err != nil {
		return err
	}
	var x struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(r, &x); err != nil {
		return errors.New("tplink: respuesta que no se entiende")
	}
	if destination == nil {
		return nil
	}
	return json.Unmarshal(x.Data, destination)
}

// pedir: cifra, firma, manda y descifra. Devuelve el JSON descifrado; un errorCode es un error.
func (s *session) ask(ctx context.Context, rpath, body string, withKey bool, signing ...*key) ([]byte, error) {
	data, err := s.encryptAES([]byte(body))
	if err != nil {
		return nil, err
	}
	str := s.str(data, withKey)
	var sign strings.Builder
	for i := 0; i < len(str); i += 53 {
		chunk := str[i:min(i+53, len(str))]
		if withKey {
			c, err := signChunk(signing[0], chunk, s.mode.oaep)
			if err != nil {
				return nil, err
			}
			sign.WriteString(c)
			continue
		}
		m := hmac.New(sha256.New, []byte("k="+s.key+"&i="+s.iv))
		m.Write([]byte(chunk))
		sign.WriteString(hex.EncodeToString(m.Sum(nil)))
	}
	r, err := s.post(ctx, rpath, "sign="+sign.String()+"&data="+url.QueryEscape(data))
	if err != nil {
		return nil, err
	}
	var x struct {
		Data string `json:"data"`
	}
	if err := code(r); err != nil { // uno sin cifrar (p. ej. la sesión ya no vale)
		return nil, err
	}
	if json.Unmarshal(r, &x) != nil || x.Data == "" {
		return nil, errors.New("tplink: respuesta que no se entiende")
	}
	clear, err := s.decryptAES(x.Data)
	if err != nil {
		return nil, errors.New("tplink: respuesta que no se descifra")
	}
	return clear, code(clear)
}

func (s *session) post(ctx context.Context, rpath, body string) ([]byte, error) {
	q, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(s.t.URL, "/")+"/cgi-bin/luci/;stok="+s.stok+rpath, strings.NewReader(body))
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
		return nil, answered(r.StatusCode)
	}
	s.cookies = append(s.cookies, r.Cookies()...)
	d, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(d) > maxBody {
		return nil, errors.New("tplink: respuesta de más")
	}
	return d, nil
}

// codigo: el error que dice el aparato, con cualquiera de sus nombres.
func code(d []byte) error {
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
			return ErrBusy
		case c == "exceeded max attempts" || c == "00000089" || c == "multiple login": // Varios a la vez, el aparato se cierra 2 h
			return ErrBlocked
		case c == "login failed":
			return ErrPassword
		}
		return rejection(fmt.Sprintf("%.40s", c))
	}
	if ok, there := x["success"].(bool); there && !ok {
		return rejection("no lo hizo")
	}
	return nil
}

// digitos: 16 cifras decimales al azar, como su página arma la llave y el iv de AES.
func digits() string {
	var b strings.Builder
	for range 16 {
		n, _ := rand.Int(rand.Reader, big.NewInt(10))
		b.WriteString(n.String())
	}
	return b.String()
}

func (s *session) encryptAES(p []byte) (string, error) {
	b, err := aes.NewCipher([]byte(s.key))
	if err != nil {
		return "", err
	}
	n := aes.BlockSize - len(p)%aes.BlockSize
	p = append(bytes.Clone(p), bytes.Repeat([]byte{byte(n)}, n)...)
	cipher.NewCBCEncrypter(b, []byte(s.iv)).CryptBlocks(p, p)
	return base64.StdEncoding.EncodeToString(p), nil
}

func (s *session) decryptAES(d string) ([]byte, error) {
	c, err := base64.StdEncoding.DecodeString(d)
	if err != nil || len(c) == 0 || len(c)%aes.BlockSize != 0 {
		return nil, errors.New("aes")
	}
	b, err := aes.NewCipher([]byte(s.key))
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
type key struct{ n, e *big.Int }

func publishes(x []string) (*key, error) {
	n, ok1 := new(big.Int).SetString(x[0], 16)
	e, ok2 := new(big.Int).SetString(x[1], 16)
	if !ok1 || !ok2 || n.BitLen() < 256 || n.BitLen() > 4096 || e.Sign() <= 0 {
		return nil, errors.New("tplink: llave que no se entiende")
	}
	return &key{n, e}, nil
}

// cifrarRSA: PKCS#1 v1.5 a mano (crypto/rsa no acepta llaves de 512 bits, que son las del aparato), en hex.
func encryptRSA(k *key, m string) (string, error) {
	size := (k.n.BitLen() + 7) / 8
	if len(m) > size-11 {
		return "", errors.New("tplink: trozo de más para su llave")
	}
	b := make([]byte, size)
	b[1] = 2
	padding := b[2 : size-len(m)-1]
	for i := range padding {
		for padding[i] == 0 {
			if _, err := rand.Read(padding[i : i+1]); err != nil {
				return "", err
			}
		}
	}
	copy(b[size-len(m):], m)
	c := new(big.Int).Exp(new(big.Int).SetBytes(b), k.e, k.n).Bytes()
	return hex.EncodeToString(append(make([]byte, size-len(c)), c...)), nil
}
