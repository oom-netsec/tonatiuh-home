package backups

import (
	"context"
	"testing"

	"tonatiuh/backend/internal/fault"
)

// A medio plan no se guarda ni se usa lo que se lea, y lo olvidado no vuelve por una lectura que ya iba.
func TestNotReadsToAverages(t *testing.T) {
	r, busy := newer(t).r, false
	time := int64(0)
	r.Busy = func(string) (bool, int64) { return busy, time }
	good := r.sources["switch"]
	r.sources["switch"] = func(ctx context.Context) ([]byte, error) { busy = true; return good(ctx) } // empieza a cambiar mientras se lee
	if _, _, err := r.Take(ctx, "switch", "button", "x", "192.0.2.9"); fault.From(err) == nil || fault.From(err).Code != "busy" {
		t.Error(err)
	}
	if _, err := r.Config(ctx, "switch", true, "x"); fault.From(err) == nil || fault.From(err).Code != "busy" {
		t.Error(err)
	}
	busy = false
	r.sources["switch"] = func(ctx context.Context) ([]byte, error) { time++; return good(ctx) } // empezó y acabó mientras se leía
	if _, _, err := r.Take(ctx, "switch", "button", "x", "192.0.2.9"); fault.From(err) == nil || fault.From(err).Code != "busy" {
		t.Error(err)
	}
	r.sources["switch"] = func(ctx context.Context) ([]byte, error) { r.Forget("switch"); return good(ctx) }
	if _, err := r.Config(ctx, "switch", true, "x"); err != nil {
		t.Error(err)
	}
	if _, there := r.readItems["switch/ahora"]; there {
		t.Error("volvió lo olvidado")
	}
	if _, _, err := r.Take(ctx, "switch", "button", "x", "192.0.2.9"); err != nil {
		t.Error(err)
	}
	if _, there := r.readItems["switch/ahora"]; there {
		t.Error("volvió lo olvidado por un respaldo")
	}
}
