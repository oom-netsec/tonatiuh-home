package server

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/reading"
)

const (
	reservedSerial = "SERIE-RESERVADA-1"
	reservedNote   = "nota muy reservada"
)

// withToken sets a device's profile and returns its id and its MAC.
func (b *bench) withToken() (id string) {
	b.t.Helper()
	ids := b.fill()
	id = ids["DVR"]
	var e api.Device
	b.good(req{method: "GET", rpath: "/api/v1/devices/" + id, role: "admin"}, &e)
	b.good(req{method: "PATCH", rpath: "/api/v1/devices/" + id, role: "admin", body: map[string]any{"revision": e.Revision, "changes": map[string]any{"name": "DVR", "type": "dvr", "serial": reservedSerial, "softwareVersion": "VERSION-ESCRITA",
		"purchase": "2025-03-01", "warranty": b.now().In(b.s.c.Timezone).AddDate(0, 0, 24).Format(time.DateOnly), "labels": []string{"Sala", "video", "ETIQUETA-RARA"}, "documents": []any{map[string]any{"title": "Nota", "type": "note", "value": reservedNote}}}}}, &e)
	if *e.Serial != reservedSerial || len(*e.Documents) != 1 || *e.WarrantyDays != 24 || strings.Join(*e.Labels, ",") != "Sala,video,ETIQUETA-RARA" {
		b.t.Fatalf("%+v", e)
	}
	return id
}

// Serial and documents: in no read of the viewer or the wall; and the wall gets nothing of the profile.
func TestReservedNotExits(t *testing.T) {
	b := newBench(t)
	id := b.withToken()
	b.s.Software.Match = func(reading.Version) (string, bool) { return id, true }
	for i, n := range []string{"SERIE-RESERVADA-A", "SERIE-RESERVADA-B"} {
		b.s.Software.Receive(t.Context(), []reading.Version{{IP: "192.0.2.10", Version: fmt.Sprint("VERSION-LEIDA-", i), Serial: n, Source: "snmp", Read: b.now().Add(time.Duration(i-5) * time.Second)}})
	}
	ids := map[string]string{"DVR": id}
	reserved := []string{"SERIE-RESERVADA", reservedNote}
	left := 0
	for _, o := range all(t) {
		if o.rpath.Method != "GET" || o.id == "liveEvents" {
			continue
		}
		for _, role := range o.roles {
			w := b.ask(req{method: "GET", rpath: pathOf(o, ids), role: role, cab: map[string]string{"X-Pin": pin}})
			for _, r := range reserved {
				if strings.Contains(w.Body.String(), r) {
					if role != "admin" {
						t.Errorf("%s to %s: %s came out", o.id, role, r)
					}
					left++
				}
			}
			for _, r := range []string{"VERSION-ESCRITA", "ETIQUETA-RARA", "2025-03-01", "VERSION-LEIDA"} {
				if strings.Contains(w.Body.String(), r) {
					if role == "wall" {
						t.Errorf("%s to the wall: %s", o.id, r)
					}
					left++
				}
			}
		}
	}
	if left < 20 {
		t.Error("the admin does see it", left)
	}
	for _, rpath := range []string{"/devices/" + id + "/revisions", "/operations/auditLog", "/operations/timeline?type=version", "/devices/" + id + "/versions", "/devices?q=" + "serie-reservada"} {
		a, l := b.ask(req{method: "GET", rpath: "/api/v1" + rpath, role: "admin"}).Body.String(), b.ask(req{method: "GET", rpath: "/api/v1" + rpath, role: "viewer"}).Body.String()
		if !strings.Contains(a, "SERIE-RESERVADA") || strings.Contains(l, "SERIE-RESERVADA") || strings.Contains(l, reservedNote) {
			t.Errorf("%s\nadmin %.400s\nviewer %.400s", rpath, a, l)
		}
	}
	// searching by the serial doesn't give it away either
	var r struct{ Data []api.Device }
	b.good(req{method: "GET", rpath: "/api/v1/devices?q=reservada", role: "viewer"}, &r)
	if len(r.Data) != 0 {
		t.Error(r.Data)
	}
	b.good(req{method: "GET", rpath: "/api/v1/devices?q=reservada", role: "admin"}, &r)
	if len(r.Data) != 1 {
		t.Error(r.Data)
	}
	// the wall doesn't find by label either: that would be knowing it (mutation of profile.go); the viewer does
	for role, n := range map[string]int{"wall": 0, "viewer": 1} {
		b.good(req{method: "GET", rpath: "/api/v1/devices?q=etiqueta-rara", role: role}, &r)
		if len(r.Data) != n {
			t.Error(role, r.Data)
		}
	}
	// the rest of an audit entry stays
	if l := b.ask(req{method: "GET", rpath: "/api/v1/operations/auditLog", role: "viewer"}).Body.String(); !strings.Contains(l, `softwareVersion`) {
		t.Error("removed too much")
	}
}

