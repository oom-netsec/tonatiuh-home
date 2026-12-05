package importador

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/migraciones"
)

func convertirArchivos(t *testing.T, inv, casa string) *Resultado {
	t.Helper()
	i, err := os.Open(inv)
	if err != nil {
		t.Fatal(err)
	}
	defer i.Close()
	c, err := os.Open(casa)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r, err := Convertir(i, c)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func guardar(t *testing.T, r *Resultado) *inventario.Inventario {
	t.Helper()
	ctx := context.Background()
	b, err := base.Abrir(ctx, filepath.Join(t.TempDir(), "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Cerrar() })
	v, err := inventario.Abrir(ctx, b, bitacora.Nueva(b, "", time.Now), time.Now, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	if err := v.Importar(ctx, inventario.Actor{Quien: "importador", Desde: "127.0.0.1"}, r.Importacion); err != nil {
		t.Fatal(err)
	}
	if err := v.Importar(ctx, inventario.Actor{}, r.Importacion); err == nil {
		t.Fatal("se importó dos veces")
	}
	return v
}

func TestImporta(t *testing.T) {
	r := convertirArchivos(t, "testdata/inventario.yaml", "testdata/casa.yaml")
	f := guardar(t, r).Foto()
	if len(f.Equipos) != 10 || len(f.Enlaces) != 2 || len(f.Visibles(f.Diagramas["principal"])) != 8 || len(f.Pisos) != 2 || len(r.Avisos) != 1 {
		t.Fatalf("%d equipos, %d enlaces, %v", len(f.Equipos), len(f.Enlaces), r.Avisos)
	}
	de := func(m string) *inventario.Equipo { return f.DeMAC("00:00:5e:00:53:" + m) }
	if e := de("01"); e.Tipo != "modem" || e.IPFija() != "192.0.2.1" || !e.RolRed.PuntoFijo || e.Lugar.Etiqueta[1] != 42 {
		t.Fatalf("%+v", e)
	}
	if e := de("02"); e.Regla() != "switch" || !e.RolRed.EmisorSyslog {
		t.Fatalf("%+v", e)
	}
	if e := f.DeAP("arriba"); e != de("04") || !e.Vigilancia.SeApagaAProposito || *f.PisoDeAP("Arriba") != "p1" {
		t.Fatalf("%+v", e)
	}
	if e := de("10"); e.Tipo != "dvr" || len(e.Flujos) != 4 || *e.Flujos[3].Canal != 4 || e.Vigilancia.Tipo != "fuente" {
		t.Fatalf("%+v", e)
	}
	if e := de("81"); e.Vigilancia.Tipo != "tcp" || *e.Vigilancia.Puerto != 4070 || e.IPFija() != "" {
		t.Fatalf("%+v", e)
	}
	if e := de("aa"); !e.RolRed.Presencia || e.Tipo != "telefono" || len(f.Presencia()) != 1 {
		t.Fatalf("%+v", e)
	}
	if f.Nombre("00:00:5e:00:53:70") != "" || de("70").Etapa != inventario.Aprobado {
		t.Fatal("«sin identificar» no es un nombre")
	}
	if p := f.Pisos[0]; p.Cuartos[0].Ancho != 300 || len(p.Muros) != 2 {
		t.Fatalf("%+v", p)
	}
	if p := r.Protegidos["Gi0/7"]; strings.Join(p.Bloquea, " ") != "apagar probar_cable" || len(r.Protegidos["Gi0/8"].Bloquea) != 0 || r.Protegidos["Gi0/8"].Aviso != "se corta internet" {
		t.Fatalf("%+v", p)
	}
	if f.Red.DHCPDesde != "192.0.2.71" || f.Red.Hasta != 90 {
		t.Fatalf("%+v", f.Red)
	}
}
