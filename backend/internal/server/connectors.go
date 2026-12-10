package server

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/texts"
)

// esperaConectores: lo más que se espera al recolector; si no contesta, cada conector es no_se_sabe (ninguna lectura espera a un aparato).
const connectorsWait = 1500 * time.Millisecond

var severity = map[string]int{"ok": 0, "warning": 1, "down": 2}

// Conectores: la lista cerrada (conectores.yaml) con lo que dice el recolector de cada uno y, si corre, el estado de su fuente peor.
func (s *Server) Connectors(ctx context.Context, _ api.ConnectorsRequestObject) (api.ConnectorsResponseObject, error) {
	var said []collector.ConnectorState
	c, end := context.WithTimeout(ctx, connectorsWait)
	err := s.Collector.Request(c, "GET", "/connectors", nil, &said)
	end()
	if err != nil {
		said = nil
	}
	blocks, _, _ := connector.ReadBlocks(s.blocksPath()) // ilegible: como sin bloques; el rearme sale pendiente
	por := map[string]collector.ConnectorState{}
	for _, d := range said {
		por[d.ID] = d
	}
	active := s.LiveHub.Sources()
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
			t = t.Con(fmt.Sprint("unknowns.", i), texts.T("connector.unknowns."+strings.ReplaceAll(f.ID, "-", "_")+"."+fmt.Sprint(i)))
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
				for i, v := range active { // la fuente switch es la de todos los switches: también sw-<clave>
					if _, sw := reading.SwitchKey(v.ID); (slices.Contains(f.Sources, v.ID) || sw && slices.Contains(f.Sources, reading.Switch)) &&
						(worst < 0 || severity[v.State] > severity[active[worst].State]) {
						worst = i
					}
				}
				if worst >= 0 {
					x.State, x.Error = api.ConnectorState(active[worst].State), active[worst].Error
				}
				if d.Error != "" && (x.State == "ok" || x.State == "unknown") { // corre, pero dejó algo fuera (un switch mal puesto)
					x.State, x.Error = "warning", &d.Error
				}
			}
		}
		if de(ctx).ses.Role != sessions.Admin { // like /ajustes/fuentes: addresses and users only for the admin (audit 0.3 N3)
			x.Error, x.Reload.Error = publicError(x.Error), publicError(x.Reload.Error)
		}
		r = append(r, x)
	}
	return r, nil
}

// cercaDelTope: los conectores cuya entrega más grande pasa de la mitad de su lecturaKb; así se sabe antes de que se descarte
// una. Sin el recolector, ninguno.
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
			What:   fmt.Sprintf("La entrega más grande de «%s» fue de %d KB: más de la mitad de su tope (%d KB)", d.ID, *d.LargestKb, f.Limit.ReadingKb),
			Review: "Subir su lecturaKb en conectores.yaml antes de que se descarte una lectura",
			Texts:  texts.Texts{"what": texts.T("finding.connector_near_limit.what", "connector", d.ID, "kb", *d.LargestKb, "limit", f.Limit.ReadingKb), "review": texts.T("finding.connector_near_limit.review")}})
	}
	return r
}
