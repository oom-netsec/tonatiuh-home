package respaldos

import (
	"context"
	"testing"

	"tonatiuh/backend/internal/fallo"
)

// A medio plan no se guarda ni se usa lo que se lea, y lo olvidado no vuelve por una lectura que ya iba.
func TestNoSeLeeAMedias(t *testing.T) {
	r, ocupado := nuevo(t).r, false
	vez := int64(0)
	r.Ocupado = func(string) (bool, int64) { return ocupado, vez }
	buena := r.fuentes["switch"]
	r.fuentes["switch"] = func(ctx context.Context) ([]byte, error) { ocupado = true; return buena(ctx) } // empieza a cambiar mientras se lee
	if _, _, err := r.Tomar(ctx, "switch", "boton", "x", "192.0.2.9"); fallo.De(err) == nil || fallo.De(err).Codigo != "ocupado" {
		t.Error(err)
	}
	if _, err := r.Config(ctx, "switch", true, "x"); fallo.De(err) == nil || fallo.De(err).Codigo != "ocupado" {
		t.Error(err)
	}
	ocupado = false
	r.fuentes["switch"] = func(ctx context.Context) ([]byte, error) { vez++; return buena(ctx) } // empezó y acabó mientras se leía
	if _, _, err := r.Tomar(ctx, "switch", "boton", "x", "192.0.2.9"); fallo.De(err) == nil || fallo.De(err).Codigo != "ocupado" {
		t.Error(err)
	}
	r.fuentes["switch"] = func(ctx context.Context) ([]byte, error) { r.Olvidar("switch"); return buena(ctx) }
	if _, err := r.Config(ctx, "switch", true, "x"); err != nil {
		t.Error(err)
	}
	if _, hay := r.leidos["switch/ahora"]; hay {
		t.Error("volvió lo olvidado")
	}
	if _, _, err := r.Tomar(ctx, "switch", "boton", "x", "192.0.2.9"); err != nil {
		t.Error(err)
	}
	if _, hay := r.leidos["switch/ahora"]; hay {
		t.Error("volvió lo olvidado por un respaldo")
	}
}
