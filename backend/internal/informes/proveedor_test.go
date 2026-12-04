package informes

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/series"
)

var ctx = context.Background()

// Una caída importada de HA, de cuando aquí no se medía, cuenta en Proveedor igual que en internet; y una medida y guardada no cuenta dos veces.
func TestProveedorCuentaLasCaidasGuardadas(t *testing.T) {
	zona, _ := time.LoadLocation("Etc/GMT+6")
	ahora := time.Date(2026, 6, 10, 12, 0, 0, 0, zona)
	reloj := func() time.Time { return ahora }
	b, err := base.Abrir(ctx, filepath.Join(t.TempDir(), "s.db"), migraciones.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cerrar()
	s, err := series.Abrir(ctx, b, reloj, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	en := func(d, h, m int) int64 { return time.Date(2026, 6, d, h, m, 0, 0, zona).Unix() }
	for ts := en(9, 0, 0); ts < en(10, 0, 0); ts += 60 { // ayer: medido, con 10 min caído que también se guardaron
		v := 1.0
		if ts >= en(9, 5, 0) && ts < en(9, 5, 10) {
			v = 0
		}
		if err := s.Metricas(ts, map[string]float64{"net.internet": v, "net.proveedor_falla": 1 - v}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []series.Caida{{Inicio: en(9, 5, 0), Fin: en(9, 5, 10)}, {Inicio: en(9, 8, 0), Fin: en(9, 8, 5)}, {Inicio: en(4, 10, 0), Fin: en(4, 10, 24)}, {Inicio: en(2, 23, 50), Fin: en(3, 0, 20)}} {
		s.PonerCaida(c)
	}
	if err := s.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Mantener(ctx, true); err != nil {
		t.Fatal(err)
	}
	dias, meses, err := Base{S: s, Zona: zona, Hoy: ahora}.Proveedor(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// ayer: 10 medidos (y guardados) y 5 que HA vio y la medición no
	quiero := map[string][4]int{"2026-06-09": {1440, 15, 15, 0}, "2026-06-04": {1440, 24, 24, 0}, "2026-06-03": {1440, 20, 20, 0}, "2026-06-02": {1440, 10, 10, 0}}
	for _, p := range dias {
		if w := quiero[p.Nombre]; w != [4]int{p.Minutos, p.SinInternet, p.PorProveedor, p.EnCasa} {
			t.Errorf("%+v", p)
		}
		delete(quiero, p.Nombre)
	}
	if len(quiero) != 0 {
		t.Error("faltan", quiero)
	}
	if len(meses) != 1 || meses[0].SinInternet != 69 || meses[0].PorProveedor != 69 || meses[0].Minutos != 4*1440 || meses[0].Disponibilidad < 98.7 || meses[0].Disponibilidad > 98.9 {
		t.Errorf("%+v", meses)
	}
}
