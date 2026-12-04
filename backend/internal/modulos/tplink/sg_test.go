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

	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/modulos/tplink/tplinkfalso"
)

// 1.18: el AXE75 del estudio dice «SG CLS L1 STAGE2» y con eso pide SHA-256, la firma del login en OAEP y replace_hash. De punta a punta
// contra el simulador en ese modo: entra, lee y sale.
func TestEntraConSG_L1_S2(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "clave-del-dueño", Certificacion: []string{"US FCC", "SG CLS L1 STAGE2"},
		Clientes: []tplinkfalso.Cliente{{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceName: "Teléfono", DeviceTag: "5G"}}})
	ahora := time.Now()
	m := modulo(a, &ahora)
	x, err := m.Leer(ctx, lectura.Ordenes{})
	if err != nil || len(x.(lectura.DatosTplink).Clientes) != 1 || a.Entradas != 1 || a.Salidas != 1 {
		t.Fatal(err, x, a.Entradas, a.Salidas, a.Tocados)
	}
}

// 1) La certificación decide el modo; sin una conocida, lo de antes.
func TestCertificacionDecideElModo(t *testing.T) {
	for _, c := range []struct {
		cert []string
		m    modo
	}{
		{[]string{"US FCC", "SG CLS L1 STAGE2"}, modo{sha256: true, oaep: true, reemplazar: true}}, // las cadenas exactas del firmware
		{[]string{"EU CE RED"}, modo{sha256: true}},
		{[]string{"IMDA TS RG-SEC"}, modo{sha256: true}},
		{[]string{"EU CE", "US FCC", "South Korea KC", "Egypt NTRA"}, modo{}},
		{[]string{"RG", "CE_RED", "SG_L1_S2"}, modo{}}, // los nombres del enum no son lo que dice el aparato
		{nil, modo{}},
	} {
		if got := modoDe(c.cert); got != c.m {
			t.Errorf("%v: %+v, quiero %+v", c.cert, got, c.m)
		}
	}
}

// 2) El hash de usuario y contraseña: SHA-256 con 2_login_SHA256, MD5 si no.
func TestHashDelLogin(t *testing.T) {
	s, m := sha256.Sum256([]byte("adminx")), md5.Sum([]byte("adminx"))
	if hashLogin("admin", "x", modo{sha256: true}) != hex.EncodeToString(s[:]) || hashLogin("admin", "x", modo{}) != hex.EncodeToString(m[:]) {
		t.Fatal("hash")
	}
}

// 3) La firma del login con OAEP (SHA-1, MGF1-SHA1, sin etiqueta), en hex del largo de la llave; aleatoria.
func TestFirmaOAEP(t *testing.T) {
	k, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	l := &llave{k.N, big.NewInt(int64(k.E))}
	trozo := "k=1234567890123456&i=6543210987654321&h=0123456789abcd"
	a, err := firmarTrozo(l, trozo, true)
	b, _ := firmarTrozo(l, trozo, true)
	if err != nil || len(a) != 256 || a == b {
		t.Fatal(err, len(a), a == b)
	}
	c, _ := hex.DecodeString(a)
	if p, err := rsa.DecryptOAEP(sha1.New(), nil, k, c, nil); err != nil || string(p) != trozo {
		t.Fatal(err, string(p))
	}
}

// 4) La contraseña sigue en PKCS#1 v1.5 aunque haya OAEP, también con llaves de 1024 bits, en hex del largo de la llave.
func TestContrasenaPKCS1Con1024(t *testing.T) {
	k, err := rsa.GenerateKey(rand.Reader, 1024)
	if err != nil {
		t.Fatal(err)
	}
	h, err := cifrarRSA(&llave{k.N, big.NewInt(int64(k.E))}, "clave")
	if err != nil || len(h) != 256 {
		t.Fatal(err, len(h))
	}
	c, _ := hex.DecodeString(h)
	if p, err := rsa.DecryptPKCS1v15(nil, k, c); err != nil || string(p) != "clave" {
		t.Fatal(err, string(p))
	}
}

