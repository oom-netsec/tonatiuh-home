package tplink

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/modules/tplink/faketplink"
	"tonatiuh/backend/internal/reading"
)

var ctx = context.Background()

func module(a *faketplink.Device, clock *time.Time) *TPLink {
	return &TPLink{URL: a.URL(), Password: logging.Secret(a.Password), H: &http.Client{Timeout: 5 * time.Second}, Now: func() time.Time { return *clock }}
}

// Logs in, reads the clients (without disconnected ones or those without an IP; the band from their tag) and logs out right away.
func TestReadsAndExits(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "clave-del-dueño", Clients: []faketplink.Client{
		{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceName: "Teléfono", DeviceTag: "5G", DownloadSpeed: 1000, UploadSpeed: 200},
		{MAC: "00-00-5E-00-53-32", IP: "192.0.2.32", DeviceName: "PC", DeviceTag: "wired"},
		{MAC: "00-00-5E-00-53-33", IP: "192.0.2.33", DeviceName: "Invitado", DeviceTag: "2.4G", IsGuest: true},
		{MAC: "00-00-5E-00-53-34", IP: "192.0.2.34", DeviceName: "Fuera", DeviceTag: "offline"},
		{MAC: "00-00-5E-00-53-35", IP: "0.0.0.0", DeviceName: "Sin IP", DeviceTag: "5G_1"},
		{MAC: "00-00-5E-00-53-36", IP: "192.0.2.36", DeviceName: "Apagado", DeviceTag: "5G", Online: new(bool)}, // online:false
	}})
	now := time.Now()
	m := module(a, &now)
	m.Port = "Gi0/11"
	x, err := m.Read(ctx, reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	d := x.(reading.TplinkData)
	if d.IP != "127.0.0.1" || d.Port != "Gi0/11" { // with them the core infers the switch port
		t.Fatal(d.IP, d.Port)
	}
	if len(d.Clients) != 3 || a.Entries != 1 || a.Exits != 1 {
		t.Fatalf("%+v %d %d", d, a.Entries, a.Exits)
	}
	c := d.Clients[0]
	if c.MAC != "00:00:5e:00:53:31" || c.Band != "5 GHz" || c.Wired || *c.DownloadBps != 8000 || d.Clients[1].Band != "" || !d.Clients[1].Wired || !d.Clients[2].Guest || d.Clients[2].Band != "2.4 GHz" {
		t.Fatalf("%+v", d.Clients)
	}
}

// With another admin logged in it doesn't kick them out: «busy», never confirm=true, and the next round tries again.
func TestBusyNotKicks(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", OtherInside: true})
	now := time.Now()
	m := module(a, &now)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if a.Forced != 0 || a.Entries != 0 {
		t.Fatal("kicked the other out")
	}
	a.OtherInside = false
	if _, err := m.Read(ctx, reading.Orders{}); err != nil || a.Entries != 1 || a.Exits != 1 {
		t.Fatal(err, a.Entries, a.Exits)
	}
}

// «exceeded max attempts» locks for 2 h: the device isn't touched again until they pass.
func TestBlockedNotRetries(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Blocked: true})
	now := time.Now()
	m := module(a, &now)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	n := len(a.Touched)
	now = now.Add(time.Hour)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBlocked) || len(a.Touched) != n {
		t.Fatal("retried during the lockout:", err, a.Touched[n:])
	}
	a.Blocked = false
	now = now.Add(time.Hour + time.Minute)
	if _, err := m.Read(ctx, reading.Orders{}); err != nil {
		t.Fatal("after the 2 h:", err)
	}
}

// The lockout survives a collector restart: a restart never tries to log in and extend the lockout.
func TestBlockSurvivesToRestart(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Blocked: true})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-lockout")
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	n := len(a.Touched)
	other := module(a, &now) // the collector starts again
	other.Brand = m.Brand
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBlocked) || len(a.Touched) != n {
		t.Fatal("tried to log in after a restart:", err, a.Touched[n:])
	}
}

// A bad password is an error that neither repeats nor reveals it.
func TestBadPassword(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "good"})
	now := time.Now()
	m := module(a, &now)
	m.Password = "mala-secreta"
	_, err := m.Read(ctx, reading.Orders{})
	if err == nil || strings.Contains(err.Error(), "mala-secreta") || errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
}

