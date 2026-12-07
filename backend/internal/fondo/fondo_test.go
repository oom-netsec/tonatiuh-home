package fondo

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"runtime"
	"strings"
	"testing"
)

func svg(t *testing.T, s string) string {
	t.Helper()
	r, err := Sanear([]byte(s))
	if err != nil {
		t.Fatalf("%v: %s", err, s)
	}
	return string(r.Datos)
}

// Una prueba por defensa del saneado del SVG: cada una muere si se quita la suya.
func TestSVGSinNadaQueCargueOEjecute(t *testing.T) {
	casos := []struct{ entra, noSale, sigue string }{
		{`<svg><rect fill="url(http://192.0.2.1/x)" stroke="red"/></svg>`, "url(", `stroke="red"`},
		{`<svg><rect fill="javascript:alert(1)" stroke="red"/></svg>`, "javascript", `stroke="red"`},
		{`<svg><rect fill="data:text/html,x" stroke="red"/></svg>`, "data:", `stroke="red"`},
		{`<svg><rect fill="expression(alert(1))" stroke="red"/></svg>`, "expression", `stroke="red"`},
		{`<svg xmlns:x="urn:x"><rect x:fill="blue" stroke="red"/></svg>`, "blue", `stroke="red"`}, // un atributo con espacio de nombres no pasa
		{`<svg xmlns:xlink="http://www.w3.org/1999/xlink"><a xlink:href="javascript:x"><text>Sala</text></a></svg>`, "href", "Sala"},
		{`<svg><image href="http://192.0.2.1/x.png" width="9"/><rect/></svg>`, "image", "<rect"},
		{`<svg><script>alert(1)</script><rect/></svg>`, "alert", "<rect"},
		{`<svg onload="alert(1)"><rect onclick="x()"/></svg>`, "alert", "<rect"},
		{`<svg><foreignObject><div>hola</div></foreignObject><rect/></svg>`, "hola", "<rect"},
		{`<svg><style>rect{fill:url(x)}</style><rect/></svg>`, "fill:", "<rect"},
		{`<svg><use href="#a"/><rect/></svg>`, "use", "<rect"},
		{`<svg><!-- nota --><?proc x?><rect/></svg>`, "nota", "<rect"},
	}
	for _, c := range casos {
		s := svg(t, c.entra)
		if strings.Contains(s, c.noSale) || !strings.Contains(s, c.sigue) {
			t.Errorf("%s\n→ %s", c.entra, s)
		}
	}
}

func TestSVGIlegible(t *testing.T) {
	for _, s := range []string{
		`<?xml version="1.0"?><!DOCTYPE svg><svg><rect/></svg>`, // un DOCTYPE, aunque no use entidades
		`<?xml version="1.0"?><!DOCTYPE svg [<!ENTITY a "b">]><svg><text>&a;</text></svg>`,
		`<svg><rect></svg>`,
		`<!-- solo un comentario -->`,
		`<svg><g></svg></g>`,
	} {
		if _, err := Sanear([]byte(s)); !errors.Is(err, ErrIlegible) {
			t.Errorf("%v: %s", err, s)
		}
	}
	if r, err := Sanear([]byte(`<svg width="800" height="600px"><rect/></svg>`)); err != nil || *r.Ancho != 800 || *r.Alto != 600 {
		t.Fatal(r, err)
	}
}

func pngDe(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Auditoría 0.2 #2: un PNG chico que se descomprime en cientos de MB se rechaza antes de decodificarlo.
func TestBombaDePNG(t *testing.T) {
	bomba := pngDe(t, image.NewNRGBA64(image.Rect(0, 0, 6400, 6400))) // ~330 KB; decodificado, ~330 MB
	if len(bomba) > Max {
		t.Fatal("la prueba necesita que quepa en 2 MB:", len(bomba))
	}
	var antes, despues runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&antes)
	_, err := Sanear(bomba)
	runtime.ReadMemStats(&despues)
	if !errors.Is(err, ErrIlegible) {
		t.Fatal(err)
	}
	if d := despues.TotalAlloc - antes.TotalAlloc; d > 16<<20 {
		t.Fatalf("asignó %d MB", d>>20)
	}
	// 16 Mpx de 8 bits pasan el tope de píxeles; de 16 bits (128 MB decodificados), no.
	if _, err := Sanear(pngDe(t, image.NewGray16(image.Rect(0, 0, 4100, 4100)))); !errors.Is(err, ErrIlegible) {
		t.Fatal("más de 16 Mpx:", err)
	}
	if _, err := Sanear(pngDe(t, image.NewNRGBA64(image.Rect(0, 0, 3000, 3000)))); !errors.Is(err, ErrIlegible) {
		t.Fatal("9 Mpx × 8 bytes = 72 MB:", err)
	}
	if r, err := Sanear(pngDe(t, image.NewNRGBA(image.Rect(0, 0, 40, 30)))); err != nil || r.Tipo != "image/png" || *r.Ancho != 40 {
		t.Fatal(r, err)
	}
}

func TestTipoPorContenido(t *testing.T) {
	if _, err := Sanear([]byte("GIF89a....")); !errors.Is(err, ErrTipo) {
		t.Fatal(err)
	}
	if _, err := Sanear(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 40)...)); !errors.Is(err, ErrIlegible) {
		t.Fatal(err)
	}
	if _, err := Sanear(make([]byte, Max+1)); !errors.Is(err, ErrGrande) {
		t.Fatal(err)
	}
}
