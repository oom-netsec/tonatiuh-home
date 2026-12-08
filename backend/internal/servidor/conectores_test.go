package servidor

import (
	"errors"
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/conector"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/recolector"
)

type conectorVisto struct {
	Id, Estado   string
	Falta        []string
	Error        *string
	MayorKb      *int
	MayorKbDesde *time.Time
	Fuentes      []string
	Escribe      []string
	Descubre     []string
	Tope         struct{ LecturaKb, MinimoS int }
	NoSabe       []string
	Textos       map[string]struct{ Clave string }
}

func TestConectoresJuntaLoDelRecolectorConSusFuentes(t *testing.T) {
	b := nuevoBanco(t)
	k37, k2048 := 37, 2048
	desde := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC) // Desde cuándo se mide, guardado en el recolector
	b.re.conectores = []recolector.EstadoConector{{ID: "cisco-ewc", Estado: "corre", Falta: []string{}, MayorKb: &k2048, MayorKbDesde: &desde}, {ID: "cisco-ios", Estado: "corre", Falta: []string{}, MayorKb: &k37},
		{ID: "bambu", Estado: "incompleto", Falta: []string{"BAMBU_TOKEN"}, Error: "falta BAMBU_TOKEN"}, {ID: "ipp", Estado: "apagado", Falta: []string{}}}
	if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: lectura.WiFi, Cuando: b.ahora(), CadaS: 60, Error: "lectura de 2048 KB, tope 1024"}); err != nil {
		t.Fatal(err)
	}
	var fuentes []struct {
		Id, Estado string
		Error      *string
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/fuentes", rol: "lector"}, &fuentes)
	var l []conectorVisto
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/conectores", rol: "admin"} /* the whole error is the admin's (audit 0.3 N3) */, &l)
	if len(l) != len(conector.Lista()) || l[0].Id != "cisco-ios" || l[1].Id != "cisco-ewc" {
		t.Fatal(l)
	}
	por := map[string]conectorVisto{}
	for _, x := range l {
		por[x.Id] = x
	}
	ewc := fuentes[slices.IndexFunc(fuentes, func(f struct {
		Id, Estado string
		Error      *string
	}) bool {
		return f.Id == "ewc"
	})]
	if x := por["cisco-ewc"]; x.Estado != ewc.Estado || x.Error == nil || *x.Error != "lectura de 2048 KB, tope 1024" || *x.MayorKb != 2048 || x.MayorKbDesde == nil || !x.MayorKbDesde.Equal(desde) || !slices.Equal(x.Fuentes, []string{"ewc", "vecinos"}) ||
		!slices.Equal(x.Escribe, []string{"bloqueos"}) || !slices.Equal(x.Descubre, []string{"macs"}) || x.Tope.LecturaKb == 0 || x.Textos["noSabe.1"].Clave != "conector.nosabe.cisco_ewc.1" {
		t.Errorf("%+v", x)
	}
	if x := por["cisco-ios"]; x.Estado != "no_se_sabe" || x.Error != nil || *x.MayorKb != 37 { // corre y no ha entregado
		t.Errorf("%+v", x)
	}
	if x := por["bambu"]; x.Estado != "incompleto" || !slices.Equal(x.Falta, []string{"BAMBU_TOKEN"}) || *x.Error != "falta BAMBU_TOKEN" || x.MayorKb != nil {
		t.Errorf("%+v", x)
	}
	if x := por["ipp"]; x.Estado != "apagado" || x.Error != nil || len(x.Falta) != 0 || len(x.Descubre) != 0 || len(x.Escribe) != 0 {
		t.Errorf("%+v", x)
	}
	if x := por["tapo"]; x.Estado != "no_se_sabe" { // el recolector no lo nombró
		t.Errorf("%+v", x)
	}
	b.re.err = errors.New("no contesta")
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/conectores", rol: "admin"}, &l)
	for _, x := range l {
		if x.Estado != "no_se_sabe" || x.MayorKb != nil || x.Error != nil {
			t.Errorf("%+v", x)
		}
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: "/api/v1/ajustes/conectores", rol: "pared"}); w.Code != 403 {
		t.Error(w.Code)
	}
}

// La fuente de otro switch cuenta para cisco-ios: si cae, el conector lo dice.
func TestOtroSwitchCaidoSeVeEnSuConector(t *testing.T) {
	b := nuevoBanco(t)
	b.re.conectores = []recolector.EstadoConector{{ID: "cisco-ios", Estado: "corre", Falta: []string{}}}
	if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: "sw-sotano", Cuando: b.ahora(), CadaS: 60, Error: "faltan SW_SOTANO_AUTH y SW_SOTANO_PRIV"}); err != nil {
		t.Fatal(err)
	}
	var l []conectorVisto
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/conectores", rol: "admin"} /* the whole error is the admin's (audit 0.3 N3) */, &l)
	if l[0].Id != "cisco-ios" || l[0].Estado == "no_se_sabe" || l[0].Estado == "ok" || l[0].Error == nil || *l[0].Error != "faltan SW_SOTANO_AUTH y SW_SOTANO_PRIV" {
		t.Errorf("%+v", l[0])
	}
}

// Un conector que corre pero dejó fuera un switch mal puesto lo dice: aviso, con por qué.
func TestConectorQueCorreConAvisos(t *testing.T) {
	b := nuevoBanco(t)
	b.re.conectores = []recolector.EstadoConector{{ID: "cisco-ios", Estado: "corre", Falta: []string{}, Error: "switch «bodega» fuera: no tiene host"}}
	if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Switch, Cuando: b.ahora(), CadaS: 60, Datos: []byte(`{"puertos":[]}`)}); err != nil {
		t.Fatal(err)
	}
	var l []conectorVisto
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/ajustes/conectores", rol: "admin"} /* the whole error is the admin's (audit 0.3 N3) */, &l)
	if l[0].Estado != "aviso" || l[0].Error == nil || *l[0].Error != "switch «bodega» fuera: no tiene host" {
		t.Errorf("%+v", l[0])
	}
}
