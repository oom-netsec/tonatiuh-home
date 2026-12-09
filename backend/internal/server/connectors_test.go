package server

import (
	"errors"
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/reading"
)

type seenConnector struct {
	Id, State      string
	Missing        []string
	Error          *string
	LargestKb      *int
	LargestKbSince *time.Time
	Sources        []string
	Writes         []string
	Discovers      []string
	Limit          struct{ ReadingKb, MinS int }
	NotKnows       []string
	Texts          map[string]struct{ Key string }
}

func TestConnectorsJoinsOfCollectorWithTheirSources(t *testing.T) {
	b := newBench(t)
	k37, k2048 := 37, 2048
	since := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC) // Desde cuándo se mide, guardado en el recolector
	b.re.connectors = []collector.ConnectorState{{ID: "cisco-ewc", State: "corre", Missing: []string{}, LargestKb: &k2048, LargestKbSince: &since}, {ID: "cisco-ios", State: "corre", Missing: []string{}, LargestKb: &k37},
		{ID: "bambu", State: "incompleto", Missing: []string{"BAMBU_TOKEN"}, Error: "falta BAMBU_TOKEN"}, {ID: "ipp", State: "apagado", Missing: []string{}}}
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.WiFi, When: b.now(), EveryS: 60, Error: "lectura de 2048 KB, tope 1024"}); err != nil {
		t.Fatal(err)
	}
	var sources []struct {
		Id, State string
		Error     *string
	}
	b.good(req{method: "GET", rpath: "/api/v1/ajustes/fuentes", role: "lector"}, &sources)
	var l []seenConnector
	b.good(req{method: "GET", rpath: "/api/v1/ajustes/conectores", role: "admin"} /* the whole error is the admin's (audit 0.3 N3) */, &l)
	if len(l) != len(connector.List()) || l[0].Id != "cisco-ios" || l[1].Id != "cisco-ewc" {
		t.Fatal(l)
	}
	por := map[string]seenConnector{}
	for _, x := range l {
		por[x.Id] = x
	}
	ewc := sources[slices.IndexFunc(sources, func(f struct {
		Id, State string
		Error     *string
	}) bool {
		return f.Id == "ewc"
	})]
	if x := por["cisco-ewc"]; x.State != ewc.State || x.Error == nil || *x.Error != "lectura de 2048 KB, tope 1024" || *x.LargestKb != 2048 || x.LargestKbSince == nil || !x.LargestKbSince.Equal(since) || !slices.Equal(x.Sources, []string{"ewc", "vecinos"}) ||
		!slices.Equal(x.Writes, []string{"bloqueos"}) || !slices.Equal(x.Discovers, []string{"macs"}) || x.Limit.ReadingKb == 0 || x.Texts["noSabe.1"].Key != "conector.nosabe.cisco_ewc.1" {
		t.Errorf("%+v", x)
	}
	if x := por["cisco-ios"]; x.State != "no_se_sabe" || x.Error != nil || *x.LargestKb != 37 { // corre y no ha entregado
		t.Errorf("%+v", x)
	}
	if x := por["bambu"]; x.State != "incompleto" || !slices.Equal(x.Missing, []string{"BAMBU_TOKEN"}) || *x.Error != "falta BAMBU_TOKEN" || x.LargestKb != nil {
		t.Errorf("%+v", x)
	}
	if x := por["ipp"]; x.State != "apagado" || x.Error != nil || len(x.Missing) != 0 || len(x.Discovers) != 0 || len(x.Writes) != 0 {
		t.Errorf("%+v", x)
	}
	if x := por["tapo"]; x.State != "no_se_sabe" { // el recolector no lo nombró
		t.Errorf("%+v", x)
	}
	b.re.err = errors.New("no contesta")
	b.good(req{method: "GET", rpath: "/api/v1/ajustes/conectores", role: "admin"}, &l)
	for _, x := range l {
		if x.State != "no_se_sabe" || x.LargestKb != nil || x.Error != nil {
			t.Errorf("%+v", x)
		}
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/ajustes/conectores", role: "pared"}); w.Code != 403 {
		t.Error(w.Code)
	}
}

// La fuente de otro switch cuenta para cisco-ios: si cae, el conector lo dice.
func TestOtherDownSwitchSeesInItsConnector(t *testing.T) {
	b := newBench(t)
	b.re.connectors = []collector.ConnectorState{{ID: "cisco-ios", State: "corre", Missing: []string{}}}
	if _, err := b.v.Receive(ctx, reading.Batch{Source: "sw-sotano", When: b.now(), EveryS: 60, Error: "faltan SW_SOTANO_AUTH y SW_SOTANO_PRIV"}); err != nil {
		t.Fatal(err)
	}
	var l []seenConnector
	b.good(req{method: "GET", rpath: "/api/v1/ajustes/conectores", role: "admin"} /* the whole error is the admin's (audit 0.3 N3) */, &l)
	if l[0].Id != "cisco-ios" || l[0].State == "no_se_sabe" || l[0].State == "ok" || l[0].Error == nil || *l[0].Error != "faltan SW_SOTANO_AUTH y SW_SOTANO_PRIV" {
		t.Errorf("%+v", l[0])
	}
}

// Un conector que corre pero dejó fuera un switch mal puesto lo dice: aviso, con por qué.
func TestConnectorThatRunsWithNotices(t *testing.T) {
	b := newBench(t)
	b.re.connectors = []collector.ConnectorState{{ID: "cisco-ios", State: "corre", Missing: []string{}, Error: "switch «bodega» fuera: no tiene host"}}
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Switch, When: b.now(), EveryS: 60, Data: []byte(`{"puertos":[]}`)}); err != nil {
		t.Fatal(err)
	}
	var l []seenConnector
	b.good(req{method: "GET", rpath: "/api/v1/ajustes/conectores", role: "admin"} /* the whole error is the admin's (audit 0.3 N3) */, &l)
	if l[0].State != "aviso" || l[0].Error == nil || *l[0].Error != "switch «bodega» fuera: no tiene host" {
		t.Errorf("%+v", l[0])
	}
}