// Bad password (A): a single attempt; while the secrets don't change it doesn't log in again, not after a restart either. They change: it retries.
func TestBadPasswordNotRetries(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "good"})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-lockout")
	m.Password = "mala"
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	n := len(a.Touched)
	for range 4 { // an hour of 15-min rounds
		now = now.Add(15 * time.Minute)
		if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(a.Touched[n:]) {
			t.Fatal("retried with the same one:", err, a.Touched[n:])
		}
	}
	other := module(a, &now) // restart with the same secrets
	other.Brand, other.Password = m.Brand, "mala"
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(a.Touched[n:]) {
		t.Fatal("retried after a restart:", err)
	}
	if d, _ := os.ReadFile(m.Brand); strings.Contains(string(d), "mala") {
		t.Fatal("the password was left on disk")
	}
	other.User = "other" // the user changes: that counts as new secrets too
	if _, err := other.Read(ctx, reading.Orders{}); errors.Is(err, ErrPassword) && len(a.Touched) == n {
		t.Fatal("did not retry with another user")
	}
	other.User, other.Password = "", "good"
	if _, err := other.Read(ctx, reading.Orders{}); err != nil || a.Entries != 1 {
		t.Fatal("with the good one:", err)
	}
	if _, err := other.Read(ctx, reading.Orders{}); err != nil || a.Entries != 2 {
		t.Fatal("good now, keeps going:", err)
	}
}

// If the logout fails (B), what was read counts and it is logged; the next round opens no session until the device expires its own.
func TestWithoutLogoutWaitThatExpires(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", NoOut: true})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-lockout")
	var log strings.Builder
	m.Log = slog.New(slog.NewTextHandler(&log, nil))
	if x, err := m.Read(ctx, reading.Orders{}); err != nil || x == nil || a.Exits != 0 {
		t.Fatal(err, x)
	}
	if !strings.Contains(log.String(), "did not close the session") {
		t.Fatal(log.String())
	}
	a.NoOut = false
	n := len(a.Touched)
	now = now.Add(15 * time.Minute)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrOwnSession) || len(a.Touched) != n { // it is ours: not «another session»
		t.Fatal("opened another session:", err, a.Touched[n:])
	}
	other := module(a, &now) // not after a restart either
	other.Brand = m.Brand
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrOwnSession) || len(a.Touched) != n {
		t.Fatal("opened another after a restart:", err)
	}
	now = now.Add(sessionExpires)
	if _, err := other.Read(ctx, reading.Orders{}); err != nil || a.Entries != 2 || a.Exits != 1 {
		t.Fatal("already expired:", err, a.Entries, a.Exits)
	}
}

// A single round (B, the supervised trial): how many clients and whether it closed, without password or data.
func TestATime(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "secreta-del-dueño", Clients: []faketplink.Client{{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceName: "Teléfono", DeviceTag: "5G"}}})
	now := time.Now()
	m := module(a, &now)
	var w strings.Builder
	if err := m.Once(ctx, &w); err != nil || w.String() != "certification: none\nclients: 1\nsession closed: yes\n" {
		t.Fatalf("%v %q", err, w.String())
	}
	a.NoOut = true
	w.Reset()
	now = now.Add(sessionExpires + time.Minute)
	if err := m.Once(ctx, &w); err == nil || w.String() != "certification: none\nclients: 1\nsession closed: no\n" {
		t.Fatalf("%v %q", err, w.String())
	}
	for _, x := range []string{"secreta", "192.0.2", "02:00", "Teléfono"} {
		if strings.Contains(w.String(), x) {
			t.Fatal("says", x)
		}
	}
}

// Any login rejection other than «user conflict» or «exceeded max attempts» counts as a bad password.
func TestOtherRejectionIsBadPassword(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Rejection: "-40401"})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-lockout")
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	n := len(a.Touched)
	now = now.Add(time.Hour)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(a.Touched[n:]) {
		t.Fatal("retried:", err)
	}
	a.Rejection, m.Password = "", "c2" // the secrets change (and the device now accepts)
	a.Password = "c2"
	if _, err := m.Read(ctx, reading.Orders{}); err != nil || a.Entries != 1 {
		t.Fatal(err)
	}
}

