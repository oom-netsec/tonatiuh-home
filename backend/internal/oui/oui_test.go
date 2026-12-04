package oui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFabricante(t *testing.T) {
	r := filepath.Join(t.TempDir(), "oui.txt")
	os.WriteFile(r, []byte("OUI\n00-00-5E   (hex)\t\tFabricante Ejemplo\n"), 0o644)
	l := Nueva(r)
	for m, w := range map[string]string{"00:00:5e:00:53:01": "Fabricante Ejemplo", "02:00:5e:00:53:01": "", "00:11:22:33:44:55": "", "": ""} {
		for range 2 {
			if f := l.Fabricante(m); f != w {
				t.Error(m, f)
			}
		}
	}
	if Nueva("/no/existe").Fabricante("00:00:5e:00:53:01") != "" {
		t.Fatal()
	}
}

// B6: una inundación de MACs con prefijos distintos no puede tener la lista abierta y recorrida bajo candado para cada una.
func TestPocasBusquedasPorMinuto(t *testing.T) {
	r := filepath.Join(t.TempDir(), "oui.txt")
	os.WriteFile(r, []byte("OUI\n00-00-5E   (hex)\t\tFabricante Ejemplo\n"), 0o644)
	l := Nueva(r)
	ahora := time.Unix(1_800_000_000, 0)
	l.ahora = func() time.Time { return ahora }
	for i := range 1000 {
		l.Fabricante(fmt.Sprintf("00:%02x:%02x:00:00:01", i/256, i%256))
	}
	if f := l.Fabricante("00:00:5e:00:53:01"); f != "" {
		t.Fatal("siguió buscando sin tope:", f)
	}
	ahora = ahora.Add(time.Minute)
	if f := l.Fabricante("00:00:5e:00:53:01"); f != "Fabricante Ejemplo" {
		t.Fatal("lo que no se buscó no se recuerda como vacío:", f)
	}
}
