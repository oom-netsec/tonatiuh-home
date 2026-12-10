// Package faketplink plays a TP-Link Archer AXE75 for tests: the same scheme as its web page (512-bit RSA
// keys, AES-128-CBC body, signing in chunks), with test keys. It carries none of the device's code: only what it does.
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

// Network: one band of its Wi-Fi config.
type Network struct {
	SSID   string
	Enable any // «on»/«off», or true/false
}

// PSK: the fake password the simulator sends in its Wi-Fi config; nothing the connector produces may carry it.
const PSK = "psk-de-mentira-7Hq2"

// ConfigPath: the page without login that states the device's certification (the same as the module's).
const ConfigPath = "/device_config?form=config"

// Client as its device list gives it.
type Client struct {
	MAC           string `json:"mac"`
	IP            string `json:"ip"`
	DeviceName    string `json:"deviceName"`
	DeviceTag     string `json:"deviceTag"`
	Online        *bool  `json:"online,omitempty"`
	IsGuest       bool   `json:"isGuest"`
	DownloadSpeed int64  `json:"downloadSpeed"` // bytes per second
	UploadSpeed   int64  `json:"uploadSpeed"`
	TxRate        any    `json:"txrate,omitempty"`     // kbps, number or string
	RxRate        any    `json:"rxrate,omitempty"`     // kbps
	OnlineTime    any    `json:"onlineTime,omitempty"` // seconds, number or string
}

// Device is the fake device.
type Device struct {
	Password    string
	Clients     []Client
	OtherInside bool   // an admin is already logged in: «user conflict» unless forced
	Blocked     bool   // «exceeded max attempts»
	NoOut       bool   // the logout fails (the session stays open on the device)
	Rejection   string // if not empty, the login is rejected with this errorcode (other than «login failed»)
	// Certification is what device_config states. With «SG CLS L1 STAGE2» (SG_L1_S2), like the AXE75: 1024-bit keys,
	// SHA-256 hash of user and password, the login signature in RSA-OAEP (SHA-1), the password in PKCS#1 v1.5, and elsewhere the signature
	// with h = SHA-256 of the encrypted data (replace_hash). A login signature that doesn't decrypt is a 403, as on the device.
	Certification []string
	Forbidden     bool // the login always answers 403
	StateConfig   int  // if not 0, device_config answers that HTTP status (503: transient; 404: doesn't exist)
	// Wireless: the Wi-Fi config per form («wireless_2g», «wireless_5g»…): ssid and enable. Each reply also carries
	// the fake password PSK, as the device carries the real one.
	Wireless map[string]Network
	Read     []string      // wireless forms that were requested
	Slow     time.Duration // if not 0, the Wi-Fi config takes this long to answer

	mu      sync.Mutex
	srv     *httptest.Server
	keyName *key // the password's
	signing *key // the signature's
	seq     int
	aes     []byte // the session's key and iv: the login sends them
	iv      []byte
	stok    string
	Entries int // logins that went through
	Exits   int // logouts
	Forced  int // logins with confirm=true (must never arrive)
	Touched []string
}

type key struct {
	n, e, d *big.Int
	priv    *rsa.PrivateKey // only in SG_L1_S2 (to decrypt OAEP)
}

// sg: the SG_L1_S2 mode.
func (a *Device) sg() bool { return slices.Contains(a.Certification, "SG CLS L1 STAGE2") }

func new1024(t testing.TB) *key {
	k, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	return &key{k.N, big.NewInt(int64(k.E)), k.D, k}
}

// hash of user and password: MD5, or SHA-256 in SG_L1_S2.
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

// decrypt an RSA PKCS#1 v1.5 block (type 2).
func (k *key) decrypt(c []byte) (string, error) {
	m := new(big.Int).Exp(new(big.Int).SetBytes(c), k.d, k.n).Bytes()
	if len(m) < 2 || m[0] != 2 {
		return "", fmt.Errorf("padding")
	}
	i := strings.IndexByte(string(m[1:]), 0)
	if i < 0 {
		return "", fmt.Errorf("padding")
	}
	return string(m[i+2:]), nil
}

// New returns a new device, already listening.
func New(t testing.TB, a *Device) *Device {
	a.keyName, a.signing, a.seq = newOne(t), newOne(t), 1000
	if a.sg() {
		a.keyName, a.signing = new1024(t), new1024(t)
	}
	a.srv = httptest.NewServer(http.HandlerFunc(a.serve))
	t.Cleanup(a.srv.Close)
	return a
}

// URL of its page.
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
		if a.Certification == nil { // a firmware without that page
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
	// the rest is encrypted and signed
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
				var y []byte
				y, err = rsa.DecryptOAEP(sha1.New(), nil, a.signing.priv, b, nil)
				x = string(y)
			}
			if err != nil {
				http.Error(w, "", 403) // like the device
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
			encrypted(map[string]any{"success": false, "errorcode": "not support " + PSK}) // it must not show up even in an error
			return
		}
		encrypted(map[string]any{"success": true, "data": map[string]any{"ssid": r.SSID, "enable": r.Enable, "hidden": "off", "encryption": "psk", "psk_key": PSK, "wpa_key": PSK, "psk_version": "auto"}})
	case "/admin/system?form=logout":
		if q.Get("operation") != "write" { // like Release's simulator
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

// okSigning on login: like Release's simulator, it only checks the count (seq plus length); a bad password is reported by «login failed», not by the signature.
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
		return "", fmt.Errorf("padding")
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
