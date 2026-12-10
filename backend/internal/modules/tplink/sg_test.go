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

// The AXE75 says «SG CLS L1 STAGE2» and with that asks for SHA-256, the login signature in OAEP and replace_hash. End to end
// against the simulator in that mode: logs in, reads and logs out.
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

// 1) The certification decides the mode; without a known one, the old behaviour.
func TestCertificationDecidesMode(t *testing.T) {
	for _, c := range []struct {
		cert []string
		m    mode
	}{
		{cert: []string{"US FCC", "SG CLS L1 STAGE2"}, m: mode{sha256: true, oaep: true, replace: true}}, // the firmware's exact strings
		{cert: []string{"EU CE RED"}, m: mode{sha256: true}},
		{cert: []string{"IMDA TS RG-SEC"}, m: mode{sha256: true}},
		{cert: []string{"EU CE", "US FCC", "South Korea KC", "Egypt NTRA"}, m: mode{}},
		{cert: []string{"RG", "CE_RED", "SG_L1_S2"}, m: mode{}}, // the enum names are not what the device says
		{cert: nil, m: mode{}},
	} {
		if got := modeOf(c.cert); got != c.m {
			t.Errorf("%v: %+v, quiero %+v", c.cert, got, c.m)
		}
	}
}

// 2) The user and password hash: SHA-256 with 2_login_SHA256, MD5 otherwise.
func TestHashOfLogin(t *testing.T) {
	s, m := sha256.Sum256([]byte("adminx")), md5.Sum([]byte("adminx"))
	if hashLogin("admin", "x", mode{sha256: true}) != hex.EncodeToString(s[:]) || hashLogin("admin", "x", mode{}) != hex.EncodeToString(m[:]) {
		t.Fatal("hash")
	}
}

// 3) The login signature with OAEP (SHA-1, MGF1-SHA1, no label), in hex of the key's length; randomized.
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

// 4) The password stays PKCS#1 v1.5 even with OAEP, also with 1024-bit keys, in hex of the key's length.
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

// 5) replace_hash: in encrypted requests other than the login and with stok, h = SHA-256 of the encrypted data (base64); the login carries the user's.
func TestReplaceHash(t *testing.T) {
	s := &session{hash: "h-del-usuario", seq: 100, key: "1234567890123456", iv: "6543210987654321", mode: mode{replace: true}}
	if c := s.str("ZGF0YQ==", true); c != "k=1234567890123456&i=6543210987654321&h=h-del-usuario&s=108" {
		t.Fatal("login:", c)
	}
	if c := s.str("ZGF0YQ==", false); c != "h=h-del-usuario&s=108" { // no stok yet: as before
		t.Fatal("without stok:", c)
	}
	s.stok = "x"
	x := sha256.Sum256([]byte("ZGF0YQ=="))
	if c := s.str("ZGF0YQ==", false); c != "h="+hex.EncodeToString(x[:])+"&s=108" {
		t.Fatal("with stok:", c)
	}
	s.mode.replace = false
	if c := s.str("ZGF0YQ==", false); c != "h=h-del-usuario&s=108" {
		t.Fatal("without replace_hash:", c)
	}
}

// 6) A 403 on login is a rejection (password or protocol, tplink.rejection): no retry until the secrets change, not after a
// restart either.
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
		t.Fatal("retried after the 403:", err, a.Touched[n:])
	}
}

// «multiple login» is the device's 2 h lockout (several at once), not a bad password.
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
		t.Fatal("retried during the lockout:", err)
	}
}

// If device_config fails on the way (5xx, network), that round doesn't log in or mark anything; the next one does. If it answers that it
// doesn't exist (404), the 1.17 schema.
func TestTransientConfigNotEnters(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", StateConfig: 503})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-lockout")
	_, err := m.Read(ctx, reading.Orders{})
	if err == nil || errors.Is(err, ErrPassword) || errors.Is(err, ErrRejection) || slices.Contains(a.Touched, "/login?form=login") {
		t.Fatal(err, a.Touched)
	}
	if d, _ := os.ReadFile(m.Brand); strings.Contains(string(d), "badPassword") || strings.Contains(string(d), "insideSince") {
		t.Fatal(string(d))
	}
	a.StateConfig = 404 // it doesn't have it: a firmware that doesn't provide it
	now = now.Add(15 * time.Minute)
	if _, err := m.Read(ctx, reading.Orders{}); err != nil || a.Entries != 1 {
		t.Fatal("with 404:", err)
	}
}

