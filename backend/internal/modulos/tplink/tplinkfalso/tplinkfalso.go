// Package tplinkfalso hace de TP-Link AXE75 (firmware 1.10.5) para las pruebas: el mismo esquema de su página web (llaves RSA de 512
// bits, AES-128-CBC del cuerpo, firma por trozos), con llaves de prueba. No lleva nada del código del aparato: solo lo que hace.
package tplinkfalso

import (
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
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Red: una banda de su configuración Wi-Fi.
type Red struct {
	SSID   string
	Enable any // «on»/«off», o true/false
}

// PSK: la contraseña de mentira que el simulador manda en su configuración Wi-Fi; nada de lo que produce el conector debe llevarla.
const PSK = "psk-de-mentira-7Hq2"

// RutaConfig (1.18): la página sin login que dice la certificación del aparato (la misma que el módulo).
const RutaConfig = "/device_config?form=config"

// Cliente como lo da su lista de equipos.
type Cliente struct {
	MAC           string `json:"mac"`
	IP            string `json:"ip"`
	DeviceName    string `json:"deviceName"`
	DeviceTag     string `json:"deviceTag"`
	Online        *bool  `json:"online,omitempty"`
	IsGuest       bool   `json:"isGuest"`
	DownloadSpeed int64  `json:"downloadSpeed"` // bytes por segundo
	UploadSpeed   int64  `json:"uploadSpeed"`
	TxRate        any    `json:"txrate,omitempty"`     // kbps, número o cadena (1.19)
	RxRate        any    `json:"rxrate,omitempty"`     // kbps
	OnlineTime    any    `json:"onlineTime,omitempty"` // segundos, número o cadena
}

// Aparato falso.
type Aparato struct {
	Contrasena string
	Clientes   []Cliente
	OtroDentro bool   // ya hay un admin con sesión: «user conflict» si no se fuerza
	Bloqueado  bool   // «exceeded max attempts»
	SinSalida  bool   // el logout falla (la sesión sigue abierta en el aparato)
	Rechazo    string // si no es vacío, el login lo rechaza con este errorcode (otro que «login failed»)
	// Certificacion (1.18) la dice device_config. Con «SG CLS L1 STAGE2» (SG_L1_S2), como el AXE75 del estudio: llaves de 1024 bits,
	// hash SHA-256 de usuario y contraseña, la firma del login en RSA-OAEP (SHA-1), la contraseña en PKCS#1 v1.5, y en lo demás la firma
	// con h = SHA-256 de la data cifrada (replace_hash). Una firma del login que no se descifra es un 403, como en el aparato.
	Certificacion []string
	Prohibido     bool // el login contesta 403 siempre
	ConfigEstado  int  // si no es 0, device_config contesta ese estado HTTP (503: pasajero; 404: no existe)
	// Inalambrico (1.19): la configuración Wi-Fi por formulario («wireless_2g», «wireless_5g»…): ssid y enable. Cada respuesta lleva
	// también la contraseña de mentira PSK, como el aparato lleva la de verdad.
	Inalambrico map[string]Red
	Leidos      []string      // formularios inalámbricos que se pidieron
	Lento       time.Duration // si no es 0, la configuración Wi-Fi tarda esto en contestar

	mu       sync.Mutex
	srv      *httptest.Server
	clave    *llave // la de la contraseña
	firma    *llave // la de la firma
	seq      int
	aes      []byte // key e iv de la sesión: los manda el login
	iv       []byte
	stok     string
	Entradas int // logins que pasaron
	Salidas  int // logouts
	Forzados int // logins con confirm=true (nunca deben llegar)
	Tocados  []string
}

type llave struct {
	n, e, d *big.Int
	priv    *rsa.PrivateKey // solo en SG_L1_S2 (para descifrar OAEP)
}

// sg: el modo SG_L1_S2.
func (a *Aparato) sg() bool { return slices.Contains(a.Certificacion, "SG CLS L1 STAGE2") }

func nueva1024(t testing.TB) *llave {
	k, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	return &llave{k.N, big.NewInt(int64(k.E)), k.D, k}
}

// hash de usuario y contraseña: MD5, o SHA-256 en SG_L1_S2.
func (a *Aparato) hash() string {
	if a.sg() {
		h := sha256.Sum256([]byte("admin" + a.Contrasena))
		return hex.EncodeToString(h[:])
	}
	h := md5.Sum([]byte("admin" + a.Contrasena))
	return hex.EncodeToString(h[:])
}

func nueva(t testing.TB) *llave {
	for {
		p, err := rand.Prime(rand.Reader, 256)
		if err != nil {
			t.Fatal(err)
		}
		q, err := rand.Prime(rand.Reader, 256)
		if err != nil {
			t.Fatal(err)
		}
		n := new(big.Int).Mul(p, q)
		phi := new(big.Int).Mul(new(big.Int).Sub(p, big.NewInt(1)), new(big.Int).Sub(q, big.NewInt(1)))
		e := big.NewInt(65537)
		d := new(big.Int).ModInverse(e, phi)
		if d != nil && n.BitLen() == 512 {
			return &llave{n: n, e: e, d: d}
		}
	}
}

// descifrar un bloque RSA PKCS#1 v1.5 (tipo 2).
func (k *llave) descifrar(c []byte) (string, error) {
	m := new(big.Int).Exp(new(big.Int).SetBytes(c), k.d, k.n).Bytes()
	if len(m) < 2 || m[0] != 2 {
		return "", fmt.Errorf("relleno")
	}
	i := strings.IndexByte(string(m[1:]), 0)
	if i < 0 {
		return "", fmt.Errorf("relleno")
	}
	return string(m[i+2:]), nil
}

// Nuevo aparato, ya escuchando.
func Nuevo(t testing.TB, a *Aparato) *Aparato {
	a.clave, a.firma, a.seq = nueva(t), nueva(t), 1000
	if a.sg() {
		a.clave, a.firma = nueva1024(t), nueva1024(t)
	}
	a.srv = httptest.NewServer(http.HandlerFunc(a.servir))
	t.Cleanup(a.srv.Close)
	return a
}

// URL de su página.
func (a *Aparato) URL() string { return a.srv.URL }

func (a *Aparato) servir(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	pre, resto, _ := strings.Cut(r.URL.Path, ";stok=")
	stok, ruta, _ := strings.Cut(resto, "/")
	ruta = "/" + ruta + "?" + r.URL.RawQuery
	a.Tocados = append(a.Tocados, ruta)
	if r.Method != http.MethodPost || pre != "/cgi-bin/luci/" {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "", 400)
		return
	}
	claro := func(x any) { _ = json.NewEncoder(w).Encode(x) }
	switch ruta {
	case RutaConfig:
		if a.ConfigEstado != 0 {
			http.Error(w, "", a.ConfigEstado)
			return
		}
		if a.Certificacion == nil { // un firmware sin esa página
			claro(map[string]any{"success": false, "errorcode": "not found"})
			return
		}
		claro(map[string]any{"success": true, "data": map[string]any{"certification": a.Certificacion}})
		return
	case "/login?form=keys":
		claro(map[string]any{"success": true, "data": map[string]any{"password": []string{a.clave.n.Text(16), a.clave.e.Text(16)}}})
		return
	case "/login?form=auth":
		claro(map[string]any{"success": true, "data": map[string]any{"key": []string{a.firma.n.Text(16), a.firma.e.Text(16)}, "seq": a.seq}})
		return
	}
	// lo demás va cifrado y firmado
	datos, sign := r.PostForm.Get("data"), r.PostForm.Get("sign")
	if ruta == "/login?form=login" {
		if a.Prohibido {
			http.Error(w, "", 403)
			return
		}
		var cadena strings.Builder
		tam := (a.firma.n.BitLen() + 7) / 8 * 2
		for i := 0; i+tam <= len(sign); i += tam {
			b, _ := hex.DecodeString(sign[i : i+tam])
			x, err := a.firma.descifrar(b)
			if a.sg() {
				var y []byte
				y, err = rsa.DecryptOAEP(sha1.New(), nil, a.firma.priv, b, nil)
				x = string(y)
			}
			if err != nil {
				http.Error(w, "", 403) // como el aparato
				return
			}
			cadena.WriteString(x)
		}
		v, _ := url.ParseQuery(cadena.String())
		a.aes, a.iv = []byte(v.Get("k")), []byte(v.Get("i"))
		if !a.firmaBien(v.Get("h"), v.Get("s"), datos) {
			http.Error(w, "", 403)
			return
		}
	} else if stok != a.stok || a.stok == "" || !a.hmacBien(sign, datos) {
		claro(map[string]any{"errorcode": "timeout", "success": false})
		return
	}
	cuerpo, err := a.descifrarAES(datos)
	if err != nil {
		http.Error(w, "", 400)
		return
	}
	q, _ := url.ParseQuery(cuerpo)
	cifrado := func(x any) {
		j, _ := json.Marshal(x)
		claro(map[string]string{"data": a.cifrarAES(j)})
	}
	switch ruta {
	case "/login?form=login":
		b, _ := hex.DecodeString(q.Get("password"))
		pw, err := a.clave.descifrar(b)
		switch {
		case a.Bloqueado:
			cifrado(map[string]any{"success": false, "errorcode": "exceeded max attempts"})
		case a.Rechazo != "":
			cifrado(map[string]any{"success": false, "errorcode": a.Rechazo})
		case err != nil || pw != a.Contrasena:
			cifrado(map[string]any{"success": false, "errorcode": "login failed"})
		case a.OtroDentro && q.Get("confirm") != "true":
			cifrado(map[string]any{"success": false, "errorcode": "user conflict"})
		default:
			if q.Get("confirm") == "true" {
				a.Forzados++
			}
			a.Entradas++
			a.stok = "stok" + strconv.Itoa(a.Entradas)
			http.SetCookie(w, &http.Cookie{Name: "sysauth", Value: "s" + a.stok})
			cifrado(map[string]any{"success": true, "data": map[string]any{"stok": a.stok}})
		}
	case "/admin/smart_network?form=game_accelerator":
		if q.Get("operation") != "loadDevice" {
			cifrado(map[string]any{"success": false, "errorcode": "invalid"})
			return
		}
		cifrado(map[string]any{"success": true, "data": a.Clientes})
	case "/admin/wireless?form=wireless_2g", "/admin/wireless?form=wireless_5g", "/admin/wireless?form=wireless_5g_2", "/admin/wireless?form=wireless_6g":
		form := strings.TrimPrefix(ruta, "/admin/wireless?form=")
		a.Leidos = append(a.Leidos, form)
		if a.Lento > 0 {
			a.mu.Unlock()
			select {
			case <-r.Context().Done():
			case <-time.After(a.Lento):
			}
			a.mu.Lock()
		}
		r, hay := a.Inalambrico[form]
		if !hay || q.Get("operation") != "read" {
			cifrado(map[string]any{"success": false, "errorcode": "not support " + PSK}) // ni en un error debe salir
			return
		}
		cifrado(map[string]any{"success": true, "data": map[string]any{"ssid": r.SSID, "enable": r.Enable, "hidden": "off", "encryption": "psk", "psk_key": PSK, "wpa_key": PSK, "psk_version": "auto"}})
	case "/admin/system?form=logout":
		if q.Get("operation") != "write" { // como el simulador de Release
			cifrado(map[string]any{"success": false, "errorcode": "invalid"})
			return
		}
		if a.SinSalida {
			cifrado(map[string]any{"success": false, "errorcode": "unknown"})
			return
		}
		a.Salidas++
		a.stok = ""
		cifrado(map[string]any{"success": true})
	default:
		cifrado(map[string]any{"success": false, "errorcode": "not found"})
	}
}

