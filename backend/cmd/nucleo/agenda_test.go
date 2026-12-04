package main

import (
	"context"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/acciones"
	"tonatiuh/backend/internal/agenda"
	"tonatiuh/backend/internal/arranque"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/eventos"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/programadas"
	"tonatiuh/backend/internal/servidor"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/versiones"
)

type ejecutorFalso struct{}

func (ejecutorFalso) Pedir(_ context.Context, metodo, ruta string, datos, destino any) error {
	if x, es := datos.(ordenes.PermisoNuevo); es {
		x.Creado = time.Now().UTC()
		*destino.(*ordenes.Permiso) = x.Permiso
	}
	if e, es := destino.(*ordenes.Estado); es {
		*e = ordenes.Estado{ID: strings.TrimPrefix(ruta, "/acciones/"), Accion: "bounce", Fase: ordenes.Hecha}
	}
	return nil
}

// Lo que el arranque une: quién puede, a quién se avisa, cómo se cierra y qué se recupera.
func TestAgendaUnida(t *testing.T) {
	ctx, fin := context.WithCancel(context.Background())
	d := t.TempDir()
	n, err := abrir(config{Datos: d, Hosts: []string{"x"}, Ancla: filepath.Join(d, "ancla"), Zona: "Etc/GMT+6"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	s, err := servidor.Nuevo(servidor.Config{Hosts: []string{"x"}, Puertas: []netip.Prefix{}, Zona: n.zona, Ahora: time.Now}, n.log)
	if err != nil {
		t.Fatal(err)
	}
	s.Acciones = acciones.Nuevas(ctx, ejecutorFalso{}, n.operacion, n.bit, time.Now, n.log, func(ordenes.Estado) {})
	t.Cleanup(func() { fin(); s.Acciones.Esperar(); n.cerrar() })
	centro := eventos.Nuevo(func(bool) {})
	f, _ := centro.Abrir("s", "s", "", true, true)
	sw, err := versiones.Nuevo(ctx, n.operacion, time.Now, n.log)
	if err != nil {
		t.Fatal(err)
	}
	n.agenda(context.Background(), s, centro, func(string) {}, sw)
	p := "una contraseña larga"
	c, err := n.ses.Crear(ctx, sesiones.Datos{Usuario: "jefe", Nombre: "j", Rol: sesiones.Admin, Contrasena: &p}, "x", "x")
	if err != nil {
		t.Fatal(err)
	}
	if si, err := s.Agenda.EsAdmin(ctx, c.ID); err != nil || !si {
		t.Fatal(si, err)
	}
	if si, _ := s.Agenda.EsAdmin(ctx, "nadie"); si {
		t.Fatal("cualquiera puede")
	}
	x, err := s.Agenda.Crear(ctx, programadas.Programada{Accion: "bounce", Puerto: "Gi0/9", Cuando: agenda.Cuando{Tipo: "semanal", Hora: "04:00", Dias: []string{"lunes"}}, Quien: "jefe", Cuenta: c.ID}, "1", true)
	if err != nil {
		t.Fatal(err)
	}
	if e := <-f.C; !e.Para("s", false) || e.Para("s", true) {
		t.Fatal("la pared lo recibe, o nadie")
	}
	if n.ses == nil || s.Juegos == nil {
		t.Fatal("sin paneles")
	}
	// quedó una en curso: al arrancar se sigue, y su final se apunta
	id := "0197a000-0000-7000-8000-000000000061"
	if err := n.operacion.Tx(ctx, func(tx base.Consultor) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO acciones (id, accion, puerto, fase, detalle, inicio, quien, desde) VALUES (?,'bounce','Gi0/9','en_curso','',?,'jefe','')", id, time.Now().Unix()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE ajustes SET valor = json_set(valor, '$.corridas', json(?)) WHERE clave = ?", `[{"n":1,"tocaba":"2026-12-01T10:00:00Z","cuando":null,"resultado":"en_curso","accion":"`+id+`","motivo":""}]`, "programada "+x.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := recuperar(ctx, s); err != nil {
		t.Fatal(err)
	}
	for range 300 {
		if y, err := s.Agenda.Una(ctx, x.ID); err == nil && y.Corridas[0].Resultado == programadas.Hecha {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no se apuntó cómo acabó")
}

func TestMaquetaPideElNucleoDetenido(t *testing.T) {
	d := t.TempDir()
	n, err := abrir(config{Datos: d, Hosts: []string{"x"}, Ancla: filepath.Join(d, "ancla"), Zona: "UTC"}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	defer n.cerrar()
	k, err := arranque.Candado(d, false)
	if err != nil {
		t.Fatal(err)
	}
	casa := filepath.Join(d, "casa.yaml")
	if err := os.WriteFile(casa, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := n.maqueta(casa, d); err == nil || !strings.Contains(err.Error(), "detén el núcleo") {
		t.Fatal("con el núcleo corriendo", err)
	}
	k.Close()
	if err := n.maqueta(casa, d); err != nil && strings.Contains(err.Error(), "detén el núcleo") {
		t.Fatal(err)
	}
}
