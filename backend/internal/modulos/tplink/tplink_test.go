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

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/tplink/tplinkfalso"
	"tonatiuh/backend/internal/registro"
)

var ctx = context.Background()

func modulo(a *tplinkfalso.Aparato, reloj *time.Time) *TPLink {
	return &TPLink{URL: a.URL(), Contrasena: registro.Secreto(a.Contrasena), H: &http.Client{Timeout: 5 * time.Second}, Ahora: func() time.Time { return *reloj }}
}

// Entra, lee los clientes (sin desconectados ni sin IP; la banda de su etiqueta) y sale en seguida.
func TestLeeYSale(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "clave-del-dueño", Clientes: []tplinkfalso.Cliente{
		{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceName: "Teléfono", DeviceTag: "5G", DownloadSpeed: 1000, UploadSpeed: 200},
		{MAC: "00-00-5E-00-53-32", IP: "192.0.2.32", DeviceName: "PC", DeviceTag: "wired"},
		{MAC: "00-00-5E-00-53-33", IP: "192.0.2.33", DeviceName: "Invitado", DeviceTag: "2.4G", IsGuest: true},
		{MAC: "00-00-5E-00-53-34", IP: "192.0.2.34", DeviceName: "Fuera", DeviceTag: "offline"},
		{MAC: "00-00-5E-00-53-35", IP: "0.0.0.0", DeviceName: "Sin IP", DeviceTag: "5G_1"},
		{MAC: "00-00-5E-00-53-36", IP: "192.0.2.36", DeviceName: "Apagado", DeviceTag: "5G", Online: new(bool)}, // online:false
	}})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Puerto = "Gi0/11"
	x, err := m.Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	d := x.(lectura.DatosTplink)
	if d.IP != "127.0.0.1" || d.Puerto != "Gi0/11" { // con ellas el núcleo deduce el puerto del switch
		t.Fatal(d.IP, d.Puerto)
	}
	if len(d.Clientes) != 3 || a.Entradas != 1 || a.Salidas != 1 {
		t.Fatalf("%+v %d %d", d, a.Entradas, a.Salidas)
	}
	c := d.Clientes[0]
	if c.MAC != "00:00:5e:00:53:31" || c.Banda != "5 GHz" || c.Cableado || *c.BajadaBps != 8000 || d.Clientes[1].Banda != "" || !d.Clientes[1].Cableado || !d.Clientes[2].Invitado || d.Clientes[2].Banda != "2.4 GHz" {
		t.Fatalf("%+v", d.Clientes)
	}
}

// Con otro admin dentro no lo expulsa: «ocupado», nunca confirm=true, y en la siguiente vuelta vuelve a intentar.
func TestOcupadoNoExpulsa(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", OtroDentro: true})
	ahora := time.Now()
	m := modulo(a, &ahora)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrOcupado) {
		t.Fatal(err)
	}
	if a.Forzados != 0 || a.Entradas != 0 {
		t.Fatal("expulsó al otro")
	}
	a.OtroDentro = false
	if _, err := m.Leer(ctx, lectura.Ordenes{}); err != nil || a.Entradas != 1 || a.Salidas != 1 {
		t.Fatal(err, a.Entradas, a.Salidas)
	}
}

// «exceeded max attempts» bloquea 2 h: no se vuelve a tocar el aparato hasta que pasen.
func TestBloqueadoNoReintenta(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", Bloqueado: true})
	ahora := time.Now()
	m := modulo(a, &ahora)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrBloqueado) {
		t.Fatal(err)
	}
	n := len(a.Tocados)
	ahora = ahora.Add(time.Hour)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrBloqueado) || len(a.Tocados) != n {
		t.Fatal("reintentó en el bloqueo:", err, a.Tocados[n:])
	}
	a.Bloqueado = false
	ahora = ahora.Add(time.Hour + time.Minute)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); err != nil {
		t.Fatal("pasadas las 2 h:", err)
	}
}

// El bloqueo sobrevive a reiniciar el recolector: un reinicio nunca intenta entrar y alarga el bloqueo.
func TestBloqueoSobreviveAlReinicio(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", Bloqueado: true})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca = filepath.Join(t.TempDir(), "tplink-bloqueo")
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrBloqueado) {
		t.Fatal(err)
	}
	n := len(a.Tocados)
	otro := modulo(a, &ahora) // el recolector arranca de nuevo
	otro.Marca = m.Marca
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrBloqueado) || len(a.Tocados) != n {
		t.Fatal("tras reiniciar intentó entrar:", err, a.Tocados[n:])
	}
}

// Una contraseña mala es un error que no la repite ni la dice.
func TestContrasenaMala(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "buena"})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Contrasena = "mala-secreta"
	_, err := m.Leer(ctx, lectura.Ordenes{})
	if err == nil || strings.Contains(err.Error(), "mala-secreta") || errors.Is(err, ErrOcupado) {
		t.Fatal(err)
	}
}

