package ejecutor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/agenda"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/snmp"
)

// conReloj: el banco a las 2026-12-01 18:00 UTC, con la hora sincronizada.
func conReloj(t *testing.T) *banco {
	b := nuevoBanco(t)
	b.reloj.t = time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)
	b.a.perm.sinc = func() bool { return true }
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/8":{"bloquea":["vlan"]},"Gi0/7":{"bloquea":["apagar"]},"Gi0/9":{"aviso":"AP de la sala"},"Gi0/16":{"bloquea":["vlan"]}}`), 0o600)
	return b
}

// manana a las 4:00 de la casa son las 10:00 UTC.
func permiso(accion, puerto string) ordenes.PermisoNuevo {
	return ordenes.PermisoNuevo{PIN: pin, Permiso: ordenes.Permiso{ID: ids.Nuevo(), Accion: accion, Puerto: puerto, Cuando: agenda.Cuando{Tipo: "una", Fecha: "2026-12-02", Hora: "04:00"}, Zona: "Etc/GMT+6", Quien: "jefe", Origen: lan}}
}

var alasCuatro = time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)

func (b *banco) correrPermiso(id string, tocaba time.Time) (ordenes.Estado, error) {
	b.t.Helper()
	o := ordenes.Ocasion{ID: ids.Nuevo(), Tocaba: tocaba}
	if _, err := b.a.CorrerPermiso(ctx, id, o); err != nil {
		return ordenes.Estado{}, err
	}
	b.a.Esperar()
	return b.a.Estado(o.ID)
}

func TestPermitir(t *testing.T) {
	b := conReloj(t)
	for nombre, c := range map[string]struct {
		f    func(*ordenes.PermisoNuevo)
		http int
	}{
		"Gi0/8":           {func(p *ordenes.PermisoNuevo) { p.Puerto, p.Confirmado = "Gi0/8", true }, 403},
		"Gi0/7":           {func(p *ordenes.PermisoNuevo) { p.Puerto, p.Accion, p.Confirmado = "Gi0/7", "poe_prender", true }, 403},
		"algo bloqueado":  {func(p *ordenes.PermisoNuevo) { p.Puerto = "Gi0/16" }, 403},
		"aviso: apagar":   {func(p *ordenes.PermisoNuevo) { p.Puerto, p.Accion, p.Confirmado = "Gi0/9", "apagar", true }, 403},
		"aviso: vlan":     {func(p *ordenes.PermisoNuevo) { p.Puerto, p.Accion, p.Confirmado = "Gi0/9", "descripcion", true }, 403},
		"aviso sin leer":  {func(p *ordenes.PermisoNuevo) { p.Puerto = "Gi0/9" }, 428},
		"guardar":         {func(p *ordenes.PermisoNuevo) { p.Accion = "guardar" }, 400},
		"no existe":       {func(p *ordenes.PermisoNuevo) { p.Accion = "plan" }, 400},
		"PIN malo":        {func(p *ordenes.PermisoNuevo) { p.PIN = "000000" }, 401},
		"ya pasó":         {func(p *ordenes.PermisoNuevo) { p.Cuando.Fecha = "2026-12-01"; p.Cuando.Hora = "12:00" }, 400},
		"muy lejos":       {func(p *ordenes.PermisoNuevo) { p.Cuando.Fecha = "2028-01-01" }, 400},
		"sin hora":        {func(p *ordenes.PermisoNuevo) { p.Cuando.Hora = "" }, 400},
		"zona":            {func(p *ordenes.PermisoNuevo) { p.Zona = "Marte/Olimpo" }, 400},
		"de fuera":        {func(p *ordenes.PermisoNuevo) { p.Origen = "203.0.113.9" }, 403},
		"VLAN que no hay": {func(p *ordenes.PermisoNuevo) { p.Accion, p.Valor = "vlan", texto("77") }, 400},
		"sin reloj":       {func(p *ordenes.PermisoNuevo) { b.a.perm.sinc = func() bool { return false } }, 503},
	} {
		b.a.perm.sinc = func() bool { return true }
		p := permiso("bounce", "Gi0/5")
		c.f(&p)
		if _, err := b.a.Permitir(ctx, p); codigo(err) != c.http {
			t.Error(nombre, err)
		}
	}
	if l := b.a.Permisos(); len(l) != 0 || len(b.ag.Escrituras()) != 0 {
		t.Fatal(l)
	}
	b.a.perm.sinc = func() bool { return true }
	p := permiso("bounce", "Gi0/9")
	p.Confirmado = true
	if _, err := b.a.Permitir(ctx, p); err != nil {
		t.Fatal(err)
	}
	p.ID = ids.Nuevo()
	if _, err := b.a.Permitir(ctx, p); codigo(err) != 409 || fallo.De(err).Codigo != "igual" {
		t.Error(err)
	}
	d, _ := os.ReadFile(filepath.Join(b.dir, "programadas.json"))
	if i, _ := os.Stat(filepath.Join(b.dir, "programadas.json")); strings.Contains(string(d), pin) || i.Mode().Perm() != 0o600 {
		t.Error("el PIN quedó guardado, o los permisos", i.Mode())
	}
	for n := 1; n < maxPermisos; n++ {
		p := permiso("bounce", "Gi0/5")
		p.Cuando.Hora = fmt.Sprintf("05:%02d", n)
		if _, err := b.a.Permitir(ctx, p); err != nil {
			t.Fatal(n, err)
		}
	}
	p = permiso("bounce", "Gi0/5")
	if _, err := b.a.Permitir(ctx, p); codigo(err) != 409 || fallo.De(err).Codigo != "tope" {
		t.Error(err)
	}
	b.reiniciar()
	if len(b.a.Permisos()) != maxPermisos {
		t.Error("no sobreviven al reinicio")
	}
}