func TestLabelsAndFilter(t *testing.T) {
	b := newBench(t)
	id := b.withToken()
	var e api.Device
	b.good(req{method: "POST", rpath: "/api/v1/devices", role: "admin", body: map[string]any{"name": "TV", "type": "tv", "labels": []string{"sala", "Ñandú"}}}, &e)
	var l []struct {
		Label   string
		Devices int
	}
	b.get("labels", "/devices/labels", &l)
	if fmt.Sprint(l) != "[{ETIQUETA-RARA 1} {Sala 2} {video 1} {Ñandú 1}]" {
		t.Error(l)
	}
	count := func(role string, q ...string) int {
		t.Helper()
		var r struct{ Data []api.Device }
		b.good(req{method: "GET", rpath: "/api/v1/devices?" + url.Values{"label": q}.Encode(), role: role}, &r)
		return len(r.Data)
	}
	for _, x := range []struct {
		n int
		q []string
	}{{n: 2, q: []string{"SALA"}}, {n: 1, q: []string{"sala", "Video"}}, {n: 0, q: []string{"video", "ñandú"}}, {n: 1, q: []string{"ñandÚ"}}, {n: 0, q: []string{"nandu"}}, {n: 0, q: []string{"no hay"}}} {
		if n := count("viewer", x.q...); n != x.n {
			t.Error(x, n)
		}
	}
	if n := count("wall", "sala"); n != 0 {
		t.Error("the wall isn't told which labels exist", n)
	}
	if w := b.ask(req{method: "PATCH", rpath: "/api/v1/devices/" + id, role: "admin", body: map[string]any{"revision": 2, "changes": map[string]any{"name": "DVR", "type": "dvr", "softwareReading": nil}}}); w.Code != 400 {
		t.Error("what is read isn't written", w.Code)
	}
	if w := b.ask(req{method: "PATCH", rpath: "/api/v1/devices/" + id, role: "admin", body: map[string]any{"revision": 2, "changes": map[string]any{"name": "DVR", "type": "dvr", "purchase": "2026-13-01"}}}); w.Code != 400 {
		t.Error(w.Code)
	}
}

func TestVersionsByApi(t *testing.T) {
	b := newBench(t)
	id := b.withToken()
	var v api.Versions
	view := func() {
		t.Helper()
		v = api.Versions{}
		b.get("versions", "/devices/"+id+"/versions", &v)
	}
	view()
	if v.UnreadReason == nil || (*v.Texts)["unreadReason"].Key != "version.unreadable" || v.Written.Version == nil || v.Written.Version.Who != "admin" || v.Written.Os != nil || v.Written.Serial != nil {
		t.Errorf("%+v", v)
	}
	reads := func(ago time.Duration, x reading.SwitchData) {
		t.Helper()
		j, _ := json.Marshal(x)
		if _, err := b.v.Receive(t.Context(), reading.Batch{Source: reading.Switch, When: b.now().Add(-ago), EveryS: 60, Data: j}); err != nil {
			t.Fatal(err)
		}
	}
	// it comes with the switch's reading and is matched by address, not by being «the switch»
	base := func(view string, ago time.Duration) reading.SwitchData {
		k := 1
		return reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", N: 9, State: "up", Mbps: 100, VLAN: &k, MACs: []reading.MACPort{{MAC: mac(9), IP: "192.0.2.10"}}}}, ARP: map[string]string{mac(9): "192.0.2.10"},
			Versions: []reading.Version{{IP: "192.0.2.10", SO: "Sistema", Version: view, Source: "snmp", Read: b.now().Add(-ago)}, {IP: "192.0.2.222", Version: "9", Source: "snmp", Read: b.now()}}}
	}
	b.passes(2 * time.Minute) // what is read is from after the enrollment
	reads(40*time.Second, base("1.0", 40*time.Second))
	reads(20*time.Second, base("1.1", 20*time.Second))
	view()
	if v.UnreadReason != nil || len(v.Data) != 1 || v.Data[0].Before != "1.0" || v.Data[0].After != "1.1" || v.Data[0].Source != "snmp" {
		t.Errorf("%+v", v)
	}
	var e api.Device
	b.get("device", "/devices/"+id, &e)
	if e.SoftwareReading == nil || *e.SoftwareReading.Version != "1.1" || *e.SoftwareVersion != "VERSION-ESCRITA" || e.SoftwareReading.Serial != nil {
		t.Errorf("what is read and what is written don't mix: %+v", e.SoftwareReading)
	}
	var l struct{ Data []api.TimelineChange }
	b.get("timeline", "/operations/timeline?type=version", &l)
	if len(l.Data) != 1 || l.Data[0].Who != nil || l.Data[0].DeviceId == nil || l.Data[0].DeviceId.String() != id || l.Data[0].Device != "other" {
		t.Errorf("%+v", l.Data)
	}
	for i := range 60 {
		b.passes(5 * time.Hour) // without reaching the day's limit
		for _, r := range []string{"admin", "viewer"} {
			b.ask(req{method: "GET", rpath: "/api/v1/session", role: r}) // keep the session alive
		}
		b.s.Software.Receive(t.Context(), []reading.Version{{IP: "192.0.2.10", Version: fmt.Sprint("2.", i), Source: "snmp", Read: b.now()}})
	}
	view()
	if len(v.Data) != 50 || v.Next == nil {
		t.Fatal(len(v.Data))
	}
	b.get("versions", "/devices/"+id+"/versions?cursor="+*v.Next, &v)
	if len(v.Data) != 11 || v.Next != nil {
		t.Error(len(v.Data), v.Next)
	}
	// two devices with that address: nobody's
	var other api.Device
	if w := b.ask(req{method: "POST", rpath: "/api/v1/devices", role: "admin", body: map[string]any{"name": "Otro", "type": "tv", "interfaces": []any{map[string]any{"mac": mac(60), "ipMode": "fixed", "expectedIp": "192.0.2.10"}}}}); w.Code == 201 {
		_ = json.Unmarshal(w.Body.Bytes(), &other)
		if e, there := b.s.Match(reading.Version{IP: "192.0.2.10", Read: b.now()}); there {
			t.Error("it was attributed to", e)
		}
	} else {
		t.Error(w.Code, w.Body)
	}
}

