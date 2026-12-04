package ejecutor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/snmp/agentefalso"
	"tonatiuh/backend/internal/textos/catalogo"
)

func cambioPlan(accion, valor, si string) ordenes.CambioPlan {
	c := ordenes.CambioPlan{Renglon: accion, Accion: accion, Si: si}
	if valor != "" {
		c.Valor = &valor
	}
	return c
}

func tres() []ordenes.CambioPlan {
	return []ordenes.CambioPlan{cambioPlan("descripcion", "PC", ""), cambioPlan("vlan", "10", "1"), cambioPlan("poe_apagar", "", "prendido")}
}

func (b *banco) plan(o ordenes.Plan) (ordenes.EstadoPlan, error) {
	b.t.Helper()
	if o.ID == "" {
		o.ID = ids.Nuevo()
	}
	if o.Puerto == "" {
		o.Puerto = "Gi0/5"
	}
	if o.PIN == "" {
		o.PIN = pin
	}
	if o.Origen == "" {
		o.Origen = lan
	}
	if o.Parte == "" {
		o.Parte = ordenes.ParteAplicar
	}
	b.leer("")
	if o.Vecino == nil {
		o.Vecino = &ordenes.Vecino{Tipo: "enlace", Nombre: "PC"}
	}
	if _, err := b.a.EjecutarPlan(ctx, o); err != nil {
		return ordenes.EstadoPlan{}, err
	}
	b.a.Esperar()
	return b.estadoPlan(o.ID)
}

func (b *banco) estadoPlan(id string) (ordenes.EstadoPlan, error) {
	b.t.Helper()
	e, err := b.a.EstadoPlan(id)
	if err == nil && e.Fase != ordenes.EnCurso {
		if m := catalogo.Mismos(e.Textos, map[string]string{"detalle": e.Detalle}); m != nil {
			b.t.Error(m)
		}
	}
	return e, err
}

// como dice si el puerto quedó como al principio.
func (b *banco) intacto() {
	b.t.Helper()
	i := idx(5)
	if d, v, p, a := b.ag.Valor(oidAlias+"."+i), b.ag.Valor(oidVLAN+"."+i), b.ag.Valor(oidPoE+".1.5"), b.ag.Valor(oidAdmin+"."+i); fmt.Sprint(d) != "" || v != 1 || p != 1 || a != 1 {
		b.t.Errorf("no se regresó: %q %v %v %v", d, v, p, a)
	}
}

func TestPlanQueda(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Poner(oidCDP+"."+idx(5)+".1", "NORTE")
	e, err := b.plan(ordenes.Plan{Cambios: tres(), Vecino: &ordenes.Vecino{Tipo: "cdp", Nombre: "NORTE"}, VecinoS: 120})
	if err != nil || e.Fase != ordenes.Hecha || e.Fin == nil || len(e.Hechos) != 3 || len(e.Escrituras) != 3 || !e.Escrituras[2].OK {
		t.Fatalf("%+v %v", e, err)
	}
	for _, h := range e.Hechos {
		if h.Estado != ordenes.Quedo {
			t.Error(h)
		}
	}
	if b.ag.Valor(oidAlias+"."+idx(5)) != "PC" || b.ag.Valor(oidVLAN+"."+idx(5)) != 10 || b.ag.Valor(oidPoE+".1.5") != 2 {
		t.Fatal(b.ag.Escrituras())
	}
	for _, x := range b.ag.Escrituras() {
		if strings.HasPrefix(x.OID, oidCopia) {
			t.Fatal("un plan nunca guarda", x)
		}
	}
	if !slices.Contains(b.esperas, asentarS*time.Second) {
		t.Fatal("se miró lo de detrás antes de que se pudiera caer", b.esperas)
	}
	b.reiniciar() // el diario lo recuerda
	if e, err := b.estadoPlan(e.ID); err != nil || e.Fase != ordenes.Hecha {
		t.Fatal(e, err)
	}
	b.bien(pedido{accion: "descripcion", valor: texto("otra")}) // el turno quedó libre
}

