package mqtt

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/mqtt/brokerfalso"
)

func escuchar(t *testing.T, b *brokerfalso.Broker) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go b.Servir(l)
	return l.Addr().String()
}

func TestSuscribeYLee(t *testing.T) {
	largo := strings.Repeat("x", 70_000)
	b := &brokerfalso.Broker{AlSuscribir: func(_ *brokerfalso.Broker, c net.Conn, tema string) {
		brokerfalso.Publicar(c, "a/b", `{"x":1}`)
		brokerfalso.Publicar(c, "a/c", largo)
	}}
	ctx, fin := context.WithCancel(context.Background())
	defer fin()
	c, err := Conectar(ctx, Opciones{Dir: escuchar(t, b), ClienteID: "yo", Usuario: "u", Contrasena: "p"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Suscribir("a/#"); err != nil {
		t.Fatal(err)
	}
	n := 0
	err = c.Leer(func(tema string, d []byte) {
		n++
		if n == 1 && (tema != "a/b" || string(d) != `{"x":1}`) || n == 2 && string(d) != largo {
			t.Errorf("%s %d", tema, len(d))
		}
		if n == 2 {
			fin() // cerrar por contexto
		}
	})
	if err == nil || n != 2 {
		t.Fatal(n, err)
	}
	b.Ver(func() {
		if b.Usuario != "u" || b.Contrasena != "p" || b.Temas[0] != "a/#" {
			t.Errorf("%+v", b.Temas)
		}
	})
}

func TestRechazos(t *testing.T) {
	for _, codigo := range []byte{4, 5} {
		_, err := Conectar(context.Background(), Opciones{Dir: escuchar(t, &brokerfalso.Broker{Codigo: codigo}), Usuario: "u", Contrasena: "muy-secreta"})
		if !errors.Is(err, ErrRechazado) || strings.Contains(err.Error(), "secreta") {
			t.Fatal(err)
		}
	}
	c, err := Conectar(context.Background(), Opciones{Dir: escuchar(t, &brokerfalso.Broker{NegarTemas: true})})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Cerrar()
	c.Suscribir("x")
	if err := c.Leer(func(string, []byte) {}); !errors.Is(err, ErrRechazado) {
		t.Fatal(err)
	}
}

func FuzzPaquete(f *testing.F) {
	f.Add([]byte{0x30, 5, 0, 1, 'a', 'b', 'c'})
	f.Add([]byte{0x30, 0xff, 0xff, 0xff, 0xff, 0x7f})
	f.Add([]byte{0x90, 0})
	f.Fuzz(func(t *testing.T, d []byte) {
		a, b := net.Pipe()
		go func() { a.SetDeadline(time.Now().Add(time.Second)); a.Write(d); a.Close() }()
		go io.Copy(io.Discard, a)
		c := nuevaPara(b)
		_ = c.Leer(func(string, []byte) {})
		c.Cerrar()
	})
}
