package server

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
	"tonatiuh/backend/internal/blocks"
	"tonatiuh/backend/internal/controller"
	"tonatiuh/backend/internal/controller/fakeewc"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/executor"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/timeline"
)

// bloqueos: el ejecutor de verdad, sin el socket de en medio.
func (e *fakeExecutor) blocks(ctx context.Context, method, rpath string, data, destination any) error {
	w := e.wifi
	if w == nil {
		g := executor.NewGuard("/no/existe", time.Now)
		w, _ = executor.NewBlocks(executor.ConfigWifi{}, g, func(string) string { return "lan" }, slog.New(slog.DiscardHandler), time.Now)
	}
	var r any
	var err error
	switch {
	case method == "POST":
		r, err = w.Change(ctx, data.(orders.Block))
	case strings.HasPrefix(rpath, "/wifi/cambios/"):
		r, err = w.State(strings.TrimPrefix(rpath, "/wifi/cambios/"))
	default:
		r = w.View(ctx, rpath == "/wifi")
	}
	if err != nil {
		return err
	}
	j, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return json.Unmarshal(j, destination)
}

const pinWifi = "482913"

// conWifi pone un controlador de mentira y el ejecutor de verdad.
func (b *bench) withWifi(t *testing.T) *fakeewc.Controller {
	t.Helper()
	e, err := fakeewc.New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	d := t.TempDir()
	e.Secrets(t, d, `[{"mac":"`+mac(1)+`","porque":"Servidor"}]`)
	h, err := executor.HashPIN(pinWifi)
	if err != nil {
		t.Fatal(err)
	}
	for n, v := range map[string]string{"pin": "PIN_HASH=" + h + "\n"} {
		if err := os.WriteFile(filepath.Join(d, n), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w, err := executor.NewBlocks(executor.ConfigWifi{Config: controller.Config{Address: e.Dir, Folder: d}, Journal: filepath.Join(d, "b.jsonl")},
		executor.NewGuard(filepath.Join(d, "pin"), b.now), func(string) string { return "lan" }, slog.New(slog.DiscardHandler), b.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(w.Wait)
	b.eg.mu.Lock()
	b.eg.wifi = w
	b.eg.mu.Unlock()
	return e
}

func (b *bench) wifiWith(l ...reading.Client) {
	b.t.Helper()
	if _, err := b.v.Receive(b.t.Context(), reading.Batch{Source: reading.WiFi, When: b.now(), EveryS: 60, Data: rawOf(b.t, reading.WiFiData{Clients: l, APs: []reading.AP{{Name: "Norte", MACRadio: mac(90), Radios: []reading.Radio{}}}})}); err != nil {
		b.t.Fatal(err)
	}
}

func rawOf(t *testing.T, v any) json.RawMessage {
	t.Helper()
	j, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func (b *bench) block(body map[string]any, pin string) (int, api.Error, api.WifiBlockChange) {
	b.t.Helper()
	w := b.ask(req{method: "POST", rpath: "/api/v1/red/wifi/bloqueos", role: "admin", cab: map[string]string{"X-Pin": pin}, body: body})
	var e api.Error
	var c api.WifiBlockChange
	if w.Code == http.StatusAccepted {
		_ = json.Unmarshal(w.Body.Bytes(), &c)
	} else {
		_ = json.Unmarshal(w.Body.Bytes(), &e)
	}
	return w.Code, e, c
}

func TestOffBlocks(t *testing.T) {
	b := newBench(t)
	var r api.WifiBlocks
	b.get("bloqueosWifi", "/red/wifi/bloqueos", &r)
	if r.State != "no_configurado" || len(r.Missing) != 5 || r.Blocked != nil || r.Untouchables != nil || r.Reason == nil || len(r.Notices) < 3 {
		t.Errorf("%+v", r)
	}
	c, e, _ := b.block(map[string]any{"accion": "bloquear", "mac": mac(40), "nombre": nil, "confirmado": true}, "000000")
	if c != 503 || (*e.Texts)["mensaje"].Key != "error.bloqueo.no_configurado" {
		t.Error(c, e)
	}
	l, err := b.s.Book.De(t.Context(), "wifi: bloquear", mac(40), time.Time{})
	if err != nil || len(l) != 0 {
		t.Error("ruido en la bitácora", l, err)
	}
}

func TestBlocksOfTruth(t *testing.T) {
	const tablet = "02:00:5e:00:53:02" // privada (bit local): el aviso de MAC rotatoria
	b := newBench(t)
	b.fill()
	ewc := b.withWifi(t)
	b.wifiWith(reading.Client{MAC: tablet, AP: "Norte", IP: "192.0.2.77", Band: "5 GHz", Channel: 36}, reading.Client{MAC: mac(41), AP: "Norte", IP: "192.0.2.9", Band: "5 GHz", Channel: 36})
	var notices []blocks.Change
	lists := 0
	b.s.Blocks.Notify = func(c blocks.Change) { notices = append(notices, c) }
	b.s.Blocks.List = func() { lists++ }
	asks := func(x ...any) map[string]any {
		m := map[string]any{"accion": "bloquear", "mac": tablet, "nombre": nil, "motivo": "Tablet perdida, sí", "confirmado": true}
		for i := 0; i < len(x); i += 2 {
			m[x[i].(string)] = x[i+1]
		}
		return m
	}
	for _, x := range []struct {
		body    map[string]any
		pin     string
		code    int
		keyName string
	}{
		{asks("motivo", "  "), pinWifi, 400, "error.bloqueo.motivo"},
		{asks("motivo", "a\u0007b"), pinWifi, 400, "error.bloqueo.motivo"},
		{asks("mac", "ff:ff:ff:ff:ff:ff"), pinWifi, 400, "error.bloqueo.mac"},
		{asks("nombre", "Otro"), pinWifi, 409, "error.bloqueo.nombre"},
		{asks("mac", mac(77)), pinWifi, 404, "error.bloqueo.no_visto"},
		{asks("confirmado", false), pinWifi, 428, "error.bloqueo.confirmar"},
		{asks(), "000000", 401, "error.pin.incorrecto"},
		{asks("accion", "desbloquear", "motivo", nil), pinWifi, 409, "error.bloqueo.no_esta"},
	} {
		c, e, _ := b.block(x.body, x.pin)
		if c != x.code || e.Texts == nil || (*e.Texts)["mensaje"].Key != x.keyName {
			t.Errorf("%v: %d %+v", x.body, c, e)
		}
		if c == 428 && ((*e.Detail)["mac"] != tablet || len((*e.Detail)["avisos"].([]any)) == 0) {
			t.Errorf("%+v", *e.Detail)
		}
	}
	if len(ewc.Orders()) != 0 {
		t.Fatal(ewc.Orders())
	}
	var can api.CanBlock
	b.get("puedeBloquear", "/red/wifi/bloqueos/"+tablet, &can)
	if !can.Can || can.EntersVia != "controlador" || *can.Via != "Norte" || can.Blocked == nil || *can.Blocked {
		t.Errorf("%+v", can)
	}
	c, _, x := b.block(asks(), pinWifi)
	if c != 202 || x.Phase != "en_curso" {
		t.Fatal(c, x)
	}
	var end api.WifiBlockChange
	for range 100 {
		b.get("cambioBloqueoWifi", "/red/wifi/bloqueos/cambios/"+x.Id.String(), &end)
		if end.Phase != "en_curso" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if end.Phase != "hecha" || *end.Outcome != "bloqueado" || *end.Who != "admin" || end.Step != nil {
		t.Fatalf("%+v", end)
	}
	b.s.Blocks.Wait()
	if len(notices) < 2 || notices[len(notices)-1].Phase != orders.Done || notices[len(notices)-1].Raw != "" || lists == 0 {
		t.Errorf("%d %+v", lists, notices)
	}
	var r api.WifiBlocks
	b.get("bloqueosWifi", "/red/wifi/bloqueos", &r)
	if r.State != "listo" || len(*r.Blocked) != 1 || r.Last == nil || r.Last.Id != x.Id || r.InProgress != nil {
		t.Fatalf("%+v", r)
	}
	if and := (*r.Blocked)[0]; *and.Who != "admin" || *and.Reason != "Tablet perdida, sí" || and.Since == nil || !and.Can {
		t.Errorf("%+v", and)
	}
	// al controlador no llega nada de lo que escribió una persona
	if or := fmt.Sprint(ewc.Orders()); strings.Contains(or, "perdida") || !strings.Contains(or, orders.Brand(x.Id.String())) {
		t.Error(or)
	}
	l, err := b.s.Book.De(t.Context(), "wifi: bloquear", tablet, time.Time{})
	if err != nil || len(l) < 2 || !strings.Contains(l[len(l)-1].Detail+l[0].Detail, "Tablet perdida") {
		t.Error(l, err)
	}
	in, err := b.s.Blocks.Between(t.Context(), b.now().Add(-time.Hour), b.now().Add(time.Hour))
	if err != nil || len(in) != 1 || in[0].Type != "accion" || in[0].Device != "ewc" || *in[0].Who != "admin" {
		t.Error(in, err)
	}
	if u := timeline.Join(timeline.Sources{Others: in}); len(u) != 1 {
		t.Error(u)
	}
	// una marca igual en otra MAC no es de nadie
	ewc.Set("0000.5e00.5355", fakeewc.Row{Description: orders.Brand(x.Id.String()), Reason: "Manually excluded", Subtracts: "N/A"})
	b.passes(2 * time.Minute)
	b.good(req{method: "GET", rpath: "/api/v1/red/wifi/bloqueos", role: "admin"}, &r)
	i := slices.IndexFunc(*r.Blocked, func(and api.WifiBlock) bool { return and.Mac == "00:00:5e:00:53:55" })
	if i < 0 || (*r.Blocked)[i].Who != nil || (*r.Blocked)[i].Reason != nil {
		t.Errorf("%+v", *r.Blocked)
	}
	// ni la de un desbloqueo, aunque su id dé la misma marca y sea de esa MAC
	ewc.Set("0000.5e00.5356", fakeewc.Row{Description: "Tonatiuh-aaaaaaaa", Reason: "Manually excluded", Subtracts: "N/A"})
	if err := b.op.Tx(t.Context(), func(tx db.Querier) error {
		_, err := tx.ExecContext(t.Context(), "INSERT INTO ajustes VALUES (?,?)", "bloqueo 0197a000-0000-7000-8000-0000aaaaaaaa",
			`{"id":"0197a000-0000-7000-8000-0000aaaaaaaa","accion":"desbloquear","mac":"00:00:5e:00:53:56","fase":"hecha","inicio":"2026-12-01T00:00:00Z","fin":null,"detalle":"","quien":"otra","motivo":"x"}`)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	b.passes(2 * time.Minute)
	b.s.Blocks.Recent(t.Context())
	b.s.Blocks.Wait()
	b.good(req{method: "GET", rpath: "/api/v1/red/wifi/bloqueos", role: "admin"}, &r)
	i = slices.IndexFunc(*r.Blocked, func(and api.WifiBlock) bool { return and.Mac == "00:00:5e:00:53:56" })
	if i < 0 || (*r.Blocked)[i].Who != nil {
		t.Errorf("%+v", *r.Blocked)
	}
}

func TestBlocksDenies(t *testing.T) {
	b := newBench(t)
	b.fill()
	ewc := b.withWifi(t)
	b.wifiWith(reading.Client{MAC: mac(40), AP: "Norte", IP: "192.0.2.77"}, reading.Client{MAC: mac(1), AP: "Norte", IP: "192.0.2.78"}, reading.Client{MAC: mac(90), AP: "Norte"})
	di := func(m string, ip string) (int, string) {
		var e api.Error
		w := b.ask(req{method: "POST", rpath: "/api/v1/red/wifi/bloqueos", role: "admin", cab: map[string]string{"X-Pin": pinWifi, "X-Forwarded-For": ip}, body: map[string]any{"accion": "bloquear", "mac": m, "nombre": b.nameOf(m), "motivo": "x", "confirmado": true}})
		_ = json.Unmarshal(w.Body.Bytes(), &e)
		if e.Texts == nil {
			return w.Code, w.Body.String()
		}
		return w.Code, (*e.Texts)["mensaje"].Key
	}
	for _, x := range []struct{ mac, ip, keyName string }{
		{mac(1), "192.0.2.200", "error.bloqueo.intocable"},
		{mac(90), "192.0.2.200", "error.bloqueo.de_la_red"},
		{mac(40), "192.0.2.77", "error.bloqueo.propio"},
	} {
		if c, k := di(x.mac, x.ip); c != 403 || k != x.keyName {
			t.Error(x, c, k)
		}
	}
	if len(ewc.Orders()) != 0 {
		t.Error(ewc.Orders())
	}
}

// get comprueba además la forma exacta del contrato.
func (b *bench) get(id, rpath string, destination any) {
	b.t.Helper()
	for _, x := range all(b.t) {
		if x.id == id {
			w := b.ask(req{method: "GET", rpath: "/api/v1" + rpath, role: "lector"})
			b.as(x, "/api/v1"+rpath, w)
			if err := json.Unmarshal(w.Body.Bytes(), destination); err != nil || w.Code != 200 {
				b.t.Fatal(id, w.Code, w.Body)
			}
		}
	}
}

func (b *bench) nameOf(m string) any {
	if n := b.s.Inventory.Snapshot().Name(m); n != "" {
		return n
	}
	return nil
}

// Lo que dijo el controlador, con sus direcciones, es solo para quien administra.
func TestRawOfEwcOnlyAdmin(t *testing.T) {
	b := newBench(t)
	b.fill()
	ewc := b.withWifi(t)
	b.wifiWith(reading.Client{MAC: mac(40), AP: "Norte", IP: "192.0.2.77"})
	ewc.With(func(e *fakeewc.Controller) {
		e.Denies["wireless exclusionlist"] = "% Rechazado por 192.0.2.250 usuario-raro"
	})
	c, _, x := b.block(map[string]any{"accion": "bloquear", "mac": mac(40), "nombre": nil, "motivo": "prueba", "confirmado": true}, pinWifi)
	if c != 202 {
		t.Fatal(c)
	}
	for range 100 {
		if and, _ := b.s.Blocks.One(t.Context(), x.Id.String()); and.Phase != orders.InProgress {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	b.s.Blocks.Wait()
	admin := b.ask(req{method: "GET", rpath: "/api/v1/operacion/bitacora", role: "admin"}).Body.String()
	viewer := b.ask(req{method: "GET", rpath: "/api/v1/operacion/bitacora", role: "lector"}).Body.String()
	if !strings.Contains(admin, "192.0.2.250") || strings.Contains(viewer, "192.0.2.250") || strings.Contains(viewer, "usuario-raro") || !strings.Contains(viewer, "El controlador rechazó la orden") {
		t.Errorf("admin %.300s\nlector %.2000s", admin, viewer)
	}
}
