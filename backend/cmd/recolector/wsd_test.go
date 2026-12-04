package main

import (
	"os"
	"path/filepath"
	"testing"

	"tonatiuh/backend/internal/wsd"
)

// recolector -wsd: sin red de la casa, o con una que no se entiende, sale con error y no escribe nada.
func TestSubcomandoWSD(t *testing.T) {
	d := t.TempDir()
	for _, lan := range []string{"", "no-es-red", "192.0.2.0/24,x"} {
		if err := preguntarLAN(d, lan, 0, nil); err == nil {
			t.Errorf("%q sin error", lan)
		}
	}
	if _, err := os.Stat(filepath.Join(d, wsd.Archivo)); !os.IsNotExist(err) {
		t.Fatal("escribió con error:", err)
	}
	if err := preguntarLAN(d, "127.0.0.0/8,192.0.2.0/24", 0, []string{"127.0.0.1:9"}); err != nil {
		t.Fatal(err)
	}
	if r, err := wsd.Leer(d); err != nil || r.Preguntado.IsZero() {
		t.Fatal(r, err)
	}
}