// firmaBien en el login: como el simulador de Release, solo la cuenta; la contraseña mala la dice «login failed», no la firma.
func (a *Aparato) firmaBien(h, s, datos string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && len(h) == len(a.hash()) && n == a.seq+len(datos)
}

func (a *Aparato) hmacBien(sign, datos string) bool {
	h := a.hash()
	if a.sg() { // replace_hash
		x := sha256.Sum256([]byte(datos))
		h = hex.EncodeToString(x[:])
	}
	cadena := "h=" + h + "&s=" + strconv.Itoa(a.seq+len(datos))
	var quiero strings.Builder
	for i := 0; i < len(cadena); i += 53 {
		m := hmac.New(sha256.New, []byte("k="+string(a.aes)+"&i="+string(a.iv)))
		m.Write([]byte(cadena[i:min(i+53, len(cadena))]))
		quiero.WriteString(hex.EncodeToString(m.Sum(nil)))
	}
	return hmac.Equal([]byte(quiero.String()), []byte(sign))
}

func (a *Aparato) descifrarAES(d string) (string, error) {
	c, err := base64.StdEncoding.DecodeString(d)
	if err != nil || len(c)%aes.BlockSize != 0 || len(c) == 0 {
		return "", fmt.Errorf("aes")
	}
	b, err := aes.NewCipher(a.aes)
	if err != nil {
		return "", err
	}
	cipher.NewCBCDecrypter(b, a.iv).CryptBlocks(c, c)
	p := int(c[len(c)-1])
	if p == 0 || p > aes.BlockSize || p > len(c) {
		return "", fmt.Errorf("relleno")
	}
	return string(c[:len(c)-p]), nil
}

func (a *Aparato) cifrarAES(p []byte) string {
	b, _ := aes.NewCipher(a.aes)
	n := aes.BlockSize - len(p)%aes.BlockSize
	p = append(p, []byte(strings.Repeat(string(rune(n)), n))...)
	cipher.NewCBCEncrypter(b, a.iv).CryptBlocks(p, p)
	return base64.StdEncoding.EncodeToString(p)
}
