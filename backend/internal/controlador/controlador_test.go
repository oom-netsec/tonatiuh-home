package controlador

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v4"

	"tonatiuh/backend/internal/controlador/ewcfalso"
	"tonatiuh/backend/internal/ordenes"
)

const marca = "Tonatiuh-0197a000"

func banco(t *testing.T) (*ewcfalso.Controlador, Config) {
	t.Helper()
	e, err := ewcfalso.Nuevo()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Cerrar)
	d := t.TempDir()
	e.Secretos(t, d, "[]")
	return e, Config{Direccion: e.Dir, Carpeta: d}
}

func abrir(t *testing.T, c Config) *Sesion {
	t.Helper()
	s, err := Abrir(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Cerrar)
	return s
}

func TestIdaYVuelta(t *testing.T) {
	e, c := banco(t)
	s := abrir(t, c)
	if l, err := s.Leer(t.Context()); err != nil || len(l) != 0 {
		t.Fatal(l, err)
	}
	if err := s.Bloquear(t.Context(), "00:00:5e:00:53:09", marca); err != nil {
		t.Fatal(err)
	}
	e.Poner("0000.5e00.530a", ewcfalso.Fila{Razon: "Wrong PSK", Resta: "58"})
	e.Poner("0000.5e00.530b", ewcfalso.Fila{Descripcion: "Vecino", Razon: "Manually excluded", Resta: "N/A"})
	e.Poner("0000.5e00.530c", ewcfalso.Fila{Razon: "Quién sabe", Resta: "quizá"})
	l, err := s.Leer(t.Context())
	m := map[string]ordenes.Excluido{}
	for _, x := range l {
		m[x.MAC] = x
	}
	quiero := map[string]ordenes.Excluido{
		"00:00:5e:00:53:09": {MAC: "00:00:5e:00:53:09", Tipo: ordenes.WifiAMano, Marca: marca},
		"00:00:5e:00:53:0a": {MAC: "00:00:5e:00:53:0a", Tipo: ordenes.WifiDelControlador},
		"00:00:5e:00:53:0b": {MAC: "00:00:5e:00:53:0b", Tipo: ordenes.WifiAMano, Marca: "Vecino"},
		"00:00:5e:00:53:0c": {MAC: "00:00:5e:00:53:0c", Tipo: ordenes.WifiNoSeSabe},
	}
	if err != nil || !reflect.DeepEqual(m, quiero) {
		t.Fatalf("%v\n%+v", err, m)
	}
	if err := errors.Join(s.Sacar(t.Context(), "00:00:5e:00:53:09"), s.Desbloquear(t.Context(), "00:00:5e:00:53:09")); err != nil {
		t.Fatal(err)
	}
	if _, sigue := e.Lista()["0000.5e00.5309"]; sigue {
		t.Error("sigue en la lista")
	}
	permitidas := map[string]bool{"terminal length 0": true, "configure terminal": true, "end": true, "show wireless exclusionlist": true, "wireless exclusionlist 0000.5e00.5309 description " + marca: true,
		"no wireless exclusionlist 0000.5e00.5309": true, "wireless client mac-address 0000.5e00.5309 deauthenticate": true}
	e.Con(func(e *ewcfalso.Controlador) {
		for _, d := range e.Dichas {
			if !permitidas[d] {
				t.Errorf("mandó %q", d)
			}
		}
	})
}

// La huella se mira antes de autenticarse: a otro equipo no se le enseña ni la llave.
func TestHuella(t *testing.T) {
	e, c := banco(t)
	ewcfalso.Escribir(t, c.Carpeta, ArchivoHuella, "SHA256:"+strings.Repeat("A", 43)+"\n")
	if _, err := Abrir(t.Context(), c); !errors.Is(err, ErrHuella) {
		t.Fatal(err)
	}
	e.Con(func(e *ewcfalso.Controlador) {
		if e.Entro != 0 || len(e.Dichas) != 0 {
			t.Error("entró o mandó algo", e.Entro, e.Dichas)
		}
	})
}

