package servidor

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bloqueos"
	"tonatiuh/backend/internal/controlador"
	"tonatiuh/backend/internal/controlador/ewcfalso"
	"tonatiuh/backend/internal/ejecutor"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/linea"
	"tonatiuh/backend/internal/ordenes"
)

// bloqueos: el ejecutor de verdad, sin el socket de en medio.
func (e *ejecutorFalso) bloqueos(ctx context.Context, metodo, ruta string, datos, destino any) error {
	w := e.wifi
	if w == nil {
		g := ejecutor.NuevaGuardia("/no/existe", time.Now)
		w, _ = ejecutor.NuevosBloqueos(ejecutor.ConfigWifi{}, g, func(string) string { return "lan" }, slog.New(slog.DiscardHandler), time.Now)
	}
	var r any
	var err error
	switch {
	case metodo == "POST":
		r, err = w.Cambiar(ctx, datos.(ordenes.Bloqueo))
	case strings.HasPrefix(ruta, "/wifi/cambios/"):
		r, err = w.Estado(strings.TrimPrefix(ruta, "/wifi/cambios/"))
	default:
		r = w.Ver(ctx, ruta == "/wifi")
	}
	if err != nil {
		return err
	}
	j, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return json.Unmarshal(j, destino)
}

const pinWifi = "482913"

// conWifi pone un controlador de mentira y el ejecutor de verdad.
func (b *banco) conWifi(t *testing.T) *ewcfalso.Controlador {
	t.Helper()
	e, err := ewcfalso.Nuevo()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Cerrar)
	d := t.TempDir()
	e.Secretos(t, d, `[{"mac":"`+mac(1)+`","porque":"Servidor"}]`)
	h, err := ejecutor.HashearPIN(pinWifi)
	if err != nil {
		t.Fatal(err)
	}
	for n, v := range map[string]string{"pin": "PIN_HASH=" + h + "\n"} {
		if err := os.WriteFile(filepath.Join(d, n), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w, err := ejecutor.NuevosBloqueos(ejecutor.ConfigWifi{Config: controlador.Config{Direccion: e.Dir, Carpeta: d}, Diario: filepath.Join(d, "b.jsonl")},
		ejecutor.NuevaGuardia(filepath.Join(d, "pin"), b.ahora), func(string) string { return "lan" }, slog.New(slog.DiscardHandler), b.ahora)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Esperar)
	b.ej.mu.Lock()
	b.ej.wifi = w
	b.ej.mu.Unlock()
	return e
}

func (b *banco) wifiCon(l ...lectura.Cliente) {
	b.t.Helper()
	if _, err := b.v.Recibir(b.t.Context(), lectura.Lote{Fuente: lectura.WiFi, Cuando: b.ahora(), CadaS: 60, Datos: crudoDe(b.t, lectura.DatosWiFi{Clientes: l, APs: []lectura.AP{{Nombre: "Norte", MACRadio: mac(90), Radios: []lectura.Radio{}}}})}); err != nil {
		b.t.Fatal(err)
	}
}

