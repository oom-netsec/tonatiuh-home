package server

import (
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/reading"
)

// Health warns (connector_near_limit) if a connector's largest delivery is over half its readingKb (512): 51 % yes,
// 49 % no.
func TestConnectorNearOfLimit(t *testing.T) {
	b := newBench(t)
	k51, k49 := 262, 250 // of 512
	b.re.connectors = []collector.ConnectorState{{ID: "cisco-ewc", State: "running", Missing: []string{}, LargestKb: &k51}, {ID: "cisco-ios", State: "running", Missing: []string{}, LargestKb: &k49}}
	var l []struct {
		Rule, Object string
		Texts        map[string]struct{ Key string }
	}
	b.good(req{method: "GET", rpath: "/api/v1/operations/health", role: "viewer"}, &l)
	var de []string
	for _, h := range l {
		if h.Rule == "connector_near_limit" {
			de = append(de, h.Object)
			if h.Texts["what"].Key != "finding.connector_near_limit.what" {
				t.Fatal(h)
			}
		}
	}
	if strings.Join(de, ",") != "cisco-ewc" {
		t.Fatal(de)
	}
}

// Source errors that are public by design travel with their key to the viewer too: Bambu
// with a rejected identity says "Link the printer again" (error.bambu.rejected), not "The device is not responding". A network
// error stays masked with the generic one, which carries its key; the admin's raw one carries none.
func TestPublicErrorOfSourceWithItsKey(t *testing.T) {
	b := newBench(t)
	source := func(role string) api.Source {
		var l []api.Source
		b.good(req{method: "GET", rpath: "/api/v1/settings/sources", role: role}, &l)
		for _, f := range l {
			if f.Id == reading.Bambu {
				return f
			}
		}
		t.Fatal("no bambu source", l)
		return api.Source{}
	}
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Bambu, When: b.now(), EveryS: 60, Error: bambu.ErrRejected.Error()}); err != nil {
		t.Fatal(err)
	}
	f := source("viewer")
	if f.Error == nil || *f.Error != bambu.ErrRejected.Error() || f.Texts == nil || (*f.Texts)["error"].Key != "error.bambu.rejected" {
		t.Fatalf("rejected for the viewer: %+v", f)
	}
	b.passes(time.Minute)
	if _, err := b.v.Receive(ctx, reading.Batch{Source: reading.Bambu, When: b.now(), EveryS: 60, Error: "dial tcp 192.0.2.5:8883: connection refused"}); err != nil {
		t.Fatal(err)
	}
	if f = source("viewer"); f.Error == nil || *f.Error != "The device is not responding" || f.Texts == nil || (*f.Texts)["error"].Key != "error.device.not_answering" { // with its key too (0.4)
		t.Fatalf("network error for the viewer: %+v", f)
	}
	if f = source("admin"); f.Error == nil || !strings.Contains(*f.Error, "192.0.2.5") || f.Texts != nil {
		t.Fatalf("the admin sees the raw one: %+v", f)
	}
}
