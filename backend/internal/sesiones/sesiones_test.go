package sesiones

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/migraciones"
)

var ctx = context.Background()

type reloj struct {
	mu sync.Mutex
	t  time.Time
}

func (r *reloj) ahora() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *reloj) pasa(d time.Duration) {
	r.mu.Lock()
	r.t = r.t.Add(d)
	r.mu.Unlock()
}

const clave = "una contraseña larga"

func nuevo(t *testing.T) (*Servicio, *reloj, *bitacora.Bitacora) {
	t.Helper()
	r := &reloj{t: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)}
	b, err := base.Abrir(ctx, filepath.Join(t.TempDir(), "o.db"), migraciones.Operacion, r.ahora)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Cerrar() })
	bit := bitacora.Nueva(b, "", r.ahora)
	s, err := Nuevo(ctx, b, bit, r.ahora)
	if err != nil {
		t.Fatal(err)
	}
	p := clave
	if _, err := s.Crear(ctx, Datos{Usuario: "jefe", Nombre: "Jefe", Rol: Admin, Contrasena: &p}, "prueba", "local"); err != nil {
		t.Fatal(err)
	}
	return s, r, bit
}

func codigo(err error) int {
	if f := fallo.De(err); f != nil {
		return f.HTTP
	}
	return 0
}

