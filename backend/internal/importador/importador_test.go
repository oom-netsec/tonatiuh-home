package importador

import (
	"context"
	"math"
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
	if len(f.Equipos) != 9 || len(f.Enlaces) != 2 || len(f.Visibles(f.Diagramas["principal"])) != 7 || len(f.Pisos) != 2 || len(r.Avisos) != 1 {
		t.Fatalf("%d equipos, %d enlaces, %v", len(f.Equipos), len(f.Enlaces), r.Avisos)
	}
	de := func(m string) *inventario.Equipo { return f.DeMAC("00:00:5e:00:53:" + m) }
	if e := de("01"); e.Tipo != "modem" || e.IPFija() != "192.0.2.1" || !e.RolRed.PuntoFijo || e.Lugar.Etiqueta[1] != 42 {
		t.Fatalf("%+v", e)
	}
	if e := de("02"); e.Regla() != "switch" || !e.RolRed.EmisorSyslog {
		t.Fatalf("%+v", e)
	}
	if e := f.DeAP("norte"); e != de("04") || !e.Vigilancia.SeApagaAProposito || *f.PisoDeAP("Norte") != "p1" {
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
	if p := f.Pisos[0]; p.Cuartos[0].Ancho != 294 || len(p.Muros) != 2 {
		t.Fatalf("%+v", p)
	}
	if p := r.Protegidos["Gi0/3"]; strings.Join(p.Bloquea, " ") != "apagar probar_cable vlan" || strings.Join(r.Protegidos["Gi0/1"].Bloquea, " ") != "vlan" || r.Protegidos["Gi0/1"].Aviso != "se corta internet" {
		t.Fatalf("%+v", p)
	}
	if f.Red.DHCPDesde != "192.0.2.71" || f.Red.Hasta != 80 {
		t.Fatalf("%+v", f.Red)
	}
}

// El archivo real de la casa (en el repo, fuera de backend/) debe poder importarse entero. No se copia ningún dato suyo.
func TestImportaElDeVerdad(t *testing.T) {
	d := "../../../legado/casa-panel/tools/red/"
	r := convertirArchivos(t, d+"inventario.yaml", d+"casa.yaml")
	f := guardar(t, r).Foto()
	if len(f.Equipos) < 20 || len(f.Pisos) != 3 || len(f.Fijos()) < 8 || len(f.Presencia()) == 0 || len(r.Protegidos) < 5 {
		t.Fatalf("%d equipos, %d pisos, %d fijos", len(f.Equipos), len(f.Pisos), len(f.Fijos()))
	}
	grupos := map[string]inventario.Grupo{}
	for _, g := range r.Diagrama.Grupos {
		grupos[g.ID] = g
	}
	for i, n := range r.Diagrama.Nodos { // la tarjeta del editor mide 200 × 60 y su posición es la esquina
		if g := grupos[*n.Grupo]; n.X < g.X || n.Y < g.Y || n.X+200 > g.X+g.Ancho || n.Y+60 > g.Y+g.Alto {
			t.Errorf("la tarjeta %d se sale de «%s»: %v, %v", i, g.Titulo, n.X, n.Y)
		}
		for _, m := range r.Diagrama.Nodos[i+1:] {
			if math.Abs(n.X-m.X) < 200 && math.Abs(n.Y-m.Y) < 60 {
				t.Errorf("la tarjeta %d se encima con otra", i)
			}
		}
	}
}
