package backups

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestImportOfPreviousApp(t *testing.T) {
	x := newer(t)
	mx, err := time.LoadLocation("Etc/GMT+6")
	if err != nil {
		t.Fatal(err)
	}
	old := t.TempDir()
	set := func(rpath, d string) {
		t.Helper()
		p := filepath.Join(old, rpath)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(d), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	outside := filepath.Join(t.TempDir(), "20260521-080000.cfg")
	os.WriteFile(outside, []byte(cfg), 0o600)
	set("switch/20260520-080000.cfg", cfg)
	set("switch/20260510-230000.cfg", strings.Replace(cfg, "Modem", "Otro", 1))
	set("switch/20260511-080000.cfg", "hostname Switch\n a medias")
	set("switch/20250101-080000.cfg", cfg) // hace más de 6 meses: ya no se conserva
	set("switch/20260512-080000.json", jsonEWC)
	set("switch/20260513-080000.parcial", cfg)
	set("switch/20269999-080000.cfg", cfg)
	set("switch/20270101-080000.cfg", cfg) // del futuro
	set("ewc/20260519-030000.json", jsonEWC)
	set("modem/20250101-120000.bin", "\x00binario") // lo subido a mano no vence
	set("modem/20260101-120000.bin", strings.Repeat("x", maxPrevious+1))
	set("modem/20260102-120000.bin", "")
	set("desconocido/20260101-120000.bin", "x")
	os.Symlink(outside, filepath.Join(old, "switch/20260521-080000.cfg"))
	os.Symlink(filepath.Dir(outside), filepath.Join(old, "dvr"))
	before, err := x.r.Upload(ctx, "modem", []byte("nuevo"), "jefe", "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	list := func() (r []string) {
		l, err := x.r.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range l {
			for _, and := range e.Backups {
				r = append(r, strings.Join([]string{e.ID, and.ID, and.Type, and.Origin}, " "))
			}
		}
		return r
	}
	want := []string{"switch 20260520-140000 texto semanal", "switch 20260511-050000 texto semanal", "ewc 20260519-090000 json semanal", "modem " + before.ID + " binario subido", "modem 20250101-180000 binario subido"}
	n, skipped, err := x.r.Import(ctx, old, mx)
	if err != nil || n != 4 || !slices.Equal(list(), want) {
		t.Fatal(n, err, list())
	}
	for _, s := range []string{"20260511-080000.cfg", "20260521-080000.cfg", "20260512-080000.json", "20260101-120000.bin", "dvr", "20270101-080000.cfg"} {
		if !slices.ContainsFunc(skipped, func(and string) bool { return strings.Contains(and, s) }) {
			t.Error("no dijo que saltó", s, skipped)
		}
	}
	if i, err := os.Stat(filepath.Join(x.dir, "switch", "20260520-140000.cfg")); err != nil || i.Mode().Perm() != 0o600 {
		t.Error(i, err)
	}
	if t2, err := x.r.View(ctx, "switch", "20260520-140000"); err != nil || !strings.Contains(t2, "hostname Switch") || strings.Contains(t2, "$9$ABCDEF") {
		t.Error(t2, err)
	}
	// se repite sin duplicar, sin más asientos y sin revivir lo que se borró aquí
	if err := x.r.Delete(ctx, "switch", "20260511-050000", "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	b0, _ := x.bit.Page(ctx, 0, 100)
	want = slices.Delete(want, 1, 2)
	if n, _, err = x.r.Import(ctx, old, mx); err != nil || n != 0 || !slices.Equal(list(), want) {
		t.Fatal(n, err, list())
	}
	if b1, _ := x.bit.Page(ctx, 0, 100); len(b1) != len(b0) {
		t.Error("asientos de más")
	}
	set("switch/20260522-080000.cfg", strings.Replace(cfg, "Modem", "Más", 1)) // lo nuevo sí entra
	if n, _, err = x.r.Import(ctx, old, mx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if d, err := os.ReadFile(filepath.Join(old, "switch/20260520-080000.cfg")); err != nil || string(d) != cfg {
		t.Error("lo viejo no se toca")
	}
	if err := x.r.prune(ctx); err != nil || len(list()) != 5 {
		t.Error(list(), err)
	}
	link := filepath.Join(t.TempDir(), "enlace")
	os.Symlink(old, link)
	if _, _, err := x.r.Import(ctx, link, mx); err == nil {
		t.Error("la carpeta no puede ser un enlace")
	}
	if _, _, err := x.r.Import(ctx, link+"/", mx); err == nil {
		t.Error("ni con diagonal al final")
	}
	if _, _, err := x.r.Import(ctx, old+"/no", mx); err == nil {
		t.Error("no existe y no lo dice")
	}
}

// Un respaldo vencido entra si de ese equipo no hay nada mejor, y entonces solo el más nuevo.
func TestExpiredImportIfUniqueIs(t *testing.T) {
	x := newer(t)
	old := t.TempDir()
	if err := os.MkdirAll(filepath.Join(old, "switch"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"20240101-080000.cfg", "20240201-080000.cfg"} {
		os.WriteFile(filepath.Join(old, "switch", n), []byte(cfg), 0o600)
	}
	n, skipped, err := x.r.Import(ctx, old, time.UTC)
	if err != nil || n != 1 || len(skipped) != 1 || !strings.Contains(skipped[0], "20240101-080000.cfg: tiene más de 6 meses") {
		t.Fatal(n, skipped, err)
	}
	l, err := x.r.List(ctx)
	if err != nil || len(l[0].Backups) != 1 || l[0].Backups[0].ID != "20240201-080000" {
		t.Fatal(l, err)
	}
	if n, _, err = x.r.Import(ctx, old, time.UTC); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