func TestCorrerPermiso(t *testing.T) {
	b := conReloj(t)
	p := permiso("bounce", "Gi0/5")
	if _, err := b.a.Permitir(ctx, p); err != nil {
		t.Fatal(err)
	}
	sin := func(que string, tocaba time.Time, http int) {
		t.Helper()
		if _, err := b.correrPermiso(p.ID, tocaba); codigo(err) != http || len(b.ag.Escrituras()) != 0 {
			t.Fatal(que, err, b.ag.Escrituras())
		}
	}
	sin("antes de su hora", alasCuatro, 409)
	b.reloj.t = alasCuatro.Add(-margenHora - time.Second)
	sin("todavía no", alasCuatro, 409)
	b.reloj.t = alasCuatro.Add(margenHora + time.Second)
	sin("ya pasó", alasCuatro, 409)
	b.reloj.t = alasCuatro.Add(2 * time.Second)
	sin("a otra hora", alasCuatro.Add(time.Second), 409)
	b.a.perm.sinc = func() bool { return false }
	sin("sin hora de fiar", alasCuatro, 409)
	b.a.perm.sinc = func() bool { return true }
	if _, err := b.correrPermiso(ids.Nuevo(), alasCuatro); codigo(err) != 404 {
		t.Fatal("sin permiso", err)
	}
	if e, err := b.correrPermiso(p.ID, alasCuatro); err != nil || e.Fase != ordenes.Hecha || e.Accion != "bounce" {
		t.Fatal(e, err)
	}
	if _, err := b.correrPermiso(p.ID, alasCuatro); codigo(err) != 404 || len(b.en(oidAdmin+"."+idx(5))) != 2 {
		t.Fatal("se corrió dos veces", err)
	}
}

