package ejecutor

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/snmp/agentefalso"
)

// En un switch que no es el principal, un puerto con vecino CDP que anuncia ser switch es un enlace y está protegido
// siempre, aunque la lista no lo nombre. Un AP de vecino (troncal o no) no lo es.
func TestEnlaceConOtroSwitchSiempreProtegido(t *testing.T) {
	b := nuevoBanco(t)
	s, ag := b.otro("sotano", `{"Gi0/7":{"aviso":"cámara"}}`)
	ag.Poner(oidModo+"."+idx(9), 1)                               // configured as a trunk: a real link
	ag.Poner(oidCDPCapacidad+"."+idx(9)+".1", "\x00\x00\x00\x28") // Switch + IGMP
	ag.Poner(oidCDPNombre+"."+idx(9)+".1", "principal.casa\n\x07\x1b")
	for _, acc := range []string{"apagar", "bounce", "vlan", "poe_apagar", "poe_reiniciar", "probar_cable"} {
		p, v := "Gi0/9", "10"
		_, err := s.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: acc, Puerto: &p, Valor: &v, PIN: pin, Origen: lan, Confirmado: true})
		if f := fallo.De(err); f == nil || f.Codigo != "protegido" || !strings.Contains(f.Mensaje, "Enlace con principal.casa") {
			t.Errorf("%s: %v", acc, err)
		}
	}
	p := "Gi0/8" // su vecino es un AP
	if _, err := s.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan}); err != nil {
		t.Error(err)
	}
	s.Esperar()
	pr, err := s.Protegidos(ctx)
	if err != nil || pr["Gi0/9"].Aviso != "Enlace con principal.casa" || len(pr["Gi0/9"].Bloquea) != 6 {
		t.Error(pr, err)
	}
}

// El principal queda exactamente como hoy: fijos y protegidos.json, aunque un vecino anuncie ser switch.
func TestElPrincipalNoProtegeEnlaces(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Poner(oidCDPCapacidad+"."+idx(9)+".1", "\x00\x00\x00\x28")
	b.ag.Poner(oidCDPNombre+"."+idx(9)+".1", "sotano.casa")
	b.bien(pedido{accion: "apagar", puerto: "Gi0/9"})
	if p, err := b.a.Protegidos(ctx); err != nil || p["Gi0/9"].Aviso != "" {
		t.Error(p, err)
	}
}

// Con el switch sin contestar, los protegidos del principal no lo esperan (son su archivo), y lo disponible dice que el switch no
// contesta: así «Refrescar» no pasa del tope del núcleo y el mensaje es el de hoy.
func TestProtegidosDelPrincipalNoEsperanAlSwitch(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Mudo(true)
	ini := time.Now()
	if p, err := b.a.Protegidos(ctx); err != nil || p["Gi0/7"].Aviso == "" {
		t.Fatal(p, err)
	}
	if d := time.Since(ini); d > 100*time.Millisecond {
		t.Error("esperó al switch:", d)
	}
	_, err := b.a.Disponibles(ctx)
	if f := fallo.De(err); f == nil || f.Texto == nil || f.Texto.Clave != "error.switch.no_contesta" {
		t.Error(err)
	}
	if d := time.Since(ini); d > 15*time.Second {
		t.Error(d)
	}
}

// otro switch del ejecutor: su propio agente, su lista y su diario; el PIN y el turno, los del principal.
func (b *banco) otro(clave, protegidos string) (*Acciones, *agentefalso.Agente) {
	return b.otroCon(clave, protegidos, true)
}