// The bad password's fingerprint is salted: the same password twice leaves different fingerprints, and neither is the unsalted one.
func TestFingerprintWithOut(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "good"})
	now := time.Now()
	var fingerprints []string
	for range 2 {
		m := module(a, &now)
		m.Brand, m.Password = filepath.Join(t.TempDir(), "tplink-lockout"), "mala"
		if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) {
			t.Fatal(err)
		}
		d, _ := os.ReadFile(m.Brand)
		var x struct{ BadPassword string }
		if json.Unmarshal(d, &x) != nil || x.BadPassword == "" {
			t.Fatal(string(d))
		}
		fingerprints = append(fingerprints, x.BadPassword)
	}
	sin := sha256.Sum256([]byte("admin\x00mala"))
	if fingerprints[0] == fingerprints[1] || strings.Contains(fingerprints[0], hex.EncodeToString(sin[:])) {
		t.Fatal("unsalted:", fingerprints)
	}
}

// -tplink-once and the collector share the mark. With the lock held by the single round, the normal one is skipped
// without touching the device (or sending a batch); the single round waits for the lock as long as its deadline lasts.
func TestLockBetweenATimeAndRound(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c"})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-lockout")
	release, err := take(ctx, m.Brand+".lock", true)
	if err != nil {
		t.Fatal(err)
	}
	if x, err := m.Read(ctx, reading.Orders{}); x != nil || err != nil || len(a.Touched) != 0 {
		t.Fatal("with the lock held:", x, err, a.Touched)
	}
	c, end := context.WithTimeout(ctx, 300*time.Millisecond)
	defer end()
	var w strings.Builder
	if err := m.Once(c, &w); err == nil || len(a.Touched) != 0 {
		t.Fatal("the single round did not wait for the lock:", err)
	}
	release()
	if x, err := m.Read(ctx, reading.Orders{}); x == nil || err != nil {
		t.Fatal("released now:", err)
	}
}

// Before logging in, «inside since» is set; if the collector dies with the session open, on startup it knows the session is its own
// and waits for it to expire (it doesn't say «another session»). On a clean logout, the mark is cleared.
func TestInsideSinceSurvivesToDie(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c"})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-lockout")
	if _, err := m.Read(ctx, reading.Orders{}); err != nil {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(m.Brand); strings.Contains(string(d), "insideSince") {
		t.Fatal("logged out fine and was left inside:", string(d))
	}
	died := now.Add(-5 * time.Minute) // another process logged in 5 min ago and died without logging out
	if err := os.WriteFile(m.Brand, []byte(`{"insideSince":"`+died.UTC().Format(time.RFC3339)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	n := len(a.Touched)
	other := module(a, &now)
	other.Brand = m.Brand
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrOwnSession) || len(a.Touched) != n {
		t.Fatal("after dying:", err, a.Touched[n:])
	}
	now = died.Add(sessionExpires + time.Second)
	if _, err := other.Read(ctx, reading.Orders{}); err != nil || a.Entries != 2 {
		t.Fatal("already expired:", err)
	}
}

// Found by Release (real.sh): if the login doesn't go through (busy, or a network error), no «inside since» is left on disk; the next round, and
// a new start, do try to log in.
func TestWithoutLoginNotRemainsInside(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", OtherInside: true})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-lockout")
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(m.Brand); strings.Contains(string(d), "insideSince") {
		t.Fatal("left inside without having logged in:", string(d))
	}
	a.OtherInside = false
	now = now.Add(15 * time.Minute)
	other := module(a, &now) // after a restart
	other.Brand = m.Brand
	if _, err := other.Read(ctx, reading.Orders{}); err != nil || a.Entries != 1 {
		t.Fatal("did not try to log in:", err)
	}
}

// If reading the clients fails, it logs out anyway.
func TestExitsEven_ifFails(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c"})
	now := time.Now()
	m := module(a, &now)
	m.clientsPath = "/admin/no_existe?form=x"
	if _, err := m.Read(ctx, reading.Orders{}); err == nil || a.Exits != 1 || !slices.Contains(a.Touched, "/admin/system?form=logout") {
		t.Fatal(err, a.Exits)
	}
}
