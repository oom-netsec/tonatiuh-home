package tplink

import (
	"crypto/md5"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/modules/tplink/faketplink"
	"tonatiuh/backend/internal/reading"
)

// El AXE75 dice «SG CLS L1 STAGE2» y con eso pide SHA-256, la firma del login en OAEP y replace_hash. De punta a punta
// contra el simulador en ese modo: entra, lee y sale.
func TestEntersWithSgL1S2(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "clave-del-dueño", Certification: []string{"US FCC", "SG CLS L1 STAGE2"},
		Clients: []faketplink.Client{{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceName: "Teléfono", DeviceTag: "5G"}}})
	now := time.Now()
	m := module(a, &now)
	x, err := m.Read(ctx, reading.Orders{})
	if err != nil || len(x.(reading.TplinkData).Clients) != 1 || a.Entries != 1 || a.Exits != 1 {
		t.Fatal(err, x, a.Entries, a.Exits, a.Touched)
	}
}

// 1) La certificación decide el modo; sin una conocida, lo de antes.
func TestCertificationDecidesMode(t *testing.T) {
	for _, c := range []struct {
		cert []string
		m    mode
	}{
		{cert: []string{"US FCC", "SG CLS L1 STAGE2"}, m: mode{sha256: true, oaep: true, replace: true}}, // las cadenas exactas del firmware
		{cert: []string{"EU CE RED"}, m: mode{sha256: true}},
		{cert: []string{"IMDA TS RG-SEC"}, m: mode{sha256: true}},
		{cert: []string{"EU CE", "US FCC", "South Korea KC", "Egypt NTRA"}, m: mode{}},
		{cert: []string{"RG", "CE_RED", "SG_L1_S2"}, m: mode{}}, // los nombres del enum no son lo que dice el aparato
		{cert: nil, m: mode{}},
	} {
		if got := modeOf(c.cert); got != c.m {
			t.Errorf("%v: %+v, quiero %+v", c.cert, got, c.m)
		}
	}
}

// 2) El hash de usuario y contraseña: SHA-256 con 2_login_SHA256, MD5 si no.
func TestHashOfLogin(t *testing.T) {
	s, m := sha256.Sum256([]byte("adminx")), md5.Sum([]byte("adminx"))
	if hashLogin("admin", "x", mode{sha256: true}) != hex.EncodeToString(s[:]) || hashLogin("admin", "x", mode{}) != hex.EncodeToString(m[:]) {
		t.Fatal("hash")
	}
}

// 3) La firma del login con OAEP (SHA-1, MGF1-SHA1, sin etiqueta), en hex del largo de la llave; aleatoria.
func TestSigningOaep(t *testing.T) {
	k, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	l := &key{k.N, big.NewInt(int64(k.E))}
	chunk := "k=1234567890123456&i=6543210987654321&h=0123456789abcd"
	a, err := signChunk(l, chunk, true)
	b, _ := signChunk(l, chunk, true)
	if err != nil || len(a) != 256 || a == b {
		t.Fatal(err, len(a), a == b)
	}
	c, _ := hex.DecodeString(a)
	if p, err := rsa.DecryptOAEP(sha1.New(), nil, k, c, nil); err != nil || string(p) != chunk {
		t.Fatal(err, string(p))
	}
}

// 4) La contraseña sigue en PKCS#1 v1.5 aunque haya OAEP, también con llaves de 1024 bits, en hex del largo de la llave.
func TestPasswordPkcs1With1024(t *testing.T) {
	k, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	h, err := encryptRSA(&key{k.N, big.NewInt(int64(k.E))}, "key")
	if err != nil || len(h) != 256 {
		t.Fatal(err, len(h))
	}
	c, _ := hex.DecodeString(h)
	if p, err := rsa.DecryptPKCS1v15(nil, k, c); err != nil || string(p) != "key" {
		t.Fatal(err, string(p))
	}
}

// 5) replace_hash: en lo cifrado que no es el login y con stok, h = SHA-256 de la data cifrada (base64); el login lleva el de usuario.
func TestReplaceHash(t *testing.T) {
	s := &session{hash: "h-del-usuario", seq: 100, key: "1234567890123456", iv: "6543210987654321", mode: mode{replace: true}}
	if c := s.str("ZGF0YQ==", true); c != "k=1234567890123456&i=6543210987654321&h=h-del-usuario&s=108" {
		t.Fatal("login:", c)
	}
	if c := s.str("ZGF0YQ==", false); c != "h=h-del-usuario&s=108" { // sin stok aún: como antes
		t.Fatal("sin stok:", c)
	}
	s.stok = "x"
	x := sha256.Sum256([]byte("ZGF0YQ=="))
	if c := s.str("ZGF0YQ==", false); c != "h="+hex.EncodeToString(x[:])+"&s=108" {
		t.Fatal("con stok:", c)
	}
	s.mode.replace = false
	if c := s.str("ZGF0YQ==", false); c != "h=h-del-usuario&s=108" {
		t.Fatal("sin replace_hash:", c)
	}
}

