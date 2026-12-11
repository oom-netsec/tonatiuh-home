package live

import (
	"context"
	"slices"
	"testing"
	"time"

	"tonatiuh/backend/internal/modules/snmpswitch"
	"tonatiuh/backend/internal/snmp"
)

type tables map[string]map[string]snmp.Value

func (t tables) Table(_ context.Context, oid string) (map[string]snmp.Value, error) {
	return t[oid], nil
}

// Audit 0.4 (C1): what the snmp module really delivers (its own type, with unknowns) reaches the core and is kept, unknowns too.
func TestSNMPReadingReachesTheCore(t *testing.T) {
	x := newer(t)
	n := func(v int64) snmp.Value { return snmp.Value{Num: v, IsNum: true} }
	sw := tables{".1.3.6.1.2.1.2.2.1.3": {"1": n(6)}, ".1.3.6.1.2.1.31.1.1.1.1": {"1": {Text: "ge1"}}, ".1.3.6.1.2.1.2.2.1.8": {"1": n(1)},
		".1.3.6.1.2.1.2.2.1.10": {"1": n(5)}, ".1.3.6.1.2.1.2.2.1.16": {"1": n(5)}}
	d, err := snmpswitch.New(sw, func() time.Time { return x.now }).Read(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	d.Unknowns = append(d.Unknowns, "clear_text") // as the collector adds for a v2c switch
	x.sends("sw-garage", d)
	got := x.v.Snapshot().Others["garage"].Data
	if got == nil || len(got.Ports) != 1 || got.Ports[0].Port != "ge1" || !slices.Contains(got.Unknowns, "counters32") || !slices.Contains(got.Unknowns, "clear_text") {
		t.Fatalf("%+v", got)
	}
}
