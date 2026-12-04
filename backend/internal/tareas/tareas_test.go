package tareas

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/textos/catalogo"
)

func init() { catalogo.Vigilar() }

func TestTarea(t *testing.T) {
	var av []Tarea
	r := Nuevo(time.Now, func(x Tarea) { av = append(av, x) })
	a := r.Empezar(Tarea{Clase: Respaldo, Equipo: "switch", Nombre: "Switch", Quien: "jefe", Textos: textos.Textos{"nombre": textos.T("respaldo.equipo.switch")}})
	b := r.Empezar(Tarea{Clase: Luz, Equipo: "x", Nombre: "3D"})
	a.Paso("leyendo")
	a.Paso("leyendo") // sin cambio no avisa
	if l := r.Actuales(); len(l) != 2 || l[0].Paso != "leyendo" || l[0].DuraS != 30 || l[0].Fase != "en_curso" || l[0].Fin != nil || len(av) != 3 {
		t.Fatalf("%+v %d", l, len(av))
	}
	a.Terminar(nil, "guardado x", textos.T("tarea.respaldo.guardado", "respaldo", "x"))
	a.Terminar(errors.New("otra vez"), "", textos.Texto{})
	a.Paso("guardando")
	b.Terminar(fallo.NoDisponible("bambu", "La impresora 3D está desconectada").T("error.bambu.desconectada"), "", textos.Texto{})
	if len(r.Actuales()) != 0 || len(av) != 5 {
		t.Fatal(len(av))
	}
	if x := av[3]; x.Fase != "hecha" || x.Paso != "" || x.Fin == nil || x.Detalle != "guardado x" || len(x.Textos) != 2 {
		t.Errorf("%+v", x)
	}
	if x := av[4]; x.Fase != "fallo" || catalogo.Mismos(x.Textos, map[string]string{"detalle": x.Detalle}) != nil {
		t.Errorf("%+v", x)
	}
	c := r.Empezar(Tarea{Clase: LeerConfig})
	c.Terminar(errors.New("contraseña en 192.0.2.1"), "", textos.Texto{})
	if x := av[len(av)-1]; strings.Contains(x.Detalle, "192") || x.Fase != "fallo" {
		t.Errorf("%+v", x)
	}
	if len(av[0].Textos) != 1 {
		t.Error("cambió lo ya avisado")
	}
	var nulo *Registro
	nulo.Empezar(Tarea{}).Paso("x")
	nulo.Empezar(Tarea{}).Terminar(nil, "", textos.Texto{})
	if nulo.Actuales() != nil {
		t.Error()
	}
}

func TestSinDirecciones(t *testing.T) {
	var ult Tarea
	r := Nuevo(time.Now, func(x Tarea) { ult = x })
	for _, e := range []error{
		fallo.Equipo("El switch no contesta: 192.0.2.2").T("error.switch.no_contesta", "motivo", "192.0.2.2"),
		fallo.Equipo("No se pudo copiar la configuración: 192.0.2.2").T("error.switch.copia", "motivo", "192.0.2.2"),
		fallo.Equipo("dial 192.0.2.3").T("error.recolector.otro", "motivo", "dial 192.0.2.3"),
		fallo.NoDisponible("bambu", "dial 192.0.2.3").T("error.bambu.otro", "motivo", "dial 192.0.2.3"),
		fallo.Equipo("dial 192.0.2.3"), errors.New("dial 192.0.2.3"),
	} {
		r.Empezar(Tarea{Clase: LeerConfig}).Terminar(e, "", textos.Texto{})
		j, _ := json.Marshal(ult)
		if strings.Contains(string(j), "192.0.2") || ult.Fase != "fallo" || catalogo.Mismos(ult.Textos, map[string]string{"detalle": ult.Detalle}) != nil {
			t.Errorf("%s", j)
		}
	}
	v := r.Empezar(Tarea{Clase: Respaldo})
	v.Terminar(fallo.Equipo("La configuración llegó incompleta").T("error.respaldo.incompleta"), "", textos.Texto{})
	if ult.Detalle != "La configuración llegó incompleta" {
		t.Error("lo que no es crudo se dice", ult.Detalle)
	}
}

// Un pánico no deja una tarea «en curso» ni dice que salió bien.
func TestPanico(t *testing.T) {
	var av []Tarea
	r := Nuevo(time.Now, func(x Tarea) { av = append(av, x) })
	func() {
		defer func() { _ = recover() }()
		v := r.Empezar(Tarea{Clase: Respaldo})
		defer v.Seguro()
		panic("x")
	}()
	v := r.Empezar(Tarea{Clase: Respaldo})
	v.Terminar(nil, "guardado x", textos.T("tarea.respaldo.guardado", "respaldo", "x"))
	v.Seguro()
	if len(r.Actuales()) != 0 || len(av) != 4 || av[1].Fase != "fallo" || av[3].Fase != "hecha" {
		t.Fatalf("%+v", av)
	}
}
