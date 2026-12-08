package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/primer"
)

type ejecutorSalud struct {
	pin    bool
	caido  bool
	pedido int
}

func (e *ejecutorSalud) Pedir(_ context.Context, _, ruta string, _, destino any) error {
	e.pedido++
	if e.caido {
		return errors.New("no contesta")
	}
	*destino.(*map[string]bool) = map[string]bool{"pin": e.pin}
	return nil
}

// Reinicio con la cuenta admin creada y el PIN sin fijar: el asistente vuelve (pendiente) con un código nuevo.
func TestReinicioConAdminSinPIN(t *testing.T) {
	d := t.TempDir()
	p, err := primer.Abrir(d, time.Now, true) // hay admin: de entrada se da por terminado
	if err != nil || p.Pendiente() {
		t.Fatal(err)
	}
	e := &ejecutorSalud{caido: true}
	hayAdmin := func(context.Context) (bool, error) { return true, nil }
	if err := revisarPIN(t.Context(), e, hayAdmin, p); err == nil || p.Pendiente() {
		t.Fatal("si el ejecutor no contesta, no se sabe: no se reabre", err)
	}
	e.caido, e.pin = false, true
	if err := revisarPIN(t.Context(), e, hayAdmin, p); err != nil || p.Pendiente() {
		t.Fatal("con PIN, nada que hacer", err)
	}
	e.pin = false
	if err := revisarPIN(t.Context(), e, hayAdmin, p); err != nil || !p.Pendiente() || !p.Reanudado() {
		t.Fatal("sin PIN: pendiente, reanudado", err)
	}
	q, _ := primer.Abrir(t.TempDir(), time.Now, false)
	f := func(context.Context) (bool, error) { return false, nil }
	if err := revisarPIN(t.Context(), e, f, q); err != nil || q.Reanudado() {
		t.Fatal("sin admin es el asistente de siempre", err)
	}
}

// saludFalsa contesta /salud con lo que diga cada llamada (y puede hacer algo mientras contesta).
type saludFalsa struct {
	llamadas  int
	contestar func(n int) bool // el pin que dice en la llamada n (desde 1)
}

func (e *saludFalsa) Pedir(_ context.Context, _, _ string, _, destino any) error {
	e.llamadas++
	*destino.(*map[string]bool) = map[string]bool{"pin": e.contestar(e.llamadas)}
	return nil
}

// La carrera del ensayo (arm64): revisarPIN leía pin=false con el asistente abierto; mientras, terminar fijaba el PIN y cerraba el
// asistente; con su lectura vieja, revisarPIN veía «no pendiente» y lo reabría con un código nuevo. Aquí terminar ocurre justo dentro
// de la lectura: si revisarPIN no respetara el candado, vería la lectura vieja.
func TestRevisarPINNoReabreConLecturaVieja(t *testing.T) {
	d := t.TempDir()
	p, err := primer.Abrir(d, time.Now, false)
	if err != nil || !p.Pendiente() {
		t.Fatal(err)
	}
	codigo, _ := os.ReadFile(filepath.Join(d, primer.ArchivoCodigo))
	ficha, _, err := p.Reclamar(strings.TrimSpace(string(codigo)), "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	hayAdmin := func(context.Context) (bool, error) { return true, nil }
	pin := false
	e := &saludFalsa{contestar: func(int) bool {
		viejo := pin
		terminado := make(chan error, 1)
		go func() { terminado <- p.Hacer(ficha, func() error { pin = true; return nil }) }() // fija el PIN y cierra el asistente
		if err := <-terminado; err != nil {
			t.Error(err)
		}
		return viejo
	}}
	if err := revisarPIN(t.Context(), e, hayAdmin, p); err != nil {
		t.Fatal(err)
	}
	if e.llamadas == 0 { // con el asistente abierto ni se lee: terminar llega después, como siempre
		if err := p.Hacer(ficha, func() error { pin = true; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if p.Pendiente() {
		t.Fatal("reabrió con una lectura vieja: el PIN ya estaba puesto")
	}

	// Terminado antes de leer y sin PIN en la primera lectura, pero con PIN justo antes de reabrir: no se reabre.
	q, _ := primer.Abrir(t.TempDir(), time.Now, true)
	f := &saludFalsa{contestar: func(n int) bool { return n > 1 }}
	if err := revisarPIN(t.Context(), f, hayAdmin, q); err != nil || q.Pendiente() || f.llamadas != 2 {
		t.Fatal("se vuelve a leer antes de reabrir", err, q.Pendiente(), f.llamadas)
	}
	g := &saludFalsa{contestar: func(int) bool { return false }}
	if err := revisarPIN(t.Context(), g, hayAdmin, q); err != nil || !q.Pendiente() {
		t.Fatal("sin PIN en las dos lecturas, sí se reabre", err)
	}
}