// 6) Un 403 al login es un rechazo (contraseña o protocolo, tplink.rechazo): no se reintenta hasta que cambien los secretos, tampoco tras
// reiniciar.
func TestForbiddenIsRejection(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Forbidden: true})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-lockout")
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrRejection) {
		t.Fatal(err)
	}
	n := len(a.Touched)
	now = now.Add(time.Hour)
	other := module(a, &now)
	other.Brand = m.Brand
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrRejection) || slices.Contains(a.Touched[n:], "/login?form=login") {
		t.Fatal("reintentó tras el 403:", err, a.Touched[n:])
	}
}

// «multiple login» es el bloqueo de 2 h del aparato (varios a la vez), no una contraseña mala.
func TestMultipleLoginIsBlock(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Rejection: "multiple login"})
	now := time.Now()
	m := module(a, &now)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	n := len(a.Touched)
	now = now.Add(time.Hour)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBlocked) || len(a.Touched) != n {
		t.Fatal("reintentó en el bloqueo:", err)
	}
}

// Si device_config falla de paso (5xx, red), esa vuelta no entra ni marca nada; la siguiente sí. Si contesta que no
// existe (404), el esquema de 1.17.
func TestTransientConfigNotEnters(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", StateConfig: 503})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-lockout")
	_, err := m.Read(ctx, reading.Orders{})
	if err == nil || errors.Is(err, ErrPassword) || errors.Is(err, ErrRejection) || slices.Contains(a.Touched, "/login?form=login") {
		t.Fatal(err, a.Touched)
	}
	if d, _ := os.ReadFile(m.Brand); strings.Contains(string(d), "contrasenaMala") || strings.Contains(string(d), "dentroDesde") {
		t.Fatal(string(d))
	}
	a.StateConfig = 404 // no la tiene: un firmware que no la da
	now = now.Add(15 * time.Minute)
	if _, err := m.Read(ctx, reading.Orders{}); err != nil || a.Entries != 1 {
		t.Fatal("con 404:", err)
	}
}

// La huella de la contraseña mala lleva el esquema con que se intentó. Una marca vieja (sin esquema) no aplica al
// esquema nuevo: se intenta una vez con él, y con el mismo esquema ya no; mientras espera no toca el aparato.
func TestFingerprintWithSchema(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "good", Certification: []string{"SG CLS L1 STAGE2"}})
	now := time.Now()
	m := module(a, &now)
	m.Brand, m.Password = filepath.Join(t.TempDir(), "tplink-lockout"), "bad"
	out := "00112233445566778899aabbccddeeff"
	old := sha256.Sum256([]byte(out + "\x00admin\x00mala")) // como la guardaba 1.17
	if err := os.WriteFile(m.Brand, []byte(`{"contrasenaMala":"`+out+`:`+hex.EncodeToString(old[:])+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !slices.Contains(a.Touched, "/login?form=login") {
		t.Fatal("con el esquema nuevo no lo intentó:", err, a.Touched)
	}
	n := len(a.Touched)
	now = now.Add(time.Hour)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(a.Touched[n:]) {
		t.Fatal("con el mismo esquema tocó el aparato:", err, a.Touched[n:])
	}
	if fingerprint(out+":x", "admin", "bad", "1.18/sg") == fingerprint(out+":x", "admin", "bad", "1.18/1.17") {
		t.Fatal("el esquema no cuenta en la huella")
	}
}

// La ruta de la certificación, la que contestó el aparato (sin login), es la misma en el módulo y en el simulador.
func TestPathConfigHowSimulator(t *testing.T) {
	if l := []string{ConfigPath, faketplink.ConfigPath}; l[0] != "/device_config?form=config" || l[1] != l[0] {
		t.Fatal(ConfigPath, faketplink.ConfigPath)
	}
}

// Velocidad (txrate en kbps → Mbps), tiempo conectado (onlineTime en segundos) y tráfico (bytes/s → bits/s), número o cadena,
// como los lee su página (parseInt). Vacío, 0 o −1: sin dato.
func TestSpeedAndConnectedTime(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Clients: []faketplink.Client{
		{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceTag: "5G", TxRate: 1201000, OnlineTime: "3725", DownloadSpeed: 1000, UploadSpeed: 25},
		{MAC: "00-00-5E-00-53-32", IP: "192.0.2.32", DeviceTag: "2.4G", TxRate: "72200", OnlineTime: 60},
		{MAC: "00-00-5E-00-53-33", IP: "192.0.2.33", DeviceTag: "2.4G", TxRate: "-1", OnlineTime: 0},
		{MAC: "00-00-5E-00-53-34", IP: "192.0.2.34", DeviceTag: "wired", TxRate: "", OnlineTime: "x"},
		{MAC: "00-00-5E-00-53-35", IP: "192.0.2.35", DeviceTag: "2.4G", TxRate: 500},
		{MAC: "00-00-5E-00-53-36", IP: "192.0.2.36", DeviceTag: "2.4G", TxRate: 49}, // Menos de 50 kbps saldría «0.0»: nulo
	}})
	now := time.Now()
	x, err := module(a, &now).Read(ctx, reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	l := x.(reading.TplinkData).Clients
	if len(l) != 6 || l[5].Mbps != nil || l[0].Mbps == nil || *l[0].Mbps != 1201 || *l[0].ConnectedS != 3725 || *l[0].DownloadBps != 8000 || *l[0].UploadBps != 200 {
		t.Fatalf("%+v", l[0])
	}
	if *l[1].Mbps != 72.2 || *l[1].ConnectedS != 60 || l[4].Mbps == nil || *l[4].Mbps != 0.5 { // con un decimal; menos de 1 Mb/s no es 0
		t.Fatalf("%+v %+v", l[1], l[4])
	}
	l = l[:4]
	for _, c := range l[2:] {
		if c.Mbps != nil || c.ConnectedS != nil {
			t.Fatalf("sin dato: %+v", c)
		}
	}
}

