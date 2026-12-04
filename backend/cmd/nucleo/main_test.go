package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/migraciones"
)

func TestDesplieguesEnLaBitacora(t *testing.T) {
	ctx := context.Background()
	b, err := base.Abrir(ctx, filepath.Join(t.TempDir(), "o.db"), migraciones.Operacion, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Cerrar()
	bit := bitacora.Nueva(b, "", time.Now)
	for _, v := range []string{"1.0 a", "1.0 a", "1.1 b", "1.0 a"} { // la última es una vuelta atrás
		if err := anotarDespliegue(ctx, b, bit, v); err != nil {
			t.Fatal(err)
		}
	}
	p, err := bit.Pagina(ctx, 0, 10)
	if err != nil || len(p) != 3 || *p[0].Antes != "1.1 b" || *p[0].Despues != "1.0 a" || p[2].Antes != nil {
		t.Fatalf("%+v %v", p, err)
	}
}
