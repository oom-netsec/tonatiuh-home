package importador

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/paridad"
	"tonatiuh/backend/internal/series"
)

// La base la hace la propia app anterior; luego se importa.
const hacerViejo = `
from catalyst import historia
h = historia.Historia(entra["ruta"])
t0 = entra["t0"]
cl = lambda m, ap, r: {"mac": m, "ap": ap, "ssid": "red", "banda": "5 GHz", "canal": 36, "rssi": r, "snr": 30, "mbps": 100, "ip": "192.0.2.9"}
pu = lambda e: {"puerto": "Gi0/9", "estado": e, "mbps": 1000, "poe": None, "vecino": None, "macs": [{"mac": "00:00:5e:00:53:30"}], "in_bps": 100, "out_bps": 200, "errores": 1, "descartes": 0}
for i in range(120):
    ts = t0 + i * 60
    c = [cl("00:00:5e:00:53:aa", "Norte" if i < 60 else "Sur", -50)]
    if i == 0:
        c += [cl("00:00:5e:00:53:bb", "Norte", -60), cl("00:00:5e:00:53:cc", "Norte", -60), cl("00:00:5e:00:53:dd", "Norte", -60)]
    h.guardar(ts, c)
    h.guardar_switch(ts, [pu("abajo" if i == 50 else "arriba")])
    h.guardar_metricas(ts, {"sw.cpu": 20, "sw.Gi0/9.poe_w": 9, "net.internet": 1})
    h.guardar_cable([(ts, "00:00:5e:00:53:aa", "Gi0/3")])
h.resumir_horas(t0 + 120 * 60)
eq = lambda mac, nombre, **k: {"mac": mac, "nombre": nombre, "tipo": "ipad", "dueno": "Casa", "presencia": 1, "reemplaza": None, "reemplazo_ts": None, "ts": t0} | k
h.guardar_equipos([eq("00:00:5e:00:53:bb", "Tableta"), eq("00:00:5e:00:53:cc", "", presencia=0), eq("00:00:5e:00:53:71", "Cámara nueva", tipo=""),
                   eq("00:00:5e:00:53:dd", "Bocina", reemplaza="00:00:5e:00:53:81", reemplazo_ts=5)])
db = h._db   # lo que el esquema viejo permite aunque la app no lo escriba
db.execute("INSERT INTO vistos VALUES ('00:00:5e:00:53:e1', NULL, 5, NULL, NULL)")
db.execute("INSERT INTO vistos VALUES (NULL, 1, 5, NULL, NULL)")
db.execute("INSERT INTO mac_puerto VALUES ('00:00:5e:00:53:e2', NULL, NULL, NULL)")
db.execute("INSERT INTO presentes VALUES (NULL, NULL)")
db.execute("INSERT INTO puertos_estado VALUES ('Gi0/8', NULL, NULL, NULL)")
db.execute("INSERT INTO muestras VALUES (?, '00:00:5e:00:53:e1', NULL, NULL, NULL, NULL, NULL, NULL, NULL, NULL)", (t0,))
db.execute("INSERT INTO metricas VALUES (?, 'sw.cpu', NULL)", (t0 + 1,))
db.execute("INSERT INTO metricas_hora VALUES (?, 'sw.temperatura', NULL, 5, NULL)", (t0,))
db.execute("INSERT INTO equipos VALUES ('00:00:5e:00:53:e1', NULL, NULL, NULL, NULL, NULL, NULL, NULL)")
h.guardar_cambio(t0 + 10, "192.0.2.60", "apagar", "Gi0/9", "arriba", "apagado", True)
h.guardar_cambio(t0 + 20, "192.0.2.60", "cable", "Gi0/9", None, "bien", True)
h.guardar_cambio(t0 + 30, "192.0.2.60", "equipo: guardar", "x", None, "y", True)
print(json.dumps({"min": len(h.serie("00:00:5e:00:53:aa", 0)), "eventos": len(h.eventos(0)) + len(h.eventos_switch(0))}))`

