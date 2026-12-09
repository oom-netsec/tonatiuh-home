package tasks

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/texts/catalog"
)

func init() { catalog.Watch() }

func TestTask(t *testing.T) {
	var av []Task
	r := New(time.Now, func(x Task) { av = append(av, x) })
	a := r.Start(Task{Class: Backup, Device: "switch", Name: "Switch", Who: "jefe", Texts: texts.Texts{"nombre": texts.T("respaldo.equipo.switch")}})
	b := r.Start(Task{Class: Light, Device: "x", Name: "3D"})
	a.Step("leyendo")
	a.Step("leyendo") // sin cambio no avisa
	if l := r.Current(); len(l) != 2 || l[0].Step != "leyendo" || l[0].LastsS != 30 || l[0].Phase != "en_curso" || l[0].End != nil || len(av) != 3 {
		t.Fatalf("%+v %d", l, len(av))
	}
	a.Finish(nil, "guardado x", texts.T("tarea.respaldo.guardado", "respaldo", "x"))
	a.Finish(errors.New("otra vez"), "", texts.Text{})
	a.Step("guardando")
	b.Finish(fault.NotAvailable("bambu", "La impresora 3D está desconectada").T("error.bambu.desconectada"), "", texts.Text{})
	if len(r.Current()) != 0 || len(av) != 5 {
		t.Fatal(len(av))
	}
	if x := av[3]; x.Phase != "hecha" || x.Step != "" || x.End == nil || x.Detail != "guardado x" || len(x.Texts) != 2 {
		t.Errorf("%+v", x)
	}
	if x := av[4]; x.Phase != "fallo" || catalog.Same(x.Texts, map[string]string{"detalle": x.Detail}) != nil {
		t.Errorf("%+v", x)
	}
	c := r.Start(Task{Class: ReadConfig})
	c.Finish(errors.New("contraseña en 192.0.2.1"), "", texts.Text{})
	if x := av[len(av)-1]; strings.Contains(x.Detail, "192") || x.Phase != "fallo" {
		t.Errorf("%+v", x)
	}
	if len(av[0].Texts) != 1 {
		t.Error("cambió lo ya avisado")
	}
	var null *Logging
	null.Start(Task{}).Step("x")
	null.Start(Task{}).Finish(nil, "", texts.Text{})
	if null.Current() != nil {
		t.Error()
	}
}

func TestWithoutAddresses(t *testing.T) {
	var last Task
	r := New(time.Now, func(x Task) { last = x })
	for _, e := range []error{
		fault.Device("El switch no contesta: 192.0.2.2").T("error.switch.no_contesta", "motivo", "192.0.2.2"),
		fault.Device("No se pudo copiar la configuración: 192.0.2.2").T("error.switch.copia", "motivo", "192.0.2.2"),
		fault.Device("dial 192.0.2.3").T("error.recolector.otro", "motivo", "dial 192.0.2.3"),
		fault.NotAvailable("bambu", "dial 192.0.2.3").T("error.bambu.otro", "motivo", "dial 192.0.2.3"),
		fault.Device("dial 192.0.2.3"), errors.New("dial 192.0.2.3"),
	} {
		r.Start(Task{Class: ReadConfig}).Finish(e, "", texts.Text{})
		j, _ := json.Marshal(last)
		if strings.Contains(string(j), "192.0.2") || last.Phase != "fallo" || catalog.Same(last.Texts, map[string]string{"detalle": last.Detail}) != nil {
			t.Errorf("%s", j)
		}
	}
	v := r.Start(Task{Class: Backup})
	v.Finish(fault.Device("La configuración llegó incompleta").T("error.respaldo.incompleta"), "", texts.Text{})
	if last.Detail != "La configuración llegó incompleta" {
		t.Error("lo que no es crudo se dice", last.Detail)
	}
}

// Un pánico no deja una tarea «en curso» ni dice que salió bien.
func TestPanic(t *testing.T) {
	var av []Task
	r := New(time.Now, func(x Task) { av = append(av, x) })
	func() {
		defer func() { _ = recover() }()
		v := r.Start(Task{Class: Backup})
		defer v.Safe()
		panic("x")
	}()
	v := r.Start(Task{Class: Backup})
	v.Finish(nil, "guardado x", texts.T("tarea.respaldo.guardado", "respaldo", "x"))
	v.Safe()
	if len(r.Current()) != 0 || len(av) != 4 || av[1].Phase != "fallo" || av[3].Phase != "hecha" {
		t.Fatalf("%+v", av)
	}
}
