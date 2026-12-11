// Package tplink reads the TP-Link's (Archer AXE75) clients through its web page's API: it logs in, reads and logs out. Read
// only. It never logs in «by force» (that kicks the owner out if they are logged in), and after an attempts lockout it doesn't touch it for 2 h.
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
	// ErrBusy: there is another admin session; it is not kicked out, and the next round retries.
	ErrBusy = errors.New(reading.TplinkBusy)
	// ErrBlocked: the TP-Link locked logins after too many attempts (2 h); it isn't touched until that passes.
	ErrBlocked = errors.New(reading.TplinkBlocked)
	// ErrPassword: the device didn't accept the user or password; no retry until they change (so the lockout is never reached).
	ErrPassword = errors.New(reading.TplinkPassword)
	// ErrRejection: a 403 on login; it may be the password or the protocol. No retry either until the secrets change.
	ErrRejection = errors.New(reading.TplinkRejection)
	// ErrOwnSession: the previous session is Tonatiuh's (it didn't log out, or the collector died inside): no new one until it expires.
	ErrOwnSession = errors.New(reading.TplinkOwnSession)

	errSkipped = errors.New("tplink: another reading holds the lock")
)

// rejection: an error the device states (its errorCode or success:false), not a network one.
type rejection string

func (r rejection) Error() string { return "tplink: " + string(r) }

const (
	block = 2 * time.Hour
	// shortcut: how long the device takes to expire a session without logout, assumed; measure it in the supervised trial and adjust.
	sessionExpires = 30 * time.Minute
	maxBody        = 1 << 20
	user           = "admin" // the page hard-codes it
)

// TPLink is the module: its page, the password and when it stops being locked.
type TPLink struct {
	URL      string // http://192.0.2.7 (over HTTPS it only serves a «Filtered Content» page)
	User     string // empty: «admin»
	Password logging.Secret
	Port     string // tplink.port: the switch port it hangs off, if the core doesn't infer it
	H        *http.Client
	Now      func() time.Time
	Brand    string // file with what must not be forgotten on restart (lockout, bad password, unclosed session); empty: memory only
	Log      *slog.Logger

	mu           sync.Mutex
	readItem     bool                // the mark was already read
	m            brand               // what is remembered
	clientsPath  string              // for tests; empty: the usual one
	ssid         map[string]readSsid // the Wi-Fi config per band, in memory: it carries the password, so it is asked for rarely
	ssidDeadline time.Duration       // per band; zero: 10 s
	cert         []string            // the certification it stated on the last login (for -tplink-once)
}

// readSsid: what was kept of a band (the SSID only) and when it was asked for.
type readSsid struct {
	ssid string
	ok   bool
	when time.Time
}

const (
	everySsid = 24 * time.Hour // the Wi-Fi config: at startup and then once a day
	retrySsid = time.Hour      // a band that failed
)

func (t *TPLink) bandsDeadline() time.Duration { return cmp.Or(t.ssidDeadline, 10*time.Second) }

// brand: what is saved in Brand. Never the password: of the bad one, only a salted fingerprint.
type brand struct {
	Until    time.Time `json:"blockedUntil,omitzero"`   // «exceeded max attempts»
	Bad      string    `json:"badPassword,omitempty"`   // salt:fingerprint of the user and password the device didn't accept
	NoLogout time.Time `json:"noLogoutUntil,omitzero"`  // the logout failed: until when that session stays alive on the device
	Inside   time.Time `json:"insideSince,omitzero"`    // set before logging in and cleared on logout: if it remains, the process died inside
	BadBy    string    `json:"badBy,omitempty"`         // «rejection» if it was a 403; otherwise, the password
	Cert     []string  `json:"certification,omitempty"` // what the device stated when the bad one was marked: the schema comes from it
}

// session: what one login holds.
type session struct {
	t       *TPLink
	stok    string
	hash    string
	seq     int
	key, iv string
	cookies []*http.Cookie
	mode    mode
}

// mode: what the device's certification turns on in its page. Without a known one, all false: the 1.17 behaviour.
type mode struct {
	sha256  bool // 2_login_SHA256: the user and password hash is SHA-256, not MD5
	oaep    bool // 13_rsa_pad_with_pkcs1_oaep: the login signature uses RSA-OAEP (SHA-1); the password stays PKCS#1 v1.5
	replace bool // 12_replace_hash: after login, h is the SHA-256 of each request's encrypted data
}

