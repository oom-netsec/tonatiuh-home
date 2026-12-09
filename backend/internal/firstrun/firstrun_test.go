package firstrun

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
)

type clock struct{ t time.Time }

func (r *clock) now() time.Time         { return r.t }
func (r *clock) passes(d time.Duration) { r.t = r.t.Add(d) }

func newer(t *testing.T) (*First, *clock, string, string) {
	t.Helper()
	d, r := t.TempDir(), &clock{time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)}
	p, err := Open(d, r.now, false)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(d, CodeFile))
	if err != nil {
		t.Fatal(err)
	}
	return p, r, strings.TrimSpace(string(b)), d
}

func code(err error) (int, string) {
	if f := fault.De(err); f != nil && f.Text != nil {
		return f.HTTP, f.Text.Key
	}
	return 0, ""
}

func TestClaimCode(t *testing.T) {
	p, r, c, d := newer(t)
	if len(c) != 8 || strings.ContainsAny(c, "0O1Il") {
		t.Fatalf("8 caracteres sin ambiguos: %q", c)
	}
	if i, _ := os.Stat(filepath.Join(d, CodeFile)); i.Mode().Perm() != 0o600 {
		t.Fatal("solo su dueño lo lee", i.Mode())
	}
	if saved, _ := os.ReadFile(filepath.Join(d, stateFile)); strings.Contains(string(saved), c) {
		t.Fatal("el estado guarda el hash, no el código")
	}
	if !p.Pending() {
		t.Fatal("recién instalado falta")
	}
	if _, _, err := p.Claim("XXXXXXXX", "192.0.2.9"); err == nil {
		t.Fatal("código malo")
	} else if h, k := code(err); h != 401 || k != "error.primer_arranque.codigo" {
		t.Fatal(h, k)
	}
	f, expires, err := p.Claim(strings.ToLower(c), "192.0.2.9") // se escribe como sea
	if err != nil || len(f) < 32 || !expires.Equal(r.t.Add(30*time.Minute)) {
		t.Fatal(f, expires, err)
	}
	if err := p.Validate("otra-" + f); err == nil {
		t.Fatal("ficha ajena")
	}
	if err := p.Validate(f); err != nil {
		t.Fatal(err)
	}
	r.passes(31 * time.Minute)
	if h, k := code(p.Validate(f)); h != 401 || k != "error.primer_arranque.ficha" {
		t.Fatal("vencida", h, k)
	}
	// reabrir (reinicio del núcleo) conserva el mismo código
	q, err := Open(d, r.now, false)
	if err != nil || !q.Pending() {
		t.Fatal(err)
	}
	if _, _, err := q.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal("el mismo código sigue", err)
	}
	r.passes(24 * time.Hour)
	if h, k := code(func() error { _, _, err := q.Claim(c, "192.0.2.9"); return err }()); h != 401 || k != "error.primer_arranque.vencido" {
		t.Fatal("vence a las 24 h", h, k)
	}
}

func TestClaimLimit(t *testing.T) {
	p, r, c, _ := newer(t)
	for range 4 {
		p.Claim("ZZZZZZZZ", "192.0.2.9")
	}
	if _, _, err := p.Claim("ZZZZZZZZ", "192.0.2.9"); err == nil {
		t.Fatal()
	}
	_, _, err := p.Claim(c, "192.0.2.9")
	h, k := code(err)
	if h != 429 || k != "error.primer_arranque.tope" {
		t.Fatal("5 fallos bloquean, también al bueno", h, k)
	}
	if s := Wait(err); s != 15*60 {
		t.Fatal("Retry-After", s)
	}
	r.passes(10 * time.Minute)
	if s := Wait(func() error { _, _, err := p.Claim(c, "192.0.2.9"); return err }()); s != 5*60 {
		t.Fatal(s)
	}
	r.passes(5 * time.Minute)
	if _, _, err := p.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal("pasado el bloqueo vuelve", err)
	}
}

func TestFinishATime(t *testing.T) {
	p, r, c, d := newer(t)
	f, _, _ := p.Claim(c, "192.0.2.9")
	if err := p.Finish(f); err != nil {
		t.Fatal(err)
	}
	if p.Pending() {
		t.Fatal("ya se hizo")
	}
	if _, err := os.Stat(filepath.Join(d, CodeFile)); !os.IsNotExist(err) {
		t.Fatal("el código se borra al terminar", err)
	}
	for _, err := range []error{p.Finish(f), p.Validate(f), func() error { _, _, err := p.Claim(c, "192.0.2.9"); return err }()} {
		if h, k := code(err); h != 404 || k != "error.primer_arranque.hecho" {
			t.Fatal(h, k)
		}
	}
	if q, _ := Open(d, r.now, false); q.Pending() {
		t.Fatal("terminado sobrevive al reinicio")
	}
	// una instalación que ya tiene admin (creado por la CLI) no tiene asistente
	if q, _ := Open(t.TempDir(), r.now, true); q.Pending() {
		t.Fatal("con admin no hay asistente")
	}
}