func crudoDe(t *testing.T, v any) json.RawMessage {
	t.Helper()
	j, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func (b *banco) bloqueo(cuerpo map[string]any, elPIN string) (int, api.Error, api.CambioBloqueoWifi) {
	b.t.Helper()
	w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/red/wifi/bloqueos", rol: "admin", cab: map[string]string{"X-Pin": elPIN}, cuerpo: cuerpo})
	var e api.Error
	var c api.CambioBloqueoWifi
	if w.Code == http.StatusAccepted {
		_ = json.Unmarshal(w.Body.Bytes(), &c)
	} else {
		_ = json.Unmarshal(w.Body.Bytes(), &e)
	}
	return w.Code, e, c
}

func TestBloqueosApagados(t *testing.T) {
	b := nuevoBanco(t)
	var r api.BloqueosWifi
	b.get("bloqueosWifi", "/red/wifi/bloqueos", &r)
	if r.Estado != "no_configurado" || len(r.Faltan) != 5 || r.Bloqueados != nil || r.Intocables != nil || r.Motivo == nil || len(r.Avisos) < 3 {
		t.Errorf("%+v", r)
	}
	c, e, _ := b.bloqueo(map[string]any{"accion": "bloquear", "mac": mac(40), "nombre": nil, "confirmado": true}, "000000")
	if c != 503 || (*e.Textos)["mensaje"].Clave != "error.bloqueo.no_configurado" {
		t.Error(c, e)
	}
	l, err := b.s.Libro.De(t.Context(), "wifi: bloquear", mac(40), time.Time{})
	if err != nil || len(l) != 0 {
		t.Error("ruido en la bitácora", l, err)
	}
}

func TestBloqueosDeVerdad(t *testing.T) {
	const tableta = "02:00:5e:00:53:02" // privada (bit local): el aviso de MAC rotatoria
	b := nuevoBanco(t)
	b.llenar()
	ewc := b.conWifi(t)
	b.wifiCon(lectura.Cliente{MAC: tableta, AP: "Norte", IP: "192.0.2.77", Banda: "5 GHz", Canal: 36}, lectura.Cliente{MAC: mac(41), AP: "Norte", IP: "192.0.2.9", Banda: "5 GHz", Canal: 36})
	var avisos []bloqueos.Cambio
	listas := 0
	b.s.Bloqueos.Avisar = func(c bloqueos.Cambio) { avisos = append(avisos, c) }
	b.s.Bloqueos.Lista = func() { listas++ }
	pide := func(x ...any) map[string]any {
		m := map[string]any{"accion": "bloquear", "mac": tableta, "nombre": nil, "motivo": "Tablet perdida, sí", "confirmado": true}
		for i := 0; i < len(x); i += 2 {
			m[x[i].(string)] = x[i+1]
		}
		return m
	}
	for _, x := range []struct {
		cuerpo map[string]any
		pin    string
		codigo int
		clave  string
	}{
		{pide("motivo", "  "), pinWifi, 400, "error.bloqueo.motivo"},
		{pide("motivo", "a\u0007b"), pinWifi, 400, "error.bloqueo.motivo"},
		{pide("mac", "ff:ff:ff:ff:ff:ff"), pinWifi, 400, "error.bloqueo.mac"},
		{pide("nombre", "Otro"), pinWifi, 409, "error.bloqueo.nombre"},
		{pide("mac", mac(77)), pinWifi, 404, "error.bloqueo.no_visto"},
		{pide("confirmado", false), pinWifi, 428, "error.bloqueo.confirmar"},
		{pide(), "000000", 401, "error.pin.incorrecto"},
		{pide("accion", "desbloquear", "motivo", nil), pinWifi, 409, "error.bloqueo.no_esta"},
	} {
		c, e, _ := b.bloqueo(x.cuerpo, x.pin)
		if c != x.codigo || e.Textos == nil || (*e.Textos)["mensaje"].Clave != x.clave {
			t.Errorf("%v: %d %+v", x.cuerpo, c, e)
		}
		if c == 428 && ((*e.Detalle)["mac"] != tableta || len((*e.Detalle)["avisos"].([]any)) == 0) {
			t.Errorf("%+v", *e.Detalle)
		}
	}
	if len(ewc.Ordenes()) != 0 {
		t.Fatal(ewc.Ordenes())
	}
	var puede api.PuedeBloquear
	b.get("puedeBloquear", "/red/wifi/bloqueos/"+tableta, &puede)
	if !puede.Puede || puede.EntraPor != "controlador" || *puede.Por != "Norte" || puede.Bloqueado == nil || *puede.Bloqueado {
		t.Errorf("%+v", puede)
	}
	c, _, x := b.bloqueo(pide(), pinWifi)
	if c != 202 || x.Fase != "en_curso" {
		t.Fatal(c, x)
	}
	var fin api.CambioBloqueoWifi
	for range 100 {
		b.get("cambioBloqueoWifi", "/red/wifi/bloqueos/cambios/"+x.Id.String(), &fin)
		if fin.Fase != "en_curso" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if fin.Fase != "hecha" || *fin.Quedo != "bloqueado" || *fin.Quien != "admin" || fin.Paso != nil {
		t.Fatalf("%+v", fin)
	}
	b.s.Bloqueos.Esperar()
	if len(avisos) < 2 || avisos[len(avisos)-1].Fase != ordenes.Hecha || avisos[len(avisos)-1].Crudo != "" || listas == 0 {
		t.Errorf("%d %+v", listas, avisos)
	}
	var r api.BloqueosWifi
	b.get("bloqueosWifi", "/red/wifi/bloqueos", &r)
	if r.Estado != "listo" || len(*r.Bloqueados) != 1 || r.Ultimo == nil || r.Ultimo.Id != x.Id || r.EnCurso != nil {
		t.Fatalf("%+v", r)
	}
	if y := (*r.Bloqueados)[0]; *y.Quien != "admin" || *y.Motivo != "Tablet perdida, sí" || y.Desde == nil || !y.Puede {
		t.Errorf("%+v", y)
	}
	// al controlador no llega nada de lo que escribió una persona
	if o := fmt.Sprint(ewc.Ordenes()); strings.Contains(o, "perdida") || !strings.Contains(o, ordenes.Marca(x.Id.String())) {
		t.Error(o)
	}
	l, err := b.s.Libro.De(t.Context(), "wifi: bloquear", tableta, time.Time{})
	if err != nil || len(l) < 2 || !strings.Contains(l[len(l)-1].Detalle+l[0].Detalle, "Tablet perdida") {
		t.Error(l, err)
	}
	en, err := b.s.Bloqueos.Entre(t.Context(), b.ahora().Add(-time.Hour), b.ahora().Add(time.Hour))
	if err != nil || len(en) != 1 || en[0].Tipo != "accion" || en[0].Equipo != "ewc" || *en[0].Quien != "admin" {
		t.Error(en, err)
	}
	if u := linea.Unir(linea.Fuentes{Otros: en}); len(u) != 1 {
		t.Error(u)
	}
	// una marca igual en otra MAC no es de nadie
	ewc.Poner("0000.5e00.5355", ewcfalso.Fila{Descripcion: ordenes.Marca(x.Id.String()), Razon: "Manually excluded", Resta: "N/A"})
	b.pasa(2 * time.Minute)
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/bloqueos", rol: "admin"}, &r)
	i := slices.IndexFunc(*r.Bloqueados, func(y api.BloqueoWifi) bool { return y.Mac == "00:00:5e:00:53:55" })
	if i < 0 || (*r.Bloqueados)[i].Quien != nil || (*r.Bloqueados)[i].Motivo != nil {
		t.Errorf("%+v", *r.Bloqueados)
	}
	// ni la de un desbloqueo, aunque su id dé la misma marca y sea de esa MAC
	ewc.Poner("0000.5e00.5356", ewcfalso.Fila{Descripcion: "Tonatiuh-aaaaaaaa", Razon: "Manually excluded", Resta: "N/A"})
	if err := b.op.Tx(t.Context(), func(tx base.Consultor) error {
		_, err := tx.ExecContext(t.Context(), "INSERT INTO ajustes VALUES (?,?)", "bloqueo 0197a000-0000-7000-8000-0000aaaaaaaa",
			`{"id":"0197a000-0000-7000-8000-0000aaaaaaaa","accion":"desbloquear","mac":"00:00:5e:00:53:56","fase":"hecha","inicio":"2026-12-01T00:00:00Z","fin":null,"detalle":"","quien":"otra","motivo":"x"}`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	b.pasa(2 * time.Minute)
	b.s.Bloqueos.Reciente(t.Context())
	b.s.Bloqueos.Esperar()
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/red/wifi/bloqueos", rol: "admin"}, &r)
	i = slices.IndexFunc(*r.Bloqueados, func(y api.BloqueoWifi) bool { return y.Mac == "00:00:5e:00:53:56" })
	if i < 0 || (*r.Bloqueados)[i].Quien != nil {
		t.Errorf("%+v", *r.Bloqueados)
	}
}

func TestBloqueosNiega(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	ewc := b.conWifi(t)
	b.wifiCon(lectura.Cliente{MAC: mac(40), AP: "Norte", IP: "192.0.2.77"}, lectura.Cliente{MAC: mac(1), AP: "Norte", IP: "192.0.2.78"}, lectura.Cliente{MAC: mac(90), AP: "Norte"})
	di := func(m string, ip string) (int, string) {
		var e api.Error
		w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/red/wifi/bloqueos", rol: "admin", cab: map[string]string{"X-Pin": pinWifi, "X-Forwarded-For": ip}, cuerpo: map[string]any{"accion": "bloquear", "mac": m, "nombre": b.nombreDe(m), "motivo": "x", "confirmado": true}})
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		if e.Textos == nil {
			return w.Code, w.Body.String()
		}
		return w.Code, (*e.Textos)["mensaje"].Clave
	}
	for _, x := range []struct{ mac, ip, clave string }{
		{mac(1), "192.0.2.200", "error.bloqueo.intocable"},
		{mac(90), "192.0.2.200", "error.bloqueo.de_la_red"},
		{mac(40), "192.0.2.77", "error.bloqueo.propio"},
	} {
		if c, k := di(x.mac, x.ip); c != 403 || k != x.clave {
			t.Error(x, c, k)
		}
	}
	if len(ewc.Ordenes()) != 0 {
		t.Error(ewc.Ordenes())
	}
}

// get comprueba además la forma exacta del contrato.
func (b *banco) get(id, ruta string, destino any) {
	b.t.Helper()
	for _, x := range todas(b.t) {
		if x.id == id {
			w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1" + ruta, rol: "lector"})
			b.conforme(x, "/api/v1"+ruta, w)
			if err := json.Unmarshal(w.Body.Bytes(), destino); err != nil || w.Code != 200 {
				b.t.Fatal(id, w.Code, w.Body)
			}
		}
	}
}

func (b *banco) nombreDe(m string) any {
	if n := b.s.Inventario.Foto().Nombre(m); n != "" {
		return n
	}
	return nil
}

// Lo que dijo el controlador, con sus direcciones, es solo para quien administra.
func TestCrudoDelEWCSoloAdmin(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	ewc := b.conWifi(t)
	b.wifiCon(lectura.Cliente{MAC: mac(40), AP: "Norte", IP: "192.0.2.77"})
	ewc.Con(func(e *ewcfalso.Controlador) {
		e.Niega["wireless exclusionlist"] = "% Rechazado por 192.0.2.250 usuario-raro"
	})
	c, _, x := b.bloqueo(map[string]any{"accion": "bloquear", "mac": mac(40), "nombre": nil, "motivo": "prueba", "confirmado": true}, pinWifi)
	if c != 202 {
		t.Fatal(c)
	}
	for range 100 {
		if y, _ := b.s.Bloqueos.Uno(t.Context(), x.Id.String()); y.Fase != ordenes.EnCurso {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	b.s.Bloqueos.Esperar()
	admin := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/bitacora", rol: "admin"}).Body.String()
	lector := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/operacion/bitacora", rol: "lector"}).Body.String()
	if !strings.Contains(admin, "192.0.2.250") || strings.Contains(lector, "192.0.2.250") || strings.Contains(lector, "usuario-raro") || !strings.Contains(lector, "El controlador rechazó la orden") {
		t.Errorf("admin %.300s\nlector %.2000s", admin, lector)
	}
}