func TestPlanRechazado(t *testing.T) {
	b := nuevoBanco(t)
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/1":{"bloquea":["vlan"]},"Gi0/3":{"bloquea":["apagar"]},"Gi0/5":{"bloquea":["apagar"],"aviso":"AP"},"Gi0/9":{"aviso":"cuidado"}}`), 0o600)
	for nombre, c := range map[string]struct {
		o    ordenes.Plan
		http int
	}{
		"prohibido":                    {ordenes.Plan{Puerto: "Gi0/1", Cambios: tres(), Confirmado: true}, 403},
		"prohibido 3":                  {ordenes.Plan{Puerto: "Gi0/3", Cambios: tres()[:1], Confirmado: true}, 403},
		"nada":                         {ordenes.Plan{}, 409},
		"acción ajena":                 {ordenes.Plan{Cambios: []ordenes.CambioPlan{cambioPlan("bounce", "", "")}}, 400},
		"guardar":                      {ordenes.Plan{Cambios: []ordenes.CambioPlan{cambioPlan("guardar", "", "")}}, 400},
		"repetida":                     {ordenes.Plan{Cambios: []ordenes.CambioPlan{tres()[0], tres()[0]}}, 400},
		"no se podría regresar":        {ordenes.Plan{Parte: ordenes.PartePrender, Cambios: []ordenes.CambioPlan{cambioPlan("prender", "", "apagado")}}, 403},
		"fuera de orden":               {ordenes.Plan{Cambios: []ordenes.CambioPlan{tres()[1], tres()[0]}}, 400},
		"otra parte":                   {ordenes.Plan{Cambios: []ordenes.CambioPlan{cambioPlan("prender", "", "apagado")}}, 400},
		"parte que no hay":             {ordenes.Plan{Parte: "x", Cambios: tres()}, 400},
		"VLAN de antes que no hay":     {ordenes.Plan{Cambios: []ordenes.CambioPlan{cambioPlan("vlan", "10", "77")}}, 400},
		"descripción que no se repone": {ordenes.Plan{Cambios: []ordenes.CambioPlan{cambioPlan("descripcion", "PC", "Cámara")}}, 400},
		"sin confirmar":                {ordenes.Plan{Puerto: "Gi0/9", Cambios: tres()[:1]}, 428},
		"ya no está así":               {ordenes.Plan{Cambios: []ordenes.CambioPlan{tres()[0], cambioPlan("vlan", "10", "2")}}, 409},
		"VLAN que no hay":              {ordenes.Plan{Cambios: []ordenes.CambioPlan{cambioPlan("vlan", "77", "1")}}, 400},
		"PIN malo":                     {ordenes.Plan{Cambios: tres(), PIN: "000000"}, 401},
		"de fuera":                     {ordenes.Plan{Cambios: tres(), Origen: "203.0.113.9"}, 403},
		"puerto raro":                  {ordenes.Plan{Puerto: "Gi0/05", Cambios: tres()}, 400},
	} {
		c.o.Confirmado = nombre != "sin confirmar"
		if _, err := b.plan(c.o); codigo(err) != c.http {
			t.Error(nombre, err)
		}
	}
	if l := b.ag.Escrituras(); len(l) != 0 {
		t.Fatal(l)
	}
}

func TestPlanSeDeshaceSolo(t *testing.T) {
	caeSi := func(oid string, valor any) func(map[string]any, agentefalso.Escritura) (bool, error) {
		return func(v map[string]any, e agentefalso.Escritura) (bool, error) {
			if e.OID == oid { // se cae con el cambio y vuelve al regresarlo
				v[oidOper+"."+idx(5)] = map[bool]int{true: 2, false: 1}[e.Valor == valor]
			}
			return false, nil
		}
	}
	for nombre, c := range map[string]struct {
		vecino  *ordenes.Vecino
		reac    func(map[string]any, agentefalso.Escritura) (bool, error)
		detalle string
	}{
		"el switch rechaza el último": {nil, func(_ map[string]any, e agentefalso.Escritura) (bool, error) {
			if strings.HasPrefix(e.OID, oidPoE) {
				return false, errors.New("no")
			}
			return false, nil
		}, "«Cortar PoE» no quedó"},
		"el enlace no vuelve": {&ordenes.Vecino{Tipo: "enlace", Nombre: "PC"}, caeSi(oidVLAN+"."+idx(5), 10), "PC no volvió en 60 s"},
		"el vecino no vuelve": {&ordenes.Vecino{Tipo: "cdp", Nombre: "NORTE"}, nil, "NORTE no volvió en 120 s"},
		"la MAC está en otro": {&ordenes.Vecino{Tipo: "mac", Nombre: "PC", MAC: "00:00:5e:00:53:0a"}, nil, "PC no volvió en 120 s"},
	} {
		t.Run(nombre, func(t *testing.T) {
			b := nuevoBanco(t)
			b.ag.Poner(oidCDP+"."+idx(5)+".1", "OTRO")
			b.ag.Poner(oidFDB+".0.0.94.0.83.10", 7)
			b.ag.Poner(oidPuente+".7", 10109)
			if c.reac != nil {
				b.ag.Reaccionar(c.reac)
			}
			e, err := b.plan(ordenes.Plan{Cambios: tres(), Vecino: c.vecino, VecinoS: 120})
			if err != nil || e.Fase != ordenes.Deshecha || !strings.Contains(e.Detalle, c.detalle) {
				t.Fatalf("%+v %v", e, err)
			}
			if e.Hechos[0].Estado != ordenes.Regresado {
				t.Error(e.Hechos)
			}
			b.intacto()
		})
	}
}