func TestEntrarYVencer(t *testing.T) {
	s, r, _ := nuevo(t)
	ses, c, err := s.Entrar(ctx, " JEFE ", clave, "192.0.2.1", "iPad\x00\n")
	if err != nil || ses.Rol != Admin || ses.Usuario != "jefe" || len(c) < 40 || ses.Preferencias != deFabrica {
		t.Fatalf("%+v %v", ses, err)
	}
	if _, err := s.Validar(ctx, c+"x"); codigo(err) != 401 {
		t.Fatal("aceptó una cookie ajena")
	}
	for range 5 { // el uso la mantiene viva
		r.pasa(SinUso - time.Minute)
		if _, err := s.Validar(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	for range 3 { // mirar no es usar
		r.pasa(SinUso / 3)
		_, _ = s.Mirar(ctx, c)
	}
	if _, err := s.Validar(ctx, c); codigo(err) != 401 {
		t.Fatal("siguió viva sin uso")
	}
	_, c, _ = s.Entrar(ctx, "jefe", clave, "192.0.2.1", "")
	for range 61 { // ni con uso pasa de 30 días
		r.pasa(SinUso - time.Minute)
		_, err = s.Validar(ctx, c)
	}
	if codigo(err) != 401 {
		t.Fatal("pasó de 30 días")
	}
	if err := s.Podar(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Abiertas(ctx); len(a) != 0 {
		t.Fatalf("%v", a)
	}
}

func TestIntentos(t *testing.T) {
	s, r, bit := nuevo(t)
	for range 5 {
		if _, _, err := s.Entrar(ctx, "jefe", "mala", "192.0.2.1", ""); codigo(err) != 401 {
			t.Fatal(err)
		}
	}
	if _, _, err := s.Entrar(ctx, "jefe", clave, "192.0.2.1", ""); codigo(err) != 429 {
		t.Fatalf("no limitó: %v", err)
	}
	if _, _, err := s.Entrar(ctx, "jefe", clave, "192.0.2.2", ""); err != nil {
		t.Fatalf("otro aparato no debe quedar fuera: %v", err)
	}
	r.pasa(ventana)
	if _, _, err := s.Entrar(ctx, "jefe", clave, "192.0.2.1", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Entrar(ctx, "mi-contraseña-tecleada-mal", "x", "192.0.2.3", ""); codigo(err) != 401 {
		t.Fatal(err)
	}
	p, _ := bit.Pagina(ctx, 0, 100)
	for _, a := range p {
		if strings.Contains(a.Quien+a.Detalle, "tecleada") {
			t.Fatal("un nombre inexistente quedó en la bitácora")
		}
	}
	if p[0].OK || p[0].Que != "entrar" || p[0].Desde != "192.0.2.3" {
		t.Fatalf("%+v", p[0])
	}
}

func TestIntentosSimultaneos(t *testing.T) {
	s, _, _ := nuevo(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	cuenta := map[int]int{}
	for range 12 {
		wg.Go(func() {
			_, _, err := s.Entrar(ctx, "jefe", "mala", "192.0.2.1", "")
			mu.Lock()
			cuenta[codigo(err)]++
			mu.Unlock()
		})
	}
	wg.Wait()
	if cuenta[401] != 5 || cuenta[429] != 7 {
		t.Fatalf("%v", cuenta)
	}
}

func TestLimiteAcotado(t *testing.T) {
	r := &reloj{t: time.Unix(0, 0)}
	l := nuevoLimite(2, time.Minute, r.ahora)
	for i := range clavesMax * 2 {
		l.tomar(string(rune(i)))
	}
	if len(l.cuentas) > clavesMax {
		t.Fatal(len(l.cuentas))
	}
}

func TestCuentas(t *testing.T) {
	s, _, _ := nuevo(t)
	p := clave
	if _, err := s.Crear(ctx, Datos{Usuario: "jefe", Nombre: "x", Rol: Lector, Contrasena: &p}, "j", "x"); codigo(err) != 409 {
		t.Fatal(err)
	}
	corta := "corta"
	for _, d := range []Datos{{Usuario: "A", Nombre: "x", Rol: Lector, Contrasena: &p}, {Usuario: "ana", Nombre: " ", Rol: Lector, Contrasena: &p},
		{Usuario: "ana", Nombre: "x", Rol: Pared, Contrasena: &p}, {Usuario: "ana", Nombre: "x", Rol: Lector, Contrasena: &corta}, {Usuario: "ana", Nombre: "x", Rol: Lector}} {
		if _, err := s.Crear(ctx, d, "j", "x"); codigo(err) != 400 {
			t.Fatalf("%+v %v", d, err)
		}
	}
	c, err := s.Crear(ctx, Datos{Usuario: "ana", Nombre: "Ana", Rol: Lector, Contrasena: &p}, "jefe", "x")
	if err != nil {
		t.Fatal(err)
	}
	_, cookie, err := s.Entrar(ctx, "ana", clave, "192.0.2.1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Editar(ctx, c.ID, Datos{Usuario: "ana", Nombre: "Anita", Rol: Lector}, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validar(ctx, cookie); err != nil {
		t.Fatal("cambiar el nombre no debe cerrar su sesión")
	}
	no := false
	if _, err := s.Editar(ctx, c.ID, Datos{Usuario: "ana", Nombre: "Ana", Rol: Lector, Activo: &no}, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validar(ctx, cookie); codigo(err) != 401 {
		t.Fatal("desactivada y sigue dentro")
	}
	if _, _, err := s.Entrar(ctx, "ana", clave, "192.0.2.1", ""); codigo(err) != 401 {
		t.Fatal("desactivada y entró")
	}
	todas, _ := s.Cuentas(ctx)
	var jefe string
	for _, x := range todas {
		if x.Usuario == "jefe" {
			jefe = x.ID
		}
	}
	if err := s.Borrar(ctx, jefe, "jefe", "x"); codigo(err) != 409 {
		t.Fatalf("dejó sin administradores: %v", err)
	}
	if _, err := s.Editar(ctx, jefe, Datos{Usuario: "jefe", Nombre: "J", Rol: Lector}, "jefe", "x"); codigo(err) != 409 {
		t.Fatalf("dejó sin administradores: %v", err)
	}
	if err := s.Borrar(ctx, c.ID, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.Borrar(ctx, c.ID, "jefe", "x"); codigo(err) != 404 {
		t.Fatal(err)
	}
}

func TestPared(t *testing.T) {
	s, r, bit := nuevo(t)
	l, secreto, err := s.CrearLlave(ctx, "Sala", "", "jefe", "x")
	if err != nil {
		t.Fatal(err)
	}
	ses, cookie, err := s.EntrarPared(ctx, secreto, "192.0.2.8", "Chromium")
	if err != nil || ses.Rol != Pared {
		t.Fatalf("%+v %v", ses, err)
	}
	if p, err := s.GuardarPreferencias(ctx, ses, Preferencias{Tema: "marfil", Nivel: "base"}); err != nil || p.Idioma != "es" {
		t.Fatal(err)
	}
	if ses, _ = s.Validar(ctx, cookie); ses.Preferencias.Tema != "marfil" {
		t.Fatalf("%+v", ses)
	}
	for range 80 { // en uso no tiene vida máxima
		r.pasa(SinUso - time.Minute)
		if ses, err = s.Validar(ctx, cookie); err != nil || !ses.Expira.Equal(r.ahora().Add(SinUso)) {
			t.Fatal("la pared se cerró a los 30 días", ses.Expira, err)
		}
	}
	if err := s.Podar(ctx); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.Abiertas(ctx); len(a) != 1 {
		t.Fatalf("la poda o la lista perdió la pared: %v", a)
	}
	if err := s.RevocarLlave(ctx, l.ID, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validar(ctx, cookie); codigo(err) != 401 {
		t.Fatal("revocada y sigue dentro")
	}
	if _, _, err := s.EntrarPared(ctx, secreto, "192.0.2.8", ""); codigo(err) != 401 {
		t.Fatal("revocada y entró")
	}
	if err := s.RevocarLlave(ctx, l.ID, "jefe", "x"); codigo(err) != 404 {
		t.Fatal(err)
	}
	p, _ := bit.Pagina(ctx, 0, 100)
	n := 0
	for _, x := range p {
		if strings.HasSuffix(x.Que, "llave de pared") {
			n++
			if x.Objeto == nil || *x.Objeto != "Sala" {
				t.Errorf("%s: objeto %+v", x.Que, x)
			}
		}
	}
	if n != 2 {
		t.Errorf("%d renglones de llaves, se esperaban crear y revocar", n)
	}
}

func TestCerrarYSalir(t *testing.T) {
	s, _, _ := nuevo(t)
	a, ca, _ := s.Entrar(ctx, "jefe", clave, "192.0.2.1", "uno")
	_, cb, _ := s.Entrar(ctx, "jefe", clave, "192.0.2.2", "dos")
	ab, _ := s.Abiertas(ctx)
	if len(ab) != 2 {
		t.Fatal(ab)
	}
	for _, x := range ab {
		if x.Aparato == "dos" {
			if err := s.Cerrar(ctx, x.ID, "jefe", "x"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.Validar(ctx, cb); codigo(err) != 401 {
		t.Fatal("cerrada y sigue")
	}
	if err := s.Salir(ctx, a, "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validar(ctx, ca); codigo(err) != 401 {
		t.Fatal("salió y sigue")
	}
}

func TestCambiarContrasenaNoDejaSesionesNuevasConLaVieja(t *testing.T) {
	s, _, _ := nuevo(t)
	todas, _ := s.Cuentas(ctx)
	otra := "otra contraseña larga"
	var wg sync.WaitGroup
	for range 4 {
		var g string
		wg.Go(func() { _, g, _ = s.Entrar(ctx, "jefe", clave, "192.0.2.1", "") })
		if _, err := s.Editar(ctx, todas[0].ID, Datos{Usuario: "jefe", Nombre: "J", Rol: Admin, Contrasena: &otra}, "jefe", "x"); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		if g != "" {
			if _, err := s.Validar(ctx, g); err == nil {
				t.Fatal("quedó viva una sesión abierta con la contraseña vieja")
			}
		}
		p := clave
		s.Editar(ctx, todas[0].ID, Datos{Usuario: "jefe", Nombre: "J", Rol: Admin, Contrasena: &p}, "jefe", "x")
	}
}

func TestCortarLaConexionNoBorraElRastro(t *testing.T) {
	s, _, bit := nuevo(t)
	c, cortar := context.WithCancel(ctx)
	turno <- struct{}{} // el cálculo espera: da tiempo de cortar
	fin := make(chan struct{})
	go func() { defer close(fin); s.Entrar(c, "jefe", "mala", "192.0.2.66", "") }()
	time.Sleep(50 * time.Millisecond)
	cortar()
	<-turno
	<-fin
	p, _ := bit.Pagina(ctx, 0, 1)
	if p[0].Desde != "192.0.2.66" || p[0].OK {
		t.Fatalf("%+v", p[0])
	}
}

func TestLlenarElLimiteNoPerdonaANadie(t *testing.T) {
	r := &reloj{t: time.Unix(1e9, 0)}
	l := nuevoLimite(2, time.Minute, r.ahora)
	l.tomar("castigado")
	l.tomar("castigado")
	r.pasa(time.Second)
	for i := range clavesMax {
		l.tomar(fmt.Sprint("ruido", i))
		if i%100 == 0 {
			l.tomar("castigado") // sigue intentando: cuenta como reciente
		}
	}
	if l.tomar("castigado") {
		t.Fatal("llenar los contadores perdonó a quien estaba bloqueado")
	}
	if len(l.cuentas) > clavesMax {
		t.Fatal(len(l.cuentas))
	}
}

func TestElDuenoEntraDesdeSuAparato(t *testing.T) {
	s, _, _ := nuevo(t)
	if _, _, err := s.Entrar(ctx, "jefe", clave, "192.0.2.50", "iPad"); err != nil {
		t.Fatal(err)
	}
	for i := range 40 { // alguien bloquea la cuenta desde otras IP
		s.Entrar(ctx, "jefe", "mala", fmt.Sprint("198.51.100.", i), "")
	}
	if _, _, err := s.Entrar(ctx, "jefe", clave, "198.51.100.200", ""); codigo(err) != 429 {
		t.Fatal("desde un aparato nuevo, la cuenta está bloqueada", err)
	}
	if _, _, err := s.Entrar(ctx, "jefe", clave, "192.0.2.50", "iPad"); err != nil {
		t.Fatal("el dueño quedó fuera de su propio aparato", err)
	}
	for range 5 {
		s.Entrar(ctx, "jefe", "mala", "192.0.2.50", "")
	}
	if _, _, err := s.Entrar(ctx, "jefe", clave, "192.0.2.50", ""); codigo(err) != 429 {
		t.Fatal("un aparato conocido también tiene su tope", err)
	}
}

func TestEsAdmin(t *testing.T) {
	s, _, _ := nuevo(t)
	p, no := clave, false
	alta := func(u, rol string) string {
		c, err := s.Crear(ctx, Datos{Usuario: u, Nombre: u, Rol: rol, Contrasena: &p}, "jefe", "x")
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	a, l := alta("otra", Admin), alta("lectora", Lector)
	ver := func(id string, quiero bool) {
		t.Helper()
		if si, err := s.EsAdmin(ctx, id); err != nil || si != quiero {
			t.Error(id, si, err)
		}
	}
	ver(a, true)
	ver(l, false)
	ver("otra", false) // por su id, no por su nombre
	ver("", false)
	if _, err := s.Editar(ctx, a, Datos{Usuario: "otra", Nombre: "x", Rol: Admin, Activo: &no}, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	ver(a, false)
}

// Mutación cuentas.go: cambiar solo la contraseña cierra las sesiones que ya estaban abiertas.
func TestCambiarContrasenaCierraLasSesiones(t *testing.T) {
	s, _, _ := nuevo(t)
	todas, _ := s.Cuentas(ctx)
	_, g, err := s.Entrar(ctx, "jefe", clave, "192.0.2.1", "")
	if err != nil {
		t.Fatal(err)
	}
	otra := "otra contraseña larga"
	if _, err := s.Editar(ctx, todas[0].ID, Datos{Usuario: todas[0].Usuario, Nombre: todas[0].Nombre, Rol: todas[0].Rol, Contrasena: &otra}, "jefe", "x"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Validar(ctx, g); codigo(err) != 401 {
		t.Fatal("la sesión de antes sigue viva", err)
	}
}

// B11 (1.16): las entradas buenas también tienen tope (cada una deja una sesión y un asiento, y gasta un Argon2), por cuenta y por
// llave; y una cuenta o llave no guarda más de maxSesiones vivas.
func TestEntradasBuenasConTope(t *testing.T) {
	s, r, _ := nuevo(t)
	var cookies []string
	n := 0
	for i := range 100 {
		_, c, err := s.Entrar(ctx, "jefe", clave, fmt.Sprintf("192.0.2.%d", i%200+1), "")
		if err == nil {
			n++
			cookies = append(cookies, c)
		} else if codigo(err) != 429 {
			t.Fatal(err)
		}
	}
	if n == 0 || n > 20 {
		t.Fatal("entradas buenas sin tope:", n)
	}
	_, secreto, err := s.CrearLlave(ctx, "Sala", "", "jefe", "x")
	if err != nil {
		t.Fatal(err)
	}
	m := 0
	for i := range 100 {
		if _, _, err := s.EntrarPared(ctx, secreto, fmt.Sprintf("192.0.2.%d", i%200+1), ""); err == nil {
			m++
		}
	}
	if m == 0 || m > 20 {
		t.Fatal("llave sin tope:", m)
	}
	r.pasa(ventana + time.Second)
	for i := range 20 {
		if _, c, err := s.Entrar(ctx, "jefe", clave, fmt.Sprintf("192.0.3.%d", i+1), ""); err == nil {
			cookies = append(cookies, c)
		}
	}
	var vivas int
	if err := s.b.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM sesiones WHERE usuario IS NOT NULL").Scan(&vivas); err != nil || vivas > maxSesiones {
		t.Fatal("sesiones vivas:", vivas, err)
	}
	if _, err := s.Validar(ctx, cookies[len(cookies)-1]); err != nil {
		t.Fatal("la más nueva sigue:", err)
	}
}

// Revisión de 1.16: cambiar el rol o desactivar la cuenta también cierra las sesiones que ya estaban abiertas.
func TestCambiarRolODesactivarCierraLasSesiones(t *testing.T) {
	for nombre, cambia := range map[string]func(*Datos){
		"rol":        func(d *Datos) { d.Rol = Lector },
		"desactivar": func(d *Datos) { no := false; d.Activo = &no },
	} {
		t.Run(nombre, func(t *testing.T) {
			s, _, _ := nuevo(t)
			p := clave
			c, err := s.Crear(ctx, Datos{Usuario: "otra", Nombre: "Otra", Rol: Admin, Contrasena: &p}, "jefe", "x")
			if err != nil {
				t.Fatal(err)
			}
			_, g, err := s.Entrar(ctx, "otra", clave, "192.0.2.1", "")
			if err != nil {
				t.Fatal(err)
			}
			d := Datos{Usuario: c.Usuario, Nombre: c.Nombre, Rol: c.Rol}
			cambia(&d)
			if _, err := s.Editar(ctx, c.ID, d, "jefe", "x"); err != nil {
				t.Fatal(err)
			}
			var n int
			if err := s.b.Lee().QueryRowContext(ctx, "SELECT COUNT(*) FROM sesiones WHERE usuario = ?", c.ID).Scan(&n); err != nil || n != 0 {
				t.Fatal("quedaron sesiones:", n, err)
			}
			if _, err := s.Validar(ctx, g); codigo(err) != 401 {
				t.Fatal(err)
			}
		})
	}
}

// Revisión de 1.16: con las entradas buenas de la cuenta llenas, se niega antes de calcular la contraseña: ni se compara (429, no 401)
// ni deja asiento de contraseña mala.
func TestCupoLlenoNiegaAntesDelArgon2(t *testing.T) {
	s, _, bit := nuevo(t)
	for i := range 20 {
		if _, _, err := s.Entrar(ctx, "jefe", clave, fmt.Sprintf("192.0.2.%d", i+1), ""); err != nil {
			t.Fatal(i, err)
		}
	}
	antes, _ := bit.Pagina(ctx, 0, 1000)
	if _, _, err := s.Entrar(ctx, "jefe", "otra contraseña", "192.0.2.99", ""); codigo(err) != 429 {
		t.Fatal(err)
	}
	if despues, _ := bit.Pagina(ctx, 0, 1000); len(despues) != len(antes) {
		t.Fatal("se comparó la contraseña")
	}
}