// El SSID por banda, de su configuración Wi-Fi (solo ssid y enable). La contraseña del Wi-Fi no sale en nada de lo que produce
// el conector: lote, log, errores ni almacén; tampoco si la lectura de una banda falla.
func TestSsidWithoutPassword(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Clients: []faketplink.Client{
		{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceTag: "5G"},
		{MAC: "00-00-5E-00-53-32", IP: "192.0.2.32", DeviceTag: "2.4G"},
		{MAC: "00-00-5E-00-53-33", IP: "192.0.2.33", DeviceTag: "6G"},
		{MAC: "00-00-5E-00-53-34", IP: "192.0.2.34", DeviceTag: "5G_2"},
		{MAC: "00-00-5E-00-53-35", IP: "192.0.2.35", DeviceTag: "wired"},
	}, Wireless: map[string]faketplink.Network{"wireless_2g": {SSID: "Casa", Enable: "on"}, "wireless_5g": {SSID: "Casa-5G", Enable: true}, "wireless_5g_2": {SSID: "Casa-5G-2", Enable: "off"}}})
	now := time.Now()
	m := module(a, &now)
	dir := t.TempDir()
	m.Brand = filepath.Join(dir, "tplink-lockout")
	var log strings.Builder
	m.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	x, err := m.Read(ctx, reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	l := x.(reading.TplinkData).Clients
	if l[0].SSID != "Casa-5G" || l[1].SSID != "Casa" || l[2].SSID != "" || l[3].SSID != "" || l[4].SSID != "" { // 6 GHz falla; 5G_2 apagada
		t.Fatalf("%+v", l)
	}
	if !slices.Contains(a.Read, "wireless_6g") || slices.Contains(a.Read, "wireless_2g") && strings.Count(strings.Join(a.Read, " "), "wireless_2g") != 1 {
		t.Fatal("formularios:", a.Read)
	}
	j, _ := json.Marshal(x)
	var w strings.Builder
	_ = m.Once(ctx, &w)
	all := string(j) + log.String() + w.String() + fmt.Sprint(err)
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		d, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		all += string(d)
	}
	if strings.Contains(all, faketplink.PSK) || strings.Contains(all, "psk") {
		t.Fatal("salió la contraseña del Wi-Fi")
	}
}

// La configuración Wi-Fi (la que trae la contraseña) se pide al arrancar y luego una vez al día, no en cada vuelta;
// una banda que falló se reintenta a la hora, no en cada vuelta.
func TestSsidATimeToDay(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Clients: []faketplink.Client{
		{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceTag: "5G"}, {MAC: "00-00-5E-00-53-33", IP: "192.0.2.33", DeviceTag: "6G"},
	}, Wireless: map[string]faketplink.Network{"wireless_5g": {SSID: "Casa-5G", Enable: "on"}}})
	now := time.Now()
	m := module(a, &now)
	account := func(f string) (n int) {
		for _, x := range a.Read {
			if x == f {
				n++
			}
		}
		return n
	}
	for _, d := range []time.Duration{0, 15 * time.Minute, 15 * time.Minute} {
		now = now.Add(d)
		x, err := m.Read(ctx, reading.Orders{})
		if err != nil || x.(reading.TplinkData).Clients[0].SSID != "Casa-5G" {
			t.Fatal(err, x)
		}
	}
	if account("wireless_5g") != 1 || account("wireless_6g") != 1 {
		t.Fatal("en cada vuelta:", a.Read)
	}
	now = now.Add(31 * time.Minute) // la que falló, a la hora
	if _, err := m.Read(ctx, reading.Orders{}); err != nil || account("wireless_6g") != 2 || account("wireless_5g") != 1 {
		t.Fatal(err, a.Read)
	}
	now = now.Add(24 * time.Hour) // al día, otra vez
	if _, err := m.Read(ctx, reading.Orders{}); err != nil || account("wireless_5g") != 2 {
		t.Fatal(err, a.Read)
	}
}

