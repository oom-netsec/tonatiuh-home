package plantillas

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"

	"tonatiuh/backend/internal/ordenes"
)

func TestCopiaDelContrato(t *testing.T) {
	d, err := os.ReadFile("../../../contrato/plantillas.yaml")
	if err != nil || !bytes.Equal(d, cruda) {
		t.Fatal("plantillas.yaml no es la del contrato: corre backend/generar.sh", err)
	}
	for _, id := range IDs {
		for _, x := range Todo.Plantillas[id].Renglones {
			if n, _ := Nombre(x.ID); n == x.ID {
				t.Error(x.ID, "sin nombre")
			}
		}
	}
	if len(Todo.Plantillas) != len(IDs) || Todo.Esperas.ConPoE != 300 || Todo.Variables.VLAN.Defecto != 1 {
		t.Fatalf("%+v", Todo)
	}
}

func uno(n int) *int { return &n }

func ver(ps []Paso) string {
	var l []string
	for _, p := range ps {
		x := p.ID + "=" + p.Estado
		if p.Antes != nil {
			x += "(" + *p.Antes + ")"
		}
		l = append(l, x)
	}
	return strings.Join(l, " ")
}

func TestSimularPC(t *testing.T) {
	bloque := []string{" description libre", " switchport mode trunk", " power inline port priority high", " spanning-tree portfast", " spanning-tree bpduguard enable", " shutdown"}
	ps := Simular("pc", Valores{"PC Estudio", 10}, Config{Bloque: bloque}, Hoy{Descripcion: "libre", VLAN: uno(1), VLANs: []int{1, 10}, Apagado: true, PoE: true})
	if v := ver(ps); v != "descripcion=cambia(description libre) modo=cambia(switchport mode trunk) vlan=cambia(switchport access vlan 1) negociar=cambia poe=cambia tormenta=cambia portfast=cambia(spanning-tree portfast) bpduguard=ya_esta(spanning-tree bpduguard enable) prender=cambia(shutdown)" {
		t.Fatal(v)
	}
	c, i := Copiar("Gi0/9", ps)
	if !slices.Equal(c, []string{"configure terminal", "interface GigabitEthernet0/9", "switchport mode access", "switchport nonegotiate", "storm-control broadcast level 5.00", "spanning-tree portfast edge", "end"}) {
		t.Fatal(c)
	}
	if !slices.Equal(i, []string{"configure terminal", "interface GigabitEthernet0/9", "switchport mode trunk", "no switchport nonegotiate", "no storm-control broadcast level", "spanning-tree portfast", "end"}) {
		t.Fatal(i)
	}
	for _, p := range ps {
		if p.Accion == "vlan" && (*p.Valor != "10" || p.Si != "1") || p.Accion == "prender" && p.Si != "apagado" {
			t.Error(p)
		}
	}
}

func TestSimularNadaQueHacer(t *testing.T) {
	bloque := []string{" description PC", " switchport mode access", " switchport nonegotiate", " storm-control broadcast level 5.00", " spanning-tree portfast edge", " spanning-tree bpduguard enable"}
	ps := Simular("pc", Valores{"PC", 1}, Config{Bloque: bloque}, Hoy{Descripcion: "PC", VLAN: uno(1)})
	for _, p := range ps {
		if p.Estado != YaEsta {
			t.Error(p.ID, p.Estado)
		}
	}
	if c, i := Copiar("Gi0/9", ps); len(c)+len(i) != 0 {
		t.Error(c, i)
	}
}

func TestSimularHeredado(t *testing.T) {
	ps := Simular("pc", Valores{"PC", 1}, Config{Generales: []string{"spanning-tree portfast edge default", "spanning-tree portfast edge bpduguard default"}}, Hoy{})
	for _, p := range ps {
		if (p.ID == "portfast" || p.ID == "bpduguard") != (p.Estado == NoSeSabe) {
			t.Error(p.ID, p.Estado)
		}
	}
	if c, _ := Copiar("Gi0/9", ps); !slices.Contains(c, "spanning-tree portfast edge") {
		t.Error("lo que no se sabe también se pega", c)
	}
}

