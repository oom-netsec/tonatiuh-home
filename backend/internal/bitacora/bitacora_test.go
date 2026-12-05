package bitacora

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/migraciones"
)

var ctx = context.Background()

func nueva(t *testing.T) (*Bitacora, string) {
	t.Helper()
	d := t.TempDir()
	b, err := base.Abrir(ctx, filepath.Join(d, "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Cerrar() })
	return Nueva(b, filepath.Join(d, "ancla.json"), time.Now), filepath.Join(d, "o.db")
}

func llenar(t *testing.T, l *Bitacora, n int) {
	t.Helper()
	for i := range n {
		if err := l.Asentar(ctx, Asiento{Quien: "admin", Desde: "192.0.2.9", Que: "prueba", Objeto: Texto(fmt.Sprint(i)), OK: true}); err != nil {
			t.Fatal(err)
		}
	}
}

// alterar simula a alguien con acceso al archivo: quita los candados y ejecuta q.
func alterar(t *testing.T, ruta, q string) {
	t.Helper()
	d, err := sql.Open("sqlite", ruta)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("DROP TRIGGER asientos_no_cambia; DROP TRIGGER asientos_no_borra; " + q); err != nil {
		t.Fatal(err)
	}
}

func TestIntegraYPaginada(t *testing.T) {
	l, _ := nueva(t)
	llenar(t, l, 5)
	v, err := l.Verificar(ctx)
	if err != nil || !v.Integra || v.Renglones != 5 || v.PrimeraFalla != nil {
		t.Fatalf("%+v %v", v, err)
	}
	p, err := l.Pagina(ctx, 0, 2)
	if err != nil || len(p) != 2 || p[0].N != 5 {
		t.Fatalf("%v %v", p, err)
	}
	if p, _ = l.Pagina(ctx, p[1].N, 10); len(p) != 3 || p[0].N != 3 {
		t.Fatalf("%v", p)
	}
	var b bytes.Buffer
	if err := l.Exportar(ctx, &b); err != nil || strings.Count(b.String(), "\n") != 5 {
		t.Fatal(b.String(), err)
	}
}

func TestDelata(t *testing.T) {
	for nombre, c := range map[string]struct {
		q     string
		falla int64
	}{
		"editar":            {"UPDATE asientos SET detalle = 'otra cosa' WHERE n = 3", 3},
		"borrar en medio":   {"DELETE FROM asientos WHERE n = 2", 2},
		"borrar el final":   {"DELETE FROM asientos WHERE n >= 4", 4},
		"borrar todo":       {"DELETE FROM asientos", 1},
		"cambiar el hash":   {"UPDATE asientos SET hash = 'x' WHERE n = 4", 4},
		"renumerar sin uno": {"DELETE FROM asientos WHERE n = 1; UPDATE asientos SET n = n - 1", 1},
	} {
		t.Run(nombre, func(t *testing.T) {
			l, ruta := nueva(t)
			llenar(t, l, 5)
			if v, _ := l.Verificar(ctx); !v.Integra {
				t.Fatal("debía estar íntegra")
			}
			alterar(t, ruta, c.q)
			v, err := l.Verificar(ctx)
			if err != nil || v.Integra || v.PrimeraFalla == nil || *v.PrimeraFalla != c.falla {
				t.Fatalf("%+v %v", v, err)
			}
		})
	}
}

func TestLaBaseNoDejaEditar(t *testing.T) {
	l, _ := nueva(t)
	llenar(t, l, 1)
	for _, q := range []string{"UPDATE asientos SET ok = 0", "DELETE FROM asientos"} {
		if err := l.b.Tx(ctx, func(tx base.Consultor) error { _, err := tx.ExecContext(ctx, q); return err }); err == nil {
			t.Fatalf("dejó: %s", q)
		}
	}
}

func TestCorteDespuesDelAncla(t *testing.T) {
	l, ruta := nueva(t)
	llenar(t, l, 5)
	if v, _ := l.Verificar(ctx); !v.Integra {
		t.Fatal()
	}
	llenar(t, l, 5) // sin verificar en medio
	alterar(t, ruta, "DELETE FROM asientos WHERE n > 7")
	if v, err := l.Verificar(ctx); err != nil || v.Integra || *v.PrimeraFalla != 8 {
		t.Fatalf("%+v %v", v, err)
	}
	llenar(t, l, 5) // seguir escribiendo no tapa el corte
	if v, _ := l.Verificar(ctx); v.Integra {
		t.Fatal("se tapó el corte")
	}
}

func TestSinAnclaNoEsIntegra(t *testing.T) {
	l, _ := nueva(t)
	llenar(t, l, 3)
	if err := os.Remove(l.ancla); err != nil {
		t.Fatal(err)
	}
	if v, err := l.Verificar(ctx); err != nil || v.Integra {
		t.Fatalf("%+v %v", v, err)
	}
	llenar(t, l, 2)
	if v, _ := l.Verificar(ctx); v.Integra {
		t.Fatal("escribir no repone el ancla sola")
	}
}

func TestRenglonesMetidosSinAncla(t *testing.T) {
	l, ruta := nueva(t)
	llenar(t, l, 3)
	a := Asiento{N: 4, Cuando: "2026-01-01T00:00:00Z", Quien: "x", Desde: "x", Que: "x"}
	var previo string
	l.b.Lee().QueryRowContext(ctx, "SELECT hash FROM asientos WHERE n = 3").Scan(&previo)
	alterar(t, ruta, fmt.Sprintf("INSERT INTO asientos VALUES (4,'%s','x','x','x',NULL,NULL,NULL,0,'','%s')", a.Cuando, encadenar(previo, a)))
	if v, err := l.Verificar(ctx); err != nil || v.Integra || *v.PrimeraFalla != 4 {
		t.Fatalf("bien encadenado pero nadie lo ancló: %+v %v", v, err)
	}
}

func TestCortesDeLuzAlAnclar(t *testing.T) {
	l, _ := nueva(t)
	llenar(t, l, 3)
	integra := func(q string) {
		t.Helper()
		if v, err := l.Verificar(ctx); err != nil || !v.Integra {
			t.Fatalf("%s: %+v %v", q, v, err)
		}
	}
	mal := errors.New("se deshizo")
	if err := l.b.Tx(ctx, func(tx base.Consultor) error { // ancló como pendiente y no se confirmó
		if err := l.Anotar(ctx, tx, Asiento{Que: "x"}); err != nil {
			return err
		}
		return mal
	}); !errors.Is(err, mal) {
		t.Fatal(err)
	}
	integra("transacción deshecha")
	llenar(t, l, 1)
	integra("y después otra")
	a, _, _ := l.leerAncla() // confirmó y se fue la luz antes de escribir el ancla
	var antes Punta
	l.b.Lee().QueryRowContext(ctx, "SELECT n, hash FROM asientos WHERE n = ?", a.N-1).Scan(&antes.N, &antes.Hash)
	l.guardarAncla(ancla{Punta: antes, Pendiente: &a.Punta})
	integra("sin confirmar el ancla")
	llenar(t, l, 2)
	integra("y siguió")
	if err := l.b.Tx(ctx, func(tx base.Consultor) error { // dos asientos en un cambio
		return errors.Join(l.Anotar(ctx, tx, Asiento{Que: "a"}), l.Anotar(ctx, tx, Asiento{Que: "b"}), l.Anotar(ctx, tx, Asiento{Que: "c"}))
	}); err != nil {
		t.Fatal(err)
	}
	integra("varios en uno")
	l.b.Tx(ctx, func(tx base.Consultor) error {
		return errors.Join(l.Anotar(ctx, tx, Asiento{Que: "a"}), l.Anotar(ctx, tx, Asiento{Que: "b"}), mal)
	})
	integra("varios en uno, deshechos")
	llenar(t, l, 1)
	integra("y siguió otra vez")
}

func TestReanclarTrasRestaurar(t *testing.T) {
	l, ruta := nueva(t)
	llenar(t, l, 3)
	vieja, _, _ := l.leerAncla() // la copia toma el ancla antes que la base
	llenar(t, l, 2)
	l.guardarAncla(vieja)
	if v, _ := l.Verificar(ctx); v.Integra {
		t.Fatal("hay renglones sin anclar")
	}
	if err := l.Reanclar(ctx, "restauración de prueba"); err != nil {
		t.Fatal(err)
	}
	v, err := l.Verificar(ctx)
	p, _ := l.Pagina(ctx, 0, 1)
	if err != nil || !v.Integra || v.Renglones != 6 || p[0].Que != "reanclar bitácora" {
		t.Fatal(v, p, err)
	}
	alterar(t, ruta, "DELETE FROM asientos WHERE n > 4")
	if err := l.Reanclar(ctx, "tapar"); err == nil {
		t.Fatal("reanclar no sirve para tapar un corte")
	}
}

func TestVerificarEnOtraMaquina(t *testing.T) {
	l, ruta := nueva(t)
	d := t.TempDir()
	exporta := func() string {
		f, _ := os.Create(filepath.Join(d, "x.ndjson"))
		defer f.Close()
		l.Exportar(ctx, f)
		return f.Name()
	}
	recuerdo := filepath.Join(d, "visto.json")
	for range 3 {
		llenar(t, l, 4)
		if v, err := VerificarArchivo(exporta(), recuerdo); err != nil || !v.Integra {
			t.Fatal(v, err)
		}
	}
	alterar(t, ruta, "DELETE FROM asientos WHERE n > 10")
	os.Remove(l.ancla) // quien manda en el servidor también puede borrar el ancla: la otra máquina lo nota
	if v, err := VerificarArchivo(exporta(), recuerdo); err != nil || v.Integra || *v.PrimeraFalla != 11 {
		t.Fatal(v, err)
	}
	alterar2(t, ruta, "DELETE FROM asientos")
	if v, _ := VerificarArchivo(exporta(), recuerdo); v.Integra {
		t.Fatal("bitácora vacía")
	}
}

func alterar2(t *testing.T, ruta, q string) {
	t.Helper()
	d, err := sql.Open("sqlite", ruta)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(q); err != nil {
		t.Fatal(err)
	}
}

// B1: el gancho tras confirmar no debe pisar el ancla hacia atrás cuando otro asiento ya la movió.
func TestAsientosALaVezNoRegresanElAncla(t *testing.T) {
	l, _ := nueva(t)
	var g sync.WaitGroup
	for range 8 {
		g.Go(func() {
			for range 25 {
				if err := l.Asentar(ctx, Asiento{Quien: "admin", Desde: "192.0.2.9", Que: "prueba", OK: true}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	g.Wait()
	if v, err := l.Verificar(ctx); err != nil || !v.Integra || v.Renglones != 200 {
		t.Fatalf("%+v %v", v, err)
	}
}