func TestLlaveYConexion(t *testing.T) {
	e, c := banco(t)
	e.Con(func(e *ewcfalso.Controlador) { e.Llave = nil })
	if _, err := Abrir(t.Context(), c); !errors.Is(err, ErrLlave) {
		t.Error(err)
	}
	e.Cerrar()
	if _, err := Abrir(t.Context(), c); !errors.Is(err, ErrNoContesta) {
		t.Error(err)
	}
	if err := os.Chmod(filepath.Join(c.Carpeta, ArchivoLlave), 0o640); err != nil {
		t.Fatal(err)
	}
	if f := c.Faltan(); !reflect.DeepEqual(f, []string{"llave"}) {
		t.Error("una llave que otros leen no vale", f)
	}
	if f := (Config{Carpeta: t.TempDir()}).Faltan(); !reflect.DeepEqual(f, []string{"direccion", "usuario", "llave", "huella"}) {
		t.Error(f)
	}
	for _, d := range []string{"8.8.8.8:22", "equipo:22", "192.168.1.2", "192.168.1.2:0", "192.168.1.2:2222", "127.0.0.1:0"} {
		if f := (Config{Direccion: d, Carpeta: c.Carpeta}).Faltan(); f[0] != "direccion" {
			t.Error(d, f)
		}
	}
}

func TestRechazos(t *testing.T) {
	for _, orden := range []string{"configure terminal", "wireless exclusionlist", "no wireless exclusionlist", "show wireless", "end"} {
		t.Run(orden, func(t *testing.T) {
			e, c := banco(t)
			s := abrir(t, c)
			e.Con(func(e *ewcfalso.Controlador) {
				e.Niega[orden] = "% Invalid input detected at '^' marker."
			})
			_, errL := s.Leer(t.Context())
			errB := s.Bloquear(t.Context(), "00:00:5e:00:53:09", marca)
			err := errB
			if orden == "show wireless" {
				err = errL
			} else if orden == "no wireless exclusionlist" {
				err = s.Desbloquear(t.Context(), "00:00:5e:00:53:09")
			}
			if !errors.Is(err, ErrRechaza) {
				t.Error(err)
			}
			if orden == "configure terminal" && (len(e.Ordenes()) != 0 || s.Escribi) {
				t.Error("sin entrar a configurar mandó", e.Ordenes())
			}
		})
	}
}

func TestMACYMarca(t *testing.T) {
	e, c := banco(t)
	s := abrir(t, c)
	for _, m := range []string{"", "ff:ff:ff:ff:ff:ff", "01:00:5e:00:00:01", "00:00:00:00:00:00", "02:00:5e:00:00", "00:00:5e:00:53:09\nreload", "0000.5e00.5309", "00:00:5E:00:53:09", "00:00:5e:00:53:09:01:02"} {
		if s.Bloquear(t.Context(), m, marca) == nil || s.Desbloquear(t.Context(), m) == nil || s.Sacar(t.Context(), m) == nil {
			t.Errorf("%q pasó", m)
		}
	}
	for _, x := range []string{"", "Tonatiuh-0197a00", "Tonatiuh-0197a000 x", "Tonatiuh-0197a000\nreload", "ñandú", "Tonatiuh-0197A000"} {
		if s.Bloquear(t.Context(), "00:00:5e:00:53:09", x) == nil {
			t.Errorf("marca %q pasó", x)
		}
	}
	if len(e.Ordenes()) != 0 || s.Escribi {
		t.Error(e.Ordenes())
	}
}

func TestIlegible(t *testing.T) {
	for n, sale := range map[string]string{
		"vacía":           "\n",
		"sin encabezado":  "0000.5e00.5309  x  y  N/A\n",
		"otro encabezado": "Client   Reason\n0000.5e00.5309 x\n",
		"renglón raro":    "MAC Address   Description   Exclusion Reason   Time Remaining\nalgo que no es una fila\n",
		"repetida":        "MAC Address   Description   Exclusion Reason   Time Remaining\n0000.5e00.5309 a b N/A\n0000.5E00.5309 a b N/A\n",
		"MAC partida":     "MAC Address   Description   Exclusion Reason   Time Remaining\n0000.5e00.53\n",
	} {
		if l, err := lista(sale); !errors.Is(err, ErrIlegible) {
			t.Errorf("%s: %v %v", n, l, err)
		}
	}
	if _, err := lista("No excluded clients.\n0000.5e00.5309 a b N/A\n"); !errors.Is(err, ErrIlegible) {
		t.Error(err)
	}
	if l, err := lista("No excluded clients.\n"); err != nil || len(l) != 0 {
		t.Error(l, err)
	}
}

// Algo que se parece a un aviso, de otro equipo y a media lista, no es el final.
func TestAvisoAjeno(t *testing.T) {
	e, c := banco(t)
	s := abrir(t, c)
	enc := "MAC Address   Description   Exclusion Reason   Time Remaining\n"
	e.Con(func(e *ewcfalso.Controlador) { e.Salida = enc + "OTRO#\x01\n0000.5e00.5309 a b N/A\n" })
	if l, err := s.Leer(t.Context()); !errors.Is(err, ErrIlegible) {
		t.Error(l, err)
	}
	// y partida en dos, se lee entera
	e.Con(func(e *ewcfalso.Controlador) {
		e.Salida = enc + "0000.5e00.5309 a b N/\x01A\n0000.5e00.530a a b N/A\n"
	})
	if l, err := s.Leer(t.Context()); err != nil || len(l) != 2 {
		t.Error(l, err)
	}
}

