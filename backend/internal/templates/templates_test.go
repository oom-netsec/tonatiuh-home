package templates

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"tonatiuh/backend/internal/orders"
)

func TestArchiveOfContract(t *testing.T) {
	d, err := os.ReadFile("../../../contrato/plantillas.yaml")
	if err != nil || !bytes.Equal(d, raw) {
		t.Fatal("plantillas.yaml no es la del contrato: corre backend/generar.sh", err)
	}
	for _, id := range IDs {
		for _, x := range All.Templates[id].Lines {
			if n, _ := Name(x.ID); n == x.ID {
				t.Error(x.ID, "sin nombre")
			}
		}
	}
	if len(All.Templates) != len(IDs) || All.Waits.WithPoE != 300 || All.Variables.VLAN.Default != 1 {
		t.Fatalf("%+v", All)
	}
}

func one(n int) *int { return &n }

func view(ps []Step) string {
	var l []string
	for _, p := range ps {
		x := p.ID + "=" + p.State
		if p.Before != nil {
			x += "(" + *p.Before + ")"
		}
		l = append(l, x)
	}
	return strings.Join(l, " ")
}

func TestSimulatePc(t *testing.T) {
	blk := []string{" description libre", " switchport mode trunk", " power inline port priority high", " spanning-tree portfast", " spanning-tree bpduguard enable", " shutdown"}
	ps := Simulate("pc", Values{"PC Oficina", 10}, Config{Block: blk}, Today{Description: "libre", VLAN: one(1), VLANs: []int{1, 10}, Off: true, PoE: true})
	if v := view(ps); v != "descripcion=cambia(description libre) modo=cambia(switchport mode trunk) vlan=cambia(switchport access vlan 1) negociar=cambia poe=cambia tormenta=cambia portfast=cambia(spanning-tree portfast) bpduguard=ya_esta(spanning-tree bpduguard enable) prender=cambia(shutdown)" {
		t.Fatal(v)
	}
	c, i := Copy("Gi0/9", ps)
	if !slices.Equal(c, []string{"configure terminal", "interface GigabitEthernet0/9", "switchport mode access", "switchport nonegotiate", "storm-control broadcast level 5.00", "spanning-tree portfast edge", "end"}) {
		t.Fatal(c)
	}
	if !slices.Equal(i, []string{"configure terminal", "interface GigabitEthernet0/9", "switchport mode trunk", "no switchport nonegotiate", "no storm-control broadcast level", "spanning-tree portfast", "end"}) {
		t.Fatal(i)
	}
	for _, p := range ps {
		if p.Action == "vlan" && (*p.Value != "10" || p.Yes != "1") || p.Action == "prender" && p.Yes != "apagado" {
			t.Error(p)
		}
	}
}

func TestSimulateNothingThatDo(t *testing.T) {
	blk := []string{" description PC", " switchport mode access", " switchport nonegotiate", " storm-control broadcast level 5.00", " spanning-tree portfast edge", " spanning-tree bpduguard enable"}
	ps := Simulate("pc", Values{"PC", 1}, Config{Block: blk}, Today{Description: "PC", VLAN: one(1)})
	for _, p := range ps {
		if p.State != AlreadyIs {
			t.Error(p.ID, p.State)
		}
	}
	if c, i := Copy("Gi0/9", ps); len(c)+len(i) != 0 {
		t.Error(c, i)
	}
}

func TestLegacySimulate(t *testing.T) {
	ps := Simulate("pc", Values{"PC", 1}, Config{General: []string{"spanning-tree portfast edge default", "spanning-tree portfast edge bpduguard default"}}, Today{})
	for _, p := range ps {
		if (p.ID == "portfast" || p.ID == "bpduguard") != (p.State == UnknownKnows) {
			t.Error(p.ID, p.State)
		}
	}
	if c, _ := Copy("Gi0/9", ps); !slices.Contains(c, "spanning-tree portfast edge") {
		t.Error("lo que no se sabe también se pega", c)
	}
}

