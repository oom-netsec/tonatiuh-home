package server

import (
	"context"
	"fmt"
	"slices"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/texts"
)

// connectorsWait: the longest the collector is waited for; if it does not answer, every connector is unknown (no reading waits on a device).
const connectorsWait = 1500 * time.Millisecond

var severity = map[string]int{"ok": 0, "warning": 1, "down": 2}

// Connectors: the closed list (connectors.yaml) with what the collector says of each one and, if it runs, the state of its worst source.
func (s *Server) Connectors(ctx context.Context, _ api.ConnectorsRequestObject) (api.ConnectorsResponseObject, error) {
	var said []collector.ConnectorState
	c, end := context.WithTimeout(ctx, connectorsWait)
	err := s.Collector.Request(c, "GET", "/connectors", nil, &said)
	end()
	if err != nil {
		said = nil
	}
	blocks, _, _ := connector.ReadBlocks(s.blocksPath()) // unreadable: as with no blocks; the reload shows as pending
	por := map[string]collector.ConnectorState{}
	for _, d := range said {
		por[d.ID] = d
	}
	active := s.LiveHub.Sources()
	snmpKeys := map[string]bool{} // an sw-<key> source is snmp's if its key is in snmp's block, cisco-ios's otherwise (audit 0.4, C21)
	if l, ok := blocks["snmp"].Fields["snmp.devices"].([]any); ok {
		for _, x := range l {
			if m, ok := x.(map[string]any); ok {
				if k, ok := m["key"].(string); ok {
					snmpKeys[k] = true
				}
			}
		}
	}
	r := api.Connectors200JSONResponse{}
	for _, f := range connector.List() {
		x := api.Connector{Id: f.ID, Version: f.Version, State: "unknown", Missing: []string{}, Sources: f.Sources, Writes: []api.ConnectorWrites{}, Unknowns: f.NotKnows}
		x.Limit.ReadingKb, x.Limit.MinIntervalS = f.Limit.ReadingKb, f.Limit.MinS
		x.Discovers = []api.ConnectorDiscovers{}
		for _, d := range f.Discovers {
			x.Discovers = append(x.Discovers, api.ConnectorDiscovers(d))
		}
		for _, e := range f.Writes {
			x.Writes = append(x.Writes, api.ConnectorWrites(e))
		}
		x.Recognizes = make([]struct {
			Brand string                     `json:"brand"`
			How   api.ConnectorRecognizesHow `json:"how"`

			Model string `json:"model"`
		}, len(f.Recognizes))
		for i, q := range f.Recognizes {
			x.Recognizes[i].How, x.Recognizes[i].Brand, x.Recognizes[i].Model = api.ConnectorRecognizesHow(q.How), q.Brand, q.Model
		}
		t := texts.Texts{}
		for i := range f.NotKnows {
			t = t.Con(fmt.Sprint("unknowns.", i), texts.T("connector.unknowns."+textKey(f.ID)+"."+fmt.Sprint(i)))
		}
		x.Texts = inAPI(t)
		var b *connector.Block
		if x, there := blocks[f.ID]; there {
			b = &x
		}
		x.Reload = reload(b, por[f.ID], err == nil)
		if d, ok := por[f.ID]; ok {
			switch d.State {
			case "off":
				x.State = "off"
			case "incomplete":
				x.State, x.Missing, x.Error = "incomplete", d.Missing, &d.Error
			case "running":
				x.LargestKb, x.LargestKbSince = d.LargestKb, d.LargestKbSince
				worst := -1
				for i, v := range active { // cisco-ios's switch source is all its switches': sw-<key> too, except snmp's
					k, sw := reading.SwitchKey(v.ID)
					mine := slices.Contains(f.Sources, v.ID) || sw && k != reading.Main && (f.ID == "snmp" && snmpKeys[k] || slices.Contains(f.Sources, reading.Switch) && !snmpKeys[k])
					if mine &&
						(worst < 0 || severity[v.State] > severity[active[worst].State]) {
						worst = i
					}
				}
				if worst >= 0 {
					x.State, x.Error = api.ConnectorState(active[worst].State), active[worst].Error
				}
				if d.Error != "" && (x.State == "ok" || x.State == "unknown") { // it runs, but left something out (a misconfigured switch)
					x.State, x.Error = "warning", &d.Error
				}
			}
		}
		if de(ctx).ses.Role != sessions.Admin { // like /settings/sources: addresses and users only for the admin (audit 0.3 N3)
			x.Error, x.Reload.Error = publicError(x.Error), publicError(x.Reload.Error)
		}
		r = append(r, x)
	}
	return r, nil
}

// limitNear: the connectors whose largest delivery is over half their readingKb; so it is known before one gets dropped.
// Without the collector, none.
func (s *Server) limitNear(ctx context.Context) []reports.Finding {
	var said []collector.ConnectorState
	c, end := context.WithTimeout(ctx, connectorsWait)
	defer end()
	if s.Collector.Request(c, "GET", "/connectors", nil, &said) != nil {
		return nil
	}
	var r []reports.Finding
	for _, d := range said {
		f, there := connector.From(d.ID)
		if !there || d.LargestKb == nil || f.Limit.ReadingKb <= 0 || *d.LargestKb*2 <= f.Limit.ReadingKb {
			continue
		}
		r = append(r, reports.Finding{Level: "review", Rule: "connector_near_limit", Object: d.ID,
			What:   fmt.Sprintf("The largest delivery from “%s” was %d KB: over half its cap (%d KB)", d.ID, *d.LargestKb, f.Limit.ReadingKb),
			Review: "Raise its readingKb in connectors.yaml before a reading gets dropped",
			Texts:  texts.Texts{"what": texts.T("finding.connector_near_limit.what", "connector", d.ID, "kb", *d.LargestKb, "limit", f.Limit.ReadingKb), "review": texts.T("finding.connector_near_limit.review")}})
	}
	return r
}
