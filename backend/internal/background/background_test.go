package background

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
	r, err := Sanitize([]byte(s))
	if err != nil {
		t.Fatalf("%v: %s", err, s)
	}
	return string(r.Data)
}

// One test per defense of the SVG sanitizer: each fails if its defense is removed.
func TestSvgWithoutNothingThatLoadsOrRuns(t *testing.T) {
	cases := []struct{ enters, notExits, continues string }{
		{enters: `<svg><rect fill="url(http://192.0.2.1/x)" stroke="red"/></svg>`, notExits: "url(", continues: `stroke="red"`},
		{enters: `<svg><rect fill="javascript:alert(1)" stroke="red"/></svg>`, notExits: "javascript", continues: `stroke="red"`},
		{enters: `<svg><rect fill="data:text/html,x" stroke="red"/></svg>`, notExits: "data:", continues: `stroke="red"`},
		{enters: `<svg><rect fill="expression(alert(1))" stroke="red"/></svg>`, notExits: "expression", continues: `stroke="red"`},
		{enters: `<svg xmlns:x="urn:x"><rect x:fill="blue" stroke="red"/></svg>`, notExits: "blue", continues: `stroke="red"`}, // an attribute with a namespace does not pass
		{enters: `<svg xmlns:xlink="http://www.w3.org/1999/xlink"><a xlink:href="javascript:x"><text>Sala</text></a></svg>`, notExits: "href", continues: "Sala"},
		{enters: `<svg><image href="http://192.0.2.1/x.png" width="9"/><rect/></svg>`, notExits: "image", continues: "<rect"},
		{enters: `<svg><script>alert(1)</script><rect/></svg>`, notExits: "alert", continues: "<rect"},
		{enters: `<svg onload="alert(1)"><rect onclick="x()"/></svg>`, notExits: "alert", continues: "<rect"},
		{enters: `<svg><foreignObject><div>hello</div></foreignObject><rect/></svg>`, notExits: "hello", continues: "<rect"},
		{enters: `<svg><style>rect{fill:url(x)}</style><rect/></svg>`, notExits: "fill:", continues: "<rect"},
		{enters: `<svg><use href="#a"/><rect/></svg>`, notExits: "use", continues: "<rect"},
		{enters: `<svg><!-- note --><?proc x?><rect/></svg>`, notExits: "note", continues: "<rect"},
	}
	for _, c := range cases {
		s := svg(t, c.enters)
		if strings.Contains(s, c.notExits) || !strings.Contains(s, c.continues) {
			t.Errorf("%s\n→ %s", c.enters, s)
		}
	}
}

func TestUnreadableSvg(t *testing.T) {
	for _, s := range []string{
		`<?xml version="1.0"?><!DOCTYPE svg><svg><rect/></svg>`, // a DOCTYPE, even without entities
		`<?xml version="1.0"?><!DOCTYPE svg [<!ENTITY a "b">]><svg><text>&a;</text></svg>`,
		`<svg><rect></svg>`,
		`<!-- only a comment -->`,
		`<svg><g></svg></g>`,
	} {
		if _, err := Sanitize([]byte(s)); !errors.Is(err, ErrUnreadable) {
			t.Errorf("%v: %s", err, s)
		}
	}
	if r, err := Sanitize([]byte(`<svg width="800" height="600px"><rect/></svg>`)); err != nil || *r.Width != 800 || *r.Height != 600 {
		t.Fatal(r, err)
	}
}

func pngOf(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// Audit 0.2 #2: a small PNG that decompresses into hundreds of MB is rejected before decoding it.
func TestBombOfPng(t *testing.T) {
	bomb := pngOf(t, image.NewNRGBA64(image.Rect(0, 0, 6400, 6400))) // ~330 KB; decoded, ~330 MB
	if len(bomb) > Max {
		t.Fatal("the test needs it to fit in 2 MB:", len(bomb))
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	_, err := Sanitize(bomb)
	runtime.ReadMemStats(&after)
	if !errors.Is(err, ErrUnreadable) {
		t.Fatal(err)
	}
	if d := after.TotalAlloc - before.TotalAlloc; d > 16<<20 {
		t.Fatalf("allocated %d MB", d>>20)
	}
	// 16 Mpx at 8 bits pass the pixel cap; at 16 bits (128 MB decoded), they do not.
	if _, err := Sanitize(pngOf(t, image.NewGray16(image.Rect(0, 0, 4100, 4100)))); !errors.Is(err, ErrUnreadable) {
		t.Fatal("more than 16 Mpx:", err)
	}
	if _, err := Sanitize(pngOf(t, image.NewNRGBA64(image.Rect(0, 0, 3000, 3000)))); !errors.Is(err, ErrUnreadable) {
		t.Fatal("9 Mpx × 8 bytes = 72 MB:", err)
	}
	if r, err := Sanitize(pngOf(t, image.NewNRGBA(image.Rect(0, 0, 40, 30)))); err != nil || r.Type != "image/png" || *r.Width != 40 {
		t.Fatal(r, err)
	}
}

func TestTypeByContent(t *testing.T) {
	if _, err := Sanitize([]byte("GIF89a....")); !errors.Is(err, ErrType) {
		t.Fatal(err)
	}
	if _, err := Sanitize(append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 40)...)); !errors.Is(err, ErrUnreadable) {
		t.Fatal(err)
	}
	if _, err := Sanitize(make([]byte, Max+1)); !errors.Is(err, ErrLarge) {
		t.Fatal(err)
	}
}