func TestPlanLaMACVolvio(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Poner(oidFDB+".0.0.94.0.83.10", 7)
	b.ag.Poner(oidPuente+".7", 10105)
	if e, err := b.plan(ordenes.Plan{Cambios: tres()[1:2], Vecino: &ordenes.Vecino{Tipo: "mac", Nombre: "PC", MAC: "00:00:5e:00:53:0a"}, VecinoS: 120}); err != nil || e.Fase != ordenes.Hecha {
		t.Fatalf("%+v %v", e, err)
	}
}

// Sin nada detrás, o solo la descripción, no se espera a nadie.
func TestPlanSinEsperar(t *testing.T) {
	b := nuevoBanco(t)
	if e, err := b.plan(ordenes.Plan{Cambios: tres()[:1], Vecino: &ordenes.Vecino{Tipo: "cdp", Nombre: "NORTE"}, VecinoS: 120}); err != nil || e.Fase != ordenes.Hecha || len(b.esperas) != 0 {
		t.Fatalf("%+v %v %v", e, err, b.esperas)
	}
	if e, err := b.plan(ordenes.Plan{Puerto: "Gi0/16", Parte: ordenes.PartePrender, Cambios: []ordenes.CambioPlan{cambioPlan("prender", "", "apagado")}}); err != nil || e.Fase != ordenes.Hecha || b.ag.Valor(oidAdmin+"."+idx(16)) != 1 {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestPlanNoSePudoRegresar(t *testing.T) {
	b := nuevoBanco(t)
	vlan, n := oidVLAN+"."+idx(5), 0
	b.ag.Reaccionar(func(_ map[string]any, e agentefalso.Escritura) (bool, error) {
		if strings.HasPrefix(e.OID, oidPoE) {
			return false, errors.New("no")
		}
		if e.OID == vlan {
			if n++; n > 1 {
				return false, errors.New("no")
			}
		}
		return false, nil
	})
	e, err := b.plan(ordenes.Plan{Cambios: tres()})
	if err != nil || e.Fase != ordenes.Fallo || !strings.Contains(e.Detalle, "«VLAN» no se pudo regresar") || e.Crudo == "" {
		t.Fatalf("%+v %v", e, err)
	}
	if b.ag.Valor(oidAlias+"."+idx(5)) != "" { // lo demás sí se regresa
		t.Fatal(b.ag.Escrituras())
	}
}

// Lo que alguien cambió en medio no se pisa al regresar.
func TestPlanNoPisaLoAjeno(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if strings.HasPrefix(e.OID, oidPoE) {
			v[oidAlias+"."+idx(5)] = "de alguien"
			return false, errors.New("no")
		}
		return false, nil
	})
	e, err := b.plan(ordenes.Plan{Cambios: tres()})
	if err != nil || e.Fase != ordenes.Fallo || b.ag.Valor(oidAlias+"."+idx(5)) != "de alguien" || b.ag.Valor(oidVLAN+"."+idx(5)) != 1 {
		t.Fatalf("%+v %v", e, err)
	}
}

