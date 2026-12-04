package respaldos

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestImportarLosDeLaAppAnterior(t *testing.T) {
	x := nuevo(t)
	mx, err := time.LoadLocation("Etc/GMT+6")
	if err != nil {
		t.Fatal(err)
	}
	viejo := t.TempDir()
	pon := func(ruta, d string) {
		t.Helper()
		p := filepath.Join(viejo, ruta)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(d), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fuera := filepath.Join(t.TempDir(), "20260521-080000.cfg")
	os.WriteFile(fuera, []byte(cfg), 0o600)
	pon("switch/20260520-080000.cfg", cfg)
	pon("switch/20260510-230000.cfg", strings.Replace(cfg, "Modem", "Otro", 1))
	pon("switch/20260511-080000.cfg", "hostname Switch\n a medias")
	pon("switch/20250101-080000.cfg", cfg) // hace más de 6 meses: ya no se conserva
	pon("switch/20260512-080000.json", jsonEWC)
	pon("switch/20260513-080000.parcial", cfg)
	pon("switch/20269999-080000.cfg", cfg)
	pon("switch/20270101-080000.cfg", cfg) // del futuro
	pon("ewc/20260519-030000.json", jsonEWC)
	pon("modem/20250101-120000.bin", "\x00binario") // lo subido a mano no vence
	pon("modem/20260101-120000.bin", strings.Repeat("x", maxPrevio+1))
	pon("modem/20260102-120000.bin", "")
	pon("desconocido/20260101-120000.bin", "x")
	os.Symlink(fuera, filepath.Join(viejo, "switch/20260521-080000.cfg"))
	os.Symlink(filepath.Dir(fuera), filepath.Join(viejo, "dvr"))
	antes, err := x.r.Subir(ctx, "modem", []byte("nuevo"), "jefe", "192.0.2.9")
	if err != nil {
		t.Fatal(err)
	}
	lista := func() (r []string) {
		l, err := x.r.Lista(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range l {
			for _, y := range e.Respaldos {
				r = append(r, strings.Join([]string{e.ID, y.ID, y.Tipo, y.Origen}, " "))
			}
		}
		return r
	}
	quiero := []string{"switch 20260520-140000 texto semanal", "switch 20260511-050000 texto semanal", "ewc 20260519-090000 json semanal", "modem " + antes.ID + " binario subido", "modem 20250101-180000 binario subido"}
	n, saltados, err := x.r.Importar(ctx, viejo, mx)
	if err != nil || n != 4 || !slices.Equal(lista(), quiero) {
		t.Fatal(n, err, lista())
	}
	for _, s := range []string{"20260511-080000.cfg", "20260521-080000.cfg", "20260512-080000.json", "20260101-120000.bin", "dvr", "20270101-080000.cfg"} {
		if !slices.ContainsFunc(saltados, func(y string) bool { return strings.Contains(y, s) }) {
			t.Error("no dijo que saltó", s, saltados)
		}
	}
	if i, err := os.Stat(filepath.Join(x.dir, "switch", "20260520-140000.cfg")); err != nil || i.Mode().Perm() != 0o600 {
		t.Error(i, err)
	}
	if t2, err := x.r.Ver(ctx, "switch", "20260520-140000"); err != nil || !strings.Contains(t2, "hostname Switch") || strings.Contains(t2, "$9$ABCDEF") {
		t.Error(t2, err)
	}
	// se repite sin duplicar, sin más asientos y sin revivir lo que se borró aquí
	if err := x.r.Borrar(ctx, "switch", "20260511-050000", "jefe", "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	b0, _ := x.bit.Pagina(ctx, 0, 100)
	quiero = slices.Delete(quiero, 1, 2)
	if n, _, err = x.r.Importar(ctx, viejo, mx); err != nil || n != 0 || !slices.Equal(lista(), quiero) {
		t.Fatal(n, err, lista())
	}
	if b1, _ := x.bit.Pagina(ctx, 0, 100); len(b1) != len(b0) {
		t.Error("asientos de más")
	}
	pon("switch/20260522-080000.cfg", strings.Replace(cfg, "Modem", "Más", 1)) // lo nuevo sí entra
	if n, _, err = x.r.Importar(ctx, viejo, mx); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if d, err := os.ReadFile(filepath.Join(viejo, "switch/20260520-080000.cfg")); err != nil || string(d) != cfg {
		t.Error("lo viejo no se toca")
	}
	if err := x.r.podar(ctx); err != nil || len(lista()) != 5 {
		t.Error(lista(), err)
	}
	enlace := filepath.Join(t.TempDir(), "enlace")
	os.Symlink(viejo, enlace)
	if _, _, err := x.r.Importar(ctx, enlace, mx); err == nil {
		t.Error("la carpeta no puede ser un enlace")
	}
	if _, _, err := x.r.Importar(ctx, enlace+"/", mx); err == nil {
		t.Error("ni con diagonal al final")
	}
	if _, _, err := x.r.Importar(ctx, viejo+"/no", mx); err == nil {
		t.Error("no existe y no lo dice")
	}
}

// Un respaldo vencido entra si de ese equipo no hay nada mejor, y entonces solo el más nuevo.
func TestImportarElVencidoSiEsElUnico(t *testing.T) {
	x := nuevo(t)
	viejo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(viejo, "switch"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"20240101-080000.cfg", "20240201-080000.cfg"} {
		os.WriteFile(filepath.Join(viejo, "switch", n), []byte(cfg), 0o600)
	}
	n, saltados, err := x.r.Importar(ctx, viejo, time.UTC)
	if err != nil || n != 1 || len(saltados) != 1 || !strings.Contains(saltados[0], "20240101-080000.cfg: tiene más de 6 meses") {
		t.Fatal(n, saltados, err)
	}
	l, err := x.r.Lista(ctx)
	if err != nil || len(l[0].Respaldos) != 1 || l[0].Respaldos[0].ID != "20240201-080000" {
		t.Fatal(l, err)
	}
	if n, _, err = x.r.Importar(ctx, viejo, time.UTC); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
