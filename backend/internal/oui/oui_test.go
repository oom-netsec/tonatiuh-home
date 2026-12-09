package oui

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestVendor(t *testing.T) {
	r := filepath.Join(t.TempDir(), "oui.txt")
	os.WriteFile(r, []byte("OUI\n00-00-5E   (hex)\t\tFabricante Ejemplo\n"), 0o644)
	l := New(r)
	for m, w := range map[string]string{"00:00:5e:00:53:01": "Fabricante Ejemplo", "02:00:5e:00:53:01": "", "00:11:22:33:44:55": "", "": ""} {
		for range 2 {
			if f := l.Vendor(m); f != w {
				t.Error(m, f)
			}
		}
	}
	if New("/no/existe").Vendor("00:00:5e:00:53:01") != "" {
		t.Fatal()
	}
}

// B6: una inundación de MACs con prefijos distintos no puede tener la lista abierta y recorrida bajo candado para cada una.
func TestFewSearchesByMinute(t *testing.T) {
	r := filepath.Join(t.TempDir(), "oui.txt")
	os.WriteFile(r, []byte("OUI\n00-00-5E   (hex)\t\tFabricante Ejemplo\n"), 0o644)
	l := New(r)
	now := time.Unix(1_800_000_000, 0)
	l.now = func() time.Time { return now }
	for i := range 1000 {
		l.Vendor(fmt.Sprintf("00:%02x:%02x:00:00:01", i/256, i%256))
	}
	if f := l.Vendor("00:00:5e:00:53:01"); f != "" {
		t.Fatal("siguió buscando sin tope:", f)
	}
	now = now.Add(time.Minute)
	if f := l.Vendor("00:00:5e:00:53:01"); f != "Fabricante Ejemplo" {
		t.Fatal("lo que no se buscó no se recuerda como vacío:", f)
	}
}
