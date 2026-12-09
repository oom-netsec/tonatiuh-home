// Package tplinkfalso hace de TP-Link Archer AXE75 para las pruebas: el mismo esquema de su página web (llaves RSA de 512
// bits, AES-128-CBC del cuerpo, firma por trozos), con llaves de prueba. No lleva nada del código del aparato: solo lo que hace.
package faketplink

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
type Network struct {
	SSID   string
	Enable any // «on»/«off», o true/false
}

// PSK: la contraseña de mentira que el simulador manda en su configuración Wi-Fi; nada de lo que produce el conector debe llevarla.
const PSK = "psk-de-mentira-7Hq2"

// RutaConfig: la página sin login que dice la certificación del aparato (la misma que el módulo).
const ConfigPath = "/device_config?form=config"

// Cliente como lo da su lista de equipos.
type Client struct {
	MAC           string `json:"mac"`
	IP            string `json:"ip"`
	DeviceName    string `json:"deviceName"`
	DeviceTag     string `json:"deviceTag"`
	Online        *bool  `json:"online,omitempty"`
	IsGuest       bool   `json:"isGuest"`
	DownloadSpeed int64  `json:"downloadSpeed"` // bytes por segundo
	UploadSpeed   int64  `json:"uploadSpeed"`
	TxRate        any    `json:"txrate,omitempty"`     // kbps, número o cadena
	RxRate        any    `json:"rxrate,omitempty"`     // kbps
	OnlineTime    any    `json:"onlineTime,omitempty"` // segundos, número o cadena
}

// Aparato falso.
type Device struct {
	Password    string
	Clients     []Client
	OtherInside bool   // ya hay un admin con sesión: «user conflict» si no se fuerza
	Blocked     bool   // «exceeded max attempts»
	NoOut       bool   // el logout falla (la sesión sigue abierta en el aparato)
	Rejection   string // si no es vacío, el login lo rechaza con este errorcode (otro que «login failed»)
	// Certificacion la dice device_config. Con «SG CLS L1 STAGE2» (SG_L1_S2), como el AXE75: llaves de 1024 bits,
	// hash SHA-256 de usuario y contraseña, la firma del login en RSA-OAEP (SHA-1), la contraseña en PKCS#1 v1.5, y en lo demás la firma
	// con h = SHA-256 de la data cifrada (replace_hash). Una firma del login que no se descifra es un 403, como en el aparato.
	Certification []string
	Forbidden     bool // el login contesta 403 siempre
	StateConfig   int  // si no es 0, device_config contesta ese estado HTTP (503: pasajero; 404: no existe)
	// Inalambrico: la configuración Wi-Fi por formulario («wireless_2g», «wireless_5g»…): ssid y enable. Cada respuesta lleva
	// también la contraseña de mentira PSK, como el aparato lleva la de verdad.
	Wireless map[string]Network
	Read     []string      // formularios inalámbricos que se pidieron
	Slow     time.Duration // si no es 0, la configuración Wi-Fi tarda esto en contestar

	mu      sync.Mutex
	srv     *httptest.Server
	keyName *key // la de la contraseña
	signing *key // la de la firma
	seq     int
	aes     []byte // key e iv de la sesión: los manda el login
	iv      []byte
	stok    string
	Entries int // logins que pasaron
	Exits   int // logouts
	Forced  int // logins con confirm=true (nunca deben llegar)
	Touched []string
}

type key struct {
	n, e, d *big.Int
	priv    *rsa.PrivateKey // solo en SG_L1_S2 (para descifrar OAEP)
}

// sg: el modo SG_L1_S2.
func (a *Device) sg() bool { return slices.Contains(a.Certification, "SG CLS L1 STAGE2") }

func new1024(t testing.TB) *key {
	k, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	return &key{k.N, big.NewInt(int64(k.E)), k.D, k}
}