// D1. Cortado a la mitad: al arrancar no se escribe nada, en ningún caso; se dice lo que se sabe y se puede regresar con el PIN.
func TestAlArrancarNoEscribe(t *testing.T) {
	for _, puerto := range []string{"Gi0/5", "Gi0/3", "Gi0/99"} { // aunque el diario diga un puerto intocable
		for _, estado := range []string{ordenes.Intentado, ordenes.Quedo, ordenes.Regresado, ordenes.Pendiente} {
			b := nuevoBanco(t)
			e := &ordenes.EstadoPlan{ID: ids.Nuevo(), Puerto: puerto, Fase: ordenes.EnCurso, Inicio: b.reloj.ahora(), Hechos: []ordenes.HechoPlan{
				{Renglon: "descripcion", Accion: "descripcion", Antes: "", Quiero: "PC", Estado: ordenes.Quedo}, {Renglon: "vlan", Accion: "vlan", Antes: "1", Quiero: "10", Estado: estado}}}
			if err := b.a.anotarPlan(e, true); err != nil {
				t.Fatal(err)
			}
			b.ag.Poner(oidAlias+"."+idx(5), "PC")
			b.ag.Poner(oidVLAN+"."+idx(5), 10)
			b.reiniciar()
			b.a.Esperar()
			r, err := b.estadoPlan(e.ID)
			quiero := map[string]string{ordenes.Intentado: ordenes.NoSeSabe}[estado]
			if quiero == "" {
				quiero = estado
			}
			if err != nil || r.Fase != ordenes.Revisar || r.Hechos[0].Estado != ordenes.Quedo || r.Hechos[1].Estado != quiero {
				t.Fatalf("%+v %v", r, err)
			}
			if len(b.ag.Escrituras()) != 0 || !b.a.turno.TryLock() {
				t.Fatal(puerto, b.ag.Escrituras())
			}
			b.a.turno.Unlock()
			b.reiniciar()
			if r, _ := b.estadoPlan(e.ID); r.Fase != ordenes.Revisar {
				t.Error(r.Fase)
			}
			if puerto != "Gi0/5" || estado == ordenes.Pendiente || estado == ordenes.Regresado {
				continue
			}
			c := tres()[:2]
			if r, err := b.plan(ordenes.Plan{Parte: ordenes.ParteRegresar, Cambios: c}); err != nil || r.Fase != ordenes.Deshecha {
				t.Fatalf("%+v %v", r, err)
			}
			b.intacto()
		}
	}
}

// D2. No se pudo anotar, no contestó, no se tocó nada: cada motivo el suyo.
func TestMotivosHonestos(t *testing.T) {
	b := nuevoBanco(t)
	n := 0
	b.ag.Reaccionar(func(_ map[string]any, e agentefalso.Escritura) (bool, error) {
		if n++; n == 1 { // ya escribió lo primero: el diario deja de poderse escribir
			os.Remove(filepath.Join(b.dir, "acciones.jsonl"))
			os.Mkdir(filepath.Join(b.dir, "acciones.jsonl"), 0o700)
		}
		return false, nil
	})
	if e, err := b.plan(ordenes.Plan{Cambios: tres()}); err != nil || e.Fase != ordenes.Deshecha || e.Detalle != "no se pudo anotar: se regresó todo" {
		t.Errorf("%+v %v", e, err)
	}
	b.intacto()
	b = nuevoBanco(t)
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if e.Valor == 10 {
			go b.ag.Mudo(true)
		}
		return false, nil
	})
	b.tarda(func(time.Duration) { b.ag.Mudo(false) })
	if e, err := b.plan(ordenes.Plan{Cambios: tres()}); err != nil || e.Fase != ordenes.Deshecha || e.Detalle != "el switch no contestó: se regresó todo" {
		t.Errorf("%+v %v", e, err)
	}
	b.intacto()
}

// leer deja la configuración como recién leída del switch.
func (b *banco) leer(renglon string) {
	c := "hostname SW\n"
	for _, n := range []string{"1", "3", "5", "9", "16"} {
		c += "interface GigabitEthernet0/" + n + "\n description x\n" + renglon
	}
	b.a.Leida([]byte(c+"end\n"), b.a.vez())
}

// M1, D7. El ejecutor decide con lo que él leyó, y hace poco; y niega lo mismo que el núcleo.
func TestEjecutorDecideConLoVivo(t *testing.T) {
	b := nuevoBanco(t)
	o := ordenes.Plan{ID: ids.Nuevo(), Puerto: "Gi0/5", Parte: ordenes.ParteAplicar, Cambios: tres(), PIN: pin, Origen: lan, Vecino: &ordenes.Vecino{Tipo: "enlace", Nombre: "PC"}}
	pide := func(que string, http int) {
		t.Helper()
		n := len(b.ag.Escrituras())
		if _, err := b.a.EjecutarPlan(ctx, o); codigo(err) != http || len(b.ag.Escrituras()) != n || strings.Contains(fmt.Sprint(err), "secreta") {
			t.Error(que, err)
		}
	}
	pide("sin leer", 409)
	b.leer(" ip algo secreta\n")
	pide("renglón desconocido", 403)
	b.leer("")
	b.reloj.pasa(duraLeida + time.Second)
	pide("leída hace mucho", 409)
	b.leer("")
	b.bien(pedido{accion: "descripcion", puerto: "Gi0/9", valor: texto("z")})
	pide("cambió algo desde que se leyó", 409)
	vez := b.a.vez()
	b.bien(pedido{accion: "descripcion", puerto: "Gi0/9", valor: texto("y")})
	b.a.Leida([]byte("interface GigabitEthernet0/5\n description x\nend\n"), vez)
	pide("cambió mientras se leía", 409)
	b.a.Leida([]byte("interface GigabitEthernet0/9\n description x\nend\n"), b.a.vez())
	pide("sin ese puerto", 409)
}