func TestHuella(t *testing.T) {
	f := func(v Valores, c Config, h Hoy) string {
		return Huella("Gi0/9", "pc", Simular("pc", v, c, h), nil, false, 0)
	}
	base := f(Valores{"PC", 1}, Config{}, Hoy{})
	if base != f(Valores{"PC", 1}, Config{}, Hoy{}) || len(base) != 64 {
		t.Fatal(base)
	}
	for i, x := range []string{f(Valores{"PC2", 1}, Config{}, Hoy{}), f(Valores{"PC", 2}, Config{}, Hoy{}), f(Valores{"PC", 1}, Config{Bloque: []string{" switchport mode trunk"}}, Hoy{}), f(Valores{"PC", 1}, Config{}, Hoy{Descripcion: "x"}), Huella("Gi0/8", "pc", Simular("pc", Valores{"PC", 1}, Config{}, Hoy{}), nil, false, 0),
		Huella("Gi0/9", "pc", Simular("pc", Valores{"PC", 1}, Config{}, Hoy{}), &ordenes.Vecino{Tipo: "cdp", Nombre: "N"}, false, 0), Huella("Gi0/9", "pc", Simular("pc", Valores{"PC", 1}, Config{}, Hoy{}), nil, true, 0)} {
		if x == base {
			t.Error(i)
		}
	}
}

func TestComprobar(t *testing.T) {
	ps := Simular("pc", Valores{"PC", 1}, Config{}, Hoy{Apagado: true, PoE: true})
	c := Config{Bloque: []string{" description PC", " switchport mode trunk", " power inline never", " spanning-tree portfast edge", " shutdown"}}
	quiero := map[string]string{"descripcion": "quedo", "modo": "distinto", "vlan": "quedo", "negociar": "falta", "poe": "quedo", "tormenta": "falta", "portfast": "quedo", "bpduguard": "falta", "prender": "pendiente"}
	for _, p := range ps {
		r, l := Comprobar("pc", p, c)
		if r != quiero[p.ID] || (r == "distinto") != (l != nil && *l == "switchport mode trunk") {
			t.Error(p.ID, r, l)
		}
	}
	if r, _ := Comprobar("pc", ps[8], Config{}); r != "quedo" {
		t.Error(r)
	}
	if r, _ := Comprobar("pc", ps[6], Config{Generales: []string{"spanning-tree portfast edge default"}}); r != NoSeSabe {
		t.Error(r)
	}
}

func TestDescripcionValida(t *testing.T) {
	for d, si := range map[string]bool{"PC Estudio": true, "": false, " x": false, "ñ": false, "a\nb": false, strings.Repeat("x", 65): false} {
		if DescripcionValida(d) != si {
			t.Errorf("%q", d)
		}
	}
}

// 9. Otro renglón de la familia no es el modo: el inverso regresa el modo.
func TestInversoDePoE(t *testing.T) {
	for _, otro := range []string{" power inline consumption 4000", " power inline police", " power inline port priority high"} {
		_, i := Copiar("Gi0/5", Simular("ap", Valores{Descripcion: "AP"}, Config{Bloque: []string{otro}}, Hoy{Descripcion: "AP", PoE: true}))
		if !slices.Contains(i, "power inline auto") {
			t.Error(otro, i)
		}
		_, i = Copiar("Gi0/5", Simular("ap", Valores{Descripcion: "AP"}, Config{Bloque: []string{otro, " power inline never"}}, Hoy{Descripcion: "AP", PoE: true}))
		if !slices.Contains(i, "power inline never") {
			t.Error(otro, i)
		}
	}
}

func TestDesconocido(t *testing.T) {
	for l, si := range map[string]bool{" description a b": true, " shutdown": true, " switchport access vlan 10": true, " switchport mode access": true, " switchport nonegotiate": true, " power inline static max 15400": true, " storm-control broadcast level 5.00": true,
		" spanning-tree portfast edge": true, " spanning-tree bpduguard enable": true, " no cdp enable": true, " load-interval 30": true, " no lldp transmit": true,
		" switchport mode trunk": false, " switchport mode dynamic desirable": false, " switchport trunk allowed vlan 1": false, " source template X": false, " no switchport": false, " channel-group 1 mode active": false, " switchport access vlan dynamic": false,
		" spanning-tree portfast trunk": false, " service-policy input x": false, " switchport voice vlan 2": false, " switchport port-security": false, " power inline never raro": false, " power inline static max x": false, " power inline auto otra cosa": false, " power inline port lo que sea": false, " storm-control broadcast level": false, " storm-control broadcast level alto": false, " storm-control broadcast level 5.00 raro": false, " storm-control action raro": false, " storm-control broadcast level pps 1k": true, " storm-control action trap": true, " power inline police action log": true, " descriptionx": false, " shutdown x": false} {
		if (Desconocido([]string{" description x", l}) == "") != si {
			t.Error(l)
		}
	}
}
