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

// Entra, lee los clientes (sin desconectados ni sin IP; la banda de su etiqueta) y sale en seguida.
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
	if d.IP != "127.0.0.1" || d.Port != "Gi0/11" { // con ellas el núcleo deduce el puerto del switch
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

// Con otro admin dentro no lo expulsa: «ocupado», nunca confirm=true, y en la siguiente vuelta vuelve a intentar.
func TestBusyNotKicks(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", OtherInside: true})
	now := time.Now()
	m := module(a, &now)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if a.Forced != 0 || a.Entries != 0 {
		t.Fatal("expulsó al otro")
	}
	a.OtherInside = false
	if _, err := m.Read(ctx, reading.Orders{}); err != nil || a.Entries != 1 || a.Exits != 1 {
		t.Fatal(err, a.Entries, a.Exits)
	}
}

// «exceeded max attempts» bloquea 2 h: no se vuelve a tocar el aparato hasta que pasen.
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
		t.Fatal("reintentó en el bloqueo:", err, a.Touched[n:])
	}
	a.Blocked = false
	now = now.Add(time.Hour + time.Minute)
	if _, err := m.Read(ctx, reading.Orders{}); err != nil {
		t.Fatal("pasadas las 2 h:", err)
	}
}

// El bloqueo sobrevive a reiniciar el recolector: un reinicio nunca intenta entrar y alarga el bloqueo.
func TestBlockSurvivesToRestart(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Blocked: true})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-bloqueo")
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBlocked) {
		t.Fatal(err)
	}
	n := len(a.Touched)
	other := module(a, &now) // el recolector arranca de nuevo
	other.Brand = m.Brand
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBlocked) || len(a.Touched) != n {
		t.Fatal("tras reiniciar intentó entrar:", err, a.Touched[n:])
	}
}

// Una contraseña mala es un error que no la repite ni la dice.
func TestBadPassword(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "buena"})
	now := time.Now()
	m := module(a, &now)
	m.Password = "mala-secreta"
	_, err := m.Read(ctx, reading.Orders{})
	if err == nil || strings.Contains(err.Error(), "mala-secreta") || errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
}

// Contraseña mala (A): un solo intento; mientras los secretos no cambien no vuelve a entrar, tampoco tras reiniciar. Cambian: reintenta.
func TestBadPasswordNotRetries(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "buena"})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-bloqueo")
	m.Password = "mala"
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	n := len(a.Touched)
	for range 4 { // una hora de vueltas de 15 min
		now = now.Add(15 * time.Minute)
		if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(a.Touched[n:]) {
			t.Fatal("reintentó con la misma:", err, a.Touched[n:])
		}
	}
	other := module(a, &now) // reinicio con los mismos secretos
	other.Brand, other.Password = m.Brand, "mala"
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(a.Touched[n:]) {
		t.Fatal("tras reiniciar reintentó:", err)
	}
	if d, _ := os.ReadFile(m.Brand); strings.Contains(string(d), "mala") {
		t.Fatal("la contraseña quedó en el disco")
	}
	other.User = "otro" // cambia el usuario: también cuenta como secretos nuevos
	if _, err := other.Read(ctx, reading.Orders{}); errors.Is(err, ErrPassword) && len(a.Touched) == n {
		t.Fatal("no reintentó con otro usuario")
	}
	other.User, other.Password = "", "buena"
	if _, err := other.Read(ctx, reading.Orders{}); err != nil || a.Entries != 1 {
		t.Fatal("con la buena:", err)
	}
	if _, err := other.Read(ctx, reading.Orders{}); err != nil || a.Entries != 2 {
		t.Fatal("ya buena, sigue:", err)
	}
}

// Si el logout falla (B), lo leído vale y se registra; la siguiente vuelta no abre otra sesión hasta que el aparato caduque la suya.
func TestWithoutLogoutWaitThatExpires(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", NoOut: true})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-bloqueo")
	var log strings.Builder
	m.Log = slog.New(slog.NewTextHandler(&log, nil))
	if x, err := m.Read(ctx, reading.Orders{}); err != nil || x == nil || a.Exits != 0 {
		t.Fatal(err, x)
	}
	if !strings.Contains(log.String(), "no cerró la sesión") {
		t.Fatal(log.String())
	}
	a.NoOut = false
	n := len(a.Touched)
	now = now.Add(15 * time.Minute)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrOwnSession) || len(a.Touched) != n { // es la nuestra: no «otra sesión»
		t.Fatal("abrió otra sesión:", err, a.Touched[n:])
	}
	other := module(a, &now) // tampoco tras reiniciar
	other.Brand = m.Brand
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrOwnSession) || len(a.Touched) != n {
		t.Fatal("tras reiniciar abrió otra:", err)
	}
	now = now.Add(sessionExpires)
	if _, err := other.Read(ctx, reading.Orders{}); err != nil || a.Entries != 2 || a.Exits != 1 {
		t.Fatal("ya caducó:", err, a.Entries, a.Exits)
	}
}

// Una vuelta suelta (B, el ensayo supervisado): cuántos clientes y si cerró, sin contraseña ni datos.
func TestATime(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "secreta-del-dueño", Clients: []faketplink.Client{{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceName: "Teléfono", DeviceTag: "5G"}}})
	now := time.Now()
	m := module(a, &now)
	var w strings.Builder
	if err := m.Once(ctx, &w); err != nil || w.String() != "certificación: ninguna\nclientes: 1\nsesión cerrada: sí\n" {
		t.Fatalf("%v %q", err, w.String())
	}
	a.NoOut = true
	w.Reset()
	now = now.Add(sessionExpires + time.Minute)
	if err := m.Once(ctx, &w); err == nil || w.String() != "certificación: ninguna\nclientes: 1\nsesión cerrada: no\n" {
		t.Fatalf("%v %q", err, w.String())
	}
	for _, x := range []string{"secreta", "192.0.2", "02:00", "Teléfono"} {
		if strings.Contains(w.String(), x) {
			t.Fatal("dice", x)
		}
	}
}

