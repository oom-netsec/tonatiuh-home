package eventos

import (
	"fmt"
	"strings"
	"testing"
)

func nuevo() (*Centro, *[]bool) {
	v := &[]bool{}
	return Nuevo(func(b bool) { *v = append(*v, b) }), v
}

func id(c *Centro, e Evento) string {
	return strings.TrimPrefix(strings.SplitN(string(c.Texto(e, false, false)), "\n", 2)[0], "id: ")
}

func TestReanudar(t *testing.T) {
	c, vivo := nuevo()
	a, _ := c.Abrir("yo", "yo", "", true, true)
	for i := range 5 {
		c.Publicar("estado", map[string]int{"i": i})
	}
	var e Evento
	for range 3 {
		e = <-a.C
	}
	ultimo := id(c, e)
	if !strings.Contains(string(c.Texto(e, false, false)), "event: estado\ndata: {\"i\":2}\n\n") {
		t.Fatal(string(c.Texto(e, false, false)))
	}
	c.Cerrar(a)
	c.Cerrar(a)
	c.Publicar("latido", 1)
	b, _ := c.Abrir("yo", "yo", ultimo, true, true)
	if b.Todo || len(b.c) != 2 {
		t.Fatal(b.Todo, len(b.c))
	}
	if x := <-b.C; string(x.json) != `{"i":3}` {
		t.Fatal(string(x.json))
	}
	for i, malo := range []string{"x", "otro-3", c.arranque + "-999", c.arranque + "-x", "-"} {
		if f, _ := c.Abrir(string(rune('a'+i)), string(rune('a'+i)), malo, true, true); !f.Todo {
			t.Error(malo)
		}
	}
	for i := range guardados {
		c.Publicar("estado", i)
	}
	if f, _ := c.Abrir("yo", "yo", ultimo, true, true); !f.Todo {
		t.Fatal("ya no estaba: hay que pedir todo")
	}
	if (*vivo)[0] != true || (*vivo)[1] != false {
		t.Fatal(*vivo)
	}
}

func TestLentoSeCorta(t *testing.T) {
	c, _ := nuevo()
	f, _ := c.Abrir("yo", "yo", "", true, true)
	otro, _ := c.Abrir("yo", "yo", "", true, true)
	for i := range enCola + 1 {
		c.Publicar("estado", i)
		<-otro.C
	}
	n := 0
	for range f.C {
		n++
	}
	if !f.Lento || n != enCola || c.Abiertos() != 1 {
		t.Fatal(f.Lento, n, c.Abiertos())
	}
}

func TestTopes(t *testing.T) {
	c, _ := nuevo()
	var uno *Flujo
	for i := range porSesion + 1 {
		f, ok := c.Abrir("yo", "yo", "", true, true)
		if ok != (i < porSesion) {
			t.Fatal(i, ok)
		}
		if ok {
			uno = f
		}
	}
	c.Cerrar(uno)
	if _, ok := c.Abrir("yo", "yo", "", true, true); !ok {
		t.Fatal("se liberó uno")
	}
	for i := porSesion; i < maximo+1; i++ {
		if _, ok := c.Abrir(string(rune('a'+i)), string(rune('a'+i)), "", true, true); ok != (i < maximo) {
			t.Fatal(i, ok)
		}
	}
}

func TestParaQuien(t *testing.T) {
	c := Nuevo(func(bool) {})
	f, _ := c.Abrir("s", "s", "", true, true)
	c.PublicarSolo("inventario", 1, "cuenta", "llave")
	c.PublicarSinPared("programada", 2)
	c.PublicarSolo("inventario", 3) // a nadie
	c.Publicar("x", 4)
	a, b, d := <-f.C, <-f.C, <-f.C
	for i, x := range []struct {
		e     Evento
		quien string
		pared bool
		si    bool
	}{{a, "cuenta", false, true}, {a, "llave", true, true}, {a, "otra", false, false}, {a, "", false, false}, {b, "cuenta", false, true}, {b, "llave", true, false}, {d, "otra", true, true}} {
		if x.e.Para(x.quien, x.pared) != x.si {
			t.Error(i)
		}
	}
}

// B10 (1.16): una llave de pared con muchas sesiones no llena los flujos: tope por cuenta o llave, y siempre quedan para el admin.
func TestUnaLlaveNoDejaSinVivoAlAdmin(t *testing.T) {
	c, _ := nuevo()
	n := 0
	for s := range 20 {
		for range porSesion {
			if _, ok := c.Abrir(fmt.Sprint("sesion", s), "llave-pared", "", false, false); ok {
				n++
			}
		}
	}
	if n > 12 {
		t.Fatal("una llave abrió", n)
	}
	for s := range 60 { // cuentas no admin hasta que ya no caben
		c.Abrir(fmt.Sprint("lector", s), fmt.Sprint("cuenta", s), "", true, false)
	}
	if _, ok := c.Abrir("admin1", "cuenta-admin", "", true, true); !ok {
		t.Fatal("el admin se quedó sin vivo")
	}
}
