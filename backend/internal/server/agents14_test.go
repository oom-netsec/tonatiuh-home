package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/agents"
	"tonatiuh/backend/internal/reading"
)

// Los servicios que su agente debe decir que corren; acotados, sin repetir, y se quitan con la lista vacía.
func TestWatchedServices(t *testing.T) {
	b := newBench(t)
	b.fill()
	var e struct {
		Id              string
		WatchedServices []string
	}
	b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Servidor", "tipo": "servidor", "serviciosVigilados": []string{"sshd", "W32Time", "SSHD", "docker.service"}}}, &e)
	if !slices.Equal(e.WatchedServices, []string{"sshd", "W32Time", "docker.service"}) {
		t.Fatalf("%+v", e)
	}
	for _, bad := range [][]string{{"a;b"}, {" x"}, {""}, {"a\nb"}} {
		if w := b.ask(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Otro", "tipo": "servidor", "serviciosVigilados": bad}}); w.Code != 400 {
			t.Errorf("%q: %d %s", bad, w.Code, w.Body)
		}
	}
	var many []string
	for i := range 33 {
		many = append(many, fmt.Sprint("s", i))
	}
	if w := b.ask(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Otro", "tipo": "servidor", "serviciosVigilados": many}}); w.Code != 400 {
		t.Error(w.Code)
	}
}