func TestHistorial(t *testing.T) {
	ctx := context.Background()
	d := t.TempDir()
	t0 := time.Now().Unix()/3600*3600 - 3*3600
	var w struct{ Min, Eventos int }
	paridad.Python(t, hacerViejo, map[string]any{"ruta": filepath.Join(d, "catalyst.db"), "t0": t0}, &w)
	abrir := func(n string, m func() *base.Base) *base.Base { b := m(); t.Cleanup(func() { b.Cerrar() }); return b }
	op := abrir("o", func() *base.Base {
		b, err := base.Abrir(ctx, filepath.Join(d, "o.db"), migraciones.Operacion, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		return b
	})
	se := abrir("s", func() *base.Base {
		b, err := base.Abrir(ctx, filepath.Join(d, "s.db"), migraciones.Series, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		return b
	})
	bit := bitacora.Nueva(op, "", time.Now)
	inv, err := inventario.Abrir(ctx, op, bit, time.Now, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := inv.Importar(ctx, inventario.Actor{Quien: "x"}, convertirArchivos(t, "testdata/inventario.yaml", "testdata/casa.yaml").Importacion); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.DiscardHandler)
	s, err := series.Abrir(ctx, se, time.Now, log)
	if err != nil {
		t.Fatal(err)
	}
	// se corta a la mitad: el historial no se deja escribir. Al volver a correrla, termina.
	se.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "ALTER TABLE muestras_cable RENAME TO x")
		return err
	})
	if err := Historial(ctx, filepath.Join(d, "catalyst.db"), op, s, inv, bit, log); err == nil || len(s.Vistos()) != 0 {
		t.Fatal("quedó a medias", err)
	}
	se.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "ALTER TABLE x RENAME TO muestras_cable")
		return err
	})
	if err := Historial(ctx, filepath.Join(d, "catalyst.db"), op, s, inv, bit, log); err != nil {
		t.Fatal(err)
	}
	const tel = "00:00:5e:00:53:aa"
	tr, _ := s.DeCliente(ctx, tel, t0, t0+7200)
	seg := int64(0)
	for _, x := range tr {
		seg += x.Segundos(t0, t0+7200)
	}
	ev, _ := s.Eventos(ctx, series.FiltroEventos{})
	if len(tr) != 2 || int(seg/60) != w.Min || len(ev) != w.Eventos {
		t.Fatal(len(tr), seg/60, w.Min, len(ev), w.Eventos)
	}
	for i := 1; i < len(ev); i++ {
		if ev[i].TS > ev[i-1].TS {
			t.Fatal("eventos fuera de orden")
		}
	}
	if m, _ := s.Metrica(ctx, "sw.cpu", t0, t0+7200); len(m) != 1 || m[0].Hasta-m[0].Desde != 119*60 {
		t.Fatal(m)
	}
	if h, _ := s.MetricaHoras(ctx, "sw.cpu", t0, t0+7200); len(h) != 2 {
		t.Fatal(h)
	}
	if k, _ := s.ClavesDe(ctx, "*", 0); len(k) != 2 {
		t.Fatal("se trajo una métrica sin uso", k)
	}
	if c, _ := s.Cable(ctx, tel, t0, t0+7200); len(c) != 1 {
		t.Fatal(c)
	}
	f := inv.Foto()
	if e := f.DeMAC("00:00:5e:00:53:bb"); e == nil || e.Nombre != "Tableta" || e.Tipo != "tableta" || !e.RolRed.Presencia || e.Dueno != "Casa" {
		t.Fatalf("%+v", e)
	}
	if e := f.DeMAC("00:00:5e:00:53:cc"); e == nil || e.Etapa != inventario.Aprobado {
		t.Fatalf("%+v", e)
	}
	if e := f.DeMAC("00:00:5e:00:53:71"); e.Nombre != "Cámara nueva" || e.Tipo != "camara" || len(e.Flujos) != 1 {
		t.Fatalf("el nombre puesto en la página gana y lo demás se conserva: %+v", e)
	}
	if e := f.DeMAC("00:00:5e:00:53:dd"); e == nil || e.ReemplazaA == nil || f.DeMAC("00:00:5e:00:53:81") != nil {
		t.Fatalf("%+v", e)
	}
	var acc int
	op.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM acciones WHERE fase = 'hecha'").Scan(&acc)
	if acc != 2 {
		t.Fatal(acc)
	}
	// no se inventan «nuevo» ni «conecta» al seguir desde ahí, y no se importa dos veces
	if e := s.WiFi(t0+7300, nil); len(e) != 1 || e[0].Tipo != "desconecta" {
		t.Fatal(e)
	}
	revs := func() (n int) {
		op.Lee().QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM revisiones) + (SELECT COUNT(*) FROM acciones)").Scan(&n)
		return
	}
	antes := revs()
	if err := Historial(ctx, filepath.Join(d, "catalyst.db"), op, s, inv, bit, log); err != nil || revs() != antes {
		t.Fatal("repetirla no hace nada", err)
	}
	op.Tx(ctx, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "DELETE FROM ajustes WHERE clave LIKE 'importado %'")
		return err
	}) // se cortó justo antes de cerrar
	if err := Historial(ctx, filepath.Join(d, "catalyst.db"), op, s, inv, bit, log); err != nil || revs() != antes {
		t.Fatal("reanudar no duplica", err, revs(), antes)
	}
	os.WriteFile(filepath.Join(d, "otra.db"), append(leerTodo(t, filepath.Join(d, "catalyst.db")), make([]byte, 4096)...), 0o600)
	if err := Historial(ctx, filepath.Join(d, "otra.db"), op, s, inv, bit, log); !errors.Is(err, series.ErrNoVacio) {
		t.Fatal("otra base encima de un historial con datos", err)
	}
	if v, _ := bit.Verificar(ctx); !v.Integra {
		t.Fatal(v)
	}
}