// Semanal: cada ocasión una vez, aunque el servicio se reinicie o la hora regrese.
func TestCorrerSemanal(t *testing.T) {
	b := conReloj(t)
	p := permiso("bounce", "Gi0/5")
	p.Cuando = agenda.Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"miercoles"}}
	if _, err := b.a.Permitir(ctx, p); err != nil {
		t.Fatal(err)
	}
	for semana := range 2 {
		toca := alasCuatro.AddDate(0, 0, 7*semana)
		b.reloj.t = toca.Add(time.Second)
		if e, err := b.correrPermiso(p.ID, toca); err != nil || e.Fase != ordenes.Hecha {
			t.Fatal(e, err)
		}
		b.reiniciar()
		b.a.perm.sinc = func() bool { return true }
		if _, err := b.correrPermiso(p.ID, toca); codigo(err) != 409 {
			t.Fatal("otra vez tras reiniciar", err)
		}
	}
	b.reloj.t = alasCuatro.Add(time.Second) // la hora regresó una semana
	if _, err := b.correrPermiso(p.ID, alasCuatro); codigo(err) != 409 || len(b.en(oidAdmin+"."+idx(5))) != 4 {
		t.Fatal("la hora regresó y lo repitió", err)
	}
	if err := b.a.Quitar(p.ID); err != nil || len(b.a.Permisos()) != 0 {
		t.Fatal(err)
	}
	if err := b.a.Quitar(p.ID); err != nil {
		t.Fatal(err)
	}
}