// 5) replace_hash: en lo cifrado que no es el login y con stok, h = SHA-256 de la data cifrada (base64); el login lleva el de usuario.
func TestReemplazarHash(t *testing.T) {
	s := &sesion{hash: "h-del-usuario", seq: 100, llave: "1234567890123456", iv: "6543210987654321", modo: modo{reemplazar: true}}
	if c := s.cadena("ZGF0YQ==", true); c != "k=1234567890123456&i=6543210987654321&h=h-del-usuario&s=108" {
		t.Fatal("login:", c)
	}
	if c := s.cadena("ZGF0YQ==", false); c != "h=h-del-usuario&s=108" { // sin stok aún: como antes
		t.Fatal("sin stok:", c)
	}
	s.stok = "x"
	x := sha256.Sum256([]byte("ZGF0YQ=="))
	if c := s.cadena("ZGF0YQ==", false); c != "h="+hex.EncodeToString(x[:])+"&s=108" {
		t.Fatal("con stok:", c)
	}
	s.modo.reemplazar = false
	if c := s.cadena("ZGF0YQ==", false); c != "h=h-del-usuario&s=108" {
		t.Fatal("sin replace_hash:", c)
	}
}

// 6) Un 403 al login es un rechazo (contraseña o protocolo, tplink.rechazo): no se reintenta hasta que cambien los secretos, tampoco tras
// reiniciar.
func TestProhibidoEsRechazo(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", Prohibido: true})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca = filepath.Join(t.TempDir(), "tplink-bloqueo")
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrRechazo) {
		t.Fatal(err)
	}
	n := len(a.Tocados)
	ahora = ahora.Add(time.Hour)
	otro := modulo(a, &ahora)
	otro.Marca = m.Marca
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrRechazo) || slices.Contains(a.Tocados[n:], "/login?form=login") {
		t.Fatal("reintentó tras el 403:", err, a.Tocados[n:])
	}
}

// Revisión de 1.18: «multiple login» es el bloqueo de 2 h del aparato (varios a la vez), no una contraseña mala.
func TestMultipleLoginEsBloqueo(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", Rechazo: "multiple login"})
	ahora := time.Now()
	m := modulo(a, &ahora)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrBloqueado) {
		t.Fatal(err)
	}
	n := len(a.Tocados)
	ahora = ahora.Add(time.Hour)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrBloqueado) || len(a.Tocados) != n {
		t.Fatal("reintentó en el bloqueo:", err)
	}
}

// Revisión de 1.18: si device_config falla de paso (5xx, red), esa vuelta no entra ni marca nada; la siguiente sí. Si contesta que no
// existe (404), el esquema de 1.17.
func TestConfigPasajeraNoEntra(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", ConfigEstado: 503})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca = filepath.Join(t.TempDir(), "tplink-bloqueo")
	_, err := m.Leer(ctx, lectura.Ordenes{})
	if err == nil || errors.Is(err, ErrContrasena) || errors.Is(err, ErrRechazo) || slices.Contains(a.Tocados, "/login?form=login") {
		t.Fatal(err, a.Tocados)
	}
	if d, _ := os.ReadFile(m.Marca); strings.Contains(string(d), "contrasenaMala") || strings.Contains(string(d), "dentroDesde") {
		t.Fatal(string(d))
	}
	a.ConfigEstado = 404 // no la tiene: lo de 1.17 (este simulador habla 1.17)
	ahora = ahora.Add(15 * time.Minute)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); err != nil || a.Entradas != 1 {
		t.Fatal("con 404:", err)
	}
}

// Revisión de 1.18: la huella de la contraseña mala lleva el esquema con que se intentó. Una marca de 1.17 (sin esquema) no aplica al
// esquema nuevo: se intenta una vez con él, y con el mismo esquema ya no; mientras espera no toca el aparato.
func TestHuellaConEsquema(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "buena", Certificacion: []string{"SG CLS L1 STAGE2"}})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca, m.Contrasena = filepath.Join(t.TempDir(), "tplink-bloqueo"), "mala"
	sal := "00112233445566778899aabbccddeeff"
	vieja := sha256.Sum256([]byte(sal + "\x00admin\x00mala")) // como la guardaba 1.17
	if err := os.WriteFile(m.Marca, []byte(`{"contrasenaMala":"`+sal+`:`+hex.EncodeToString(vieja[:])+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) || !slices.Contains(a.Tocados, "/login?form=login") {
		t.Fatal("con el esquema nuevo no lo intentó:", err, a.Tocados)
	}
	n := len(a.Tocados)
	ahora = ahora.Add(time.Hour)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) || !soloConfig(a.Tocados[n:]) {
		t.Fatal("con el mismo esquema tocó el aparato:", err, a.Tocados[n:])
	}
	if huella(sal+":x", "admin", "mala", "1.18/sg") == huella(sal+":x", "admin", "mala", "1.18/1.17") {
		t.Fatal("el esquema no cuenta en la huella")
	}
}