// otroCon: cdp dice si su tabla CDP trae un vecino (un AP en Gi0/8); sin él, con puertos arriba, no se sabe cuál es el enlace.
func (b *banco) otroCon(clave, protegidos string, cdp bool) (*Acciones, *agentefalso.Agente) {
	b.t.Helper()
	v := map[string]any{oidNombre + ".1": "Vl1", oidVLANs + ".1.1": 1}
	if cdp {
		v[oidCDPCapacidad+"."+idx(8)+".1"], v[oidCDPNombre+"."+idx(8)+".1"] = "\x00\x00\x00\x02", "AP-Norte"
	}
	for _, n := range []int{7, 8, 9} {
		i := idx(n)
		v[oidNombre+"."+i], v[oidAdmin+"."+i], v[oidOper+"."+i], v[oidAlias+"."+i], v[oidVLAN+"."+i], v[oidTroncal+"."+i] = fmt.Sprintf("Gi0/%d", n), 1, 1, "", 1, 2
	}
	ag := agentefalso.Nuevo(b.t, v)
	ag.Reaccionar(reaccion)
	c, err := snmp.Nuevo(snmp.Config{Host: "127.0.0.1", Puerto: ag.Puerto, Usuario: agentefalso.Usuario, Auth: agentefalso.Auth, Priv: agentefalso.Priv, Espera: 150 * time.Millisecond})
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(c.Cerrar)
	ruta := filepath.Join(b.dir, "protegidos-"+clave+".json")
	if protegidos != "" {
		os.WriteFile(ruta, []byte(protegidos), 0o600)
	}
	a, err := Nuevas(Config{Clave: clave, Turno: b.a.turno, Protegidos: ruta, Diario: filepath.Join(b.dir, "acciones-"+clave+".jsonl"), LAN: b.a.c.LAN, VPN: b.a.c.VPN},
		c, b.a.guardia, slog.New(slog.DiscardHandler), b.reloj.ahora)
	if err != nil {
		b.t.Fatal("otro switch sin lista no detiene al ejecutor:", err)
	}
	a.esperar = b.a.esperar
	return a, ag
}

func TestOtroSwitchSinListaNoSeEscribe(t *testing.T) {
	for _, lista := range []string{"", "{}", "no es json"} {
		b := nuevoBanco(t)
		s, ag := b.otro("sotano", lista)
		p := "Gi0/9"
		_, err := s.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan})
		if f := fallo.De(err); f == nil || f.HTTP != 503 || len(ag.Escrituras()) != 0 {
			t.Errorf("%q: %v %v", lista, err, ag.Escrituras())
		}
		b.bien(pedido{accion: "apagar"}) // el principal, como siempre
	}
}

func TestOtroSwitchConListaSinLosFijosDelPrincipal(t *testing.T) {
	b := nuevoBanco(t)
	s, ag := b.otro("sotano", `{"Gi0/9":{"bloquea":["apagar"],"aviso":"cámara"}}`)
	p := "Gi0/7" // en el principal está protegido; aquí es un puerto cualquiera
	e, err := s.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan})
	if err != nil || e.Switch != "sotano" {
		t.Fatal(e, err)
	}
	s.Esperar()
	if ag.Valor(oidAdmin+"."+idx(7)) != 2 || b.ag.Valor(oidAdmin+"."+idx(7)) != 1 {
		t.Error("se escribió en el que no era")
	}
	if x, err := s.Estado(e.ID); err != nil || x.Fase != ordenes.Hecha || x.Switch != "sotano" {
		t.Error(x, err)
	}
	p = "Gi0/9"
	if _, err := s.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan}); fallo.De(err) == nil || fallo.De(err).Codigo != "protegido" {
		t.Error(err)
	}
	if b.a.turno != s.turno {
		t.Error("una a la vez en toda la casa: el turno es el mismo")
	}
}

// Las rutas del ejecutor con dos switches: lo que se pide va al de su clave y se encuentra por id; una clave que no hay no existe.
func TestRutasConDosSwitches(t *testing.T) {
	b := nuevoBanco(t)
	s, ag := b.otro("sotano", `{"Gi0/9":{"bloquea":["apagar"],"aviso":"cámara"}}`)
	ruta := filepath.Join(t.TempDir(), "e.sock")
	l, err := firma.Escuchar(ruta)
	if err != nil {
		t.Fatal(err)
	}
	llave := firma.Llave("0123456789abcdef0123456789abcdef")
	srv := &http.Server{Handler: firma.Exigir(llave, time.Now, Servidor(b.a.guardia, b.a, nil, &Luz{}, nil, Otro{Clave: "sotano", A: s}))}
	go srv.Serve(l)
	defer srv.Close()
	cl := firma.NuevoCliente(ruta, llave)
	var claves []string
	if err := cl.Pedir(ctx, "GET", "/switches", nil, &claves); err != nil || strings.Join(claves, ",") != "switch,sotano" {
		t.Error(claves, err)
	}
	p := "Gi0/7"
	var e ordenes.Estado
	if err := cl.Pedir(ctx, "POST", "/acciones", ordenes.Accion{Switch: "sotano", ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan}, &e); err != nil || e.Switch != "sotano" {
		t.Fatal(e, err)
	}
	s.Esperar()
	if ag.Valor(oidAdmin+"."+idx(7)) != 2 || b.ag.Valor(oidAdmin+"."+idx(7)) != 1 {
		t.Error("se escribió en el que no era")
	}
	var x ordenes.Estado
	if err := cl.Pedir(ctx, "GET", "/acciones/"+e.ID, nil, &x); err != nil || x.Fase != ordenes.Hecha {
		t.Error(x, err)
	}
	if err := cl.Pedir(ctx, "POST", "/acciones", ordenes.Accion{Switch: "nada", ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan}, nil); fallo.De(err) == nil || fallo.De(err).HTTP != 404 {
		t.Error(err)
	}
	var prot map[string]ordenes.Protegido
	if err := cl.Pedir(ctx, "GET", "/protegidos?switch=sotano", nil, &prot); err != nil || prot["Gi0/9"].Aviso != "cámara" || prot["Gi0/7"].Aviso != "" {
		t.Error(prot, err)
	}
	if err := cl.Pedir(ctx, "GET", "/protegidos", nil, &prot); err != nil || prot["Gi0/7"].Aviso == "" {
		t.Error("el principal, con sus fijos:", prot, err)
	}
}