// Las lecturas de las bandas tienen su propio plazo; si tarda, el SSID queda vacío y la lista sale igual.
func TestBandsWithItsDeadline(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Slow: 3 * time.Second, Clients: []faketplink.Client{{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceTag: "5G"}},
		Wireless: map[string]faketplink.Network{"wireless_5g": {SSID: "Casa-5G", Enable: "on"}}})
	now := time.Now()
	m := module(a, &now)
	m.ssidDeadline = 100 * time.Millisecond
	start := time.Now()
	x, err := m.Read(ctx, reading.Orders{})
	if err != nil || time.Since(start) > 2*time.Second || x.(reading.TplinkData).Clients[0].SSID != "" || a.Exits != 1 {
		t.Fatal(err, time.Since(start), x)
	}
	if n := (&TPLink{}).bandsDeadline(); n != 10*time.Second {
		t.Fatal(n)
	}
}

// -tplink-una-vez dice también la certificación que leyó (no es secreta).
func TestATimeSaysCertification(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Certification: []string{"US FCC", "SG CLS L1 STAGE2"}})
	now := time.Now()
	var w strings.Builder
	if err := module(a, &now).Once(ctx, &w); err != nil || w.String() != "certificación: US FCC, SG CLS L1 STAGE2\nclientes: 0\nsesión cerrada: sí\n" {
		t.Fatalf("%v %q", err, w.String())
	}
}

// soloConfig: con la marca puesta solo se lee la certificación (sin sesión, no es un intento): nada más se toca.
func configOnly(l []string) bool {
	for _, x := range l {
		if x != ConfigPath {
			return false
		}
	}
	return true
}

// Con la marca de contraseña mala (o de rechazo) se lee device_config antes de decidir: si la certificación cambió de esquema, se
// intenta una vez con el nuevo; si no, nada más que esa lectura. Si device_config falla, no se intenta.
func TestNewCertificationTriesATime(t *testing.T) {
	old := faketplink.New(t, &faketplink.Device{Password: "good"}) // sin device_config: esquema de 1.17
	now := time.Now()
	m := module(old, &now)
	m.Brand, m.Password = filepath.Join(t.TempDir(), "tplink-lockout"), "bad"
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	n := len(old.Touched)
	now = now.Add(time.Hour)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(old.Touched[n:]) || len(old.Touched) != n+1 {
		t.Fatal("con la misma certificación:", err, old.Touched[n:])
	}
	newer := faketplink.New(t, &faketplink.Device{Password: "good", Certification: []string{"SG CLS L1 STAGE2"}}) // firmware nuevo
	other := module(newer, &now)
	other.Brand, other.Password = m.Brand, "bad"
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !slices.Contains(newer.Touched, "/login?form=login") {
		t.Fatal("con la certificación nueva no lo intentó:", err, newer.Touched)
	}
	n = len(newer.Touched)
	now = now.Add(time.Hour)
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(newer.Touched[n:]) {
		t.Fatal("una sola vez:", err, newer.Touched[n:])
	}
	newer.StateConfig = 503 // device_config falla: no se intenta
	n = len(newer.Touched)
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(newer.Touched[n:]) {
		t.Fatal("con device_config caído:", err, newer.Touched[n:])
	}
}

// Con la marca puesta solo cuenta como cambio una certificación que device_config dio bien; un 404, un rechazo o un
// fallo no. Si el aparato alterna entre contestar y no, con la misma certificación: ningún login.
func TestCertificationThatAlternatesNotSpendsAttempts(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "good", Certification: []string{"SG CLS L1 STAGE2"}})
	now := time.Now()
	m := module(a, &now)
	m.Brand, m.Password = filepath.Join(t.TempDir(), "tplink-lockout"), "bad"
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	n := len(a.Touched)
	for i, state := range []int{404, 0, 404, 0, 503, 0} {
		a.StateConfig = state
		now = now.Add(15 * time.Minute)
		if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(a.Touched[n:]) {
			t.Fatal("round", i, state, err, a.Touched[n:])
		}
	}
}
