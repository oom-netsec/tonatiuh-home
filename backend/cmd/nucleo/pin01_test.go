package main

import (
	"context"
	"errors"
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