// The bad password's fingerprint carries the schema it was tried with. An old mark (without a schema) doesn't apply to the
// new schema: one attempt is made with it, and with the same schema no more; while waiting it doesn't touch the device.
func TestFingerprintWithSchema(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "good", Certification: []string{"SG CLS L1 STAGE2"}})
	now := time.Now()
	m := module(a, &now)
	m.Brand, m.Password = filepath.Join(t.TempDir(), "tplink-lockout"), "mala"
	out := "00112233445566778899aabbccddeeff"
	old := sha256.Sum256([]byte(out + "\x00admin\x00mala")) // as 1.17 saved it
	if err := os.WriteFile(m.Brand, []byte(`{"badPassword":"`+out+`:`+hex.EncodeToString(old[:])+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !slices.Contains(a.Touched, "/login?form=login") {
		t.Fatal("did not try with the new schema:", err, a.Touched)
	}
	n := len(a.Touched)
	now = now.Add(time.Hour)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(a.Touched[n:]) {
		t.Fatal("touched the device with the same schema:", err, a.Touched[n:])
	}
	if fingerprint(out+":x", "admin", "mala", "1.18/sg") == fingerprint(out+":x", "admin", "mala", "1.18/1.17") {
		t.Fatal("the schema doesn't count in the fingerprint")
	}
}

// The certification path, the one the device answered (without login), is the same in the module and in the simulator.
func TestPathConfigHowSimulator(t *testing.T) {
	if l := []string{ConfigPath, faketplink.ConfigPath}; l[0] != "/device_config?form=config" || l[1] != l[0] {
		t.Fatal(ConfigPath, faketplink.ConfigPath)
	}
}

// Speed (txrate in kbps → Mbps), connected time (onlineTime in seconds) and traffic (bytes/s → bits/s), number or string,
// as its page reads them (parseInt). Empty, 0 or −1: no data.
func TestSpeedAndConnectedTime(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Clients: []faketplink.Client{
		{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceTag: "5G", TxRate: 1201000, OnlineTime: "3725", DownloadSpeed: 1000, UploadSpeed: 25},
		{MAC: "00-00-5E-00-53-32", IP: "192.0.2.32", DeviceTag: "2.4G", TxRate: "72200", OnlineTime: 60},
		{MAC: "00-00-5E-00-53-33", IP: "192.0.2.33", DeviceTag: "2.4G", TxRate: "-1", OnlineTime: 0},
		{MAC: "00-00-5E-00-53-34", IP: "192.0.2.34", DeviceTag: "wired", TxRate: "", OnlineTime: "x"},
		{MAC: "00-00-5E-00-53-35", IP: "192.0.2.35", DeviceTag: "2.4G", TxRate: 500},
		{MAC: "00-00-5E-00-53-36", IP: "192.0.2.36", DeviceTag: "2.4G", TxRate: 49}, // under 50 kbps would show «0.0»: null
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
	if *l[1].Mbps != 72.2 || *l[1].ConnectedS != 60 || l[4].Mbps == nil || *l[4].Mbps != 0.5 { // with one decimal; under 1 Mb/s is not 0
		t.Fatalf("%+v %+v", l[1], l[4])
	}
	l = l[:4]
	for _, c := range l[2:] {
		if c.Mbps != nil || c.ConnectedS != nil {
			t.Fatalf("no data: %+v", c)
		}
	}
}

// The SSID per band, from its Wi-Fi config (ssid and enable only). The Wi-Fi password shows up in nothing the connector
// produces: batch, log, errors or store; not even if reading a band fails.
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
	if l[0].SSID != "Casa-5G" || l[1].SSID != "Casa" || l[2].SSID != "" || l[3].SSID != "" || l[4].SSID != "" { // 6 GHz fails; 5G_2 off
		t.Fatalf("%+v", l)
	}
	if !slices.Contains(a.Read, "wireless_6g") || slices.Contains(a.Read, "wireless_2g") && strings.Count(strings.Join(a.Read, " "), "wireless_2g") != 1 {
		t.Fatal("forms:", a.Read)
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
		t.Fatal("the Wi-Fi password leaked")
	}
}

// The Wi-Fi config (the one carrying the password) is asked for at startup and then once a day, not every round;
// a band that failed is retried after an hour, not every round.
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
		t.Fatal("every round:", a.Read)
	}
	now = now.Add(31 * time.Minute) // the failed one, after an hour
	if _, err := m.Read(ctx, reading.Orders{}); err != nil || account("wireless_6g") != 2 || account("wireless_5g") != 1 {
		t.Fatal(err, a.Read)
	}
	now = now.Add(24 * time.Hour) // a day later, again
	if _, err := m.Read(ctx, reading.Orders{}); err != nil || account("wireless_5g") != 2 {
		t.Fatal(err, a.Read)
	}
}