// Cualquier rechazo del login que no sea «user conflict» ni «exceeded max attempts» cuenta como contraseña mala.
func TestOtherRejectionIsBadPassword(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", Rejection: "-40401"})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-bloqueo")
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) {
		t.Fatal(err)
	}
	n := len(a.Touched)
	now = now.Add(time.Hour)
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrPassword) || !configOnly(a.Touched[n:]) {
		t.Fatal("reintentó:", err)
	}
	a.Rejection, m.Password = "", "c2" // cambian los secretos (y el aparato ya acepta)
	a.Password = "c2"
	if _, err := m.Read(ctx, reading.Orders{}); err != nil || a.Entries != 1 {
		t.Fatal(err)
	}
}

// La huella de la contraseña mala lleva sal: dos veces la misma contraseña dejan huellas distintas, y ninguna es la de sin sal.
func TestFingerprintWithOut(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "buena"})
	now := time.Now()
	var fingerprints []string
	for range 2 {
		m := module(a, &now)
		m.Brand, m.Password = filepath.Join(t.TempDir(), "tplink-bloqueo"), "mala"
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
	no := sha256.Sum256([]byte("admin\x00mala"))
	if fingerprints[0] == fingerprints[1] || strings.Contains(fingerprints[0], hex.EncodeToString(no[:])) {
		t.Fatal("sin sal:", fingerprints)
	}
}

// -tplink-una-vez y el recolector comparten la marca. Con el candado tomado por la vuelta suelta, la normal se salta
// sin tocar el aparato (ni lote); la suelta espera el candado lo que dure su plazo.
func TestLockBetweenATimeAndRound(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c"})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-bloqueo")
	release, err := take(ctx, m.Brand+".candado", true)
	if err != nil {
		t.Fatal(err)
	}
	if x, err := m.Read(ctx, reading.Orders{}); x != nil || err != nil || len(a.Touched) != 0 {
		t.Fatal("con el candado tomado:", x, err, a.Touched)
	}
	c, end := context.WithTimeout(ctx, 300*time.Millisecond)
	defer end()
	var w strings.Builder
	if err := m.Once(c, &w); err == nil || len(a.Touched) != 0 {
		t.Fatal("la suelta no esperó el candado:", err)
	}
	release()
	if x, err := m.Read(ctx, reading.Orders{}); x == nil || err != nil {
		t.Fatal("ya suelto:", err)
	}
}

// Antes de entrar queda «dentro desde»; si el recolector muere con la sesión abierta, al arrancar sabe que es la suya
// y espera a que caduque (no dice «otra sesión»). Al salir bien, la marca se quita.
func TestInsideSinceSurvivesToDie(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c"})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-bloqueo")
	if _, err := m.Read(ctx, reading.Orders{}); err != nil {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(m.Brand); strings.Contains(string(d), "dentroDesde") {
		t.Fatal("salió bien y quedó dentro:", string(d))
	}
	died := now.Add(-5 * time.Minute) // otro proceso entró hace 5 min y murió sin salir
	if err := os.WriteFile(m.Brand, []byte(`{"dentroDesde":"`+died.UTC().Format(time.RFC3339)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	n := len(a.Touched)
	other := module(a, &now)
	other.Brand = m.Brand
	if _, err := other.Read(ctx, reading.Orders{}); !errors.Is(err, ErrOwnSession) || len(a.Touched) != n {
		t.Fatal("tras morir:", err, a.Touched[n:])
	}
	now = died.Add(sessionExpires + time.Second)
	if _, err := other.Read(ctx, reading.Orders{}); err != nil || a.Entries != 2 {
		t.Fatal("ya caducó:", err)
	}
}

// Halló Release (real.sh): si el login no pasa (ocupado, o un error de red), no queda «dentro desde» en el disco; la siguiente vuelta, y
// un arranque nuevo, sí intentan entrar.
func TestWithoutLoginNotRemainsInside(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c", OtherInside: true})
	now := time.Now()
	m := module(a, &now)
	m.Brand = filepath.Join(t.TempDir(), "tplink-bloqueo")
	if _, err := m.Read(ctx, reading.Orders{}); !errors.Is(err, ErrBusy) {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(m.Brand); strings.Contains(string(d), "dentroDesde") {
		t.Fatal("quedó dentro sin haber entrado:", string(d))
	}
	a.OtherInside = false
	now = now.Add(15 * time.Minute)
	other := module(a, &now) // tras reiniciar
	other.Brand = m.Brand
	if _, err := other.Read(ctx, reading.Orders{}); err != nil || a.Entries != 1 {
		t.Fatal("no intentó entrar:", err)
	}
}

// Si la lectura de clientes falla, sale igual.
func TestExitsEven_ifFails(t *testing.T) {
	a := faketplink.New(t, &faketplink.Device{Password: "c"})
	now := time.Now()
	m := module(a, &now)
	m.clientsPath = "/admin/no_existe?form=x"
	if _, err := m.Read(ctx, reading.Orders{}); err == nil || a.Exits != 1 || !slices.Contains(a.Touched, "/admin/system?form=logout") {
		t.Fatal(err, a.Exits)
	}
}