// hash de usuario y contraseña: MD5, o SHA-256 en SG_L1_S2.
func (a *Device) hash() string {
	if a.sg() {
		h := sha256.Sum256([]byte("admin" + a.Password))
		return hex.EncodeToString(h[:])
	}
	h := md5.Sum([]byte("admin" + a.Password))
	return hex.EncodeToString(h[:])
}

func newOne(t testing.TB) *key {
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
			return &key{n: n, e: e, d: d}
		}
	}
}

// descifrar un bloque RSA PKCS#1 v1.5 (tipo 2).
func (k *key) decrypt(c []byte) (string, error) {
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
func New(t testing.TB, a *Device) *Device {
	a.keyName, a.signing, a.seq = newOne(t), newOne(t), 1000
	if a.sg() {
		a.keyName, a.signing = new1024(t), new1024(t)
	}
	a.srv = httptest.NewServer(http.HandlerFunc(a.serve))
	t.Cleanup(a.srv.Close)
	return a
}

// URL de su página.
func (a *Device) URL() string { return a.srv.URL }

func (a *Device) serve(w http.ResponseWriter, r *http.Request) {
	a.mu.Lock()
	defer a.mu.Unlock()
	pre, rest, _ := strings.Cut(r.URL.Path, ";stok=")
	stok, rpath, _ := strings.Cut(rest, "/")
	rpath = "/" + rpath + "?" + r.URL.RawQuery
	a.Touched = append(a.Touched, rpath)
	if r.Method != http.MethodPost || pre != "/cgi-bin/luci/" {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "", 400)
		return
	}
	clear := func(x any) { _ = json.NewEncoder(w).Encode(x) }
	switch rpath {
	case ConfigPath:
		if a.StateConfig != 0 {
			http.Error(w, "", a.StateConfig)
			return
		}
		if a.Certification == nil { // un firmware sin esa página
			clear(map[string]any{"success": false, "errorcode": "not found"})
			return
		}
		clear(map[string]any{"success": true, "data": map[string]any{"certification": a.Certification}})
		return
	case "/login?form=keys":
		clear(map[string]any{"success": true, "data": map[string]any{"password": []string{a.keyName.n.Text(16), a.keyName.e.Text(16)}}})
		return
	case "/login?form=auth":
		clear(map[string]any{"success": true, "data": map[string]any{"key": []string{a.signing.n.Text(16), a.signing.e.Text(16)}, "seq": a.seq}})
		return
	}
	// lo demás va cifrado y firmado
	data, sign := r.PostForm.Get("data"), r.PostForm.Get("sign")
	if rpath == "/login?form=login" {
		if a.Forbidden {
			http.Error(w, "", 403)
			return
		}
		var str strings.Builder
		size := (a.signing.n.BitLen() + 7) / 8 * 2
		for i := 0; i+size <= len(sign); i += size {
			b, _ := hex.DecodeString(sign[i : i+size])
			x, err := a.signing.decrypt(b)
			if a.sg() {
				var and []byte
				and, err = rsa.DecryptOAEP(sha1.New(), nil, a.signing.priv, b, nil)
				x = string(and)
			}
			if err != nil {
				http.Error(w, "", 403) // como el aparato
				return
			}
			str.WriteString(x)
		}
		v, _ := url.ParseQuery(str.String())
		a.aes, a.iv = []byte(v.Get("k")), []byte(v.Get("i"))
		if !a.okSigning(v.Get("h"), v.Get("s"), data) {
			http.Error(w, "", 403)
			return
		}
	} else if stok != a.stok || a.stok == "" || !a.okHmac(sign, data) {
		clear(map[string]any{"errorcode": "timeout", "success": false})
		return
	}
	body, err := a.decryptAES(data)
	if err != nil {
		http.Error(w, "", 400)
		return
	}
	q, _ := url.ParseQuery(body)
	encrypted := func(x any) {
		j, _ := json.Marshal(x)
		clear(map[string]string{"data": a.encryptAES(j)})
	}
	switch rpath {
	case "/login?form=login":
		b, _ := hex.DecodeString(q.Get("password"))
		pw, err := a.keyName.decrypt(b)
		switch {
		case a.Blocked:
			encrypted(map[string]any{"success": false, "errorcode": "exceeded max attempts"})
		case a.Rejection != "":
			encrypted(map[string]any{"success": false, "errorcode": a.Rejection})
		case err != nil || pw != a.Password:
			encrypted(map[string]any{"success": false, "errorcode": "login failed"})
		case a.OtherInside && q.Get("confirm") != "true":
			encrypted(map[string]any{"success": false, "errorcode": "user conflict"})
		default:
			if q.Get("confirm") == "true" {
				a.Forced++
			}
			a.Entries++
			a.stok = "stok" + strconv.Itoa(a.Entries)
			http.SetCookie(w, &http.Cookie{Name: "sysauth", Value: "s" + a.stok})
			encrypted(map[string]any{"success": true, "data": map[string]any{"stok": a.stok}})
		}
	case "/admin/smart_network?form=game_accelerator":
		if q.Get("operation") != "loadDevice" {
			encrypted(map[string]any{"success": false, "errorcode": "invalid"})
			return
		}
		encrypted(map[string]any{"success": true, "data": a.Clients})
	case "/admin/wireless?form=wireless_2g", "/admin/wireless?form=wireless_5g", "/admin/wireless?form=wireless_5g_2", "/admin/wireless?form=wireless_6g":
		form := strings.TrimPrefix(rpath, "/admin/wireless?form=")
		a.Read = append(a.Read, form)
		if a.Slow > 0 {
			a.mu.Unlock()
			select {
			case <-r.Context().Done():
			case <-time.After(a.Slow):
			}
			a.mu.Lock()
		}
		r, there := a.Wireless[form]
		if !there || q.Get("operation") != "read" {
			encrypted(map[string]any{"success": false, "errorcode": "not support " + PSK}) // ni en un error debe salir
			return
		}
		encrypted(map[string]any{"success": true, "data": map[string]any{"ssid": r.SSID, "enable": r.Enable, "hidden": "off", "encryption": "psk", "psk_key": PSK, "wpa_key": PSK, "psk_version": "auto"}})
	case "/admin/system?form=logout":
		if q.Get("operation") != "write" { // como el simulador de Release
			encrypted(map[string]any{"success": false, "errorcode": "invalid"})
			return
		}
		if a.NoOut {
			encrypted(map[string]any{"success": false, "errorcode": "unknown"})
			return
		}
		a.Exits++
		a.stok = ""
		encrypted(map[string]any{"success": true})
	default:
		encrypted(map[string]any{"success": false, "errorcode": "not found"})
	}
}