// La ruta de la certificación, la que contestó el aparato (sin login), es la misma en el módulo y en el simulador.
func TestRutaConfigComoElSimulador(t *testing.T) {
	if l := []string{RutaConfig, tplinkfalso.RutaConfig}; l[0] != "/device_config?form=config" || l[1] != l[0] {
		t.Fatal(RutaConfig, tplinkfalso.RutaConfig)
	}
}

// 1.19: velocidad (txrate en kbps → Mbps), tiempo conectado (onlineTime en segundos) y tráfico (bytes/s → bits/s), número o cadena,
// como los lee su página (parseInt). Vacío, 0 o −1: sin dato.
func TestVelocidadYTiempoConectado(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", Clientes: []tplinkfalso.Cliente{
		{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceTag: "5G", TxRate: 1201000, OnlineTime: "3725", DownloadSpeed: 1000, UploadSpeed: 25},
		{MAC: "00-00-5E-00-53-32", IP: "192.0.2.32", DeviceTag: "2.4G", TxRate: "72200", OnlineTime: 60},
		{MAC: "00-00-5E-00-53-33", IP: "192.0.2.33", DeviceTag: "2.4G", TxRate: "-1", OnlineTime: 0},
		{MAC: "00-00-5E-00-53-34", IP: "192.0.2.34", DeviceTag: "wired", TxRate: "", OnlineTime: "x"},
		{MAC: "00-00-5E-00-53-35", IP: "192.0.2.35", DeviceTag: "2.4G", TxRate: 500},
		{MAC: "00-00-5E-00-53-36", IP: "192.0.2.36", DeviceTag: "2.4G", TxRate: 49}, // 1.20: menos de 50 kbps saldría «0.0»: nulo
	}})
	ahora := time.Now()
	x, err := modulo(a, &ahora).Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	l := x.(lectura.DatosTplink).Clientes
	if len(l) != 6 || l[5].Mbps != nil || l[0].Mbps == nil || *l[0].Mbps != 1201 || *l[0].ConectadoS != 3725 || *l[0].BajadaBps != 8000 || *l[0].SubidaBps != 200 {
		t.Fatalf("%+v", l[0])
	}
	if *l[1].Mbps != 72.2 || *l[1].ConectadoS != 60 || l[4].Mbps == nil || *l[4].Mbps != 0.5 { // con un decimal; menos de 1 Mb/s no es 0
		t.Fatalf("%+v %+v", l[1], l[4])
	}
	l = l[:4]
	for _, c := range l[2:] {
		if c.Mbps != nil || c.ConectadoS != nil {
			t.Fatalf("sin dato: %+v", c)
		}
	}
}

