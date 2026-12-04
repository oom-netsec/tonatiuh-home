package servidor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/informes"
)

// Con datos de verdad, reporte y tendencias tienen la forma exacta del contrato.
func TestReporteYTendenciasPorHTTP(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	for i, d := range []string{"par 1-2 bien (10 m)", "par 1-2 abierto a 4 m"} {
		if err := b.op.Tx(ctx, func(tx base.Consultor) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO acciones (id, accion, puerto, fase, despues, detalle, inicio, fin, quien, desde) VALUES (?,'probar_cable','Gi0/9','hecha',?,'',?,?,'admin','')", []string{"0197a000-0000-7000-8000-000000000041", "0197a000-0000-7000-8000-000000000042"}[i], d, time.Now().Unix()-100, time.Now().Unix()-int64(50-i))
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	b.pasa(70 * time.Minute)
	if err := b.s.Series.Mantener(ctx, false); err != nil {
		t.Fatal(err)
	}
	ver := func(id, ruta string, destino any) {
		t.Helper()
		p := pedido{metodo: "GET", ruta: prefijo + ruta, rol: "lector"}
		b.bien(p, destino)
		l := todas(t)
		b.conforme(l[slices.IndexFunc(l, func(o operacion) bool { return o.id == id })], p.ruta, b.pedir(p))
	}
	var ms []struct{ Mes string }
	ver("reportes", "/operacion/reportes", &ms)
	if len(ms) == 0 {
		t.Fatal("ningún mes")
	}
	var r api.Reporte
	ver("reporte", "/operacion/reportes/"+ms[0].Mes, &r)
	if len(r.Dias) < 28 || len(r.Cambios.Acciones) != 2 || r.Cambios.Acciones[1].Hechas != 2 || len(r.Cambios.Lista) == 0 || r.Internet.Disponibilidad == nil {
		t.Errorf("%+v", r.Cambios)
	}
	var d api.Tendencias200JSONResponse
	ver("tendencias", "/operacion/tendencias", &d)
	if len(d.Datos) != 1 || d.Datos[0].Veredicto != "se_degrada" || len(d.SinHistoria) == 0 {
		t.Errorf("%+v", d)
	}
	for ruta, k := range map[string]int{"/operacion/reportes/2019-01": 404, "/operacion/reportes/2026-13": 400} {
		if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + ruta, rol: "lector"}); w.Code != k {
			t.Error(ruta, w.Code)
		}
	}
	for _, ruta := range []string{"/operacion/reportes", "/operacion/reportes/" + ms[0].Mes, "/operacion/tendencias"} {
		if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + ruta, rol: "pared"}); w.Code != 403 {
			t.Error("pared", ruta, w.Code)
		}
	}
}

// De lo que ya se podó, o no se alcanzó a leer, no se dice 0.
func TestReporteDeLoQueYaNoSeSabe(t *testing.T) {
	b := nuevoBanco(t)
	b.respaldar()
	b.pasa(220 * 24 * time.Hour)
	h := time.Now().AddDate(0, 0, -1)
	l, err := b.s.respaldosDe(ctx, h, h.AddDate(0, 0, 3))
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range l {
		if x["total"].(*int) != nil {
			t.Error(x)
		}
	}
	a := b.ahora().AddDate(0, 0, -3)
	if l, err = b.s.respaldosDe(ctx, a, b.ahora()); err != nil || *l[0]["total"].(*int) != 0 {
		t.Error(l, err)
	}
	dia := b.ahora().UTC().Format("2006-01-02")
	carpeta := filepath.Join(b.s.c.Syslog, "switch", dia[:7])
	if err := os.MkdirAll(carpeta, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(carpeta, dia+".jsonl"), []byte(strings.Repeat(`{"cisco":"LINK-3-UPDOWN"}`+"\n", 200000)), 0o600); err != nil {
		t.Fatal(err)
	}
	m := informes.Mes{Mes: a.Format("2006-01"), Ini: a.Unix(), Fin: a.AddDate(0, 1, 0).Unix()}
	antes := topeIncidentes
	topeIncidentes = time.Nanosecond
	defer func() { topeIncidentes = antes }()
	if i, err := b.s.incidentesDe(ctx, m, b.ahora(), nil); err != nil || i != nil {
		t.Error("sin alcanzar a leer", i, err)
	}
	topeIncidentes = antes
	c, fin := context.WithCancel(ctx)
	fin()
	if _, err := b.s.incidentesDe(c, m, b.ahora(), nil); !errors.Is(err, context.Canceled) {
		t.Error("no se corta", err)
	}
	if i, err := b.s.incidentesDe(ctx, m, b.ahora(), nil); err != nil || i == nil {
		t.Error(i, err)
	}
}
