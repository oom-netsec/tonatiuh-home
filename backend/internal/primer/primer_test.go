package primer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	if _, _, err := p.Reclamar("XXXXXXXX", "192.0.2.9"); err == nil {
		t.Fatal("código malo")
	} else if h, k := codigo(err); h != 401 || k != "error.primer_arranque.codigo" {
		t.Fatal(h, k)
	}
	f, vence, err := p.Reclamar(strings.ToLower(c), "192.0.2.9") // se escribe como sea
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
	if _, _, err := q.Reclamar(c, "192.0.2.9"); err != nil {
		t.Fatal("el mismo código sigue", err)
	}
	r.pasa(24 * time.Hour)
	if h, k := codigo(func() error { _, _, err := q.Reclamar(c, "192.0.2.9"); return err }()); h != 401 || k != "error.primer_arranque.vencido" {
		t.Fatal("vence a las 24 h", h, k)
	}
}

func TestReclamarTope(t *testing.T) {
	p, r, c, _ := nuevo(t)
	for range 4 {
		p.Reclamar("ZZZZZZZZ", "192.0.2.9")
	}
	if _, _, err := p.Reclamar("ZZZZZZZZ", "192.0.2.9"); err == nil {
		t.Fatal()
	}
	_, _, err := p.Reclamar(c, "192.0.2.9")
	h, k := codigo(err)
	if h != 429 || k != "error.primer_arranque.tope" {
		t.Fatal("5 fallos bloquean, también al bueno", h, k)
	}
	if s := Espera(err); s != 15*60 {
		t.Fatal("Retry-After", s)
	}
	r.pasa(10 * time.Minute)
	if s := Espera(func() error { _, _, err := p.Reclamar(c, "192.0.2.9"); return err }()); s != 5*60 {
		t.Fatal(s)
	}
	r.pasa(5 * time.Minute)
	if _, _, err := p.Reclamar(c, "192.0.2.9"); err != nil {
		t.Fatal("pasado el bloqueo vuelve", err)
	}
}

