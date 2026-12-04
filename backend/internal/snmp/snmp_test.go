package snmp

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/snmp/agentefalso"
)

var ctx = context.Background()

func cliente(t *testing.T, a *agentefalso.Agente, priv string) *Cliente {
	t.Helper()
	c, err := Nuevo(Config{Host: "127.0.0.1", Puerto: a.Puerto, Usuario: agentefalso.Usuario, Auth: agentefalso.Auth, Priv: "x", Espera: 300 * time.Millisecond})
	if err == nil {
		t.Fatal("aceptó una clave corta")
	}
	c, err = Nuevo(Config{Host: "127.0.0.1", Puerto: a.Puerto, Usuario: agentefalso.Usuario, Auth: agentefalso.Auth, Priv: "clave-priv-prueba", Espera: 300 * time.Millisecond, MaxFilas: 300})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Cerrar)
	return c
}

func TestLeerRecorrerEscribir(t *testing.T) {
	v := map[string]any{".1.3.6.1.2.1.1.3.0": int64(12345678901), ".1.3.6.1.9.1.1": "\x02\x00\x5e\x00\x00\x01", ".1.3.6.1.9.2.1": "fuera"}
	for i := range 60 {
		v[fmt.Sprintf(".1.3.6.1.2.1.2.2.1.7.%d", 10101+i)] = 1
	}
	a := agentefalso.Nuevo(t, v)
	c := cliente(t, a, "")
	x, err := c.Leer(ctx, ".1.3.6.1.2.1.1.3.0")
	if err != nil || !x.EsNum || x.Num != 12345678901 {
		t.Fatalf("%+v %v", x, err)
	}
	m, err := c.Tabla(ctx, ".1.3.6.1.2.1.2.2.1.7")
	if err != nil || len(m) != 60 || m["10101"].Num != 1 {
		t.Fatalf("%d %v", len(m), err)
	}
	if m, err = c.Tabla(ctx, ".1.3.6.1.9.1"); err != nil || len(m) != 1 || m["1"].Texto != "\x02\x00\x5e\x00\x00\x01" {
		t.Fatalf("%v %v", m, err)
	}
	if m, err = c.Tabla(ctx, ".1.3.6.1.99"); err != nil || len(m) != 0 {
		t.Fatalf("%v %v", m, err)
	}
	if _, err := c.Leer(ctx, ".1.3.6.1.99.1"); err == nil {
		t.Fatal("leyó lo que no hay")
	}
	if err := c.Escribir(ctx, Cambio{".1.3.6.1.2.1.2.2.1.7.10101", 2}, Cambio{".1.3.6.1.9.3", "hola"}, Cambio{".1.3.6.1.9.4", IP("192.0.2.1")}); err != nil {
		t.Fatal(err)
	}
	if a.Valor(".1.3.6.1.2.1.2.2.1.7.10101") != 2 || a.Valor(".1.3.6.1.9.3") != "hola" || a.Valor(".1.3.6.1.9.4") != agentefalso.IP("192.0.2.1") {
		t.Fatalf("%v", a.Escrituras())
	}
	a.Reaccionar(func(map[string]any, agentefalso.Escritura) (bool, error) { return false, errors.New("no") })
	if err := c.Escribir(ctx, Cambio{".1.3.6.1.9.3", "x"}); err == nil || !strings.Contains(err.Error(), "rechazó") || a.Valor(".1.3.6.1.9.3") != "hola" {
		t.Fatal(err)
	}
}

func TestTopeDeFilasYClaveMala(t *testing.T) {
	v := map[string]any{}
	for i := range 400 {
		v[fmt.Sprintf(".1.3.6.1.5.%d", i+1)] = i
	}
	a := agentefalso.Nuevo(t, v)
	if _, err := cliente(t, a, "").Tabla(ctx, ".1.3.6.1.5"); err == nil {
		t.Fatal("una tabla enorme no debe llenar la memoria")
	}
	malo, err := Nuevo(Config{Host: "127.0.0.1", Puerto: a.Puerto, Usuario: agentefalso.Usuario, Auth: "otra-clave-mala", Priv: agentefalso.Priv, Espera: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	defer malo.Cerrar()
	if _, err := malo.Leer(ctx, ".1.3.6.1.5.1"); err == nil || strings.Contains(err.Error(), "otra-clave") {
		t.Fatal(err)
	}
	c, cancelar := context.WithCancel(ctx)
	cancelar()
	if _, err := cliente(t, a, "").Leer(c, ".1.3.6.1.5.1"); err == nil {
		t.Fatal("ignoró la cancelación")
	}
}

// Menor (1.16): un SET sin respuesta no se reenvía. En guardar y en la copia, el segundo caería sobre la fila ya hecha y saldría
// «rechazó» aunque sí guardó; mejor «no se sabe».
func TestUnSetNoSeRepite(t *testing.T) {
	a := agentefalso.Nuevo(t, map[string]any{".1.3.6.1.2.1.1.5.0": "x"})
	a.Reaccionar(func(map[string]any, agentefalso.Escritura) (bool, error) { return true, nil }) // la recibe y no contesta
	c := cliente(t, a, agentefalso.Priv)
	if err := c.Escribir(ctx, Cambio{OID: ".1.3.6.1.2.1.1.5.0", Valor: "y"}); err == nil {
		t.Fatal("sin respuesta no es éxito")
	}
	if n := len(a.Escrituras()); n != 1 {
		t.Fatal("el SET llegó", n, "veces")
	}
}
