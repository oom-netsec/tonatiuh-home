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
	since := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC) // since when it measures, saved in the collector
	b.re.connectors = []collector.ConnectorState{{ID: "cisco-ewc", State: "running", Missing: []string{}, LargestKb: &k2048, LargestKbSince: &since}, {ID: "cisco-ios", State: "running", Missing: []string{}, LargestKb: &k37},
		{ID: "bambu", State: "incomplete", Missing: []string{"BAMBU_TOKEN"}, Error: "falta BAMBU_TOKEN"}, {ID: "ipp", State: "off", Missing: []string{}}}
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.WiFi, When: b.now(), EveryS: 60, Error: "lectura de 2048 KB, tope 1024"}); err != nil {
		t.Fatal(err)
	}
	var sources []struct {
		Id, State string
		Error     *string
	}
	b.good(req{method: "GET", rpath: "/api/v1/settings/sources", role: "viewer"}, &sources)
	var l []seenConnector
	b.good(req{method: "GET", rpath: "/api/v1/settings/connectors", role: "admin"} /* the whole error is the admin's (audit 0.3 N3) */, &l)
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
	if x := por["cisco-ewc"]; x.State != ewc.State || x.Error == nil || *x.Error != "lectura de 2048 KB, tope 1024" || *x.LargestKb != 2048 || x.LargestKbSince == nil || !x.LargestKbSince.Equal(since) || !slices.Equal(x.Sources, []string{"ewc", "neighbors"}) ||
		!slices.Equal(x.Writes, []string{"blocks"}) || !slices.Equal(x.Discovers, []string{"macs"}) || x.Limit.ReadingKb == 0 || x.Texts["unknowns.1"].Key != "connector.unknowns.cisco_ewc.1" {
		t.Errorf("%+v", x)
	}
	if x := por["cisco-ios"]; x.State != "unknown" || x.Error != nil || *x.LargestKb != 37 { // running and has not delivered
		t.Errorf("%+v", x)
	}
	if x := por["bambu"]; x.State != "incomplete" || !slices.Equal(x.Missing, []string{"BAMBU_TOKEN"}) || *x.Error != "falta BAMBU_TOKEN" || x.LargestKb != nil {
		t.Errorf("%+v", x)
	}
	if x := por["ipp"]; x.State != "off" || x.Error != nil || len(x.Missing) != 0 || len(x.Discovers) != 0 || len(x.Writes) != 0 {
		t.Errorf("%+v", x)
	}
	if x := por["tapo"]; x.State != "unknown" { // the collector did not name it
		t.Errorf("%+v", x)
	}
	b.re.err = errors.New("no contesta")
	b.good(req{method: "GET", rpath: "/api/v1/settings/connectors", role: "admin"}, &l)
	for _, x := range l {
		if x.State != "unknown" || x.LargestKb != nil || x.Error != nil {
			t.Errorf("%+v", x)
		}
	}
	if w := b.ask(req{method: "GET", rpath: "/api/v1/settings/connectors", role: "wall"}); w.Code != 403 {
		t.Error(w.Code)
	}
}

// Another switch's source counts for cisco-ios: if it goes down, the connector says so.
func TestOtherDownSwitchSeesInItsConnector(t *testing.T) {
	b := newBench(t)
	b.re.connectors = []collector.ConnectorState{{ID: "cisco-ios", State: "running", Missing: []string{}}}
	if _, err := b.v.Receive(ctx, reading.Batch{Source: "sw-sotano", When: b.now(), EveryS: 60, Error: "faltan SW_SOTANO_AUTH y SW_SOTANO_PRIV"}); err != nil {
		t.Fatal(err)
	}
	var l []seenConnector
	b.good(req{method: "GET", rpath: "/api/v1/settings/connectors", role: "admin"} /* the whole error is the admin's (audit 0.3 N3) */, &l)
	if l[0].Id != "cisco-ios" || l[0].State == "unknown" || l[0].State == "ok" || l[0].Error == nil || *l[0].Error != "faltan SW_SOTANO_AUTH y SW_SOTANO_PRIV" {
		t.Errorf("%+v", l[0])
	}
}

// Audit 0.4 (C21): an snmp switch's source (sw-<key>, its key in snmp's block) counts for snmp, not for cisco-ios.
func TestSNMPSwitchSourceIsSNMPs(t *testing.T) {
	b := newBench(t)
	if err := connector.WriteBlocks(b.s.blocksPath(), map[string]connector.Block{"snmp": {Fields: map[string]any{"snmp.devices": []any{map[string]any{"key": "garage", "host": "192.0.2.30"}}}, Changed: b.now(), Who: "admin"}}); err != nil {
		t.Fatal(err)
	}
	b.re.connectors = []collector.ConnectorState{{ID: "cisco-ios", State: "running", Missing: []string{}}, {ID: "snmp", State: "running", Missing: []string{}}}
	if _, err := b.v.Receive(ctx, reading.Batch{Source: "sw-garage", When: b.now(), EveryS: 60, Error: "the switch did not answer"}); err != nil {
		t.Fatal(err)
	}
	var l []seenConnector
	b.good(req{method: "GET", rpath: "/api/v1/settings/connectors", role: "admin"}, &l)
	for _, x := range l {
		switch x.Id {
		case "snmp":
			if x.Error == nil || *x.Error != "the switch did not answer" {
				t.Errorf("%+v", x)
			}
		case "cisco-ios":
			if x.Error != nil {
				t.Errorf("not cisco-ios's: %+v", x)
			}
		}
	}
}

// A connector that runs but left out a misconfigured switch says so: warning, with why.
func TestConnectorThatRunsWithNotices(t *testing.T) {
	b := newBench(t)
	b.re.connectors = []collector.ConnectorState{{ID: "cisco-ios", State: "running", Missing: []string{}, Error: "switch «bodega» fuera: no tiene host"}}
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Switch, When: b.now(), EveryS: 60, Data: []byte(`{"ports":[]}`)}); err != nil {
		t.Fatal(err)
	}
	var l []seenConnector
	b.good(req{method: "GET", rpath: "/api/v1/settings/connectors", role: "admin"} /* the whole error is the admin's (audit 0.3 N3) */, &l)
	if l[0].State != "warning" || l[0].Error == nil || *l[0].Error != "switch «bodega» fuera: no tiene host" {
		t.Errorf("%+v", l[0])
	}
}