// Contraseña mala (A): un solo intento; mientras los secretos no cambien no vuelve a entrar, tampoco tras reiniciar. Cambian: reintenta.
func TestContrasenaMalaNoReintenta(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "buena"})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca = filepath.Join(t.TempDir(), "tplink-bloqueo")
	m.Contrasena = "mala"
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) {
		t.Fatal(err)
	}
	n := len(a.Tocados)
	for range 4 { // una hora de vueltas de 15 min
		ahora = ahora.Add(15 * time.Minute)
		if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) || !soloConfig(a.Tocados[n:]) {
			t.Fatal("reintentó con la misma:", err, a.Tocados[n:])
		}
	}
	otro := modulo(a, &ahora) // reinicio con los mismos secretos
	otro.Marca, otro.Contrasena = m.Marca, "mala"
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) || !soloConfig(a.Tocados[n:]) {
		t.Fatal("tras reiniciar reintentó:", err)
	}
	if d, _ := os.ReadFile(m.Marca); strings.Contains(string(d), "mala") {
		t.Fatal("la contraseña quedó en el disco")
	}
	otro.Usuario = "otro" // cambia el usuario: también cuenta como secretos nuevos
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); errors.Is(err, ErrContrasena) && len(a.Tocados) == n {
		t.Fatal("no reintentó con otro usuario")
	}
	otro.Usuario, otro.Contrasena = "", "buena"
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); err != nil || a.Entradas != 1 {
		t.Fatal("con la buena:", err)
	}
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); err != nil || a.Entradas != 2 {
		t.Fatal("ya buena, sigue:", err)
	}
}

// Si el logout falla (B), lo leído vale y se registra; la siguiente vuelta no abre otra sesión hasta que el aparato caduque la suya.
func TestSinSalirEsperaQueCaduque(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", SinSalida: true})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca = filepath.Join(t.TempDir(), "tplink-bloqueo")
	var log strings.Builder
	m.Log = slog.New(slog.NewTextHandler(&log, nil))
	if x, err := m.Leer(ctx, lectura.Ordenes{}); err != nil || x == nil || a.Salidas != 0 {
		t.Fatal(err, x)
	}
	if !strings.Contains(log.String(), "no cerró la sesión") {
		t.Fatal(log.String())
	}
	a.SinSalida = false
	n := len(a.Tocados)
	ahora = ahora.Add(15 * time.Minute)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrSesionPropia) || len(a.Tocados) != n { // es la nuestra: no «otra sesión»
		t.Fatal("abrió otra sesión:", err, a.Tocados[n:])
	}
	otro := modulo(a, &ahora) // tampoco tras reiniciar
	otro.Marca = m.Marca
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrSesionPropia) || len(a.Tocados) != n {
		t.Fatal("tras reiniciar abrió otra:", err)
	}
	ahora = ahora.Add(caducaSesion)
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); err != nil || a.Entradas != 2 || a.Salidas != 1 {
		t.Fatal("ya caducó:", err, a.Entradas, a.Salidas)
	}
}

// Una vuelta suelta (B, el ensayo supervisado): cuántos clientes y si cerró, sin contraseña ni datos.
func TestUnaVez(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "secreta-del-dueño", Clientes: []tplinkfalso.Cliente{{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceName: "Teléfono", DeviceTag: "5G"}}})
	ahora := time.Now()
	m := modulo(a, &ahora)
	var w strings.Builder
	if err := m.UnaVez(ctx, &w); err != nil || w.String() != "certificación: ninguna\nclientes: 1\nsesión cerrada: sí\n" {
		t.Fatalf("%v %q", err, w.String())
	}
	a.SinSalida = true
	w.Reset()
	ahora = ahora.Add(caducaSesion + time.Minute)
	if err := m.UnaVez(ctx, &w); err == nil || w.String() != "certificación: ninguna\nclientes: 1\nsesión cerrada: no\n" {
		t.Fatalf("%v %q", err, w.String())
	}
	for _, x := range []string{"secreta", "192.0.2", "02:00", "Teléfono"} {
		if strings.Contains(w.String(), x) {
			t.Fatal("dice", x)
		}
	}
}

// Revisión de 1.17: cualquier rechazo del login que no sea «user conflict» ni «exceeded max attempts» cuenta como contraseña mala.
func TestOtroRechazoEsContrasenaMala(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", Rechazo: "-40401"})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca = filepath.Join(t.TempDir(), "tplink-bloqueo")
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) {
		t.Fatal(err)
	}
	n := len(a.Tocados)
	ahora = ahora.Add(time.Hour)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) || !soloConfig(a.Tocados[n:]) {
		t.Fatal("reintentó:", err)
	}
	a.Rechazo, m.Contrasena = "", "c2" // cambian los secretos (y el aparato ya acepta)
	a.Contrasena = "c2"
	if _, err := m.Leer(ctx, lectura.Ordenes{}); err != nil || a.Entradas != 1 {
		t.Fatal(err)
	}
}

