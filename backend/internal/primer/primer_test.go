package primer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fallo"
)

type reloj struct{ t time.Time }

func (r *reloj) ahora() time.Time     { return r.t }
func (r *reloj) pasa(d time.Duration) { r.t = r.t.Add(d) }

func nuevo(t *testing.T) (*Primer, *reloj, string, string) {
	t.Helper()
	d, r := t.TempDir(), &reloj{time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}
	p, err := Abrir(d, r.ahora, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(d, ArchivoCodigo))
	if err != nil {
		t.Fatal(err)
	}
	return p, r, strings.TrimSpace(string(b)), d
}

func codigo(err error) (int, string) {
	if f := fallo.De(err); f != nil && f.Texto != nil {
		return f.HTTP, f.Texto.Clave
	}
	return 0, ""
}

func TestReclamarCodigo(t *testing.T) {
	p, r, c, d := nuevo(t)
	if len(c) != 8 || strings.ContainsAny(c, "0O1Il") {
		t.Fatalf("8 caracteres sin ambiguos: %q", c)
	}
	if i, _ := os.Stat(filepath.Join(d, ArchivoCodigo)); i.Mode().Perm() != 0o600 {
		t.Fatal("solo su dueño lo lee", i.Mode())
	}
	if guardado, _ := os.ReadFile(filepath.Join(d, archivoEstado)); strings.Contains(string(guardado), c) {
		t.Fatal("el estado guarda el hash, no el código")
	}
	if !p.Pendiente() {
		t.Fatal("recién instalado falta")
	}
	if _, _, err := p.Reclamar("XXXXXXXX"); err == nil {
		t.Fatal("código malo")
	} else if h, k := codigo(err); h != 401 || k != "error.primer_arranque.codigo" {
		t.Fatal(h, k)
	}
	f, vence, err := p.Reclamar(strings.ToLower(c)) // se escribe como sea
	if err != nil || len(f) < 32 || !vence.Equal(r.t.Add(30*time.Minute)) {
		t.Fatal(f, vence, err)
	}
	if err := p.Validar("otra-" + f); err == nil {
		t.Fatal("ficha ajena")
	}
	if err := p.Validar(f); err != nil {
		t.Fatal(err)
	}
	r.pasa(31 * time.Minute)
	if h, k := codigo(p.Validar(f)); h != 401 || k != "error.primer_arranque.ficha" {
		t.Fatal("vencida", h, k)
	}
	// reabrir (reinicio del núcleo) conserva el mismo código
	q, err := Abrir(d, r.ahora, false)
	if err != nil || !q.Pendiente() {
		t.Fatal(err)
	}
	if _, _, err := q.Reclamar(c); err != nil {
		t.Fatal("el mismo código sigue", err)
	}
	r.pasa(24 * time.Hour)
	if h, k := codigo(func() error { _, _, err := q.Reclamar(c); return err }()); h != 401 || k != "error.primer_arranque.vencido" {
		t.Fatal("vence a las 24 h", h, k)
	}
}

func TestReclamarTope(t *testing.T) {
	p, r, c, _ := nuevo(t)
	for range 4 {
		p.Reclamar("ZZZZZZZZ")
	}
	if _, _, err := p.Reclamar("ZZZZZZZZ"); err == nil {
		t.Fatal()
	}
	_, _, err := p.Reclamar(c)
	h, k := codigo(err)
	if h != 429 || k != "error.primer_arranque.tope" {
		t.Fatal("5 fallos bloquean, también al bueno", h, k)
	}
	if s := Espera(err); s != 15*60 {
		t.Fatal("Retry-After", s)
	}
	r.pasa(10 * time.Minute)
	if s := Espera(func() error { _, _, err := p.Reclamar(c); return err }()); s != 5*60 {
		t.Fatal(s)
	}
	r.pasa(5 * time.Minute)
	if _, _, err := p.Reclamar(c); err != nil {
		t.Fatal("pasado el bloqueo vuelve", err)
	}
}

func TestTerminarUnaVez(t *testing.T) {
	p, r, c, d := nuevo(t)
	f, _, _ := p.Reclamar(c)
	if err := p.Terminar(f); err != nil {
		t.Fatal(err)
	}
	if p.Pendiente() {
		t.Fatal("ya se hizo")
	}
	if _, err := os.Stat(filepath.Join(d, ArchivoCodigo)); !os.IsNotExist(err) {
		t.Fatal("el código se borra al terminar", err)
	}
	for _, err := range []error{p.Terminar(f), p.Validar(f), func() error { _, _, err := p.Reclamar(c); return err }()} {
		if h, k := codigo(err); h != 404 || k != "error.primer_arranque.hecho" {
			t.Fatal(h, k)
		}
	}
	if q, _ := Abrir(d, r.ahora, false); q.Pendiente() {
		t.Fatal("terminado sobrevive al reinicio")
	}
	// una instalación que ya tiene admin (creado por la CLI) no tiene asistente
	if q, _ := Abrir(t.TempDir(), r.ahora, true); q.Pendiente() {
		t.Fatal("con admin no hay asistente")
	}
}
