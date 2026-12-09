package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/firstrun"
)

type healthExecutor struct {
	pin  bool
	down bool
	req  int
}

func (e *healthExecutor) Request(_ context.Context, _, rpath string, _, destination any) error {
	e.req++
	if e.down {
		return errors.New("no contesta")
	}
	*destination.(*map[string]bool) = map[string]bool{"pin": e.pin}
	return nil
}

// Reinicio con la cuenta admin creada y el PIN sin fijar: el asistente vuelve (pendiente) con un código nuevo.
func TestRestartWithAdminWithoutPin(t *testing.T) {
	d := t.TempDir()
	p, err := firstrun.Open(d, time.Now, true) // hay admin: de entrada se da por terminado
	if err != nil || p.Pending() {
		t.Fatal(err)
	}
	e := &healthExecutor{down: true}
	hasAdmin := func(context.Context) (bool, error) { return true, nil }
	if err := reviewPIN(t.Context(), e, hasAdmin, p); err == nil || p.Pending() {
		t.Fatal("si el ejecutor no contesta, no se sabe: no se reabre", err)
	}
	e.down, e.pin = false, true
	if err := reviewPIN(t.Context(), e, hasAdmin, p); err != nil || p.Pending() {
		t.Fatal("con PIN, nada que hacer", err)
	}
	e.pin = false
	if err := reviewPIN(t.Context(), e, hasAdmin, p); err != nil || !p.Pending() || !p.Resumed() {
		t.Fatal("sin PIN: pendiente, reanudado", err)
	}
	q, _ := firstrun.Open(t.TempDir(), time.Now, false)
	f := func(context.Context) (bool, error) { return false, nil }
	if err := reviewPIN(t.Context(), e, f, q); err != nil || q.Resumed() {
		t.Fatal("sin admin es el asistente de siempre", err)
	}
}

// saludFalsa contesta /salud con lo que diga cada llamada (y puede hacer algo mientras contesta).
type fakeHealth struct {
	calls  int
	answer func(n int) bool // el pin que dice en la llamada n (desde 1)
}

func (e *fakeHealth) Request(_ context.Context, _, _ string, _, destination any) error {
	e.calls++
	*destination.(*map[string]bool) = map[string]bool{"pin": e.answer(e.calls)}
	return nil
}

// La carrera del ensayo (arm64): revisarPIN leía pin=false con el asistente abierto; mientras, terminar fijaba el PIN y cerraba el
// asistente; con su lectura vieja, revisarPIN veía «no pendiente» y lo reabría con un código nuevo. Aquí terminar ocurre justo dentro
// de la lectura: si revisarPIN no respetara el candado, vería la lectura vieja.
func TestReviewPinNotReopensWithOldReading(t *testing.T) {
	d := t.TempDir()
	p, err := firstrun.Open(d, time.Now, false)
	if err != nil || !p.Pending() {
		t.Fatal(err)
	}
	code, _ := os.ReadFile(filepath.Join(d, firstrun.CodeFile))
	token, _, err := p.Claim(strings.TrimSpace(string(code)), "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	hasAdmin := func(context.Context) (bool, error) { return true, nil }
	pin := false
	e := &fakeHealth{answer: func(int) bool {
		old := pin
		finished := make(chan error, 1)
		go func() { finished <- p.Do(token, func() error { pin = true; return nil }) }() // fija el PIN y cierra el asistente
		if err := <-finished; err != nil {
			t.Error(err)
		}
		return old
	}}
	if err := reviewPIN(t.Context(), e, hasAdmin, p); err != nil {
		t.Fatal(err)
	}
	if e.calls == 0 { // con el asistente abierto ni se lee: terminar llega después, como siempre
		if err := p.Do(token, func() error { pin = true; return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if p.Pending() {
		t.Fatal("reabrió con una lectura vieja: el PIN ya estaba puesto")
	}

	// Terminado antes de leer y sin PIN en la primera lectura, pero con PIN justo antes de reabrir: no se reabre.
	q, _ := firstrun.Open(t.TempDir(), time.Now, true)
	f := &fakeHealth{answer: func(n int) bool { return n > 1 }}
	if err := reviewPIN(t.Context(), f, hasAdmin, q); err != nil || q.Pending() || f.calls != 2 {
		t.Fatal("se vuelve a leer antes de reabrir", err, q.Pending(), f.calls)
	}
	g := &fakeHealth{answer: func(int) bool { return false }}
	if err := reviewPIN(t.Context(), g, hasAdmin, q); err != nil || !q.Pending() {
		t.Fatal("sin PIN en las dos lecturas, sí se reabre", err)
	}
}