func TestPlanSinDiarioNoTocaNada(t *testing.T) {
	b := nuevoBanco(t)
	b.a.c.Diario = filepath.Join(b.dir, "no", "existe")
	if _, err := b.plan(ordenes.Plan{Cambios: tres()}); codigo(err) != 503 || len(b.ag.Escrituras()) != 0 {
		t.Fatal(err, b.ag.Escrituras())
	}
	if !b.a.turno.TryLock() {
		t.Fatal("se quedó con el turno")
	}
}

func TestPlanOcupado(t *testing.T) {
	b := nuevoBanco(t)
	espera, suelta := make(chan struct{}), make(chan struct{})
	b.ag.Reaccionar(func(map[string]any, agentefalso.Escritura) (bool, error) {
		select {
		case <-espera:
		default:
			close(espera)
			<-suelta
		}
		return false, nil
	})
	o := ordenes.Plan{ID: ids.Nuevo(), Puerto: "Gi0/5", Parte: ordenes.ParteAplicar, Cambios: tres(), PIN: pin, Origen: lan, Vecino: &ordenes.Vecino{Tipo: "enlace", Nombre: "PC"}}
	b.leer("")
	if _, err := b.a.EjecutarPlan(ctx, o); err != nil {
		t.Fatal(err)
	}
	<-espera
	if b.a.turno.TryLock() {
		t.Error("el turno está libre")
	}
	f := fallo.De(b.a.ocupado())
	if f == nil || f.Detalle["id"] != o.ID || f.Detalle["puerto"] != "Gi0/5" {
		t.Error(f)
	}
	close(suelta)
	b.a.Esperar()
}

// Mutación plan.go: con una acción en curso, lo leído no vale para aplicar aunque sea reciente (casi todo lo tapan el turno y la
// relectura; queda una carrera estrecha).
func TestVivoConAccionEnCurso(t *testing.T) {
	b := nuevoBanco(t)
	a := b.a
	a.mu.Lock()
	a.leida = leida{renglones: []string{"interface GigabitEthernet0/5", " switchport mode access", "!"}, cuando: a.ahora(), vez: a.cambios}
	a.mu.Unlock()
	if _, err := a.vivo("Gi0/5"); err != nil {
		t.Fatal("sin nada en curso sí vale:", err)
	}
	a.mu.Lock()
	a.curso = &ordenes.Estado{Accion: "apagar"}
	a.mu.Unlock()
	if _, err := a.vivo("Gi0/5"); codigo(err) != 409 || fallo.De(err).Codigo != "sin_config" {
		t.Fatal(err)
	}
}

// Menor (1.16): al regresar, lo que se va a escribir (Si) se valida aunque el cambio no traiga Valor; y una VLAN que no es número no
// se escribe como 0.
func TestRegresarValidaLoQueEscribe(t *testing.T) {
	b := nuevoBanco(t)
	largo := strings.Repeat("ñ", 225) // 450 bytes, no ASCII
	c := []ordenes.CambioPlan{{Renglon: "descripcion", Accion: "descripcion", Si: largo}}
	if _, err := b.plan(ordenes.Plan{Parte: ordenes.ParteRegresar, Cambios: c}); codigo(err) != 400 {
		t.Fatal("descripción sin validar:", err)
	}
	c = []ordenes.CambioPlan{{Renglon: "vlan", Accion: "vlan", Si: " 10"}}
	if _, err := b.plan(ordenes.Plan{Parte: ordenes.ParteRegresar, Cambios: c}); codigo(err) != 400 {
		t.Fatal("vlan sin validar:", err)
	}
	for _, e := range b.ag.Escrituras() {
		t.Fatal("escribió:", e)
	}
}

// Menor (1.16): pin.env se lee solo si nadie más que su dueño puede (como la llave de la firma).
func TestPINSoloCon600(t *testing.T) {
	d := t.TempDir()
	r := archivoPIN(t, d)
	if !NuevaGuardia(r, time.Now).Activa() {
		t.Fatal("con 600 vale")
	}
	os.Chmod(r, 0o644)
	if NuevaGuardia(r, time.Now).Activa() {
		t.Fatal("con 644 no vale")
	}
}