// Sin su lista, sus acciones disponibles dicen por qué no (sin_protegidos), puerto por puerto.
func TestOtroSwitchSinListaDiceQueNo(t *testing.T) {
	b := nuevoBanco(t)
	s, _ := b.otro("sotano", "")
	d, err := s.Disponibles(ctx)
	if err != nil || len(d) != 4 {
		t.Fatal(d, err)
	}
	for _, x := range d {
		if x.MotivoNo == nil || *x.MotivoNo != ordenes.SinProtegidos || len(x.Acciones) != 0 {
			t.Errorf("%+v", x)
		}
	}
}

// sinCDP: un switch cuya tabla CDP no se deja leer.
type sinCDP struct{ equipo }

func (s sinCDP) Tabla(ctx context.Context, oid string) (map[string]snmp.Valor, error) {
	if strings.HasPrefix(oid, ".1.3.6.1.4.1.9.9.23.") {
		return nil, errors.New("sin permiso")
	}
	return s.equipo.Tabla(ctx, oid)
}

// Sin poder leer CDP no se sabe cuál es el enlace: a otro switch no se le escribe (sin_cdp). Una tabla vacía con puertos arriba es lo
// mismo (la vista no la deja ver). El principal sigue como hoy.
func TestOtroSwitchSinCDPNoSeEscribe(t *testing.T) {
	b := nuevoBanco(t)
	s, ag := b.otroCon("sotano", `{"Gi0/9":{"bloquea":["apagar"],"aviso":"cámara"}}`, false)
	p := "Gi0/7"
	pedir := func(a *Acciones) error {
		_, err := a.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan})
		return err
	}
	for nombre, a := range map[string]*Acciones{"vacía con puertos arriba": s, "lectura fallida": b.con(s, sinCDP{s.e})} {
		if f := fallo.De(pedir(a)); f == nil || f.HTTP != 503 || !strings.Contains(f.Mensaje, "CDP") {
			t.Errorf("%s: %v", nombre, f)
		}
		d, err := a.Disponibles(ctx)
		if err != nil || d[1].MotivoNo == nil || *d[1].MotivoNo != ordenes.SinCDP {
			t.Errorf("%s: %+v %v", nombre, d, err)
		}
	}
	if len(ag.Escrituras()) != 0 {
		t.Error(ag.Escrituras())
	}
	ag.Poner(oidCDPCapacidad+"."+idx(8)+".1", "\x00\x00\x00\x02") // con un vecino que se lee, ya se sabe
	ag.Poner(oidCDPNombre+"."+idx(8)+".1", "AP-Norte")
	s.mu.Lock()
	s.vista = nil
	s.mu.Unlock()
	if err := pedir(s); err != nil {
		t.Error(err)
	}
	s.Esperar()
	principal := b.con(b.a, sinCDP{b.a.e}) // el principal no lee de más: sin CDP escribe como siempre
	b.a = principal
	b.bien(pedido{accion: "apagar"})
}

// con: las mismas acciones sobre otro equipo (para fallar a propósito una lectura).
func (b *banco) con(a *Acciones, e equipo) *Acciones {
	b.t.Helper()
	x, err := Nuevas(a.c, e, a.guardia, slog.New(slog.DiscardHandler), b.reloj.ahora)
	if err != nil {
		b.t.Fatal(err)
	}
	x.esperar = a.esperar
	return x
}

