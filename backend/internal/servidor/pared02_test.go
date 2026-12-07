package servidor

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pngConMetadatos(t *testing.T) []byte {
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	// un trozo tEXt (metadatos) justo antes de IEND
	d := b.Bytes()
	fin := bytes.LastIndex(d, []byte("IEND")) - 4
	texto := []byte("Comment\x00casa de prueba")
	trozo := binary.BigEndian.AppendUint32(nil, uint32(len(texto)))
	cuerpo := append([]byte("tEXt"), texto...)
	trozo = append(append(trozo, cuerpo...), binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(cuerpo))...)
	return append(append(append([]byte{}, d[:fin]...), trozo...), d[fin:]...)
}

func (b *banco) fondo(piso string, d []byte) (int, string) {
	b.t.Helper()
	w := b.pedir(pedido{metodo: "PUT", ruta: prefijo + "/casa/pisos/" + piso + "/fondo", rol: "admin", cuerpo: string(d), cab: map[string]string{"Content-Type": "application/octet-stream"}})
	return w.Code, codigo(w)
}

// 0.2, Pared: el fondo se reconoce por su contenido, se guarda saneado y se sirve con cabeceras que no dejan ejecutar nada.
func TestFondoDePiso(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var p struct{ Id string }
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/casa/pisos", rol: "admin", cuerpo: map[string]any{"titulo": "Planta alta", "anchoCm": 800, "fondoCm": 1000}}, &p)
	if c, _ := b.fondo(p.Id, pngConMetadatos(t)); c != 200 {
		t.Fatal(c)
	}
	w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/casa/pisos/" + p.Id + "/fondo", rol: "pared"})
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Content-Security-Policy") != "sandbox; default-src 'none'; style-src 'unsafe-inline'" {
		t.Fatal(w.Code, w.Header())
	}
	if bytes.Contains(w.Body.Bytes(), []byte("casa de prueba")) {
		t.Fatal("los metadatos se quitan")
	}
	if c, err := png.DecodeConfig(bytes.NewReader(w.Body.Bytes())); err != nil || c.Width != 40 {
		t.Fatal(c, err)
	}
	var j bytes.Buffer
	jpeg.Encode(&j, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil)
	if c, _ := b.fondo(p.Id, j.Bytes()); c != 200 {
		t.Fatal("jpeg", c)
	}
	svg := `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="800" height="1000" onload="alert(1)">` +
		`<script>alert(2)</script><rect x="0" y="0" width="10" height="10" fill="red" onclick="alert(3)"/><foreignObject><p>x</p></foreignObject>` +
		`<image xlink:href="https://ejemplo.invalid/a.png"/><a href="javascript:alert(4)"><text x="1" y="2">Sala</text></a><style>@import url(https://ejemplo.invalid/x.css)</style></svg>`
	if c, _ := b.fondo(p.Id, []byte(svg)); c != 200 {
		t.Fatal("svg", c)
	}
	w = b.pedir(pedido{metodo: "GET", ruta: prefijo + "/casa/pisos/" + p.Id + "/fondo", rol: "lector"})
	s := w.Body.String()
	if w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(s, "<rect") || !strings.Contains(s, "Sala") {
		t.Fatal(w.Header(), s)
	}
	for _, malo := range []string{"script", "onload", "onclick", "foreignObject", "href", "javascript", "ejemplo.invalid", "<style", "alert"} {
		if strings.Contains(s, malo) {
			t.Errorf("el SVG guardado trae %q: %s", malo, s)
		}
	}
	for d, quiero := range map[string]string{"GIF89a....": "fondo_tipo", "\x89PNG\r\n\x1a\nroto": "fondo_ilegible", `<?xml version="1.0"?><!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/passwd">]><svg>&x;</svg>`: "fondo_ilegible"} {
		if c, k := b.fondo(p.Id, []byte(d)); c != 400 || k != quiero {
			t.Errorf("%.12q: %d %s", d, c, k)
		}
	}
	if c, k := b.fondo(p.Id, append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 2<<20)...)); c != 400 || k != "fondo_grande" {
		t.Error("más de 2 MB", c, k)
	}
	if c, _ := b.fondo("no-hay", j.Bytes()); c != 404 {
		t.Error(c)
	}
	var pisos []struct {
		Id    string
		Fondo *struct{ Tipo string }
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/casa/pisos", rol: "lector"}, &pisos)
	if pisos[len(pisos)-1].Fondo == nil || pisos[len(pisos)-1].Fondo.Tipo != "image/svg+xml" {
		t.Fatal(pisos)
	}
	b.bien(pedido{metodo: "DELETE", ruta: prefijo + "/casa/pisos/" + p.Id + "/fondo", rol: "admin"}, nil)
	if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/casa/pisos/" + p.Id + "/fondo", rol: "lector"}); w.Code != 404 {
		t.Fatal(w.Code)
	}
	b.fondo(p.Id, j.Bytes())
	b.bien(pedido{metodo: "DELETE", ruta: prefijo + "/casa/pisos/" + p.Id, rol: "admin"}, nil)
	if _, err := os.Stat(filepath.Join(b.datos, "fondos", p.Id)); err == nil {
		t.Fatal("al quitar el piso se va su fondo")
	}
}

// Pisos por la API: crear, editar, importar; solo admin.
func TestPisosPorLaAPI(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/casa/pisos", rol: "lector", cuerpo: map[string]any{"titulo": "x", "anchoCm": 800, "fondoCm": 1000}}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	var p struct {
		Id, Titulo       string
		AnchoCm, FondoCm *int
	}
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/casa/pisos", rol: "admin", cuerpo: map[string]any{"titulo": "Planta alta", "orden": 0, "anchoCm": 800, "fondoCm": 1000}}, &p)
	if p.Id == "" || *p.AnchoCm != 800 {
		t.Fatal(p)
	}
	b.bien(pedido{metodo: "PUT", ruta: prefijo + "/casa/pisos/" + p.Id, rol: "admin", cuerpo: map[string]any{"titulo": "Arriba", "anchoCm": 900, "fondoCm": 1000}}, &p)
	if p.Titulo != "Arriba" || *p.AnchoCm != 900 {
		t.Fatal(p)
	}
	if w := b.pedir(pedido{metodo: "PUT", ruta: prefijo + "/casa/pisos/no-hay", rol: "admin", cuerpo: map[string]any{"titulo": "x", "anchoCm": 800, "fondoCm": 1000}}); w.Code != 404 {
		t.Fatal(w.Code)
	}
	var l []struct{ Id string }
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/casa/pisos/importar", rol: "admin", cuerpo: []map[string]any{{"id": "pb", "titulo": "Planta baja", "alturaCm": 260, "muros": [][]float64{}, "cuartos": []any{}}}}, &l)
	if len(l) != 1 || l[0].Id != "pb" {
		t.Fatal(l)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/casa/pisos/importar", rol: "admin", cuerpo: []map[string]any{{"id": "A B", "titulo": "x", "alturaCm": 260, "muros": [][]float64{}, "cuartos": []any{}}}}); w.Code != 400 {
		t.Fatal(w.Code)
	}
}