// Band reads have their own deadline; if slow, the SSID stays empty and the list comes out anyway.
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

// -tplink-once also says the certification it read (it is not secret).
func TestATimeSaysCertification(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Certification: []string{"US FCC", "SG CLS L1 STAGE2"}})
	now := time.Now()
	var w strings.Builder
	if err := module(a, &now).Once(ctx, &w); err != nil || w.String() != "certification: US FCC, SG CLS L1 STAGE2\nclients: 0\nsession closed: yes\n" {
		t.Fatalf("%v %q", err, w.String())
	}
}

// configOnly: with the mark set only the certification is read (without a session, not an attempt): nothing else is touched.
func configOnly(l []string) bool {
	for _, x := range l {
		if x != ConfigPath {
			return false
		}
	}
	return true
}

// With the bad-password (or rejection) mark, device_config is read before deciding: if the certification changed schema, one
// attempt is made with the new one; otherwise nothing but that read. If device_config fails, no attempt.
func TestNewCertificationTriesATime(t *testing.T) {
	old := faketplink.New(t, &faketplink.Device{Password: "good"}) // no device_config: the 1.17 schema
	now := time.Now()
	m := module(old, &now)
	m.Brand, m.Password = filepath.Join(t.TempDir(), "tplink-lockout"), "mala"
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	n := len(old.Touched)
	now = now.Add(time.Hour)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(old.Touched[n:]) || len(old.Touched) != n+1 {
		t.Fatal("with the same certification:", err, old.Touched[n:])
	}
	newer := faketplink.New(t, &faketplink.Device{Password: "good", Certification: []string{"SG CLS L1 STAGE2"}}) // new firmware
	other := module(newer, &now)
	other.Brand, other.Password = m.Brand, "mala"
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !slices.Contains(newer.Touched, "/login?form=login") {
		t.Fatal("did not try with the new certification:", err, newer.Touched)
	}
	n = len(newer.Touched)
	now = now.Add(time.Hour)
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(newer.Touched[n:]) {
		t.Fatal("only once:", err, newer.Touched[n:])
	}
	newer.StateConfig = 503 // device_config fails: no attempt
	n = len(newer.Touched)
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(newer.Touched[n:]) {
		t.Fatal("with device_config down:", err, newer.Touched[n:])
	}
}

// With the mark set, only a certification device_config gave fine counts as a change; a 404, a rejection or a
// failure don't. If the device alternates between answering and not, with the same certification: no login.
func TestCertificationThatAlternatesNotSpendsAttempts(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "good", Certification: []string{"SG CLS L1 STAGE2"}})
	now := time.Now()
	m := module(a, &now)
	m.Brand, m.Password = filepath.Join(t.TempDir(), "tplink-lockout"), "mala"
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