// 1.19: el SSID por banda, de su configuración Wi-Fi (solo ssid y enable). La contraseña del Wi-Fi no sale en nada de lo que produce
// el conector: lote, log, errores ni almacén; tampoco si la lectura de una banda falla.
func TestSSIDSinLaContrasena(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", Clientes: []tplinkfalso.Cliente{
		{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceTag: "5G"},
		{MAC: "00-00-5E-00-53-32", IP: "192.0.2.32", DeviceTag: "2.4G"},
		{MAC: "00-00-5E-00-53-33", IP: "192.0.2.33", DeviceTag: "6G"},
		{MAC: "00-00-5E-00-53-34", IP: "192.0.2.34", DeviceTag: "5G_2"},
		{MAC: "00-00-5E-00-53-35", IP: "192.0.2.35", DeviceTag: "wired"},
	}, Inalambrico: map[string]tplinkfalso.Red{"wireless_2g": {SSID: "Casa", Enable: "on"}, "wireless_5g": {SSID: "Casa-5G", Enable: true}, "wireless_5g_2": {SSID: "Casa-5G-2", Enable: "off"}}})
	ahora := time.Now()
	m := modulo(a, &ahora)
	dir := t.TempDir()
	m.Marca = filepath.Join(dir, "tplink-bloqueo")
	var log strings.Builder
	m.Log = slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug}))
	x, err := m.Leer(ctx, lectura.Ordenes{})
	if err != nil {
		t.Fatal(err)
	}
	l := x.(lectura.DatosTplink).Clientes
	if l[0].SSID != "Casa-5G" || l[1].SSID != "Casa" || l[2].SSID != "" || l[3].SSID != "" || l[4].SSID != "" { // 6 GHz falla; 5G_2 apagada
		t.Fatalf("%+v", l)
	}
	if !slices.Contains(a.Leidos, "wireless_6g") || slices.Contains(a.Leidos, "wireless_2g") && strings.Count(strings.Join(a.Leidos, " "), "wireless_2g") != 1 {
		t.Fatal("formularios:", a.Leidos)
	}
	j, _ := json.Marshal(x)
	var w strings.Builder
	_ = m.UnaVez(ctx, &w)
	todo := string(j) + log.String() + w.String() + fmt.Sprint(err)
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		d, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		todo += string(d)
	}
	if strings.Contains(todo, tplinkfalso.PSK) || strings.Contains(todo, "psk") {
		t.Fatal("salió la contraseña del Wi-Fi")
	}
}

// Revisión de 1.19: la configuración Wi-Fi (la que trae la contraseña) se pide al arrancar y luego una vez al día, no en cada vuelta;
// una banda que falló se reintenta a la hora, no en cada vuelta.
func TestSSIDUnaVezAlDia(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", Clientes: []tplinkfalso.Cliente{
		{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceTag: "5G"}, {MAC: "00-00-5E-00-53-33", IP: "192.0.2.33", DeviceTag: "6G"},
	}, Inalambrico: map[string]tplinkfalso.Red{"wireless_5g": {SSID: "Casa-5G", Enable: "on"}}})
	ahora := time.Now()
	m := modulo(a, &ahora)
	cuenta := func(f string) (n int) {
		for _, x := range a.Leidos {
			if x == f {
				n++
			}
		}
		return n
	}
	for _, d := range []time.Duration{0, 15 * time.Minute, 15 * time.Minute} {
		ahora = ahora.Add(d)
		x, err := m.Leer(ctx, lectura.Ordenes{})
		if err != nil || x.(lectura.DatosTplink).Clientes[0].SSID != "Casa-5G" {
			t.Fatal(err, x)
		}
	}
	if cuenta("wireless_5g") != 1 || cuenta("wireless_6g") != 1 {
		t.Fatal("en cada vuelta:", a.Leidos)
	}
	ahora = ahora.Add(31 * time.Minute) // la que falló, a la hora
	if _, err := m.Leer(ctx, lectura.Ordenes{}); err != nil || cuenta("wireless_6g") != 2 || cuenta("wireless_5g") != 1 {
		t.Fatal(err, a.Leidos)
	}
	ahora = ahora.Add(24 * time.Hour) // al día, otra vez
	if _, err := m.Leer(ctx, lectura.Ordenes{}); err != nil || cuenta("wireless_5g") != 2 {
		t.Fatal(err, a.Leidos)
	}
}

// Revisión de 1.19: las lecturas de las bandas tienen su propio plazo; si tarda, el SSID queda vacío y la lista sale igual.
func TestBandasConSuPlazo(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", Lento: 3 * time.Second, Clientes: []tplinkfalso.Cliente{{MAC: "00-00-5E-00-53-31", IP: "192.0.2.31", DeviceTag: "5G"}},
		Inalambrico: map[string]tplinkfalso.Red{"wireless_5g": {SSID: "Casa-5G", Enable: "on"}}})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.plazoSSID = 100 * time.Millisecond
	inicio := time.Now()
	x, err := m.Leer(ctx, lectura.Ordenes{})
	if err != nil || time.Since(inicio) > 2*time.Second || x.(lectura.DatosTplink).Clientes[0].SSID != "" || a.Salidas != 1 {
		t.Fatal(err, time.Since(inicio), x)
	}
	if n := (&TPLink{}).plazoBandas(); n != 10*time.Second {
		t.Fatal(n)
	}
}