// ConfigPath: the page without login that states the certification, the one the device answered; the simulator uses the same.
const ConfigPath = "/device_config?form=config"

// modeOf the certification device_config gives (the strings of the firmware's CertificationEnum): RG, SG_L1_S2 or CE_RED → SHA-256;
// SG_L1_S2 → also OAEP and replace_hash. The others (EU CE, US FCC…) change nothing.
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

// hashLogin of the user and password, in hex.
func hashLogin(u, pw string, m mode) string {
	if m.sha256 {
		h := sha256.Sum256([]byte(u + pw))
		return hex.EncodeToString(h[:])
	}
	h := md5.Sum([]byte(u + pw))
	return hex.EncodeToString(h[:])
}

// str is the string that gets signed: on login with the AES key; afterwards, with replace_hash and stok, h is the SHA-256 of the encrypted data.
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

// signChunk signs a login chunk with the form=auth key: OAEP (SHA-1, MGF1-SHA1, no label, like node-rsa) or PKCS#1 v1.5; in hex.
func signChunk(k *key, chunk string, oaep bool) (string, error) {
	if !oaep {
		return encryptRSA(k, chunk)
	}
	if !k.e.IsInt64() || k.n.BitLen() < 1024 {
		return "", errors.New("tplink: key unusable for OAEP")
	}
	c, err := rsa.EncryptOAEP(sha1.New(), rand.Reader, &rsa.PublicKey{N: k.n, E: int(k.e.Int64())}, []byte(chunk), nil)
	if err != nil {
		return "", errors.New("tplink: chunk too long for its key")
	}
	size := (k.n.BitLen() + 7) / 8
	return hex.EncodeToString(append(make([]byte, size-len(c)), c...)), nil
}

// answered: the device replied with an HTTP status other than 200.
type answered int

func (c answered) Error() string { return fmt.Sprintf("tplink: replied %d", int(c)) }

// Read logs in, reads the clients and logs out, also if the reading fails. If it couldn't log out, what was read counts and it is logged.
// If -tplink-once holds the lock, this round is skipped without touching the device or sending a batch.
func (t *TPLink) Read(ctx context.Context, _ reading.Orders) (any, error) {
	d, _, err := t.read(ctx, false) // the failed logout was already logged
	if errors.Is(err, errSkipped) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return d, nil
}

// Once (collector -tplink-once): logs in, reads and logs out once, and says how many clients it saw and whether it closed the session. Nothing more.
func (t *TPLink) Once(ctx context.Context, w io.Writer) error {
	d, errLogout, err := t.read(ctx, true)
	if err != nil {
		return err
	}
	fmt.Fprintf(w, "certification: %s\n", cmp.Or(strings.Join(t.cert, ", "), "none")) // not secret; it says which schema was used
	closed := "yes"
	if errLogout != nil {
		closed = "no"
	}
	fmt.Fprintf(w, "clients: %d\nsession closed: %s\n", len(d.Clients), closed)
	return errLogout
}