// ocupado dice qué acción tiene el turno, en qué switch y en qué puerto, aunque sea de otro switch.
func TestOcupadoDiceQuienYDonde(t *testing.T) {
	b := nuevoBanco(t)
	s, _ := b.otro("sotano", `{"Gi0/9":{"aviso":"cámara"}}`)
	p := "Gi0/7"
	b.a.turno.Lock()
	b.a.turno.poner(&ordenes.Estado{ID: ids.Nuevo(), Accion: "bounce", Puerto: texto("Gi0/5"), Inicio: b.reloj.ahora(), DuraS: 60})
	_, err := s.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan})
	if f := fallo.De(err); f == nil || f.Codigo != "ocupado" || !strings.Contains(f.Mensaje, "Gi0/5") || !strings.Contains(f.Mensaje, "switch") {
		t.Error(err)
	}
	b.a.turno.poner(&ordenes.Estado{ID: ids.Nuevo(), Switch: "sotano", Accion: "apagar", Puerto: texto("Gi0/7"), Inicio: b.reloj.ahora(), DuraS: 60})
	_, err = b.pedir(pedido{accion: "apagar"})
	if f := fallo.De(err); f == nil || f.Codigo != "ocupado" || !strings.Contains(f.Mensaje, "sotano") || !strings.Contains(f.Mensaje, "Gi0/7") {
		t.Error(err)
	}
	b.a.turno.poner(nil)
	b.a.turno.Unlock()
}

// Las copias TFTP de varios switches van una a la vez: todas usan el mismo receptor.
func TestCopiasUnaALaVez(t *testing.T) {
	var turno sync.Mutex
	a := &Copiador{Publicado: true, Turno: &turno}
	turno.Lock()
	defer turno.Unlock()
	if _, err := a.Copiar(ctx, ordenes.Corriendo); fallo.De(err) == nil || fallo.De(err).Codigo != "ocupado" {
		t.Error(err)
	}
}

// DELETE /permisos/{id} toca solo el archivo del switch de ese permiso; un plan para otro switch se niega.
func TestPermisoYPlanDeOtroSwitch(t *testing.T) {
	b := nuevoBanco(t)
	s, _ := b.otro("sotano", `{"Gi0/9":{"aviso":"cámara"}}`)
	id := ids.Nuevo()
	s.perm.l = []ordenes.Permiso{{ID: id, Switch: "sotano", Accion: "apagar", Puerto: "Gi0/7"}}
	ruta := filepath.Join(t.TempDir(), "e.sock")
	l, err := firma.Escuchar(ruta)
	if err != nil {
		t.Fatal(err)
	}
	llave := firma.Llave("0123456789abcdef0123456789abcdef")
	srv := &http.Server{Handler: firma.Exigir(llave, time.Now, Servidor(b.a.guardia, b.a, nil, &Luz{}, nil, Otro{Clave: "sotano", A: s}))}
	go srv.Serve(l)
	defer srv.Close()
	cl := firma.NuevoCliente(ruta, llave)
	if err := cl.Pedir(ctx, "DELETE", "/permisos/"+id, nil, nil); err != nil || len(s.Permisos()) != 0 {
		t.Fatal(err, s.Permisos())
	}
	if _, err := os.Stat(b.a.rutaPermisos()); !errors.Is(err, os.ErrNotExist) {
		t.Error("se escribió el archivo del principal:", err)
	}
	if err := cl.Pedir(ctx, "POST", "/planes", ordenes.Plan{Switch: "sotano", ID: ids.Nuevo(), Puerto: "Gi0/7", PIN: pin, Origen: lan}, nil); fallo.De(err) == nil || fallo.De(err).Codigo != "solo_acciones" {
		t.Error(err)
	}
}

// Audit 0.3 E3: a device on an access port could make its own port «protected» by announcing itself as a switch over CDP, and the
// owner could no longer turn it off. CDP only protects a port configured as a trunk; the neighbor's name arrives cleaned.
func TestCDPFalsoNoProtegeSuPuerto(t *testing.T) {
	b := nuevoBanco(t)
	s, ag := b.otro("sotano", `{"Gi0/7":{"aviso":"cámara"}}`)
	ag.Poner(oidCDPCapacidad+"."+idx(8)+".1", "\x00\x00\x00\x28") // it says it is a switch, on an access port
	ag.Poner(oidCDPNombre+"."+idx(8)+".1", "principal.casa")
	p := "Gi0/8"
	if _, err := s.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan}); err != nil {
		t.Fatal("an access port is not a link because its device says so:", err)
	}
	s.Esperar()
	if pr, err := s.Protegidos(ctx); err != nil || pr["Gi0/8"].Aviso != "" {
		t.Fatal(pr, err)
	}
}