// firmaBien en el login: como el simulador de Release, solo la cuenta; la contraseña mala la dice «login failed», no la firma.
func (a *Device) okSigning(h, s, data string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && len(h) == len(a.hash()) && n == a.seq+len(data)
}

func (a *Device) okHmac(sign, data string) bool {
	h := a.hash()
	if a.sg() { // replace_hash
		x := sha256.Sum256([]byte(data))
		h = hex.EncodeToString(x[:])
	}
	str := "h=" + h + "&s=" + strconv.Itoa(a.seq+len(data))
	var want strings.Builder
	for i := 0; i < len(str); i += 53 {
		m := hmac.New(sha256.New, []byte("k="+string(a.aes)+"&i="+string(a.iv)))
		m.Write([]byte(str[i:min(i+53, len(str))]))
		want.WriteString(hex.EncodeToString(m.Sum(nil)))
	}
	return hmac.Equal([]byte(want.String()), []byte(sign))
}

func (a *Device) decryptAES(d string) (string, error) {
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

func (a *Device) encryptAES(p []byte) string {
	b, _ := aes.NewCipher(a.aes)
	n := aes.BlockSize - len(p)%aes.BlockSize
	p = append(p, []byte(strings.Repeat(string(rune(n)), n))...)
	cipher.NewCBCEncrypter(b, a.iv).CryptBlocks(p, p)
	return base64.StdEncoding.EncodeToString(p)
}