func TestFingerprint(t *testing.T) {
	f := func(v Values, c Config, h Today) string {
		return Fingerprint("Gi0/9", "pc", Simulate("pc", v, c, h), nil, false, 0)
	}
	base := f(Values{"PC", 1}, Config{}, Today{})
	if base != f(Values{"PC", 1}, Config{}, Today{}) || len(base) != 64 {
		t.Fatal(base)
	}
	for i, x := range []string{f(Values{"PC2", 1}, Config{}, Today{}), f(Values{"PC", 2}, Config{}, Today{}), f(Values{"PC", 1}, Config{Block: []string{" switchport mode trunk"}}, Today{}), f(Values{"PC", 1}, Config{}, Today{Description: "x"}), Fingerprint("Gi0/8", "pc", Simulate("pc", Values{"PC", 1}, Config{}, Today{}), nil, false, 0),
		Fingerprint("Gi0/9", "pc", Simulate("pc", Values{"PC", 1}, Config{}, Today{}), &orders.Neighbor{Type: "cdp", Name: "N"}, false, 0), Fingerprint("Gi0/9", "pc", Simulate("pc", Values{"PC", 1}, Config{}, Today{}), nil, true, 0)} {
		if x == base {
			t.Error(i)
		}
	}
}

func TestCheck(t *testing.T) {
	ps := Simulate("pc", Values{"PC", 1}, Config{}, Today{Off: true, PoE: true})
	c := Config{Block: []string{" description PC", " switchport mode trunk", " power inline never", " spanning-tree portfast edge", " shutdown"}}
	want := map[string]string{"descripcion": "quedo", "modo": "distinto", "vlan": "quedo", "negociar": "falta", "poe": "quedo", "tormenta": "falta", "portfast": "quedo", "bpduguard": "falta", "prender": "pendiente"}
	for _, p := range ps {
		r, l := Check("pc", p, c)
		if r != want[p.ID] || (r == "distinto") != (l != nil && *l == "switchport mode trunk") {
			t.Error(p.ID, r, l)
		}
	}
	if r, _ := Check("pc", ps[8], Config{}); r != "quedo" {
		t.Error(r)
	}
	if r, _ := Check("pc", ps[6], Config{General: []string{"spanning-tree portfast edge default"}}); r != UnknownKnows {
		t.Error(r)
	}
}

func TestValidDescription(t *testing.T) {
	for d, yes := range map[string]bool{"PC Oficina": true, "": false, " x": false, "ñ": false, "a\nb": false, strings.Repeat("x", 65): false} {
		if ValidDescription(d) != yes {
			t.Errorf("%q", d)
		}
	}
}

// 9. Otro renglón de la familia no es el modo: el inverso regresa el modo.
func TestReverseOfPoe(t *testing.T) {
	for _, other := range []string{" power inline consumption 4000", " power inline police", " power inline port priority high"} {
		_, i := Copy("Gi0/5", Simulate("ap", Values{Description: "AP"}, Config{Block: []string{other}}, Today{Description: "AP", PoE: true}))
		if !slices.Contains(i, "power inline auto") {
			t.Error(other, i)
		}
		_, i = Copy("Gi0/5", Simulate("ap", Values{Description: "AP"}, Config{Block: []string{other, " power inline never"}}, Today{Description: "AP", PoE: true}))
		if !slices.Contains(i, "power inline never") {
			t.Error(other, i)
		}
	}
}

func TestUnknown(t *testing.T) {
	for l, yes := range map[string]bool{" description a b": true, " shutdown": true, " switchport access vlan 10": true, " switchport mode access": true, " switchport nonegotiate": true, " power inline static max 15400": true, " storm-control broadcast level 5.00": true,
		" spanning-tree portfast edge": true, " spanning-tree bpduguard enable": true, " no cdp enable": true, " load-interval 30": true, " no lldp transmit": true,
		" switchport mode trunk": false, " switchport mode dynamic desirable": false, " switchport trunk allowed vlan 1": false, " source template X": false, " no switchport": false, " channel-group 1 mode active": false, " switchport access vlan dynamic": false,
		" spanning-tree portfast trunk": false, " service-policy input x": false, " switchport voice vlan 2": false, " switchport port-security": false, " power inline never raro": false, " power inline static max x": false, " power inline auto otra cosa": false, " power inline port lo que sea": false, " storm-control broadcast level": false, " storm-control broadcast level alto": false, " storm-control broadcast level 5.00 raro": false, " storm-control action raro": false, " storm-control broadcast level pps 1k": true, " storm-control action trap": true, " power inline police action log": true, " descriptionx": false, " shutdown x": false} {
		if (Unknown([]string{" description x", l}) == "") != yes {
			t.Error(l)
		}
	}
}
