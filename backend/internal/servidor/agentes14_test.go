package servidor

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"tonatiuh/backend/internal/agentes"
	"tonatiuh/backend/internal/lectura"
)

// Contrato 1.14: los servicios que su agente debe decir que corren; acotados, sin repetir, y se quitan con la lista vacía.
func TestServiciosVigilados(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var e struct {
		Id                 string
		ServiciosVigilados []string
	}
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Servidor", "tipo": "servidor", "serviciosVigilados": []string{"sshd", "W32Time", "SSHD", "docker.service"}}}, &e)
	if !slices.Equal(e.ServiciosVigilados, []string{"sshd", "W32Time", "docker.service"}) {
		t.Fatalf("%+v", e)
	}
	for _, mal := range [][]string{{"a;b"}, {" x"}, {""}, {"a\nb"}} {
		if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Otro", "tipo": "servidor", "serviciosVigilados": mal}}); w.Code != 400 {
			t.Errorf("%q: %d %s", mal, w.Code, w.Body)
		}
	}
	var muchos []string
	for i := range 33 {
		muchos = append(muchos, fmt.Sprint("s", i))
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Otro", "tipo": "servidor", "serviciosVigilados": muchos}}); w.Code != 400 {
		t.Error(w.Code)
	}
}

// Alta, lectura, rotación y revocación del agente de un equipo (1.14): con PIN; la contraseña se ve una sola vez.
func TestAgenteDeUnEquipo(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var e struct{ Id string }
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Servidor", "tipo": "servidor"}}, &e)
	ruta := "/api/v1/equipos/" + e.Id + "/agente"
	if w := b.pedir(pedido{metodo: "GET", ruta: ruta, rol: "lector"}); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: ruta, rol: "admin"}); w.Code != 401 {
		t.Fatal("sin PIN:", w.Code)
	}
	var n struct {
		Usuario, Contrasena, Tema string
		Puerto                    int
	}
	w := b.pedir(pedido{metodo: "POST", ruta: ruta, rol: "admin", cab: map[string]string{"X-Pin": pin}})
	if json.Unmarshal(w.Body.Bytes(), &n); w.Code != 201 || len(n.Contrasena) < 32 || n.Puerto != 8883 || !strings.HasPrefix(n.Usuario, "agente-") || n.Tema != "tonatiuh/agente/"+n.Usuario+"/estado" {
		t.Fatal(w.Code, w.Body)
	}
	var a map[string]any
	b.bien(pedido{metodo: "GET", ruta: ruta, rol: "lector"}, &a)
	if a["usuario"] != n.Usuario || strings.Contains(fmt.Sprint(a), n.Contrasena) {
		t.Fatal(a)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: ruta, rol: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 409 {
		t.Fatal("dos veces:", w.Code)
	}
	var r struct{ Contrasena string }
	b.bien(pedido{metodo: "POST", ruta: ruta + "/rotar", rol: "admin", cab: map[string]string{"X-Pin": pin}}, &r)
	if r.Contrasena == "" || r.Contrasena == n.Contrasena {
		t.Fatal(r)
	}
	if w := b.pedir(pedido{metodo: "DELETE", ruta: ruta, rol: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	b.acusar()
	if w := b.pedir(pedido{metodo: "GET", ruta: ruta, rol: "admin"}); w.Code != 404 {
		t.Fatal(w.Code)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/equipos/0197a000-0000-7000-8000-00000000ffff/agente", rol: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 404 {
		t.Fatal("equipo que no existe:", w.Code)
	}
}

// Lo que dice el agente se ve en la computadora y en su credencial: cuándo fue lo último y cuántos se tiraron.
func TestLoQueDiceElAgente(t *testing.T) {
	b := nuevoBanco(t)
	var e struct{ Id string }
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Servidor", "tipo": "servidor", "vigilancia": map[string]any{"tipo": "fuente", "puerto": nil, "seApagaAProposito": false, "calidad": false}, "serviciosVigilados": []string{"sshd"}}}, &e)
	var n struct{ Usuario string }
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos/" + e.Id + "/agente", rol: "admin", cab: map[string]string{"X-Pin": pin}}, &n)
	b.acusar() // lo de antes del acuse no cuenta (1.16)
	b.s.Agentes.Ordenes()
	b.pasa(time.Second)
	var a struct {
		Ultimo      *time.Time
		Descartados int
	}
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos/" + e.Id + "/agente", rol: "lector"}, &a)
	if a.Ultimo != nil || a.Descartados != 0 {
		t.Fatal("nunca ha publicado:", a)
	}
	cpu, parches, cuando := 12.5, 2, b.ahora().UTC()
	rev := cuando.Add(-time.Hour)
	b.lote(lectura.Agentes, []lectura.DatosAgente{{Usuario: n.Usuario, Equipo: e.Id, Leido: cuando, CPU: &cpu, SO: "Windows 11 Pro 10.0.26100",
		Servicios: []lectura.ServicioAgente{{Nombre: "sshd", Activo: true}}, Parches: &parches, ParchesRevisado: &rev, Discos: []lectura.Disco{{Nombre: "C:", Pct: &cpu}}, Descartados: 3}}, 0)
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos/" + e.Id + "/agente", rol: "lector"}, &a)
	if a.Ultimo == nil || !a.Ultimo.Equal(cuando) || a.Descartados != 3 {
		t.Fatal(a)
	}
	type pc struct {
		Equipo    string
		Cpu       *float64
		So        *string
		Parches   *int
		Servicios []struct {
			Nombre string
			Activo bool
		}
		Discos []struct{ Nombre string }
		Leido  *time.Time
	}
	var l []pc
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos/computadoras", rol: "lector"}, &l)
	i := slices.IndexFunc(l, func(x pc) bool { return x.Equipo == e.Id })
	if i < 0 {
		t.Fatal(l)
	}
	x := l[i]
	if x.Cpu == nil || *x.Cpu != 12.5 || x.So == nil || *x.So != "Windows 11 Pro 10.0.26100" || x.Parches == nil || *x.Parches != 2 || len(x.Servicios) != 1 || !x.Servicios[0].Activo || len(x.Discos) != 1 || x.Leido == nil {
		t.Fatalf("%+v", x)
	}
	b.v.Vigilar()
	if n, _ := b.v.Estado(e.Id); n != "ok" {
		t.Error("con agente, su estado sale de lo que dice:", n)
	}
}

// El host acusa con aplicado.json lo último que se escribió (revisión de 1.14).
func (b *banco) acusar() {
	b.t.Helper()
	var x struct{ Cambiado string }
	d, _ := os.ReadFile(filepath.Join(b.agentes, agentes.Archivo))
	json.Unmarshal(d, &x)
	j, _ := json.Marshal(map[string]string{"cambiado": x.Cambiado, "aplicado": "2026-12-02T18:00:00Z"})
	if err := os.WriteFile(filepath.Join(b.agentes, agentes.Aplicado), j, 0o600); err != nil {
		b.t.Fatal(err)
	}
}

func (b *banco) conAgente(nombre string) string {
	b.t.Helper()
	var e struct{ Id string }
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": nombre, "tipo": "servidor"}}, &e)
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/equipos/" + e.Id + "/agente", rol: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 201 || !strings.Contains(w.Body.String(), `"broker":"pendiente"`) {
		b.t.Fatal(w.Code, w.Body)
	}
	return e.Id
}

// Revisión de 1.14: no se dice «revocado» hasta que el broker lo acusa; retirar o borrar el equipo revoca su credencial en la misma operación.
func TestAgenteBrokerPendiente(t *testing.T) {
	b := nuevoBanco(t)
	var a struct {
		Broker   string
		Revocado *time.Time
	}
	uno := b.conAgente("Uno")
	ruta := "/api/v1/equipos/" + uno + "/agente"
	b.bien(pedido{metodo: "GET", ruta: ruta, rol: "lector"}, &a)
	if a.Broker != "pendiente" {
		t.Fatal(a)
	}
	b.acusar()
	b.bien(pedido{metodo: "GET", ruta: ruta, rol: "lector"}, &a)
	if a.Broker != "aplicado" {
		t.Fatal(a)
	}
	w := b.pedir(pedido{metodo: "DELETE", ruta: ruta, rol: "admin", cab: map[string]string{"X-Pin": pin}})
	if w.Code != 202 || !strings.Contains(w.Body.String(), `"broker":"pendiente"`) {
		t.Fatal("revocar no es 204 hasta el acuse:", w.Code, w.Body)
	}
	b.bien(pedido{metodo: "GET", ruta: ruta, rol: "lector"}, &a)
	if a.Broker != "pendiente" || a.Revocado == nil {
		t.Fatal("revocada, pendiente en el broker:", a)
	}
	b.acusar()
	if w := b.pedir(pedido{metodo: "GET", ruta: ruta, rol: "lector"}); w.Code != 404 {
		t.Fatal("ya acusada:", w.Code)
	}

	dos, tres := b.conAgente("Dos"), b.conAgente("Tres")
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos/" + dos + "/retiro", rol: "admin"}, nil)
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos/" + dos + "/agente", rol: "admin"}, &a)
	if a.Revocado == nil || a.Broker != "pendiente" {
		t.Fatal("retirado: su credencial se revoca", a)
	}
	b.bien(pedido{metodo: "DELETE", ruta: "/api/v1/equipos/" + tres + "?confirmo=Tres", rol: "admin"}, nil)
	if o := b.s.Agentes.Ordenes(); len(o) != 0 {
		t.Fatal("el recolector los deja:", o)
	}
	if _, hay := b.s.Agentes.De(tres); hay {
		t.Fatal("borrado: sin credencial")
	}
	// Deshacer la reactivación lo deja retirado: su credencial nueva también se va.
	b.bien(pedido{metodo: "DELETE", ruta: "/api/v1/equipos/" + dos + "/retiro", rol: "admin"}, nil)
	b.acusar()
	if w := b.pedir(pedido{metodo: "POST", ruta: "/api/v1/equipos/" + dos + "/agente", rol: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 201 {
		t.Fatal(w.Code, w.Body)
	}
	var rv struct{ Datos []struct{ Id string } }
	b.bien(pedido{metodo: "GET", ruta: "/api/v1/equipos/" + dos + "/revisiones?limite=1", rol: "admin"}, &rv)
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/revisiones/" + rv.Datos[0].Id + "/deshacer", rol: "admin"}, nil)
	if _, hay := b.s.Agentes.De(dos); hay || len(b.s.Agentes.Ordenes()) != 0 {
		t.Fatal("retirado otra vez: sin credencial")
	}
}

// Release, en real.sh: tras la baja, una alta nueva del mismo equipo no hereda lo último del revocado, ni por la foto ni porque el
// recolector lo vuelva a entregar (el usuario es el mismo: sale del equipo).
func TestAltaNuevaNoHeredaLoDelRevocado(t *testing.T) {
	b := nuevoBanco(t)
	var e struct{ Id string }
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Servidor", "tipo": "servidor", "vigilancia": map[string]any{"tipo": "fuente", "puerto": nil, "seApagaAProposito": false, "calidad": false}}}, &e)
	ruta := "/api/v1/equipos/" + e.Id + "/agente"
	var n struct{ Usuario string }
	b.bien(pedido{metodo: "POST", ruta: ruta, rol: "admin", cab: map[string]string{"X-Pin": pin}}, &n)
	b.acusar()
	b.s.Agentes.Ordenes() // el núcleo ve el acuse
	b.pasa(time.Second)
	viejo := b.ahora().UTC()
	b.lote(lectura.Agentes, []lectura.DatosAgente{{Usuario: n.Usuario, Equipo: e.Id, Leido: viejo}}, 0)
	var a struct{ Ultimo *time.Time }
	if b.bien(pedido{metodo: "GET", ruta: ruta, rol: "lector"}, &a); a.Ultimo == nil {
		t.Fatal("la primera sí publicó")
	}
	if w := b.pedir(pedido{metodo: "DELETE", ruta: ruta, rol: "admin", cab: map[string]string{"X-Pin": pin}}); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	b.acusar()
	b.pasa(35 * time.Second)
	b.bien(pedido{metodo: "POST", ruta: ruta, rol: "admin", cab: map[string]string{"X-Pin": pin}}, &n)
	a.Ultimo = nil
	if b.bien(pedido{metodo: "GET", ruta: ruta, rol: "lector"}, &a); a.Ultimo != nil {
		t.Fatal("la nueva heredó lo de la foto:", a.Ultimo)
	}
	b.lote(lectura.Agentes, []lectura.DatosAgente{{Usuario: n.Usuario, Equipo: e.Id, Leido: viejo}}, 0) // el recolector todavía lo trae
	if b.bien(pedido{metodo: "GET", ruta: ruta, rol: "lector"}, &a); a.Ultimo != nil {
		t.Fatal("la nueva heredó lo que volvió a entregar el recolector:", a.Ultimo)
	}
	b.pasa(5 * time.Second)
	entre := b.ahora().UTC() // entre el alta y el acuse: puede ser del revocado
	b.lote(lectura.Agentes, []lectura.DatosAgente{{Usuario: n.Usuario, Equipo: e.Id, Leido: entre}}, 0)
	if b.bien(pedido{metodo: "GET", ruta: ruta, rol: "lector"}, &a); a.Ultimo != nil {
		t.Fatal("contó lo llegado antes del acuse:", a.Ultimo)
	}
	b.acusar()
	b.pasa(time.Second)
	b.s.Agentes.Ordenes() // el núcleo ve el acuse
	b.pasa(time.Second)
	nuevo := b.ahora().UTC()
	b.lote(lectura.Agentes, []lectura.DatosAgente{{Usuario: n.Usuario, Equipo: e.Id, Leido: nuevo}}, 0)
	if b.bien(pedido{metodo: "GET", ruta: ruta, rol: "lector"}, &a); a.Ultimo == nil || !a.Ultimo.Equal(nuevo) {
		t.Fatal("lo suyo sí:", a.Ultimo)
	}
}
