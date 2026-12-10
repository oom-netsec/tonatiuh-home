package server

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

func pngWithMetadata(t *testing.T) []byte {
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	// a tEXt chunk (metadata) right before IEND
	d := b.Bytes()
	end := bytes.LastIndex(d, []byte("IEND")) - 4
	text := []byte("Comment\x00casa de prueba")
	chunk := binary.BigEndian.AppendUint32(nil, uint32(len(text)))
	body := append([]byte("tEXt"), text...)
	chunk = append(append(chunk, body...), binary.BigEndian.AppendUint32(nil, crc32.ChecksumIEEE(body))...)
	return append(append(append([]byte{}, d[:end]...), chunk...), d[end:]...)
}

func (b *bench) background(floor string, d []byte) (int, string) {
	b.t.Helper()
	w := b.ask(req{method: "PUT", rpath: prefix + "/home/floors/" + floor + "/background", role: "admin", body: string(d), cab: map[string]string{"Content-Type": "application/octet-stream"}})
	return w.Code, code(w)
}

// 0.2, Wall: the background is recognized by its content, stored sanitized and served with headers that let nothing run.
func TestBackgroundOfFloor(t *testing.T) {
	b := newBench(t)
	b.fill()
	var p struct{ Id string }
	b.good(req{method: "POST", rpath: prefix + "/home/floors", role: "admin", body: map[string]any{"title": "Planta alta", "widthCm": 800, "depthCm": 1000}}, &p)
	if c, _ := b.background(p.Id, pngWithMetadata(t)); c != 200 {
		t.Fatal(c)
	}
	w := b.ask(req{method: "GET", rpath: prefix + "/home/floors/" + p.Id + "/background", role: "wall"})
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Content-Security-Policy") != "sandbox; default-src 'none'; style-src 'unsafe-inline'" {
		t.Fatal(w.Code, w.Header())
	}
	if bytes.Contains(w.Body.Bytes(), []byte("casa de prueba")) {
		t.Fatal("the metadata is removed")
	}
	if c, err := png.DecodeConfig(bytes.NewReader(w.Body.Bytes())); err != nil || c.Width != 40 {
		t.Fatal(c, err)
	}
	var j bytes.Buffer
	jpeg.Encode(&j, image.NewRGBA(image.Rect(0, 0, 8, 8)), nil)
	if c, _ := b.background(p.Id, j.Bytes()); c != 200 {
		t.Fatal("jpeg", c)
	}
	svg := `<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="800" height="1000" onload="alert(1)">` +
		`<script>alert(2)</script><rect x="0" y="0" width="10" height="10" fill="red" onclick="alert(3)"/><foreignObject><p>x</p></foreignObject>` +
		`<image xlink:href="https://ejemplo.invalid/a.png"/><a href="javascript:alert(4)"><text x="1" y="2">Sala</text></a><style>@import url(https://ejemplo.invalid/x.css)</style></svg>`
	if c, _ := b.background(p.Id, []byte(svg)); c != 200 {
		t.Fatal("svg", c)
	}
	w = b.ask(req{method: "GET", rpath: prefix + "/home/floors/" + p.Id + "/background", role: "viewer"})
	s := w.Body.String()
	if w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(s, "<rect") || !strings.Contains(s, "Sala") {
		t.Fatal(w.Header(), s)
	}
	for _, bad := range []string{"script", "onload", "onclick", "foreignObject", "href", "javascript", "example.invalid", "<style", "alert"} {
		if strings.Contains(s, bad) {
			t.Errorf("the stored SVG carries %q: %s", bad, s)
		}
	}
	for d, want := range map[string]string{"GIF89a....": "background_type", "\x89PNG\r\n\x1a\nroto": "background_unreadable", `<?xml version="1.0"?><!DOCTYPE svg [<!ENTITY x SYSTEM "file:///etc/passwd">]><svg>&x;</svg>`: "background_unreadable"} {
		if c, k := b.background(p.Id, []byte(d)); c != 400 || k != want {
			t.Errorf("%.12q: %d %s", d, c, k)
		}
	}
	if c, k := b.background(p.Id, append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 2<<20)...)); c != 400 || k != "background_too_large" {
		t.Error("over 2 MB", c, k)
	}
	if c, _ := b.background("no-hay", j.Bytes()); c != 404 {
		t.Error(c)
	}
	var floors []struct {
		Id         string
		Background *struct{ Type string }
	}
	b.good(req{method: "GET", rpath: prefix + "/home/floors", role: "viewer"}, &floors)
	if floors[len(floors)-1].Background == nil || floors[len(floors)-1].Background.Type != "image/svg+xml" {
		t.Fatal(floors)
	}
	b.good(req{method: "DELETE", rpath: prefix + "/home/floors/" + p.Id + "/background", role: "admin"}, nil)
	if w := b.ask(req{method: "GET", rpath: prefix + "/home/floors/" + p.Id + "/background", role: "viewer"}); w.Code != 404 {
		t.Fatal(w.Code)
	}
	b.background(p.Id, j.Bytes())
	b.good(req{method: "DELETE", rpath: prefix + "/home/floors/" + p.Id, role: "admin"}, nil)
	if _, err := os.Stat(filepath.Join(b.data, "backgrounds", p.Id)); err == nil {
		t.Fatal("removing the floor removes its background")
	}
}

// Floors through the API: create, edit, import; admin only.
func TestFloorsByApi(t *testing.T) {
	b := newBench(t)
	b.fill()
	if w := b.ask(req{method: "POST", rpath: prefix + "/home/floors", role: "viewer", body: map[string]any{"title": "x", "widthCm": 800, "depthCm": 1000}}); w.Code != 403 {
		t.Fatal(w.Code)
	}
	var p struct {
		Id, Title             string
		WidthCm, BackgroundCm *int
	}
	b.good(req{method: "POST", rpath: prefix + "/home/floors", role: "admin", body: map[string]any{"title": "Planta alta", "order": 0, "widthCm": 800, "depthCm": 1000}}, &p)
	if p.Id == "" || *p.WidthCm != 800 {
		t.Fatal(p)
	}
	b.good(req{method: "PUT", rpath: prefix + "/home/floors/" + p.Id, role: "admin", body: map[string]any{"title": "Arriba", "widthCm": 900, "depthCm": 1000}}, &p)
	if p.Title != "Arriba" || *p.WidthCm != 900 {
		t.Fatal(p)
	}
	if w := b.ask(req{method: "PUT", rpath: prefix + "/home/floors/no-hay", role: "admin", body: map[string]any{"title": "x", "widthCm": 800, "depthCm": 1000}}); w.Code != 404 {
		t.Fatal(w.Code)
	}
	var l []struct{ Id string }
	b.good(req{method: "POST", rpath: prefix + "/home/floors/import", role: "admin", body: []map[string]any{{"id": "pb", "title": "Planta baja", "heightCm": 260, "wallSegments": [][]float64{}, "rooms": []any{}}}}, &l)
	if len(l) != 1 || l[0].Id != "pb" {
		t.Fatal(l)
	}
	if w := b.ask(req{method: "POST", rpath: prefix + "/home/floors/import", role: "admin", body: []map[string]any{{"id": "A B", "title": "x", "heightCm": 260, "wallSegments": [][]float64{}, "rooms": []any{}}}}); w.Code != 400 {
		t.Fatal(w.Code)
	}
}
