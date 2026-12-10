package cisco

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/reading"
)

const descr = "Cisco IOS Software, C0000 Software (C0000-UNIVERSALK9-M), Version 15.2(7)E10, RELEASE SOFTWARE (fc2)\r\nTechnical Support: http://ejemplo.invalid\r\nCompiled x"

func TestOfDescr(t *testing.T) {
	for d, q := range map[string][2]string{
		descr: {"Cisco IOS Software", "15.2(7)E10"},
		"Cisco IOS Software [Ejemplo], C9800-AP Software (C9800-AP-K9_IOSXE-UNIVERSALK9-M), Version 17.15.6, RELEASE SOFTWARE": {"Cisco IOS Software [Ejemplo]", "17.15.6"},
		"Linux equipo 6.1": {"Linux equipo 6.1", ""},
		"":                 {"", ""},
		"\x01\x02":         {"", ""},
		"X, Version " + strings.Repeat("9", 80) + ", y": {"", ""},
		"Algo\nVersion 1.2,":                            {"Algo", ""},
	} {
		if so, v := fromDescr(d); so != q[0] || v != q[1] {
			t.Errorf("%q: %q %q", d, so, v)
		}
	}
}

func TestVersionOfSwitch(t *testing.T) {
	a, c := agent(t)
	now := time.Unix(1_800_000_000, 0)
	s := NewSwitch(c, func() time.Time { return now })
	s.Host = "192.0.2.2"
	reads := func() []reading.Version {
		t.Helper()
		x, err := s.Read(ctx, reading.Orders{})
		if err != nil {
			t.Fatal(err)
		}
		return x.(reading.SwitchData).Versions
	}
	if l := reads(); len(l) != 0 {
		t.Fatal("without permission in the view it is unknown, and the reading goes on", l)
	}
	a.Set(descrSysOid+".0", descr)
	a.Set(classOid+".1", 3)
	a.Set(classOid+".2", 9)
	a.Set(serialOid+".1", "EJ0000001")
	a.Set(serialOid+".2", "otra")
	a.Set(modelOid+".1", "EJ-1")
	now = now.Add(10 * time.Minute)
	if l := reads(); len(l) != 0 {
		t.Fatal("insisted before an hour")
	}
	now = now.Add(time.Hour)
	q := []reading.Version{{IP: "192.0.2.2", SO: "Cisco IOS Software", Version: "15.2(7)E10", Serial: "EJ0000001", Model: "EJ-1", Source: "snmp", Read: now.UTC()}}
	if l := reads(); !reflect.DeepEqual(l, q) {
		t.Fatalf("%+v", l)
	}
	a.Set(descrSysOid+".0", strings.Replace(descr, "E10", "E11", 1))
	now = now.Add(5 * time.Hour)
	if l := reads(); !reflect.DeepEqual(l, q) {
		t.Fatal("every 6 h, and meanwhile the previous one with its time", l)
	}
	now = now.Add(2 * time.Hour)
	if l := reads(); l[0].Version != "15.2(7)E11" {
		t.Fatal(l)
	}
	a.Set(classOid+".2", 3) // a stack: it's not known which is «the» serial
	now = now.Add(7 * time.Hour)
	if l := reads(); l[0].Serial != "" || l[0].Model != "" || l[0].Version == "" {
		t.Fatal(l)
	}
	now = now.Add(-400 * 24 * time.Hour) // the clock went back: it doesn't go a year without reading
	if l := reads(); !l[0].Read.Equal(now) {
		t.Fatal(l)
	}
}

func TestVersionOfEwc(t *testing.T) {
	ap := `{"x:capwap-data":[
		{"wtp-mac":"00:00:5e:00:53:04","ip-addr":"192.0.2.4","device-detail":{"wtp-version":{"sw-version":"17.15.6.23"},"static-info":{"board-data":{"wtp-serial-num":"EJ0000004"},"ap-models":{"model":"EJ-AP"}}}},
		{"wtp-mac":"00:00:5e:00:53:05","ip-addr":"192.0.2.5","device-detail":{"wtp-version":{"sw-ver":{"version":17,"release":15,"maint":6,"build":23}}}},
		{"wtp-mac":"00:00:5e:00:53:06","ip-addr":"192.0.2.6"},
		{"wtp-mac":"00:00:5e:00:53:07","ip-addr":"no es","device-detail":{"wtp-version":{"sw-version":"1"}}}]}`
	for n, x := range map[string]struct {
		routes map[string]string
		q      []string
	}{
		"todo": {routes: map[string]string{"device-system-data": `{"x:device-system-data":{"software-version":"Cisco IOS Software [Ejemplo], C9800-AP Software, Version 17.15.6, RELEASE"}}`, "capwap-data": ap},
			q: []string{"127.0.0.1 17.15.6  ", "192.0.2.4 17.15.6.23 EJ0000004 EJ-AP", "192.0.2.5 17.15.6.23  "}},
		"nada":       {routes: map[string]string{}, q: nil},
		"unreadable": {routes: map[string]string{"device-system-data": `[1]`, "capwap-data": `{"x":{"y":1}}`}, q: nil},
		"solo AP":    {routes: map[string]string{"capwap-data": ap}, q: []string{"192.0.2.4 17.15.6.23 EJ0000004 EJ-AP", "192.0.2.5 17.15.6.23  "}},
	} {
		e, _ := ewcFake(t, x.routes)
		var l []string
		for _, v := range e.view.watch(context.Background(), time.Now(), e.versions) {
			l = append(l, strings.Join([]string{v.IP, v.Version, v.Serial, v.Model}, " "))
		}
		if !reflect.DeepEqual(l, x.q) {
			t.Errorf("%s: %q", n, l)
		}
	}
}

// If one day sysDescr can't be read, the version doesn't come from elsewhere: written differently, it would be a change that didn't happen.
func TestVersionOnlyOfSysDescr(t *testing.T) {
	a, c := agent(t)
	now := time.Unix(1_800_000_000, 0)
	s := NewSwitch(c, func() time.Time { return now })
	a.Set(classOid+".1", 3)
	a.Set(".1.3.6.1.2.1.47.1.1.1.1.10.1", "15.2(7)E10a")
	a.Set(serialOid+".1", "EJ0000001")
	x, err := s.Read(ctx, reading.Orders{})
	if err != nil {
		t.Fatal(err)
	}
	if l := x.(reading.SwitchData).Versions; len(l) != 1 || l[0].Version != "" || l[0].Serial != "EJ0000001" {
		t.Fatalf("%+v", l)
	}
}