// A device is replaced and the new one inherits its IP: what the old one said is not the new one's history.
func TestVersionAfterReplacement(t *testing.T) {
	b := newBench(t)
	id := b.withToken() // DVR, mac(9), 192.0.2.10
	b.passes(2 * time.Minute)
	batch := func(m string, v reading.Version) {
		t.Helper()
		k := 1
		x := reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", N: 9, State: "up", Mbps: 100, VLAN: &k, MACs: []reading.MACPort{{MAC: m, IP: "192.0.2.10"}}}}, ARP: map[string]string{m: "192.0.2.10"}, Versions: []reading.Version{v}}
		j, _ := json.Marshal(x)
		if _, err := b.v.Receive(t.Context(), reading.Batch{Source: reading.Switch, When: b.now(), EveryS: 60, Data: j}); err != nil {
			t.Fatal(err)
		}
	}
	old := b.now().Add(-time.Minute)
	batch(mac(9), reading.Version{IP: "192.0.2.10", Version: "1.0", Source: "snmp", Read: old})
	if x := b.s.Software.From(id); x == nil || x.Now["version"] != "1.0" {
		t.Fatal(x)
	}
	b.passes(time.Second)
	var n api.Device
	b.good(req{method: "POST", rpath: "/api/v1/devices/replacement", role: "admin", body: map[string]any{"old": id, "mac": mac(40)}}, &n)
	b.passes(time.Second)
	batch(mac(40), reading.Version{IP: "192.0.2.10", Version: "1.0", Source: "snmp", Read: old}) // the same reading from before, kept in the collector
	if x := b.s.Software.From(n.Id.String()); x != nil {
		t.Fatalf("a reading from before the enrollment belongs to the old one: %+v", x)
	}
	batch(mac(40), reading.Version{IP: "192.0.2.10", Version: "2.0", Source: "snmp", Read: b.now()})
	if x := b.s.Software.From(n.Id.String()); x == nil || x.Now["version"] != "2.0" || len(x.Changes) != 0 {
		t.Fatalf("the first time is not a change: %+v", x)
	}
	if x := b.s.Software.From(id); x.Now["version"] != "1.0" || len(x.Changes) != 0 {
		t.Fatalf("nothing changes for the old one: %+v", x)
	}
}

// The expected IP is one device's, but the ARP says another is there: the MAC wins.
func TestVersionByMac(t *testing.T) {
	b := newBench(t)
	id := b.withToken()
	var other api.Device
	b.good(req{method: "POST", rpath: "/api/v1/devices", role: "admin", body: map[string]any{"name": "Otro", "type": "tv", "macs": []string{mac(41)}}}, &other)
	b.passes(time.Second)
	k := 1
	x := reading.SwitchData{Ports: []reading.Port{{Port: "Gi0/9", N: 9, State: "up", Mbps: 100, VLAN: &k, MACs: []reading.MACPort{{MAC: mac(41), IP: "192.0.2.10"}}}}, ARP: map[string]string{mac(41): "192.0.2.10"},
		Versions: []reading.Version{{IP: "192.0.2.10", Version: "7", Source: "snmp", Read: b.now()}}}
	j, _ := json.Marshal(x)
	if _, err := b.v.Receive(t.Context(), reading.Batch{Source: reading.Switch, When: b.now(), EveryS: 60, Data: j}); err != nil {
		t.Fatal(err)
	}
	if y := b.s.Software.From(other.Id.String()); y == nil || y.Now["version"] != "7" {
		t.Errorf("%+v", y)
	}
	if y := b.s.Software.From(id); y != nil {
		t.Errorf("%+v", y)
	}
}