func (t *TPLink) read(ctx context.Context, wait bool) (d reading.TplinkData, errLogout, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.Brand != "" { // the mark belongs to both processes (-tplink-once and the collector): one at a time
		release, err := take(ctx, t.Brand+".lock", wait)
		if err != nil {
			return d, nil, err
		}
		defer release()
		t.readItem = false // the other process may have changed it
	}
	if !t.readItem && t.Brand != "" { // a restart never tries to log in during a lockout (that would extend it)
		if b, err := os.ReadFile(t.Brand); err == nil {
			t.m = brand{}
			if json.Unmarshal(b, &t.m) != nil { // the older one: just the lockout's «until»
				t.m.Until, _ = time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
			}
			if !t.m.Inside.IsZero() { // died inside: that session is ours and stays alive until it expires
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
		if t.m.BadBy == "rejection" {
			return d, nil, ErrRejection
		}
		return d, nil, ErrPassword
	case now.Before(t.m.NoLogout): // our previous session is still open: no new one is opened
		return d, nil, ErrOwnSession
	}
	t.m.Inside = now
	t.save()
	s, cert, err := t.login(ctx)
	t.cert = cert
	if err != nil { // didn't log in: so the next start doesn't think it died inside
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
			t.m.BadBy = "rejection"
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
			t.Log.Warn("tplink: did not close the session; no new one until the device expires it", "error", errLogout, "until", t.m.NoLogout)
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

// take the mark's lock (flock). Without waiting: if another holds it, errSkipped. Waiting: it tries until ctx expires.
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

// otherSchema: with the mark set, if device_config answered fine and its certification asks for a schema other than the mark's,
// one attempt is made with the new one. A 404, a rejection or a failure don't count as a change (if the device alternates, no attempts
// are spent).
func (t *TPLink) otherSchema(ctx context.Context) bool {
	cert, said, err := (&session{t: t}).certification(ctx)
	return err == nil && said && schema(cert) != schema(t.m.Cert)
}

func (t *TPLink) user() string { return cmp.Or(t.User, user) }

// save the mark; if it can't be saved, it stays in memory.
func (t *TPLink) save() {
	if t.Brand == "" {
		return
	}
	if b, err := json.Marshal(t.m); err == nil {
		_ = os.WriteFile(t.Brand, append(b, '\n'), 0o600)
	}
}

// schemaVersion: raise it if how to log in changes for the same certification; that way a password marked bad with the previous
// schema is tried once with the new one.
const schemaVersion = "1.18"

// schema used to log in with that certification: the version and the mode.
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

// fingerprint of the user, password and schema, with the previous salt (from «salt:fingerprint»), or a new one if there is none.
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

// login: the certification, the keys and the login. It also returns the certification the device stated.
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

// certification that device_config states, without a session (not a login attempt); said means it answered fine. If it has none (404,
// success:false), nil and not said: the 1.17 schema. If it fails on the way (network, deadline, 5xx), an error: that round doesn't log in.
func (s *session) certification(ctx context.Context) (cert []string, said bool, err error) {
	var c struct {
		Certification []string `json:"certification"`
	}
	var no rejection
	var st answered
	switch err := s.clear(ctx, ConfigPath, &c); {
	case err == nil:
		return c.Certification, true, nil
	case errors.As(err, &st) && st == http.StatusNotFound, errors.As(err, &no):
		return nil, false, nil
	default:
		return nil, false, fmt.Errorf("tplink: did not state its certification; the next round retries: %w", err)
	}
}

func (s *session) login(ctx context.Context) (*session, error) {
	t := s.t
	var k struct {
		Password []string `json:"password"`
	}
	if err := s.clear(ctx, "/login?form=keys", &k); err != nil || len(k.Password) != 2 {
		return nil, errors.Join(errors.New("tplink: did not give its key"), err)
	}
	var a struct {
		Key []string `json:"key"`
		Seq int      `json:"seq"`
	}
	if err := s.clear(ctx, "/login?form=auth", &a); err != nil || len(a.Key) != 2 {
		return nil, errors.Join(errors.New("tplink: did not give the signing key"), err)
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
	body := "password=" + pw + "&operation=login&confirm=false" // never true: it would kick out whoever is logged in
	if err := s.encrypted(ctx, "/login?form=login", body, signing, &r); err != nil {
		var no rejection
		var c answered
		switch {
		case errors.As(err, &c) && c == http.StatusForbidden: // password or protocol; not retried
			return nil, ErrRejection
		case errors.As(err, &no): // any other «no» from the device on login: like a bad password, so the lockout is never reached
			return nil, ErrPassword
		}
		return nil, err
	}
	if r.Stok == "" {
		return nil, errors.New("tplink: logged in without stok")
	}
	s.stok = r.Stok
	return s, nil
}

// clients from its device list, as its page shows them: without the disconnected ones or those without an IP.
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
		DownloadSpeed any    `json:"downloadSpeed"` // bytes per second
		UploadSpeed   any    `json:"uploadSpeed"`
		TxRate        any    `json:"txrate"`     // kbps
		OnlineTime    any    `json:"onlineTime"` // seconds
	}
	if err := s.encrypted(ctx, rpath, "operation=loadDevice", nil, &l); err != nil {
		return reading.TplinkData{}, err
	}
	d := reading.TplinkData{Clients: []reading.TplinkClient{}}
	var forms []string // each client's Wi-Fi form, in order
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
		if n, ok := integer(x.TxRate); ok && n >= 50 { // less would show «0.0 Mb/s»: no data
			c.Mbps = new(math.Round(float64(n)/100) / 10) // kbps → Mbps with one decimal, like its page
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
	ssid := s.ssids(ctx, ask) // once per round, only the bands in use
	for i, f := range forms {
		d.Clients[i].SSID = ssid[f]
	}
	return d, nil
}

// integer as its page reads it (parseInt): a number, or a string starting with digits (signed). Anything else: none.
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

// formWifi: the Wi-Fi config form for a client's tag; empty if it isn't wireless.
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

// ssids of the requested bands, from its Wi-Fi config, with what is kept in memory: each band is asked for at startup and then once
// a day (or after an hour if it failed). Those replies carry the Wi-Fi password: they are decoded into a struct that only has
// ssid and enable, and nothing else is kept; an error only says which band. Each band has its own deadline. Off or failing: no SSID.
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
			t.Log.Debug("tplink: no SSID for a band", "band", f) // without the error: it may carry what the device said
		}
		t.ssid[f], r[f] = x, x.ssid
	}
	return r
}

// clear: an unencrypted request (the two keys before login).
func (s *session) clear(ctx context.Context, rpath string, destination any) error {
	r, err := s.post(ctx, rpath, "operation=read")
	if err != nil {
		return err
	}
	var x struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(r, &x); err != nil {
		return errors.New("tplink: reply that can't be understood")
	}
	if err := code(r); err != nil {
		return err
	}
	return json.Unmarshal(x.Data, destination)
}

// encrypted: the body in AES and signed; with signing (the login) the signature goes with RSA and carries the AES key. The reply, decrypted.
func (s *session) encrypted(ctx context.Context, rpath, body string, signing *key, destination any) error {
	r, err := s.ask(ctx, rpath, body, signing != nil, signing)
	if err != nil {
		return err
	}
	var x struct {
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(r, &x); err != nil {
		return errors.New("tplink: reply that can't be understood")
	}
	if destination == nil {
		return nil
	}
	return json.Unmarshal(x.Data, destination)
}

// ask: encrypts, signs, sends and decrypts. It returns the decrypted JSON; an errorCode is an error.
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
	if err := code(r); err != nil { // an unencrypted one (e.g. the session is no longer valid)
		return nil, err
	}
	if json.Unmarshal(r, &x) != nil || x.Data == "" {
		return nil, errors.New("tplink: reply that can't be understood")
	}
	clear, err := s.decryptAES(x.Data)
	if err != nil {
		return nil, errors.New("tplink: reply that can't be decrypted")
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
		return nil, errors.New("tplink: not answering")
	}
	defer r.Body.Close()
	if r.StatusCode != http.StatusOK {
		return nil, answered(r.StatusCode)
	}
	s.cookies = append(s.cookies, r.Cookies()...)
	d, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
	if err != nil || len(d) > maxBody {
		return nil, errors.New("tplink: reply too large")
	}
	return d, nil
}

// code: the error the device states, under any of its names.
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
		case c == "exceeded max attempts" || c == "00000089" || c == "multiple login": // several at once: the device locks for 2 h
			return ErrBlocked
		case c == "login failed":
			return ErrPassword
		}
		return rejection(fmt.Sprintf("%.40s", c))
	}
	if ok, there := x["success"].(bool); there && !ok {
		return rejection("it did not do it")
	}
	return nil
}

// digits: 16 random decimal digits, the way its page builds the AES key and iv.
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
		return nil, errors.New("padding")
	}
	return c[:len(c)-n], nil
}

// key is a public RSA key as its page gives it: modulus and exponent in hex.
type key struct{ n, e *big.Int }

func publishes(x []string) (*key, error) {
	n, ok1 := new(big.Int).SetString(x[0], 16)
	e, ok2 := new(big.Int).SetString(x[1], 16)
	if !ok1 || !ok2 || n.BitLen() < 256 || n.BitLen() > 4096 || e.Sign() <= 0 {
		return nil, errors.New("tplink: key that can't be understood")
	}
	return &key{n, e}, nil
}

// encryptRSA: PKCS#1 v1.5 by hand (crypto/rsa doesn't accept 512-bit keys, which are the device's), in hex.
func encryptRSA(k *key, m string) (string, error) {
	size := (k.n.BitLen() + 7) / 8
	if len(m) > size-11 {
		return "", errors.New("tplink: chunk too long for its key")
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