// #3: el código se gasta de verdad: de dos que reclaman a la vez con el bueno, uno solo recibe ficha.
func TestClaimATime(t *testing.T) {
	p, r, c, _ := newer(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	profiles, failures := 0, 0
	for range 2 {
		wg.Go(func() {
			_, _, err := p.Claim(c, "192.0.2.9")
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				profiles++
			} else if h, _ := code(err); h == 401 {
				failures++
			}
		})
	}
	wg.Wait()
	if profiles != 1 || failures != 1 {
		t.Fatal(profiles, failures)
	}
	r.passes(31 * time.Minute) // la ficha venció sin terminar: el código vuelve a servir, o el asistente quedaría atascado
	if _, _, err := p.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
}

// Hacer va bajo candado de principio a fin: la ficha se valida, se hace lo de adentro y se gasta sin que otro se cuele.
func TestLowDoLock(t *testing.T) {
	p, _, c, _ := newer(t)
	f, _, _ := p.Claim(c, "192.0.2.9")
	if err := p.Do(f, func() error { return errors.New("falló el disco") }); err == nil || !p.Pending() {
		t.Fatal("si falla lo de adentro, la ficha sigue valiendo")
	}
	inside := make(chan struct{})
	continues := make(chan struct{})
	go p.Do(f, func() error { close(inside); <-continues; return nil })
	<-inside
	ready := make(chan error)
	go func() { ready <- p.Validate(f) }()
	select {
	case <-ready:
		t.Fatal("se coló a la mitad")
	case <-time.After(50 * time.Millisecond):
	}
	close(continues)
	if h, _ := code(<-ready); h != 404 {
		t.Fatal("ya terminado", h)
	}
}

// Mutante: un acierto pone en cero los fallos (si no, 4 de antes y 1 después bloquearían).
func TestHitRestartsFailures(t *testing.T) {
	p, r, c, _ := newer(t)
	for range 4 {
		p.Claim("ZZZZZZZZ", "192.0.2.9")
	}
	if _, _, err := p.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	r.passes(31 * time.Minute)
	p.Claim("ZZZZZZZZ", "192.0.2.9")
	if _, _, err := p.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal("los fallos de antes del acierto ya no cuentan", err)
	}
}

// #12: muestreo uniforme: en muchos códigos sale todo el alfabeto.
func TestCodeUsesAllAlphabet(t *testing.T) {
	seen := map[rune]int{}
	for range 2000 {
		for _, x := range newCode() {
			seen[rune(x)]++
		}
	}
	if len(seen) != len(alphabet) {
		t.Fatal(len(seen), seen)
	}
}

// Reinicio con la cuenta admin ya creada y el PIN sin fijar: el asistente se reanuda con un código nuevo, y se sabe que es reanudación
// (no se crea otra cuenta).
func TestReopenWithoutPin(t *testing.T) {
	p, r, c, d := newer(t)
	f, _, _ := p.Claim(c, "192.0.2.9")
	if err := p.Finish(f); err != nil {
		t.Fatal(err)
	}
	q, err := Open(d, r.now, true) // reinicio: hay admin
	if err != nil || q.Pending() || q.Resumed() {
		t.Fatal(err)
	}
	if err := q.Review(func() (bool, error) { return true, nil }); err != nil { // el ejecutor dijo que no hay PIN
		t.Fatal(err)
	}
	if !q.Pending() || !q.Resumed() {
		t.Fatal("se reanuda")
	}
	b, err := os.ReadFile(filepath.Join(d, CodeFile))
	newC := strings.TrimSpace(string(b))
	if err != nil || len(newC) != 8 || newC == c {
		t.Fatal("con un código nuevo", newC, err)
	}
	if _, _, err := q.Claim(c, "192.0.2.9"); err == nil {
		t.Fatal("el código viejo ya no sirve")
	}
	if z, _ := Open(d, r.now, true); !z.Pending() || !z.Resumed() {
		t.Fatal("reanudado sobrevive a otro reinicio")
	}
	g, _, err := q.Claim(newC, "192.0.2.9")
	if err != nil || q.Finish(g) != nil || q.Pending() {
		t.Fatal(err)
	}
	if err := q.Review(func() (bool, error) { return true, nil }); err != nil || !q.Pending() {
		t.Fatal("se puede volver a reanudar si otra vez falta el PIN")
	}
}

// Audit 0.3: any device on the LAN could lock the first run for everyone with 5 wrong codes every 15 min. Now each origin has its
// own limit; the global one is much higher (with 31⁸ codes, 100 tries in 15 min don't get anywhere) and the owner, from another
// address, gets in.
func TestClaimLimitByOrigin(t *testing.T) {
	p, _, c, _ := newer(t)
	for range 5 {
		p.Claim("ZZZZZZZZ", "192.0.2.66")
	}
	if h, k := code(func() error { _, _, err := p.Claim(c, "192.0.2.66"); return err }()); h != 429 || k != "error.primer_arranque.tope" {
		t.Fatal("the origin that failed is locked, also with the good code:", h, k)
	}
	if _, _, err := p.Claim(c, "192.0.2.9"); err != nil {
		t.Fatal("the owner, from another address, gets in:", err)
	}
	q, _, c2, _ := newer(t)
	for i := range globalFailures {
		q.Claim("ZZZZZZZZ", fmt.Sprintf("192.0.2.%d", 10+i%100)) // many addresses, a few tries each
	}
	if h, _ := code(func() error { _, _, err := q.Claim(c2, "198.51.100.1"); return err }()); h != 429 {
		t.Fatal("past the global limit everyone waits:", h)
	}
}