// 1.20: -tplink-una-vez dice también la certificación que leyó (no es secreta).
func TestUnaVezDiceLaCertificacion(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "c", Certificacion: []string{"US FCC", "SG CLS L1 STAGE2"}})
	ahora := time.Now()
	var w strings.Builder
	if err := modulo(a, &ahora).UnaVez(ctx, &w); err != nil || w.String() != "certificación: US FCC, SG CLS L1 STAGE2\nclientes: 0\nsesión cerrada: sí\n" {
		t.Fatalf("%v %q", err, w.String())
	}
}

// soloConfig: con la marca puesta solo se lee la certificación (sin sesión, no es un intento): nada más se toca (1.21).
func soloConfig(l []string) bool {
	for _, x := range l {
		if x != RutaConfig {
			return false
		}
	}
	return true
}

// 1.21: con la marca de contraseña mala (o de rechazo) se lee device_config antes de decidir: si la certificación cambió de esquema, se
// intenta una vez con el nuevo; si no, nada más que esa lectura. Si device_config falla, no se intenta.
func TestCertificacionNuevaIntentaUnaVez(t *testing.T) {
	viejo := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "buena"}) // sin device_config: esquema de 1.17
	ahora := time.Now()
	m := modulo(viejo, &ahora)
	m.Marca, m.Contrasena = filepath.Join(t.TempDir(), "tplink-bloqueo"), "mala"
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) {
		t.Fatal(err)
	}
	n := len(viejo.Tocados)
	ahora = ahora.Add(time.Hour)
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) || !soloConfig(viejo.Tocados[n:]) || len(viejo.Tocados) != n+1 {
		t.Fatal("con la misma certificación:", err, viejo.Tocados[n:])
	}
	nuevo := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "buena", Certificacion: []string{"SG CLS L1 STAGE2"}}) // firmware nuevo
	otro := modulo(nuevo, &ahora)
	otro.Marca, otro.Contrasena = m.Marca, "mala"
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) || !slices.Contains(nuevo.Tocados, "/login?form=login") {
		t.Fatal("con la certificación nueva no lo intentó:", err, nuevo.Tocados)
	}
	n = len(nuevo.Tocados)
	ahora = ahora.Add(time.Hour)
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) || !soloConfig(nuevo.Tocados[n:]) {
		t.Fatal("una sola vez:", err, nuevo.Tocados[n:])
	}
	nuevo.ConfigEstado = 503 // device_config falla: no se intenta
	n = len(nuevo.Tocados)
	if _, err := otro.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) || !soloConfig(nuevo.Tocados[n:]) {
		t.Fatal("con device_config caído:", err, nuevo.Tocados[n:])
	}
}

// Revisión de 1.21: con la marca puesta solo cuenta como cambio una certificación que device_config dio bien; un 404, un rechazo o un
// fallo no. Si el aparato alterna entre contestar y no, con la misma certificación: ningún login.
func TestCertificacionQueAlternaNoGastaIntentos(t *testing.T) {
	a := tplinkfalso.Nuevo(t, &tplinkfalso.Aparato{Contrasena: "buena", Certificacion: []string{"SG CLS L1 STAGE2"}})
	ahora := time.Now()
	m := modulo(a, &ahora)
	m.Marca, m.Contrasena = filepath.Join(t.TempDir(), "tplink-bloqueo"), "mala"
	if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) {
		t.Fatal(err)
	}
	n := len(a.Tocados)
	for i, estado := range []int{404, 0, 404, 0, 503, 0} {
		a.ConfigEstado = estado
		ahora = ahora.Add(15 * time.Minute)
		if _, err := m.Leer(ctx, lectura.Ordenes{}); !errors.Is(err, ErrContrasena) || !soloConfig(a.Tocados[n:]) {
			t.Fatal("vuelta", i, estado, err, a.Tocados[n:])
		}
	}
}