// Alta, lectura, rotación y revocación del agente de un equipo: con PIN; la contraseña se ve una sola vez.
func TestAgentOfADevice(t *testing.T) {
	b := newBench(t)
	b.fill()
	var e struct{ Id string }
	b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Servidor", "tipo": "servidor"}}, &e)
	rpath := "/api/v1/equipos/" + e.Id + "/agente"
	if w := b.ask(req{method: "GET", rpath: rpath, role: "lector"}); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := b.ask(req{method: "POST", rpath: rpath, role: "admin"}); w.Code != 401 {
		t.Fatal("sin PIN:", w.Code)
	}
	var n struct {
		User, Password, Topic string
		Port                  int
	}
	w := b.ask(req{method: "POST", rpath: rpath, role: "admin", cab: map[string]string{"X-Pin": pin}})
	if json.Unmarshal(w.Body.Bytes(), &n); w.Code != 201 || len(n.Password) < 32 || n.Port != 8883 || !strings.HasPrefix(n.User, "agente-") || n.Topic != "tonatiuh/agente/"+n.User+"/estado" {
		t.Fatal(w.Code, w.Body)
	}
	var a map[string]any
	b.good(req{method: "GET", rpath: rpath, role: "lector"}, &a)
	if a["usuario"] != n.User || strings.Contains(fmt.Sprint(a), n.Password) {
		t.Fatal(a)
	}
	if w := b.ask(req{method: "POST", rpath: rpath, role: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 409 {
		t.Fatal("dos veces:", w.Code)
	}
	var r struct{ Password string }
	b.good(req{method: "POST", rpath: rpath + "/rotar", role: "admin", cab: map[string]string{"X-Pin": pin}}, &r)
	if r.Password == "" || r.Password == n.Password {
		t.Fatal(r)
	}
	if w := b.ask(req{method: "DELETE", rpath: rpath, role: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	b.ack()
	if w := b.ask(req{method: "GET", rpath: rpath, role: "admin"}); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := b.ask(req{method: "POST", rpath: "/api/v1/equipos/0197a000-0000-7000-8000-00000000ffff/agente", role: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 404 {
		t.Fatal("equipo que no existe:", w.Code)
	}
}

// Lo que dice el agente se ve en la computadora y en su credencial: cuándo fue lo último y cuántos se tiraron.
func TestThatSaysAgent(t *testing.T) {
	b := newBench(t)
	var e struct{ Id string }
	b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Servidor", "tipo": "servidor", "vigilancia": map[string]any{"tipo": "fuente", "puerto": nil, "seApagaAProposito": false, "calidad": false}, "serviciosVigilados": []string{"sshd"}}}, &e)
	var n struct{ User string }
	b.good(req{method: "POST", rpath: "/api/v1/equipos/" + e.Id + "/agente", role: "admin", cab: map[string]string{"X-Pin": pin}}, &n)
	b.ack() // lo de antes del acuse no cuenta
	b.s.Agents.Orders()
	b.passes(time.Second)
	var a struct {
		Last    *time.Time
		Dropped int
	}
	b.good(req{method: "GET", rpath: "/api/v1/equipos/" + e.Id + "/agente", role: "lector"}, &a)
	if a.Last != nil || a.Dropped != 0 {
		t.Fatal("nunca ha publicado:", a)
	}
	cpu, patches, when := 12.5, 2, b.now().UTC()
	rev := when.Add(-time.Hour)
	b.batch(reading.Agents, []reading.AgentData{{User: n.User, Device: e.Id, Read: when, CPU: &cpu, OS: "Windows 11 Pro 10.0.26100",
		Services: []reading.AgentService{{Name: "sshd", Active: true}}, Patches: &patches, ReviewedPatches: &rev, Disks: []reading.Disk{{Name: "C:", Pct: &cpu}}, Dropped: 3}}, 0)
	b.good(req{method: "GET", rpath: "/api/v1/equipos/" + e.Id + "/agente", role: "lector"}, &a)
	if a.Last == nil || !a.Last.Equal(when) || a.Dropped != 3 {
		t.Fatal(a)
	}
	type pc struct {
		Device   string
		Cpu      *float64
		Os       *string
		Patches  *int
		Services []struct {
			Name   string
			Active bool
		}
		Disks []struct{ Name string }
		Read  *time.Time
	}
	var l []pc
	b.good(req{method: "GET", rpath: "/api/v1/equipos/computadoras", role: "lector"}, &l)
	i := slices.IndexFunc(l, func(x pc) bool { return x.Device == e.Id })
	if i < 0 {
		t.Fatal(l)
	}
	x := l[i]
	if x.Cpu == nil || *x.Cpu != 12.5 || x.Os == nil || *x.Os != "Windows 11 Pro 10.0.26100" || x.Patches == nil || *x.Patches != 2 || len(x.Services) != 1 || !x.Services[0].Active || len(x.Disks) != 1 || x.Read == nil {
		t.Fatalf("%+v", x)
	}
	b.v.Watch()
	if n, _ := b.v.State(e.Id); n != "ok" {
		t.Error("con agente, su estado sale de lo que dice:", n)
	}
}

// El host acusa con aplicado.json lo último que se escribió.
func (b *bench) ack() {
	b.t.Helper()
	var x struct{ Changed string }
	d, _ := os.ReadFile(filepath.Join(b.agents, agents.File))
	json.Unmarshal(d, &x)
	j, _ := json.Marshal(map[string]string{"cambiado": x.Changed, "aplicado": "2026-12-02T18:00:00Z"})
	if err := os.WriteFile(filepath.Join(b.agents, agents.Applied), j, 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *bench) withAgent(name string) string {
	b.t.Helper()
	var e struct{ Id string }
	b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": name, "tipo": "servidor"}}, &e)
	if w := b.ask(req{method: "POST", rpath: "/api/v1/equipos/" + e.Id + "/agente", role: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 201 || !strings.Contains(w.Body.String(), `"broker":"pendiente"`) {
		b.t.Fatal(w.Code, w.Body)
	}
	return e.Id
}

// No se dice «revocado» hasta que el broker lo acusa; retirar o borrar el equipo revoca su credencial en la misma operación.
func TestAgentPendingBroker(t *testing.T) {
	b := newBench(t)
	var a struct {
		Broker  string
		Revoked *time.Time
	}
	one := b.withAgent("Uno")
	rpath := "/api/v1/equipos/" + one + "/agente"
	b.good(req{method: "GET", rpath: rpath, role: "lector"}, &a)
	if a.Broker != "pendiente" {
		t.Fatal(a)
	}
	b.ack()
	b.good(req{method: "GET", rpath: rpath, role: "lector"}, &a)
	if a.Broker != "aplicado" {
		t.Fatal(a)
	}
	w := b.ask(req{method: "DELETE", rpath: rpath, role: "admin", cab: map[string]string{"X-Pin": pin}})
	if w.Code != 202 || !strings.Contains(w.Body.String(), `"broker":"pendiente"`) {
		t.Fatal("revocar no es 204 hasta el acuse:", w.Code, w.Body)
	}
	b.good(req{method: "GET", rpath: rpath, role: "lector"}, &a)
	if a.Broker != "pendiente" || a.Revoked == nil {
		t.Fatal("revocada, pendiente en el broker:", a)
	}
	b.ack()
	if w := b.ask(req{method: "GET", rpath: rpath, role: "lector"}); w.Code != 404 {
		t.Fatal("ya acusada:", w.Code)
	}

	two, three := b.withAgent("Dos"), b.withAgent("Tres")
	b.good(req{method: "POST", rpath: "/api/v1/equipos/" + two + "/retiro", role: "admin"}, nil)
	b.good(req{method: "GET", rpath: "/api/v1/equipos/" + two + "/agente", role: "admin"}, &a)
	if a.Revoked == nil || a.Broker != "pendiente" {
		t.Fatal("retirado: su credencial se revoca", a)
	}
	b.good(req{method: "DELETE", rpath: "/api/v1/equipos/" + three + "?confirmo=Tres", role: "admin"}, nil)
	if or := b.s.Agents.Orders(); len(or) != 0 {
		t.Fatal("el recolector los deja:", or)
	}
	if _, there := b.s.Agents.De(three); there {
		t.Fatal("borrado: sin credencial")
	}
	// Deshacer la reactivación lo deja retirado: su credencial nueva también se va.
	b.good(req{method: "DELETE", rpath: "/api/v1/equipos/" + two + "/retiro", role: "admin"}, nil)
	b.ack()
	if w := b.ask(req{method: "POST", rpath: "/api/v1/equipos/" + two + "/agente", role: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 201 {
		t.Fatal(w.Code, w.Body)
	}
	var rv struct{ Data []struct{ Id string } }
	b.good(req{method: "GET", rpath: "/api/v1/equipos/" + two + "/revisiones?limite=1", role: "admin"}, &rv)
	b.good(req{method: "POST", rpath: "/api/v1/revisiones/" + rv.Data[0].Id + "/deshacer", role: "admin"}, nil)
	if _, there := b.s.Agents.De(two); there || len(b.s.Agents.Orders()) != 0 {
		t.Fatal("retirado otra vez: sin credencial")
	}
}

// Release, en real.sh: tras la baja, una alta nueva del mismo equipo no hereda lo último del revocado, ni por la foto ni porque el
// recolector lo vuelva a entregar (el usuario es el mismo: sale del equipo).
func TestNewEnrollNotInheritsRevokedOf(t *testing.T) {
	b := newBench(t)
	var e struct{ Id string }
	b.good(req{method: "POST", rpath: "/api/v1/equipos", role: "admin", body: map[string]any{"nombre": "Servidor", "tipo": "servidor", "vigilancia": map[string]any{"tipo": "fuente", "puerto": nil, "seApagaAProposito": false, "calidad": false}}}, &e)
	rpath := "/api/v1/equipos/" + e.Id + "/agente"
	var n struct{ User string }
	b.good(req{method: "POST", rpath: rpath, role: "admin", cab: map[string]string{"X-Pin": pin}}, &n)
	b.ack()
	b.s.Agents.Orders() // el núcleo ve el acuse
	b.passes(time.Second)
	old := b.now().UTC()
	b.batch(reading.Agents, []reading.AgentData{{User: n.User, Device: e.Id, Read: old}}, 0)
	var a struct{ Last *time.Time }
	if b.good(req{method: "GET", rpath: rpath, role: "lector"}, &a); a.Last == nil {
		t.Fatal("la primera sí publicó")
	}
	if w := b.ask(req{method: "DELETE", rpath: rpath, role: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	b.ack()
	b.passes(35 * time.Second)
	b.good(req{method: "POST", rpath: rpath, role: "admin", cab: map[string]string{"X-Pin": pin}}, &n)
	a.Last = nil
	if b.good(req{method: "GET", rpath: rpath, role: "lector"}, &a); a.Last != nil {
		t.Fatal("la nueva heredó lo de la foto:", a.Last)
	}
	b.batch(reading.Agents, []reading.AgentData{{User: n.User, Device: e.Id, Read: old}}, 0) // el recolector todavía lo trae
	if b.good(req{method: "GET", rpath: rpath, role: "lector"}, &a); a.Last != nil {
		t.Fatal("la nueva heredó lo que volvió a entregar el recolector:", a.Last)
	}
	b.passes(5 * time.Second)
	between := b.now().UTC() // entre el alta y el acuse: puede ser del revocado
	b.batch(reading.Agents, []reading.AgentData{{User: n.User, Device: e.Id, Read: between}}, 0)
	if b.good(req{method: "GET", rpath: rpath, role: "lector"}, &a); a.Last != nil {
		t.Fatal("contó lo llegado antes del acuse:", a.Last)
	}
	b.ack()
	b.passes(time.Second)
	b.s.Agents.Orders() // el núcleo ve el acuse
	b.passes(time.Second)
	newer := b.now().UTC()
	b.batch(reading.Agents, []reading.AgentData{{User: n.User, Device: e.Id, Read: newer}}, 0)
	if b.good(req{method: "GET", rpath: rpath, role: "lector"}, &a); a.Last == nil || !a.Last.Equal(newer) {
		t.Fatal("lo suyo sí:", a.Last)
	}
}