// La huella de la contraseña mala lleva sal: dos veces la misma contraseña dejan huellas distintas, y ninguna es la de sin sal.
func TestHuellaConSal(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "buena"})
	ahora := time.Now()
	var huellas []string
	for range 2 {
		m := modulo(a, &ahora)
		m.Marca, m.Contrasena = filepath.Join(t.TempDir(), "tplink-bloqueo"), "mala"
		if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) {
			t.Fatal(err)
		}
		d, _ := os.ReadFile(m.Marca)
		var x struct{ ContrasenaMala string }
		if json.Unmarshal(d, &x) != nil || x.ContrasenaMala == "" {
			t.Fatal(string(d))
		}
		huellas = append(huellas, x.ContrasenaMala)
	}
	sin := sha256.Sum256([]byte("admin\x00mala"))
	if huellas[0] == huellas[1] || strings.Contains(huellas[0], hex.EncodeToString(sin[:])) {
		t.Fatal("sin sal:", huellas)
	}
}

// Revisión de 1.17: -tplink-una-vez y el recolector comparten la marca. Con el candado tomado por la vuelta suelta, la normal se salta
// sin tocar el aparato (ni lote); la suelta espera el candado lo que dure su plazo.
func TestCandadoEntreUnaVezYLaVuelta(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c"})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca = filepath.Join(t.TempDir(), "tplink-bloqueo")
	soltar, err := tomar(ctx, m.Marca+".candado", true)
	if err != nil {
		t.Fatal(err)
	}
	if x, err := m.Leer(ctx, lectura.Ordenes{}); x != nil || err != nil || len(a.Tocados) != 0 {
		t.Fatal("con el candado tomado:", x, err, a.Tocados)
	}
	c, fin := context.WithTimeout(ctx, 300*time.Millisecond)
	defer fin()
	var w strings.Builder
	if err := m.UnaVez(c, &w); err == nil || len(a.Tocados) != 0 {
		t.Fatal("la suelta no esperó el candado:", err)
	}
	soltar()
	if x, err := m.Leer(ctx, lectura.Ordenes{}); x == nil || err != nil {
		t.Fatal("ya suelto:", err)
	}
}

// Revisión de 1.17: antes de entrar queda «dentro desde»; si el recolector muere con la sesión abierta, al arrancar sabe que es la suya
// y espera a que caduque (no dice «otra sesión»). Al salir bien, la marca se quita.
func TestDentroDesdeSobreviveAMorir(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c"})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca = filepath.Join(t.TempDir(), "tplink-bloqueo")
	if _, err := m.Leer(ctx, lectura.Ordenes{}); err != nil {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(m.Marca); strings.Contains(string(d), "dentroDesde") {
		t.Fatal("salió bien y quedó dentro:", string(d))
	}
	murio := ahora.Add(-5 * time.Minute) // otro proceso entró hace 5 min y murió sin salir
	if err := os.WriteFile(m.Marca, []byte(`{"dentroDesde":"`+murio.UTC().Format(time.RFC3339)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	n := len(a.Tocados)
	otro := modulo(a, &ahora)
	otro.Marca = m.Marca
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrSesionPropia) || len(a.Tocados) != n {
		t.Fatal("tras morir:", err, a.Tocados[n:])
	}
	ahora = murio.Add(caducaSesion + time.Second)
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); err != nil || a.Entradas != 2 {
		t.Fatal("ya caducó:", err)
	}
}

// Halló Release (real.sh): si el login no pasa (ocupado, o un error de red), no queda «dentro desde» en el disco; la siguiente vuelta, y
// un arranque nuevo, sí intentan entrar.
func TestSinEntrarNoQuedaDentro(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", OtroDentro: true})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca = filepath.Join(t.TempDir(), "tplink-bloqueo")
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrOcupado) {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(m.Marca); strings.Contains(string(d), "dentroDesde") {
		t.Fatal("quedó dentro sin haber entrado:", string(d))
	}
	a.OtroDentro = false
	ahora = ahora.Add(15 * time.Minute)
	otro := modulo(a, &ahora) // tras reiniciar
	otro.Marca = m.Marca
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); err != nil || a.Entradas != 1 {
		t.Fatal("no intentó entrar:", err)
	}
}

// Si la lectura de clientes falla, sale igual.
func TestSaleAunqueFalle(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c"})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.rutaClientes = "/admin/no_existe?form=x"
	if _, err := m.Leer(ctx, lectura.Ordenes{}); err == nil || a.Salidas != 1 || !slices.Contains(a.Tocados, "/admin/system?form=logout") {
		t.Fatal(err, a.Salidas)
	}
}