// A su hora se revalida todo, y la ocasión se gasta igual.
func TestRevalidaALaHora(t *testing.T) {
	for nombre, c := range map[string]struct {
		accion string
		pasa   func(*banco)
		http   int
		clave  string
	}{
		"ahora protegido": {"bounce", func(b *banco) {
			os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/5":{"bloquea":["vlan"],"aviso":"x"}}`), 0o600)
		}, 403, "error.programada.puerto"},
		"ahora con aviso": {"bounce", func(b *banco) {
			os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/5":{"aviso":"AP"}}`), 0o600)
		}, 409, "programada.no.aviso"},
		"ahora en la lista": {"bounce", func(b *banco) {
			os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/5":{}}`), 0o600)
		}, 409, "programada.no.aviso"},
		"otro PIN":          {"bounce", func(b *banco) { b.otroPIN() }, 409, "programada.no.pin_cambio"},
		"índice que cambia": {"bounce", func(b *banco) { b.a.e = otroNombre{b.a.e, oidNombre + "." + idx(5)} }, 409, "programada.no.cambio"},
		"descripción ajena": {"descripcion", func(b *banco) { b.ag.Poner(oidAlias+"."+idx(5), "lo cambió otro") }, 409, "programada.no.cambio"},
		"lista dañada":      {"bounce", func(b *banco) { os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{`), 0o600) }, 503, "error.ejecutor.protegidos"},
		"otra descripción":  {"bounce", func(b *banco) { b.ag.Poner(oidAlias+"."+idx(5), "TV") }, 409, "programada.no.cambio"},
		"otro índice":       {"bounce", func(b *banco) { b.ag.Poner(oidNombre+"."+idx(5), "Gi0/6") }, 400, "error.accion.puerto_inexistente"},
		"ya está apagado":   {"apagar", func(b *banco) { b.ag.Poner(oidAdmin+"."+idx(5), 2) }, 409, "accion.no_aplica.ya_apagado"},
		"ya no da energía":  {"poe_apagar", func(b *banco) { b.ag.Poner(oidPoE+".1.5", 2) }, 409, "accion.no_aplica.poe_ya_apagado"},
		"ahora troncal":     {"vlan", func(b *banco) { b.ag.Poner(oidModo+"."+idx(5), 1) }, 400, "error.accion.troncal"},
		"sin PIN":           {"bounce", func(b *banco) { b.a.guardia.hash = nil }, 503, "error.ejecutor.sin_pin"},
		"el switch callado": {"bounce", func(b *banco) { b.ag.Mudo(true) }, 502, "error.switch.no_contesta"},
		"otra acción corre": {"bounce", func(b *banco) { b.a.turno.Lock() }, 409, "error.accion.ocupado"},
	} {
		t.Run(nombre, func(t *testing.T) {
			b := conReloj(t)
			p := permiso(c.accion, "Gi0/5")
			if c.accion == "vlan" {
				p.Valor = texto("10")
			} else if c.accion == "descripcion" {
				p.Valor = texto("nueva")
			}
			if _, err := b.a.Permitir(ctx, p); err != nil {
				t.Fatal(err)
			}
			b.reloj.t = alasCuatro.Add(time.Second)
			if _, err := b.a.Disponibles(ctx); err != nil { // lo recién visto tampoco vale
				t.Fatal(err)
			}
			c.pasa(b)
			if _, err := b.correrPermiso(p.ID, alasCuatro); codigo(err) != c.http || fallo.De(err).Texto.Clave != c.clave {
				t.Fatal(err)
			}
			b.ag.Mudo(false)
			if len(b.ag.Escrituras()) != 0 || len(b.a.Permisos()) != 0 {
				t.Fatal("escribió, o se puede repetir", b.ag.Escrituras(), b.a.Permisos())
			}
		})
	}
}

// Si no se puede anotar que se gastó, no se corre; y un archivo dañado no corre ni pierde nada.
func TestPermisosEnDisco(t *testing.T) {
	b := conReloj(t)
	p := permiso("bounce", "Gi0/5")
	if _, err := b.a.Permitir(ctx, p); err != nil {
		t.Fatal(err)
	}
	b.reloj.t = alasCuatro
	b.a.c.Diario = filepath.Join(b.dir, "no", "cabe")
	if _, err := b.correrPermiso(p.ID, alasCuatro); codigo(err) != 503 || len(b.ag.Escrituras()) != 0 || len(b.a.Permisos()) != 1 {
		t.Fatal(err)
	}
	ruta := filepath.Join(b.dir, "programadas.json")
	os.WriteFile(ruta, []byte(`[{"id":`), 0o600)
	b.reiniciar()
	b.a.perm.sinc = func() bool { return true }
	b.reloj.t = alasCuatro.Add(-time.Hour)
	if _, err := b.a.Permitir(ctx, permiso("bounce", "Gi0/5")); codigo(err) != 503 || fallo.De(err).Texto.Clave != "error.ejecutor.sin_anotar" {
		t.Fatal(err)
	}
	if err := b.a.Quitar(p.ID); codigo(err) != 503 {
		t.Fatal(err)
	}
	b.reloj.t = alasCuatro
	if _, err := b.correrPermiso(p.ID, alasCuatro); codigo(err) != 404 {
		t.Fatal(err)
	}
	if d, _ := os.ReadFile(ruta); string(d) != `[{"id":` {
		t.Error("pisó lo dañado")
	}
	b.bien(pedido{accion: "descripcion", valor: texto("x")}) // lo demás sigue
}

func TestProgramablesPorPuerto(t *testing.T) {
	b := conReloj(t)
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/8":{"bloquea":["vlan"]},"Gi0/7":{"bloquea":["apagar"]},"Gi0/9":{"aviso":"AP de la sala"},"Gi0/16":{"bloquea":["vlan"]}}`), 0o600)
	d, err := b.a.Disponibles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	de := map[string]string{}
	for _, x := range d {
		if x.Puerto != nil {
			de[*x.Puerto] = strings.Join(x.Programables, " ")
			if (x.NoProgramable == nil) != (len(x.Programables) > 0) {
				t.Error(*x.Puerto)
			}
		}
	}
	todas := slices.DeleteFunc(slices.Clone(ordenes.Acciones), func(a string) bool { return a == "guardar" })
	for p, quiero := range map[string]string{"Gi0/8": "", "Gi0/7": "", "Gi0/16": "", "Gi0/9": "bounce poe_reiniciar", "Gi0/5": strings.Join(todas, " ")} {
		if de[p] != quiero {
			t.Errorf("%s: %q", p, de[p])
		}
	}
	b.ag.Poner(oidAdmin+"."+idx(5), 2) // apagado hoy: mañana quizá no
	b.reloj.pasa(2 * vistaVigente)
	if d, _ = b.a.Disponibles(ctx); !slices.Contains(d[1].Programables, "apagar") {
		t.Error(d[1])
	}
}

// otroNombre: el índice cambia de puerto justo después de leer la lista.
type otroNombre struct {
	equipo
	oid string
}

func (o otroNombre) Leer(ctx context.Context, oid string) (snmp.Valor, error) {
	v, err := o.equipo.Leer(ctx, oid)
	if oid == o.oid {
		v.Texto = "Gi0/6"
	}
	return v, err
}

// otroPIN: el mismo archivo, con otra sal.
func (b *banco) otroPIN() {
	h, err := hashearCon("739164", []byte("fedcba9876543210"), 1000)
	if err != nil {
		b.t.Fatal(err)
	}
	ruta := filepath.Join(b.dir, "otro.env")
	if err := os.WriteFile(ruta, []byte("PIN_HASH="+h+"\n"), 0o600); err != nil {
		b.t.Fatal(err)
	}
	b.a.guardia = NuevaGuardia(ruta, b.reloj.ahora)
}

func TestCambiarElPINRevoca(t *testing.T) {
	b := conReloj(t)
	p := permiso("bounce", "Gi0/5")
	r, err := b.a.Permitir(ctx, p)
	if err != nil || r.Huella != "" || r.Revocado {
		t.Fatal(r, err)
	}
	antes := b.a.guardia
	b.otroPIN()
	if l := b.a.Permisos(); !l[0].Revocado || l[0].Huella != "" {
		t.Fatal(l)
	}
	b.a.perm.mu.Lock()
	b.a.revocar() // lo que hace al arrancar
	b.a.perm.mu.Unlock()
	b.a.guardia = antes // volver al de antes no lo revive
	b.reloj.t = alasCuatro
	if _, err := b.correrPermiso(p.ID, alasCuatro); codigo(err) != 409 || fallo.De(err).Texto.Clave != "programada.no.pin_cambio" || len(b.ag.Escrituras()) != 0 {
		t.Fatal(err)
	}
	// uno revocado no estorba al nuevo
	b = conReloj(t)
	if _, err := b.a.Permitir(ctx, permiso("bounce", "Gi0/5")); err != nil {
		t.Fatal(err)
	}
	b.a.perm.l[0].Revocado = true
	if _, err := b.a.Permitir(ctx, permiso("bounce", "Gi0/5")); err != nil {
		t.Fatal(err)
	}
	// al arrancar con otro PIN, quedan revocados en disco
	b.a.perm.l[1].Huella = "otra"
	if err := b.a.guardarPermisos(b.a.perm.l); err != nil {
		t.Fatal(err)
	}
	b.reiniciar()
	if !b.a.perm.l[1].Revocado {
		t.Fatal("no se revocó al arrancar")
	}
	if d, _ := os.ReadFile(filepath.Join(b.dir, "programadas.json")); strings.Count(string(d), `"revocado":true`) != 2 {
		t.Fatal(string(d))
	}
	// un archivo con el mismo id dos veces no se usa
	b.a.perm.l[1].ID = b.a.perm.l[0].ID
	if err := b.a.guardarPermisos(b.a.perm.l); err != nil {
		t.Fatal(err)
	}
	b.reiniciar()
	if b.a.perm.falla == nil || len(b.a.Permisos()) != 0 {
		t.Fatal("ids repetidos")
	}
}

// Lo que pone el ejecutor no lo dice quien pide, y un id no se usa dos veces.
func TestPermisoSinTrampas(t *testing.T) {
	b := conReloj(t)
	p := permiso("bounce", "Gi0/5")
	p.Creado, p.Ultima, p.EnLista, p.Aviso, p.Huella, p.Descripcion = time.Time{}, alasCuatro.AddDate(-1, 0, 0), true, "x", "y", "z"
	if _, err := b.a.Permitir(ctx, p); err != nil {
		t.Fatal(err)
	}
	if x := b.a.perm.l[0]; !x.Creado.Equal(b.reloj.t) || !x.Ultima.IsZero() || x.EnLista || x.Aviso != "" || x.Huella != b.a.guardia.Huella() || x.Descripcion == "z" {
		t.Fatalf("%+v", x)
	}
	p.Cuando.Hora = "05:00"
	if _, err := b.a.Permitir(ctx, p); codigo(err) != 409 {
		t.Fatal("el mismo id", err)
	}
	// una ocasión de antes de darse el permiso no es suya, aunque esté dentro del margen
	q := permiso("bounce", "Gi0/5")
	q.Cuando = agenda.Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"miercoles"}}
	b.reloj.t = alasCuatro.Add(time.Minute)
	if _, err := b.a.Permitir(ctx, q); err != nil {
		t.Fatal(err)
	}
	if _, err := b.correrPermiso(q.ID, alasCuatro); codigo(err) != 409 || len(b.ag.Escrituras()) != 0 {
		t.Fatal(err)
	}
	// bloqueado solo desde la VPN: tampoco
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/5":{"vpnBloquea":["apagar"]}}`), 0o600)
	q = permiso("bounce", "Gi0/5")
	q.Cuando.Fecha = "2026-12-05"
	if _, err := b.a.Permitir(ctx, q); codigo(err) != 403 {
		t.Fatal(err)
	}
}

// Aviso aceptado: si es el mismo se corre; si cambió, no.
func TestAvisoAceptado(t *testing.T) {
	for _, c := range []struct {
		despues string
		corre   bool
	}{{`{"Gi0/9":{"aviso":"AP de la sala"}}`, true}, {`{"Gi0/9":{"aviso":"AP y cámaras"}}`, false}, {`{"Gi0/9":{}}`, false}, {`{}`, false}} {
		b := conReloj(t)
		p := permiso("bounce", "Gi0/9")
		p.Confirmado = true
		if _, err := b.a.Permitir(ctx, p); err != nil {
			t.Fatal(err)
		}
		b.reloj.t = alasCuatro
		os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(c.despues), 0o600)
		e, err := b.correrPermiso(p.ID, alasCuatro)
		if c.corre && (err != nil || e.Fase != ordenes.Hecha) || !c.corre && (codigo(err) != 409 || len(b.ag.Escrituras()) != 0) {
			t.Error(c.despues, e, err)
		}
	}
	b := conReloj(t) // en la lista, sin aviso: lo mismo que con aviso, sin «Entiendo»
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/5":{}}`), 0o600)
	if _, err := b.a.Permitir(ctx, permiso("apagar", "Gi0/5")); codigo(err) != 403 {
		t.Error(err)
	}
	if _, err := b.a.Permitir(ctx, permiso("bounce", "Gi0/5")); err != nil {
		t.Error(err)
	}
}

// La descripción semanal no se estorba a sí misma.
func TestDescripcionSemanal(t *testing.T) {
	b := conReloj(t)
	p := permiso("descripcion", "Gi0/5")
	p.Valor = texto("de noche")
	p.Cuando = agenda.Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"miercoles"}}
	if _, err := b.a.Permitir(ctx, p); err != nil {
		t.Fatal(err)
	}
	for semana := range 2 {
		toca := alasCuatro.AddDate(0, 0, 7*semana)
		b.reloj.t = toca
		if e, err := b.correrPermiso(p.ID, toca); err != nil || e.Fase != ordenes.Hecha {
			t.Fatal(semana, e, err)
		}
	}
}

// Quien la pidió ya no espera: no se empieza nada.
func TestSinNadieQueEspereNoSeLanza(t *testing.T) {
	b := conReloj(t)
	c, fin := context.WithCancel(ctx)
	fin()
	if _, err := b.a.lanzar(c, ids.Nuevo(), validada{accion: "bounce"}); codigo(err) != 503 || len(b.ag.Escrituras()) != 0 {
		t.Fatal(err)
	}
}