func TestTerminarUnaVez(t *testing.T) {
	p, r, c, d := nuevo(t)
	f, _, _ := p.Reclamar(c, "192.0.2.9")
	if err := p.Terminar(f); err != nil {
		t.Fatal(err)
	}
	if p.Pendiente() {
		t.Fatal("ya se hizo")
	}
	if _, err := os.Stat(filepath.Join(d, ArchivoCodigo)); !os.IsNotExist(err) {
		t.Fatal("el código se borra al terminar", err)
	}
	for _, err := range []error{p.Terminar(f), p.Validar(f), func() error { _, _, err := p.Reclamar(c, "192.0.2.9"); return err }()} {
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

// #3: el código se gasta de verdad: de dos que reclaman a la vez con el bueno, uno solo recibe ficha.
func TestReclamarUnaVez(t *testing.T) {
	p, r, c, _ := nuevo(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	fichas, fallos := 0, 0
	for range 2 {
		wg.Go(func() {
			_, _, err := p.Reclamar(c, "192.0.2.9")
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				fichas++
			} else if h, _ := codigo(err); h == 401 {
				fallos++
			}
		})
	}
	wg.Wait()
	if fichas != 1 || fallos != 1 {
		t.Fatal(fichas, fallos)
	}
	r.pasa(31 * time.Minute) // la ficha venció sin terminar: el código vuelve a servir, o el asistente quedaría atascado
	if _, _, err := p.Reclamar(c, "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
}

// Hacer va bajo candado de principio a fin: la ficha se valida, se hace lo de adentro y se gasta sin que otro se cuele.
func TestHacerBajoCandado(t *testing.T) {
	p, _, c, _ := nuevo(t)
	f, _, _ := p.Reclamar(c, "192.0.2.9")
	if err := p.Hacer(f, func() error { return errors.New("falló el disco") }); err == nil || !p.Pendiente() {
		t.Fatal("si falla lo de adentro, la ficha sigue valiendo")
	}
	adentro := make(chan struct{})
	sigue := make(chan struct{})
	go p.Hacer(f, func() error { close(adentro); <-sigue; return nil })
	<-adentro
	listo := make(chan error)
	go func() { listo <- p.Validar(f) }()
	select {
	case <-listo:
		t.Fatal("se coló a la mitad")
	case <-time.After(50 * time.Millisecond):
	}
	close(sigue)
	if h, _ := codigo(<-listo); h != 404 {
		t.Fatal("ya terminado", h)
	}
}

// Mutante: un acierto pone en cero los fallos (si no, 4 de antes y 1 después bloquearían).
func TestAciertoReiniciaFallos(t *testing.T) {
	p, r, c, _ := nuevo(t)
	for range 4 {
		p.Reclamar("ZZZZZZZZ", "192.0.2.9")
	}
	if _, _, err := p.Reclamar(c, "192.0.2.9"); err != nil {
		t.Fatal(err)
	}
	r.pasa(31 * time.Minute)
	p.Reclamar("ZZZZZZZZ", "192.0.2.9")
	if _, _, err := p.Reclamar(c, "192.0.2.9"); err != nil {
		t.Fatal("los fallos de antes del acierto ya no cuentan", err)
	}
}

// #12: muestreo uniforme: en muchos códigos sale todo el alfabeto.
func TestCodigoUsaTodoElAlfabeto(t *testing.T) {
	vistos := map[rune]int{}
	for range 2000 {
		for _, x := range nuevoCodigo() {
			vistos[rune(x)]++
		}
	}
	if len(vistos) != len(alfabeto) {
		t.Fatal(len(vistos), vistos)
	}
}

// Reinicio con la cuenta admin ya creada y el PIN sin fijar: el asistente se reanuda con un código nuevo, y se sabe que es reanudación
// (no se crea otra cuenta).
func TestReabrirSinPIN(t *testing.T) {
	p, r, c, d := nuevo(t)
	f, _, _ := p.Reclamar(c, "192.0.2.9")
	if err := p.Terminar(f); err != nil {
		t.Fatal(err)
	}
	q, err := Abrir(d, r.ahora, true) // reinicio: hay admin
	if err != nil || q.Pendiente() || q.Reanudado() {
		t.Fatal(err)
	}
	if err := q.Revisar(func() (bool, error) { return true, nil }); err != nil { // el ejecutor dijo que no hay PIN
		t.Fatal(err)
	}
	if !q.Pendiente() || !q.Reanudado() {
		t.Fatal("se reanuda")
	}
	b, err := os.ReadFile(filepath.Join(d, ArchivoCodigo))
	nuevoC := strings.TrimSpace(string(b))
	if err != nil || len(nuevoC) != 8 || nuevoC == c {
		t.Fatal("con un código nuevo", nuevoC, err)
	}
	if _, _, err := q.Reclamar(c, "192.0.2.9"); err == nil {
		t.Fatal("el código viejo ya no sirve")
	}
	if z, _ := Abrir(d, r.ahora, true); !z.Pendiente() || !z.Reanudado() {
		t.Fatal("reanudado sobrevive a otro reinicio")
	}
	g, _, err := q.Reclamar(nuevoC, "192.0.2.9")
	if err != nil || q.Terminar(g) != nil || q.Pendiente() {
		t.Fatal(err)
	}
	if err := q.Revisar(func() (bool, error) { return true, nil }); err != nil || !q.Pendiente() {
		t.Fatal("se puede volver a reanudar si otra vez falta el PIN")
	}
}

// Audit 0.3: any device on the LAN could lock the first run for everyone with 5 wrong codes every 15 min. Now each origin has its
// own limit; the global one is much higher (with 31⁸ codes, 100 tries in 15 min don't get anywhere) and the owner, from another
// address, gets in.
func TestReclamarTopePorOrigen(t *testing.T) {
	p, _, c, _ := nuevo(t)
	for range 5 {
		p.Reclamar("ZZZZZZZZ", "192.0.2.66")
	}
	if h, k := codigo(func() error { _, _, err := p.Reclamar(c, "192.0.2.66"); return err }()); h != 429 || k != "error.primer_arranque.tope" {
		t.Fatal("the origin that failed is locked, also with the good code:", h, k)
	}
	if _, _, err := p.Reclamar(c, "192.0.2.9"); err != nil {
		t.Fatal("the owner, from another address, gets in:", err)
	}
	q, _, c2, _ := nuevo(t)
	for i := range fallosGlobal {
		q.Reclamar("ZZZZZZZZ", fmt.Sprintf("192.0.2.%d", 10+i%100)) // many addresses, a few tries each
	}
	if h, _ := codigo(func() error { _, _, err := q.Reclamar(c2, "198.51.100.1"); return err }()); h != 429 {
		t.Fatal("past the global limit everyone waits:", h)
	}
}