// Dijo que sí y no entró a configurar: no se manda nada.
func TestNoEntroAConfigurar(t *testing.T) {
	e, c := banco(t)
	s := abrir(t, c)
	e.Con(func(e *ewcfalso.Controlador) { e.Niega["configure terminal"] = "Enter configuration commands" })
	if err := s.Bloquear(t.Context(), "00:00:5e:00:53:09", marca); !errors.Is(err, ErrRechaza) || len(e.Ordenes()) != 0 || s.Escribi {
		t.Error(err, e.Ordenes())
	}
}

func TestSeCorta(t *testing.T) {
	e, c := banco(t)
	s := abrir(t, c)
	e.Con(func(e *ewcfalso.Controlador) { e.Corta, e.CortaYa = "wireless exclusionlist", true })
	if err := s.Bloquear(t.Context(), "00:00:5e:00:53:09", marca); !errors.Is(err, ErrNoContesta) || !s.Escribi {
		t.Error(err, s.Escribi)
	}
	e.Con(func(e *ewcfalso.Controlador) { e.Corta, e.Calla = "", "show wireless" })
	s2 := abrir(t, c)
	ctx, fin := context.WithCancel(t.Context())
	fin()
	if _, err := s2.Leer(ctx); !errors.Is(err, ErrNoContesta) {
		t.Error(err)
	}
}

// Las órdenes de aquí son las del contrato, ni una más.
func TestContrato(t *testing.T) {
	d, err := os.ReadFile("../../../contrato/bloqueos.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var x struct {
		Variables map[string]string
		Ordenes   map[string]struct{ Modo, Orden string }
		Sesion    []string
	}
	if err := yaml.Unmarshal(d, &x); err != nil {
		t.Fatal(err)
	}
	m := map[string]string{}
	for k, o := range x.Ordenes {
		m[k] = o.Modo + " " + o.Orden
	}
	if !reflect.DeepEqual(m, map[string]string{"leer": "exec " + ordenLeer, "bloquear": "configure " + ordenBloquear, "desbloquear": "configure " + ordenDesbloquear, "sacar": "exec " + ordenSacar}) {
		t.Error(m)
	}
	if !reflect.DeepEqual(x.Sesion, ordenesSesion) || x.Variables["mac"] != formaMAC.String() || x.Variables["marca"] != formaMarca.String() {
		t.Error(x.Sesion, x.Variables)
	}
}

// Lo que llega en pedazos se junta antes de buscar el aviso; y de más, no se acepta.
func TestHastaJuntaYTopa(t *testing.T) {
	s := &Sesion{lee: make(chan []byte, 16), nombre: "EWC"}
	s.lee <- []byte("uno\r\nEWC#")
	s.lee <- []byte(" dos\r\nEWC#")
	d, a, err := s.hasta(t.Context(), true)
	if err != nil || d != "uno\nEWC# dos\n" || a != "EWC#" {
		t.Errorf("%q %q %v", d, a, err)
	}
	go func() {
		for range 70 {
			s.lee <- []byte(strings.Repeat("x", 4096))
		}
		s.lee <- []byte("\r\nEWC#")
	}()
	if _, _, err := s.hasta(t.Context(), true); !errors.Is(err, ErrIlegible) {
		t.Error(err)
	}
}

// Quien acepta la conexión y no saluda no deja nada colgado.
func TestNoSaluda(t *testing.T) {
	e, c := banco(t)
	e.Con(func(e *ewcfalso.Controlador) { e.Mudo = true })
	ctx, fin := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer fin()
	ini := time.Now()
	if _, err := Abrir(ctx, c); !errors.Is(err, ErrNoContesta) || time.Since(ini) > 3*time.Second {
		t.Error(err, time.Since(ini))
	}
}

// Si no repite la orden, no se sabe qué entendió.
func TestOtroEco(t *testing.T) {
	e, c := banco(t)
	s := abrir(t, c)
	e.Con(func(e *ewcfalso.Controlador) { e.OtroEco = true })
	if _, err := s.Leer(t.Context()); !errors.Is(err, ErrIlegible) {
		t.Error(err)
	}
}
