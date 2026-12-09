package sessions

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/migrations"
)

var ctx = context.Background()

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (r *clock) now() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *clock) passes(d time.Duration) {
	r.mu.Lock()
	r.t = r.t.Add(d)
	r.mu.Unlock()
}

const keyName = "una contraseña larga"

func newer(t *testing.T) (*Service, *clock, *auditlog.AuditLog) {
	t.Helper()
	r := &clock{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	b, err := db.Open(ctx, filepath.Join(t.TempDir(), "o.db"), migrations.Operations, r.now)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	bit := auditlog.New(b, "", r.now)
	s, err := New(ctx, b, bit, r.now)
	if err != nil {
		t.Fatal(err)
	}
	p := keyName
	if _, err := s.Create(ctx, Data{User: "jefe", Name: "Jefe", Role: Admin, Password: &p}, "prueba", "local"); err != nil {
		t.Fatal(err)
	}
	return s, r, bit
}

func code(err error) int {
	if f := fault.De(err); f != nil {
		return f.HTTP
	}
	return 0
}

func TestLoginAndExpire(t *testing.T) {
	s, r, _ := newer(t)
	ses, c, err := s.Login(ctx, " JEFE ", keyName, "192.0.2.1", "iPad\x00\n")
	if err != nil || ses.Role != Admin || ses.User != "jefe" || len(c) < 40 || ses.Preferences != factoryDefault {
		t.Fatalf("%+v %v", ses, err)
	}
	if _, err := s.Validate(ctx, c+"x"); code(err) != 401 {
		t.Fatal("aceptó una cookie ajena")
	}
	for range 5 { // el uso la mantiene viva
		r.passes(NoUse - time.Minute)
		if _, err := s.Validate(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 { // mirar no es usar
		r.passes(NoUse / 3)
		_, _ = s.Watch(ctx, c)
	}
	if _, err := s.Validate(ctx, c); code(err) != 401 {
		t.Fatal("siguió viva sin uso")
	}
	_, c, _ = s.Login(ctx, "jefe", keyName, "192.0.2.1", "")
	for range 61 { // ni con uso pasa de 30 días
		r.passes(NoUse - time.Minute)
		_, err = s.Validate(ctx, c)
	}
	if code(err) != 401 {
		t.Fatal("pasó de 30 días")
	}
	if err := s.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Open(ctx); len(a) != 0 {
		t.Fatalf("%v", a)
	}
}

func TestAttempts(t *testing.T) {
	s, r, bit := newer(t)
	for range 5 {
		if _, _, err := s.Login(ctx, "jefe", "mala", "192.0.2.1", ""); code(err) != 401 {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Login(ctx, "jefe", keyName, "192.0.2.1", ""); code(err) != 429 {
		t.Fatalf("no limitó: %v", err)
	}
	if _, _, err := s.Login(ctx, "jefe", keyName, "192.0.2.2", ""); err != nil {
		t.Fatalf("otro aparato no debe quedar fuera: %v", err)
	}
	r.passes(window)
	if _, _, err := s.Login(ctx, "jefe", keyName, "192.0.2.1", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Login(ctx, "mi-contraseña-tecleada-mal", "x", "192.0.2.3", ""); code(err) != 401 {
		t.Fatal(err)
	}
	p, _ := bit.Page(ctx, 0, 100)
	for _, a := range p {
		if strings.Contains(a.Who+a.Detail, "tecleada") {
			t.Fatal("un nombre inexistente quedó en la bitácora")
		}
	}
	if p[0].OK || p[0].What != "entrar" || p[0].Since != "192.0.2.3" {
		t.Fatalf("%+v", p[0])
	}
}

func TestConcurrentAttempts(t *testing.T) {
	s, _, _ := newer(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	account := map[int]int{}
	for range 12 {
		wg.Go(func() {
			_, _, err := s.Login(ctx, "jefe", "mala", "192.0.2.1", "")
			mu.Lock()
			account[code(err)]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if account[401] != 5 || account[429] != 7 {
		t.Fatalf("%v", account)
	}
}

func TestBoundedLimit(t *testing.T) {
	r := &clock{t: time.Unix(0, 0)}
	l := newLimit(2, time.Minute, r.now)
	for i := range maxKeys * 2 {
		l.take(string(rune(i)))
	}
	if len(l.accounts) > maxKeys {
		t.Fatal(len(l.accounts))
	}
}

func TestAccounts(t *testing.T) {
	s, _, _ := newer(t)
	p := keyName
	if _, err := s.Create(ctx, Data{User: "jefe", Name: "x", Role: Viewer, Password: &p}, "j", "x"); code(err) != 409 {
		t.Fatal(err)
	}
	cuts := "corta"
	for _, d := range []Data{{User: "A", Name: "x", Role: Viewer, Password: &p}, {User: "ana", Name: " ", Role: Viewer, Password: &p},
		{User: "ana", Name: "x", Role: Wall, Password: &p}, {User: "ana", Name: "x", Role: Viewer, Password: &cuts}, {User: "ana", Name: "x", Role: Viewer}} {
		if _, err := s.Create(ctx, d, "j", "x"); code(err) != 400 {
			t.Fatalf("%+v %v", d, err)
		}
	}
	c, err := s.Create(ctx, Data{User: "ana", Name: "Ana", Role: Viewer, Password: &p}, "jefe", "x")
	if err != nil {
		t.Fatal(err)
	}
	_, cookie, err := s.Login(ctx, "ana", keyName, "192.0.2.1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Edit(ctx, c.ID, Data{User: "ana", Name: "Anita", Role: Viewer}, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validate(ctx, cookie); err != nil {
		t.Fatal("cambiar el nombre no debe cerrar su sesión")
	}
	not := false
	if _, err := s.Edit(ctx, c.ID, Data{User: "ana", Name: "Ana", Role: Viewer, Active: &not}, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validate(ctx, cookie); code(err) != 401 {
		t.Fatal("desactivada y sigue dentro")
	}
	if _, _, err := s.Login(ctx, "ana", keyName, "192.0.2.1", ""); code(err) != 401 {
		t.Fatal("desactivada y entró")
	}
	all, _ := s.Accounts(ctx)
	var boss string
	for _, x := range all {
		if x.User == "jefe" {
			boss = x.ID
		}
	}
	if err := s.Delete(ctx, boss, "jefe", "x"); code(err) != 409 {
		t.Fatalf("dejó sin administradores: %v", err)
	}
	if _, err := s.Edit(ctx, boss, Data{User: "jefe", Name: "J", Role: Viewer}, "jefe", "x"); code(err) != 409 {
		t.Fatalf("dejó sin administradores: %v", err)
	}
	if err := s.Delete(ctx, c.ID, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(ctx, c.ID, "jefe", "x"); code(err) != 404 {
		t.Fatal(err)
	}
}

func TestWall(t *testing.T) {
	s, r, bit := newer(t)
	l, secret, err := s.CreateKey(ctx, "Sala", "", "jefe", "x")
	if err != nil {
		t.Fatal(err)
	}
	ses, cookie, err := s.WallLogin(ctx, secret, "192.0.2.8", "Chromium")
	if err != nil || ses.Role != Wall {
		t.Fatalf("%+v %v", ses, err)
	}
	if p, err := s.SavePreferences(ctx, ses, Preferences{Topic: "marfil", Level: "base"}); err != nil || p.Language != "en" { // en, the default since 0.3
		t.Fatal(err)
	}
	if ses, _ = s.Validate(ctx, cookie); ses.Preferences.Topic != "marfil" {
		t.Fatalf("%+v", ses)
	}
	for range 80 { // en uso no tiene vida máxima
		r.passes(NoUse - time.Minute)
		if ses, err = s.Validate(ctx, cookie); err != nil || !ses.Expires.Equal(r.now().Add(NoUse)) {
			t.Fatal("la pared se cerró a los 30 días", ses.Expires, err)
		}
	}
	if err := s.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Open(ctx); len(a) != 1 {
		t.Fatalf("la poda o la lista perdió la pared: %v", a)
	}
	if err := s.RevokeKey(ctx, l.ID, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validate(ctx, cookie); code(err) != 401 {
		t.Fatal("revocada y sigue dentro")
	}
	if _, _, err := s.WallLogin(ctx, secret, "192.0.2.8", ""); code(err) != 401 {
		t.Fatal("revocada y entró")
	}
	if err := s.RevokeKey(ctx, l.ID, "jefe", "x"); code(err) != 404 {
		t.Fatal(err)
	}
	p, _ := bit.Page(ctx, 0, 100)
	n := 0
	for _, x := range p {
		if strings.HasSuffix(x.What, "llave de pared") {
			n++
			if x.Object == nil || *x.Object != "Sala" {
				t.Errorf("%s: objeto %+v", x.What, x)
			}
		}
	}
	if n != 2 {
		t.Errorf("%d renglones de llaves, se esperaban crear y revocar", n)
	}
}

func TestCloseAndLogout(t *testing.T) {
	s, _, _ := newer(t)
	a, ca, _ := s.Login(ctx, "jefe", keyName, "192.0.2.1", "uno")
	_, cb, _ := s.Login(ctx, "jefe", keyName, "192.0.2.2", "dos")
	ab, _ := s.Open(ctx)
	if len(ab) != 2 {
		t.Fatal(ab)
	}
	for _, x := range ab {
		if x.Device == "dos" {
			if err := s.Close(ctx, x.ID, "jefe", "x"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.Validate(ctx, cb); code(err) != 401 {
		t.Fatal("cerrada y sigue")
	}
	if err := s.Logout(ctx, a, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validate(ctx, ca); code(err) != 401 {
		t.Fatal("salió y sigue")
	}
}

func TestChangePasswordNotLeavesNewSessionsOldWith(t *testing.T) {
	s, _, _ := newer(t)
	all, _ := s.Accounts(ctx)
	other := "otra contraseña larga"
	var wg sync.WaitGroup
	for range 4 {
		var g string
		wg.Go(func() { _, g, _ = s.Login(ctx, "jefe", keyName, "192.0.2.1", "") })
		if _, err := s.Edit(ctx, all[0].ID, Data{User: "jefe", Name: "J", Role: Admin, Password: &other}, "jefe", "x"); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if g != "" {
			if _, err := s.Validate(ctx, g); err == nil {
				t.Fatal("quedó viva una sesión abierta con la contraseña vieja")
			}
		}
		p := keyName
		s.Edit(ctx, all[0].ID, Data{User: "jefe", Name: "J", Role: Admin, Password: &p}, "jefe", "x")
	}
}

func TestCutConnectionNotDeletesTrace(t *testing.T) {
	s, _, bit := newer(t)
	c, cut := context.WithCancel(ctx)
	turn <- struct{}{} // el cálculo espera: da tiempo de cortar
	end := make(chan struct{})
	go func() { defer close(end); s.Login(c, "jefe", "mala", "192.0.2.66", "") }()
	time.Sleep(50 * time.Millisecond)
	cut()
	<-turn
	<-end
	p, _ := bit.Page(ctx, 0, 1)
	if p[0].Since != "192.0.2.66" || p[0].OK {
		t.Fatalf("%+v", p[0])
	}
}

func TestFillLimitNotForgivesToNobody(t *testing.T) {
	r := &clock{t: time.Unix(1e9, 0)}
	l := newLimit(2, time.Minute, r.now)
	l.take("castigado")
	l.take("castigado")
	r.passes(time.Second)
	for i := range maxKeys {
		l.take(fmt.Sprint("ruido", i))
		if i%100 == 0 {
			l.take("castigado") // sigue intentando: cuenta como reciente
		}
	}
	if l.take("castigado") {
		t.Fatal("llenar los contadores perdonó a quien estaba bloqueado")
	}
	if len(l.accounts) > maxKeys {
		t.Fatal(len(l.accounts))
	}
}

func TestOwnerEntersSinceItsDevice(t *testing.T) {
	s, _, _ := newer(t)
	if _, _, err := s.Login(ctx, "jefe", keyName, "192.0.2.50", "iPad"); err != nil {
		t.Fatal(err)
	}
	for i := range 40 { // alguien bloquea la cuenta desde otras IP
		s.Login(ctx, "jefe", "mala", fmt.Sprint("198.51.100.", i), "")
	}
	if _, _, err := s.Login(ctx, "jefe", keyName, "198.51.100.200", ""); code(err) != 429 {
		t.Fatal("desde un aparato nuevo, la cuenta está bloqueada", err)
	}
	if _, _, err := s.Login(ctx, "jefe", keyName, "192.0.2.50", "iPad"); err != nil {
		t.Fatal("el dueño quedó fuera de su propio aparato", err)
	}
	for range 5 {
		s.Login(ctx, "jefe", "mala", "192.0.2.50", "")
	}
	if _, _, err := s.Login(ctx, "jefe", keyName, "192.0.2.50", ""); code(err) != 429 {
		t.Fatal("un aparato conocido también tiene su tope", err)
	}
}

func TestIsAdmin(t *testing.T) {
	s, _, _ := newer(t)
	p, not := keyName, false
	enroll := func(u, role string) string {
		c, err := s.Create(ctx, Data{User: u, Name: u, Role: role, Password: &p}, "jefe", "x")
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	a, l := enroll("otra", Admin), enroll("lectora", Viewer)
	view := func(id string, want bool) {
		t.Helper()
		if yes, err := s.IsAdmin(ctx, id); err != nil || yes != want {
			t.Error(id, yes, err)
		}
	}
	view(a, true)
	view(l, false)
	view("otra", false) // por su id, no por su nombre
	view("", false)
	if _, err := s.Edit(ctx, a, Data{User: "otra", Name: "x", Role: Admin, Active: &not}, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	view(a, false)
}

// Mutación cuentas.go: cambiar solo la contraseña cierra las sesiones que ya estaban abiertas.
func TestChangePasswordClosesSessions(t *testing.T) {
	s, _, _ := newer(t)
	all, _ := s.Accounts(ctx)
	_, g, err := s.Login(ctx, "jefe", keyName, "192.0.2.1", "")
	if err != nil {
		t.Fatal(err)
	}
	other := "otra contraseña larga"
	if _, err := s.Edit(ctx, all[0].ID, Data{User: all[0].User, Name: all[0].Name, Role: all[0].Role, Password: &other}, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validate(ctx, g); code(err) != 401 {
		t.Fatal("la sesión de antes sigue viva", err)
	}
}

// B11: las entradas buenas también tienen tope (cada una deja una sesión y un asiento, y gasta un Argon2), por cuenta y por
// llave; y una cuenta o llave no guarda más de maxSesiones vivas.
func TestGoodEntriesWithLimit(t *testing.T) {
	s, r, _ := newer(t)
	var cookies []string
	n := 0
	for i := range 100 {
		_, c, err := s.Login(ctx, "jefe", keyName, fmt.Sprintf("192.0.2.%d", i%200+1), "")
		if err == nil {
			n++
			cookies = append(cookies, c)
		} else if code(err) != 429 {
			t.Fatal(err)
		}
	}
	if n == 0 || n > 20 {
		t.Fatal("entradas buenas sin tope:", n)
	}
	_, secret, err := s.CreateKey(ctx, "Sala", "", "jefe", "x")
	if err != nil {
		t.Fatal(err)
	}
	m := 0
	for i := range 100 {
		if _, _, err := s.WallLogin(ctx, secret, fmt.Sprintf("192.0.2.%d", i%200+1), ""); err == nil {
			m++
		}
	}
	if m == 0 || m > 20 {
		t.Fatal("llave sin tope:", m)
	}
	r.passes(window + time.Second)
	for i := range 20 {
		if _, c, err := s.Login(ctx, "jefe", keyName, fmt.Sprintf("192.0.3.%d", i+1), ""); err == nil {
			cookies = append(cookies, c)
		}
	}
	var active int
	if err := s.b.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM sesiones WHERE usuario IS NOT NULL").Scan(&active); err != nil || active > maxSessions {
		t.Fatal("sesiones vivas:", active, err)
	}
	if _, err := s.Validate(ctx, cookies[len(cookies)-1]); err != nil {
		t.Fatal("la más nueva sigue:", err)
	}
}

// Cambiar el rol o desactivar la cuenta también cierra las sesiones que ya estaban abiertas.
func TestChangeRoleOrDisableClosesSessions(t *testing.T) {
	for name, changes := range map[string]func(*Data){
		"rol":        func(d *Data) { d.Role = Viewer },
		"desactivar": func(d *Data) { not := false; d.Active = &not },
	} {
		t.Run(name, func(t *testing.T) {
			s, _, _ := newer(t)
			p := keyName
			c, err := s.Create(ctx, Data{User: "otra", Name: "Otra", Role: Admin, Password: &p}, "jefe", "x")
			if err != nil {
				t.Fatal(err)
			}
			_, g, err := s.Login(ctx, "otra", keyName, "192.0.2.1", "")
			if err != nil {
				t.Fatal(err)
			}
			d := Data{User: c.User, Name: c.Name, Role: c.Role}
			changes(&d)
			if _, err := s.Edit(ctx, c.ID, d, "jefe", "x"); err != nil {
				t.Fatal(err)
			}
			var n int
			if err := s.b.Reads().QueryRowContext(ctx, "SELECT COUNT(*) FROM sesiones WHERE usuario = ?", c.ID).Scan(&n); err != nil || n != 0 {
				t.Fatal("quedaron sesiones:", n, err)
			}
			if _, err := s.Validate(ctx, g); code(err) != 401 {
				t.Fatal(err)
			}
		})
	}
}

// Con las entradas buenas de la cuenta llenas, se niega antes de calcular la contraseña: ni se compara (429, no 401)
// ni deja asiento de contraseña mala.
func TestFullSlotDeniesBeforeArgon2(t *testing.T) {
	s, _, bit := newer(t)
	for i := range 20 {
		if _, _, err := s.Login(ctx, "jefe", keyName, fmt.Sprintf("192.0.2.%d", i+1), ""); err != nil {
			t.Fatal(i, err)
		}
	}
	before, _ := bit.Page(ctx, 0, 1000)
	if _, _, err := s.Login(ctx, "jefe", "otra contraseña", "192.0.2.99", ""); code(err) != 429 {
		t.Fatal(err)
	}
	if after, _ := bit.Page(ctx, 0, 1000); len(after) != len(before) {
		t.Fatal("se comparó la contraseña")
	}
}