func leerTodo(t *testing.T, r string) []byte {
	t.Helper()
	d, err := os.ReadFile(r)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestHistorialHA(t *testing.T) {
	ctx := context.Background()
	d := t.TempDir()
	t0 := time.Now().Unix()/3600*3600 - 5*86400
	ruta := filepath.Join(d, "ha.db")
	x, err := sql.Open("sqlite", ruta)
	if err != nil {
		t.Fatal(err)
	}
	ej := func(q string, a ...any) {
		t.Helper()
		if _, err := x.Exec(q, a...); err != nil {
			t.Fatal(err)
		}
	}
	ej("CREATE TABLE states_meta (metadata_id INTEGER PRIMARY KEY, entity_id TEXT); CREATE TABLE states (state_id INTEGER PRIMARY KEY, state TEXT, last_updated_ts REAL, metadata_id INTEGER)")
	ej("INSERT INTO states_meta VALUES (1,'binary_sensor.internet_caido'),(2,'sensor.internet_bajada'),(3,'sensor.internet_subida'),(4,'sensor.otra')")
	for _, e := range []struct {
		m     int
		min   float64
		valor any
	}{{1, 0, "off"}, {1, 10.01, "on"}, {1, 34.5, "off"}, {1, 60, "on"}, {1, 61, "unavailable"}, {1, 70, "off"}, {1, 200, "on"}, {2, 17, "95.5"}, {2, 18, "unknown"}, {2, 20, nil}, {2, 257, "90.5"}, {3, 17, "40"}, {3, 257, "-5"}, {4, 17, "7"}} {
		ej("INSERT INTO states (state, last_updated_ts, metadata_id) VALUES (?,?,?)", e.valor, float64(t0)+e.min*60, e.m)
	}
	x.Close()
	op, err := base.Abrir(ctx, filepath.Join(d, "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer op.Cerrar()
	se, err := base.Abrir(ctx, filepath.Join(d, "s.db"), migraciones.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer se.Cerrar()
	log := slog.New(slog.DiscardHandler)
	s, err := series.Abrir(ctx, se, time.Now, log)
	if err != nil {
		t.Fatal(err)
	}
	bit := bitacora.Nueva(op, "", time.Now)
	s.Metricas(t0+257*60+30, map[string]float64{"net.bajada": 90.5}) // ya la tenía la app anterior
	s.Vaciar(ctx, true)
	for range 2 {
		if err := HistorialHA(ctx, ruta, op, s, bit, log); err != nil {
			t.Fatal(err)
		}
	}
	c, err := s.Caidas(ctx, 0)
	if err != nil || len(c) != 2 || c[1].Fin-c[1].Inicio != 1470 || c[0].Fin-c[0].Inicio != 60 {
		t.Fatal(c, err)
	}
	b, _ := s.Metrica(ctx, "net.bajada", t0, t0+86400)
	u, _ := s.Metrica(ctx, "net.subida", t0, t0+86400)
	h, _ := s.MetricaHoras(ctx, "net.bajada", t0, t0+86400)
	if len(b) != 2 || b[0].V != 95.5 || len(u) != 1 || len(h) != 1 || h[0].Prom != 95.5 {
		t.Fatal(b, u, h)
	}
	if p, _ := bit.Pagina(ctx, 0, 10); len(p) != 1 {
		t.Fatal(p)
	}
}
