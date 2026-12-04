package ejecutor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/snmp"
	"tonatiuh/backend/internal/snmp/agentefalso"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/textos/catalogo"
)

var ctx = context.Background()

const pin, lan, vpn = "482913", "192.0.2.60", "198.51.100.5"

type reloj struct {
	mu sync.Mutex
	t  time.Time
}

func (r *reloj) ahora() time.Time     { r.mu.Lock(); defer r.mu.Unlock(); return r.t }
func (r *reloj) pasa(d time.Duration) { r.mu.Lock(); r.t = r.t.Add(d); r.mu.Unlock() }

type banco struct {
	t       *testing.T
	a       *Acciones
	ag      *agentefalso.Agente
	reloj   *reloj
	dir     string
	cliente *snmp.Cliente
	mu      sync.Mutex
	esperas []time.Duration
}

func idx(n int) string { return strconv.Itoa(10100 + n) }

func archivoPIN(t *testing.T, dir string) string {
	t.Helper()
	h, err := hashearCon(pin, []byte("0123456789abcdef"), 1000)
	if err != nil {
		t.Fatal(err)
	}
	r := filepath.Join(dir, "pin.env")
	os.WriteFile(r, []byte("# PIN\nPIN_HASH="+h+"\n"), 0o600)
	return r
}

func nuevoBanco(t *testing.T) *banco {
	t.Helper()
	v := map[string]any{oidNombre + ".1": "Vl1", oidVLANs + ".1.1": 1, oidVLANs + ".1.2": 1, oidVLANs + ".1.10": 1, oidVLANs + ".1.1002": 1}
	for _, p := range []struct {
		n, admin, oper, troncal int
		poe                     bool
	}{{1, 1, 1, 2, true}, {3, 1, 1, 2, true}, {5, 1, 1, 2, true}, {9, 1, 1, 1, true}, {16, 2, 2, 2, false}} {
		i := idx(p.n)
		v[oidNombre+"."+i], v[oidAdmin+"."+i], v[oidOper+"."+i] = fmt.Sprintf("Gi0/%d", p.n), p.admin, p.oper
		v[oidAlias+"."+i], v[oidVLAN+"."+i], v[oidTroncal+"."+i] = "", 1, p.troncal
		if p.poe {
			v[fmt.Sprintf("%s.1.%d", oidPoE, p.n)], v[fmt.Sprintf("%s.1.%d", oidPoEEst, p.n)] = 1, 3
		}
	}
	b := &banco{t: t, ag: agentefalso.Nuevo(t, v), reloj: &reloj{t: time.Unix(1_800_000_000, 0)}, dir: t.TempDir()}
	b.ag.Reaccionar(reaccion)
	var err error
	if b.cliente, err = snmp.Nuevo(snmp.Config{Host: "127.0.0.1", Puerto: b.ag.Puerto, Usuario: agentefalso.Usuario, Auth: agentefalso.Auth, Priv: agentefalso.Priv, Espera: 150 * time.Millisecond}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(b.cliente.Cerrar)
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/3":{"bloquea":["apagar"],"aviso":"TP-Link"},"Gi0/1":{"aviso":"se corta internet","vpnBloquea":["apagar"]}}`), 0o600)
	b.reiniciar()
	return b
}

func (b *banco) reiniciar() {
	b.t.Helper()
	a, err := Nuevas(Config{Protegidos: filepath.Join(b.dir, "protegidos.json"), Diario: filepath.Join(b.dir, "acciones.jsonl"),
		LAN: []netip.Prefix{netip.MustParsePrefix("192.0.2.0/24")}, VPN: []netip.Prefix{netip.MustParsePrefix("198.51.100.0/24")}},
		b.cliente, NuevaGuardia(archivoPIN(b.t, b.dir), b.reloj.ahora), slog.New(slog.DiscardHandler), b.reloj.ahora)
	if err != nil {
		b.t.Fatal(err)
	}
	a.esperar = func(_ context.Context, d time.Duration) {
		b.mu.Lock()
		b.esperas = append(b.esperas, d)
		b.mu.Unlock()
		b.reloj.pasa(d)
	}
	b.a = a
}

// reaccion: el enlace sigue al estado administrativo y la copia termina al momento.
func reaccion(v map[string]any, e agentefalso.Escritura) (bool, error) {
	if p, hay := strings.CutPrefix(e.OID, oidAdmin+"."); hay {
		v[oidOper+"."+p] = map[any]int{1: 1, 2: 2}[e.Valor]
	}
	if f, hay := strings.CutPrefix(e.OID, oidCopia+".14."); hay && e.Valor == 4 {
		v[oidCopia+".10."+f] = copiaExito
	}
	return false, nil
}

type pedido struct {
	accion, puerto, pin, origen string
	valor                       *string
	confirmado                  bool
}

func texto(s string) *string { return &s }

func (b *banco) pedir(p pedido) (ordenes.Estado, error) {
	b.t.Helper()
	if p.puerto == "" && p.accion != "guardar" {
		p.puerto = "Gi0/5"
	}
	if p.pin == "" {
		p.pin = pin
	}
	if p.origen == "" {
		p.origen = lan
	}
	o := ordenes.Accion{ID: ids.Nuevo(), Accion: p.accion, Valor: p.valor, PIN: p.pin, Origen: p.origen, Confirmado: p.confirmado}
	if p.puerto != "" {
		o.Puerto = &p.puerto
	}
	e, err := b.a.Ejecutar(ctx, o)
	if err != nil {
		return e, err
	}
	b.a.Esperar()
	e, err = b.a.Estado(o.ID)
	campos := map[string]string{}
	if e.Detalle != "" {
		campos["detalle"] = e.Detalle
	}
	if p.accion != "vlan" && p.accion != "descripcion" {
		for k, v := range map[string]*string{"antes": e.Antes, "despues": e.Despues} {
			if v != nil {
				campos[k] = *v
			}
		}
	}
	if m := catalogo.Mismos(e.Textos, campos); m != nil {
		b.t.Errorf("%s: %v", p.accion, m)
	}
	return e, err
}

func (b *banco) bien(p pedido) ordenes.Estado {
	b.t.Helper()
	e, err := b.pedir(p)
	if err != nil || e.Fase != ordenes.Hecha {
		b.t.Fatalf("%+v %v", e, err)
	}
	return e
}

func codigo(err error) int {
	if f := fallo.De(err); f != nil {
		return f.HTTP
	}
	return 0
}

func (b *banco) en(oid string) (r []any) {
	for _, e := range b.ag.Escrituras() {
		if e.OID == oid {
			r = append(r, e.Valor)
		}
	}
	return r
}

func TestApagarVerifica(t *testing.T) {
	b := nuevoBanco(t)
	e := b.bien(pedido{accion: "apagar"})
	if ver(e.Antes) != "arriba" || ver(e.Despues) != "apagado" || *e.Puerto != "Gi0/5" || e.Fin == nil {
		t.Fatalf("%+v", e)
	}
	if !slices.Equal(b.en(oidAdmin+"."+idx(5)), []any{2}) {
		t.Fatal(b.ag.Escrituras())
	}
	if e = b.bien(pedido{accion: "prender"}); ver(e.Despues) != "arriba" {
		t.Fatalf("%+v", e)
	}
}

func TestSiNoQuedoNoDiceQueSi(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) { return true, nil }) // aplica y no contesta: no se sabe
	if e, err := b.pedir(pedido{accion: "apagar"}); err != nil || e.Fase != ordenes.Fallo || e.Detalle != "el equipo no contesta" || !strings.Contains(e.Crudo, "SNMP") {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestBounce(t *testing.T) {
	b := nuevoBanco(t)
	b.bien(pedido{accion: "bounce"})
	if !slices.Equal(b.en(oidAdmin+"."+idx(5)), []any{2, 1}) || !slices.Contains(b.esperas, esperaApagado) {
		t.Fatal(b.ag.Escrituras(), b.esperas)
	}
}

func TestBounceDeApagadoNoLoPrende(t *testing.T) {
	b := nuevoBanco(t)
	e, err := b.pedir(pedido{accion: "bounce", puerto: "Gi0/16"})
	if err != nil || e.Fase != ordenes.Fallo || !strings.Contains(e.Detalle, "prender") || len(b.ag.Escrituras()) != 0 {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestBounceNuncaAMedias(t *testing.T) {
	n := 0
	for nombre, c := range map[string]struct {
		reacciona func(v map[string]any, e agentefalso.Escritura) (bool, error)
		fase      string
		detalle   string
		admin     int
	}{
		"«apagar» se aplicó pero no contestó": {func(v map[string]any, e agentefalso.Escritura) (bool, error) {
			_, _ = reaccion(v, e)
			return e.Valor == 2, nil
		}, ordenes.Hecha, "", 1},
		"«prender» falla una vez": {func(v map[string]any, e agentefalso.Escritura) (bool, error) {
			if e.Valor == 1 {
				if n++; n == 1 {
					return false, errors.New("no")
				}
			}
			return reaccion(v, e)
		}, ordenes.Hecha, "", 1},
		"«prender» nunca entra": {func(v map[string]any, e agentefalso.Escritura) (bool, error) {
			if e.Valor == 1 {
				return false, errors.New("no")
			}
			return reaccion(v, e)
		}, ordenes.Fallo, "quedó abajo", 2},
		"el enlace no vuelve": {func(v map[string]any, e agentefalso.Escritura) (bool, error) {
			v[oidOper+"."+idx(5)] = 2
			return false, nil
		}, ordenes.Fallo, "el enlace no volvió", 1},
	} {
		t.Run(nombre, func(t *testing.T) {
			b := nuevoBanco(t)
			b.ag.Reaccionar(c.reacciona)
			e, err := b.pedir(pedido{accion: "bounce"})
			if err != nil || e.Fase != c.fase || !strings.Contains(e.Detalle, c.detalle) || b.ag.Valor(oidAdmin+"."+idx(5)) != c.admin {
				t.Fatalf("%+v %v admin=%v", e, err, b.ag.Valor(oidAdmin+"."+idx(5)))
			}
		})
	}
}

func TestLecturaFinalFallaDiceDesconocido(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if e.Valor == 1 {
			delete(v, oidAdmin+"."+idx(5))
			delete(v, oidOper+"."+idx(5))
			return false, nil
		}
		return reaccion(v, e)
	})
	b.a.e = borraTras{b.a.e, b.ag}
	e, err := b.pedir(pedido{accion: "bounce"})
	if err != nil || e.Fase != ordenes.Fallo || !strings.Contains(e.Detalle, "desconocido") || !slices.Equal(b.en(oidAdmin+"."+idx(5)), []any{2, 1}) {
		t.Fatalf("%+v %v", e, err)
	}
}

// borraTras: después de prender, el switch deja de contestar.
type borraTras struct {
	equipo
	ag *agentefalso.Agente
}

func (x borraTras) Escribir(ctx context.Context, c ...snmp.Cambio) error {
	err := x.equipo.Escribir(ctx, c...)
	if c[0].Valor == 1 {
		x.ag.Mudo(true)
	}
	return err
}

func TestPoE(t *testing.T) {
	b := nuevoBanco(t)
	if e := b.bien(pedido{accion: "poe_reiniciar"}); ver(e.Despues) != "prendido" || !slices.Equal(b.en(oidPoE+".1.5"), []any{2, 1}) {
		t.Fatalf("%+v", e)
	}
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) { return e.Valor == 2, nil })
	if e := b.bien(pedido{accion: "poe_reiniciar"}); ver(e.Despues) != "prendido" {
		t.Fatalf("%+v", e)
	}
	b.ag.Reaccionar(reaccion)
	if e := b.bien(pedido{accion: "poe_apagar"}); ver(e.Antes) != "prendido" || ver(e.Despues) != "apagado" {
		t.Fatalf("%+v", e)
	}
}

func TestProtegidos(t *testing.T) {
	b := nuevoBanco(t)
	for _, a := range []string{"apagar", "bounce", "vlan", "poe_apagar", "poe_reiniciar", "probar_cable"} {
		if _, err := b.pedir(pedido{accion: a, puerto: "Gi0/3", valor: texto("10"), confirmado: true}); codigo(err) != 403 {
			t.Fatal(a, err)
		}
	}
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{}`), 0o600) // aunque el archivo no diga nada
	if _, err := b.pedir(pedido{accion: "apagar", puerto: "Gi0/3", confirmado: true}); codigo(err) != 403 {
		t.Fatal(err)
	}
	if _, err := b.pedir(pedido{accion: "vlan", puerto: "Gi0/1", valor: texto("10"), confirmado: true}); codigo(err) != 403 { // la del módem, tampoco
		t.Fatal(err)
	}
	for _, p := range []string{"gi0/3", "Gi0/03", "GigabitEthernet0/3", " Gi0/3", "Gi0/3\x00", "10103", "Vl1"} {
		if _, err := b.pedir(pedido{accion: "apagar", puerto: p, confirmado: true}); codigo(err) != 400 {
			t.Fatalf("%q %v", p, err)
		}
	}
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{mal`), 0o600)
	if _, err := b.pedir(pedido{accion: "apagar"}); codigo(err) != 503 {
		t.Fatal("sin la lista no se toca nada", err)
	}
	os.Remove(filepath.Join(b.dir, "protegidos.json"))
	if _, err := b.pedir(pedido{accion: "apagar"}); codigo(err) != 503 {
		t.Fatal("sin la lista no se toca nada", err)
	}
	if len(b.ag.Escrituras()) != 0 {
		t.Fatal(b.ag.Escrituras())
	}
}

func TestElIndiceCambioDePuerto(t *testing.T) {
	b := nuevoBanco(t)
	if _, err := b.a.Disponibles(ctx); err != nil { // deja la vista en memoria
		t.Fatal(err)
	}
	b.ag.Poner(oidNombre+"."+idx(5), "Gi0/3") // el switch reinició y renumeró
	e, err := b.pedir(pedido{accion: "apagar"})
	if err != nil || e.Fase != ordenes.Fallo || len(b.ag.Escrituras()) != 0 {
		t.Fatalf("escribió en otro puerto: %+v %v", e, err)
	}
}

func TestAvisoPideConfirmar(t *testing.T) {
	b := nuevoBanco(t)
	_, err := b.pedir(pedido{accion: "apagar", puerto: "Gi0/1"})
	if codigo(err) != 428 || !strings.Contains(err.Error(), "se corta internet") {
		t.Fatal(err)
	}
	b.bien(pedido{accion: "apagar", puerto: "Gi0/1", confirmado: true})
}

func TestVPN(t *testing.T) {
	b := nuevoBanco(t)
	if _, err := b.pedir(pedido{accion: "apagar", puerto: "Gi0/1", origen: vpn, confirmado: true}); codigo(err) != 403 {
		t.Fatal(err)
	}
	b.bien(pedido{accion: "bounce", puerto: "Gi0/1", origen: vpn, confirmado: true})
	for _, o := range []string{"172.17.0.1", "no-es-ip", "203.0.113.4", "::1"} {
		if _, err := b.pedir(pedido{accion: "apagar", origen: o}); codigo(err) != 403 {
			t.Fatal(o, err)
		}
	}
	b.bien(pedido{accion: "apagar", origen: "::ffff:192.0.2.60"})
}

func TestPIN(t *testing.T) {
	b := nuevoBanco(t)
	for i, p := range []string{"000000", "  ", "1", "x", strings.Repeat("9", 100)} {
		_, err := b.pedir(pedido{accion: "apagar", pin: p})
		if codigo(err) != 401 || (fallo.De(err).Detalle["bloqueo"] == true) != (i == 4) {
			t.Fatal(i, err, fallo.De(err).Detalle)
		}
	}
	if _, err := b.pedir(pedido{accion: "apagar"}); codigo(err) != 423 {
		t.Fatal(err)
	}
	if err := b.a.guardia.Verificar(pin); codigo(err) != 423 {
		t.Fatal("el bloqueo vale para todo", err)
	}
	if len(b.ag.Escrituras()) != 0 {
		t.Fatal("tocó el switch")
	}
	b.reloj.pasa(bloqueo + time.Second)
	b.bien(pedido{accion: "apagar"})
	for range 4 {
		b.pedir(pedido{accion: "apagar", pin: "1"})
	}
	b.bien(pedido{accion: "prender"}) // el acierto reinicia la cuenta
	for range 4 {
		b.pedir(pedido{accion: "apagar", pin: "1"})
	}
	b.bien(pedido{accion: "apagar"})
}

func TestPINSimultaneos(t *testing.T) {
	g := NuevaGuardia(archivoPIN(t, t.TempDir()), time.Now)
	var wg sync.WaitGroup
	var mu sync.Mutex
	n := map[int]int{}
	for range 20 {
		wg.Go(func() { err := g.Verificar("000000"); mu.Lock(); n[codigo(err)]++; mu.Unlock() })
	}
	wg.Wait()
	if n[401] != 5 || n[423] != 15 {
		t.Fatal(n)
	}
}

func TestFormatoDelPINDeHoy(t *testing.T) {
	h, _ := hashearCon("123456", make([]byte, 16), 1000)
	if h != "pbkdf2_sha256$1000$00000000000000000000000000000000$c4b2f911865b1a55abf7deb663563bef104af632bfc246b91581ea0eac11630f" { // calculado con legado/app/catalyst/pin.py
		t.Fatal(h)
	}
	d := t.TempDir()
	for nombre, v := range map[string]string{"vacío": "", "texto": "PIN_HASH=texto\n", "cero": "PIN_HASH=pbkdf2_sha256$0$" + strings.Repeat("0", 32) + "$" + strings.Repeat("0", 64)} {
		os.WriteFile(filepath.Join(d, "p"), []byte(v), 0o600)
		g := NuevaGuardia(filepath.Join(d, "p"), time.Now)
		if g.Activa() || codigo(g.Verificar("123456")) != 503 {
			t.Fatal(nombre)
		}
	}
	if NuevaGuardia("/no/existe", time.Now).Activa() {
		t.Fatal()
	}
}

func TestValidaciones(t *testing.T) {
	b := nuevoBanco(t)
	for _, p := range []pedido{{accion: "descripcion", valor: texto(strings.Repeat("x", 65))}, {accion: "descripcion", valor: texto("cámara")}, {accion: "descripcion", valor: texto("a\nb")},
		{accion: "vlan", valor: texto("99")}, {accion: "vlan", puerto: "Gi0/9", valor: texto("10")}, {accion: "formatear"}, {accion: "apagar", puerto: "Gi0/99"},
		{accion: "poe_apagar", puerto: "Gi0/16"}, {accion: "vlan", valor: texto("diez")}, {accion: "vlan"}, {accion: "vlan", valor: texto("1002")}, {accion: "guardar", puerto: "Gi0/5"}, {accion: "apagar", puerto: "{}"}} {
		if _, err := b.pedir(p); codigo(err) != 400 {
			t.Fatalf("%+v %v", p, err)
		}
	}
	if _, err := b.a.Ejecutar(ctx, ordenes.Accion{Accion: "guardar", PIN: pin, Origen: lan}); codigo(err) != 400 {
		t.Fatal("sin id", err)
	}
	if len(b.ag.Escrituras()) != 0 {
		t.Fatal(b.ag.Escrituras())
	}
}

func TestDescripcionYVLAN(t *testing.T) {
	b := nuevoBanco(t)
	if e := b.bien(pedido{accion: "descripcion", valor: texto(`Camara "patio" \ 1`)}); ver(e.Despues) != `Camara "patio" \ 1` {
		t.Fatalf("%+v", e)
	}
	if e := b.bien(pedido{accion: "vlan", valor: texto("10")}); ver(e.Antes) != "1" || ver(e.Despues) != "10" {
		t.Fatalf("%+v", e)
	}
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) { return false, errors.New("notWritable") })
	if e, err := b.pedir(pedido{accion: "vlan", valor: texto("2")}); err != nil || e.Fase != ordenes.Fallo {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestGuardar(t *testing.T) {
	b := nuevoBanco(t)
	if e := b.bien(pedido{accion: "guardar"}); e.Puerto != nil {
		t.Fatalf("%+v", e)
	}
	w := b.ag.Escrituras()
	if len(w) != 4 || w[3].Valor != 6 {
		t.Fatal("la fila temporal se destruye siempre", w)
	}
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if f, hay := strings.CutPrefix(e.OID, oidCopia+".14."); hay && e.Valor == 4 {
			v[oidCopia+".10."+f] = copiaFalla
		}
		return false, nil
	})
	if e, _ := b.pedir(pedido{accion: "guardar"}); e.Fase != ordenes.Fallo || !strings.Contains(e.Detalle, "falla") {
		t.Fatalf("%+v", e)
	}
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if f, hay := strings.CutPrefix(e.OID, oidCopia+".14."); hay {
			v[oidCopia+".10."+f] = 2
		}
		return false, nil
	})
	if e, _ := b.pedir(pedido{accion: "guardar"}); !strings.Contains(e.Detalle, "tiempo agotado") {
		t.Fatalf("%+v", e)
	}
}

func TestProbarCable(t *testing.T) {
	b := nuevoBanco(t)
	i := idx(5)
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		if e.OID == oidCable+".1."+i {
			e.Valor = 2
			v[oidCable+".2."+i], v[oidCable+".4."+i] = 1, 1
			for par := 1; par <= 4; par++ {
				for col, x := range map[int]int{3: 12, 5: -1, 7: 2, 8: 2} {
					v[fmt.Sprintf("%s.%d.%s.%d", oidCablePar, col, i, par)] = x
				}
			}
			v[fmt.Sprintf("%s.8.%s.3", oidCablePar, i)], v[fmt.Sprintf("%s.5.%s.3", oidCablePar, i)] = 5, 7
		}
		return false, nil
	})
	e := b.bien(pedido{accion: "probar_cable"})
	if e.Detalle != ver(e.Despues) {
		t.Fatal(e.Detalle)
	}
	if ver(e.Despues) != "par 1-2 bien (12 m) · par 3-6 bien (12 m) · par 4-5 abierto a 7 m · par 7-8 bien (12 m)" {
		t.Fatal(ver(e.Despues))
	}
	// 1.21: de qué es la distancia: el largo del par bien, la distancia a la falla del abierto
	pp, _ := e.Textos["despues"].Datos["pares"].([]textos.Par)
	if len(pp) != 4 || pp[0].DistanciaEs == nil || *pp[0].DistanciaEs != "largo" || pp[2].DistanciaEs == nil || *pp[2].DistanciaEs != "falla" {
		t.Fatalf("%+v", pp)
	}
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		v[oidCable+".2."+i] = 6
		return false, nil
	})
	if e, _ = b.pedir(pedido{accion: "probar_cable"}); !strings.Contains(e.Detalle, "apagado") {
		t.Fatalf("%+v", e)
	}
}

func TestUnaALaVezYSobreviveAlQuePidio(t *testing.T) {
	b := nuevoBanco(t)
	sigue, entro := make(chan struct{}), make(chan struct{})
	var una sync.Once
	b.a.esperar = func(context.Context, time.Duration) { una.Do(func() { close(entro); <-sigue }) }
	c, cancelar := context.WithCancel(ctx)
	p := "Gi0/5"
	o := ordenes.Accion{ID: ids.Nuevo(), Accion: "bounce", Puerto: &p, PIN: pin, Origen: lan}
	e, err := b.a.Ejecutar(c, o)
	if err != nil || e.Fase != ordenes.EnCurso {
		t.Fatalf("%+v %v", e, err)
	}
	<-entro
	cancelar() // el núcleo se fue a media acción
	if _, err := b.a.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan}); codigo(err) != 409 {
		t.Fatal(err)
	}
	close(sigue)
	b.a.Esperar()
	if e, _ = b.a.Estado(o.ID); e.Fase != ordenes.Hecha || b.ag.Valor(oidAdmin+"."+idx(5)) != 1 {
		t.Fatalf("%+v", e)
	}
	b.a.esperar = func(context.Context, time.Duration) {}
	b.bien(pedido{accion: "apagar"})
}

type explota struct{ equipo }

func (explota) Escribir(context.Context, ...snmp.Cambio) error { panic("valor raro") }

func TestErrorInesperadoTieneFinal(t *testing.T) {
	b := nuevoBanco(t)
	bueno := b.a.e
	b.a.e = explota{b.a.e}
	if e, err := b.pedir(pedido{accion: "apagar"}); err != nil || e.Fase != ordenes.Fallo {
		t.Fatalf("%+v %v", e, err)
	}
	b.a.e = bueno
	b.bien(pedido{accion: "apagar"}) // el turno quedó libre
}

func TestDiarioSobreviveUnReinicio(t *testing.T) {
	b := nuevoBanco(t)
	e := b.bien(pedido{accion: "apagar"})
	cortada := ordenes.Estado{ID: ids.Nuevo(), Accion: "bounce", Fase: ordenes.EnCurso, Inicio: time.Now()}
	if err := b.a.recordar(&cortada, true); err != nil {
		t.Fatal(err)
	}
	b.reiniciar()
	if x, err := b.a.Estado(e.ID); err != nil || x.Fase != ordenes.Hecha {
		t.Fatalf("%+v %v", x, err)
	}
	if x, err := b.a.Estado(cortada.ID); err != nil || x.Fase != ordenes.Fallo || !strings.Contains(x.Detalle, "reinició") {
		t.Fatalf("%+v %v", x, err)
	}
	if d, _ := os.ReadFile(filepath.Join(b.dir, "acciones.jsonl")); strings.Contains(string(d), pin) {
		t.Fatal("el PIN quedó en el diario")
	}
	if _, err := b.a.Estado("x"); codigo(err) != 404 {
		t.Fatal(err)
	}
}

func TestSinDiarioNoHaceNada(t *testing.T) {
	b := nuevoBanco(t)
	b.a.c.Diario = "/no/existe/diario"
	if _, err := b.pedir(pedido{accion: "apagar"}); codigo(err) != 503 || len(b.ag.Escrituras()) != 0 {
		t.Fatal(err)
	}
}

func TestSwitchMudo(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Mudo(true)
	if _, err := b.pedir(pedido{accion: "apagar"}); codigo(err) != 502 {
		t.Fatal(err)
	}
}

// Cada acción tiene su nombre para una persona: ningún texto enseña el interno.
func TestNombresDeAcciones(t *testing.T) {
	for _, a := range ordenes.Acciones {
		if n := ordenes.Nombre(a); n == a {
			t.Error(a, "sin nombre")
		}
	}
}

func TestDisponibles(t *testing.T) {
	b := nuevoBanco(t)
	d, err := b.a.Disponibles(ctx)
	if err != nil || len(d) != 6 || d[0].Puerto != nil || *d[1].Puerto != "Gi0/1" || *d[5].Puerto != "Gi0/16" {
		t.Fatalf("%v %v", d, err)
	}
	if x := d[2]; !slices.Equal(x.Acciones, []string{"descripcion"}) || ver(x.Aviso) != "TP-Link" {
		t.Fatalf("%+v", x)
	}
	for _, x := range d[1:] { // todas, cada una una vez y con su motivo
		l := slices.Clone(x.Acciones)
		for _, n := range x.NoAplica {
			l = append(l, n.Accion)
			if m := catalogo.Mismos(n.Textos, map[string]string{"motivo": n.Motivo}); m != nil {
				t.Error(m)
			}
		}
		for _, n := range x.Limitadas {
			if m := catalogo.Mismos(n.Textos, map[string]string{"motivo": n.Motivo}); m != nil || n.Estado != "sin_comprobar" || !slices.Contains(x.Acciones, n.Accion) {
				t.Error(m, n)
			}
		}
		slices.Sort(l)
		todas := slices.DeleteFunc(slices.Clone(ordenes.Acciones), func(a string) bool { return a == "guardar" })
		if slices.Sort(todas); !slices.Equal(l, todas) {
			t.Error(*x.Puerto, l)
		}
		if p := *x.Puerto; (p == "Gi0/1" || p == "Gi0/3") && slices.Contains(x.Acciones, "vlan") {
			t.Error(p, "ofrece la VLAN")
		}
	}
	if _, err := b.pedir(pedido{accion: "vlan", puerto: "Gi0/1", valor: texto("10"), confirmado: true}); codigo(err) != 403 {
		t.Error(err)
	}
	if slices.Contains(d[4].Acciones, "vlan") || slices.Contains(d[5].Acciones, "poe_apagar") {
		t.Fatal(d)
	}
}

// La prueba de cable: no se sabe, hasta que el switch la hace o la rechaza por permiso.
func TestLimitadaPorLaVista(t *testing.T) {
	b := nuevoBanco(t)
	de := func() string {
		t.Helper()
		b.reloj.pasa(2 * vistaVigente)
		d, err := b.a.Disponibles(ctx)
		if err != nil {
			t.Fatal(err)
		}
		x, r := d[3], "se puede" // Gi0/5
		if !slices.Contains(x.Acciones, "probar_cable") {
			r = "no se ofrece"
		}
		for _, l := range x.Limitadas {
			r += " " + l.Estado
			if m := catalogo.Mismos(l.Textos, map[string]string{"motivo": l.Motivo}); m != nil {
				t.Error(m)
			}
		}
		return r
	}
	if r := de(); r != "se puede sin_comprobar" {
		t.Fatal(r)
	}
	b.ag.Reaccionar(func(map[string]any, agentefalso.Escritura) (bool, error) { return false, errors.New("no") })
	if e, _ := b.pedir(pedido{accion: "descripcion", valor: texto("x")}); e.Fase != ordenes.Fallo {
		t.Fatal(e)
	}
	if e, _ := b.pedir(pedido{accion: "probar_cable"}); e.Fase != ordenes.Fallo || e.Detalle != rechazo {
		t.Fatal(e)
	}
	if r := de(); r != "no se ofrece rechazada" {
		t.Fatal(r)
	}
	b.reiniciar() // corregida la vista: se vuelve a ofrecer
	if r := de(); r != "se puede sin_comprobar" {
		t.Fatal(r)
	}
	if err := b.a.recordar(&ordenes.Estado{ID: ids.Nuevo(), Accion: "probar_cable", Fase: ordenes.Hecha}, true); err != nil {
		t.Fatal(err)
	}
	b.reiniciar() // se sabe por el diario
	if r := de(); r != "se puede" {
		t.Fatal(r)
	}
}

// Solo lo que aplica al estado del puerto: apagar o prender, nunca ambos; igual con PoE. Y al terminar una acción se vuelve a leer.
func TestDisponiblesSegunElEstado(t *testing.T) {
	b := nuevoBanco(t)
	de := func(puerto string) string {
		t.Helper()
		d, err := b.a.Disponibles(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range d {
			if x.Puerto != nil && *x.Puerto == puerto {
				return strings.Join(x.Acciones, " ")
			}
		}
		t.Fatal(puerto)
		return ""
	}
	ve := func(que, puerto string, si, no []string) {
		t.Helper()
		l := strings.Fields(de(puerto))
		for _, x := range si {
			if !slices.Contains(l, x) {
				t.Errorf("%s: falta %s en %v", que, x, l)
			}
		}
		for _, x := range no {
			if slices.Contains(l, x) {
				t.Errorf("%s: sobra %s en %v", que, x, l)
			}
		}
	}
	ve("arriba", "Gi0/5", []string{"apagar", "bounce", "probar_cable", "poe_apagar", "poe_reiniciar", "descripcion", "vlan"}, []string{"prender", "poe_prender"})
	ve("apagado y sin PoE", "Gi0/16", []string{"prender", "descripcion", "vlan"}, []string{"apagar", "bounce", "probar_cable", "poe_apagar", "poe_prender", "poe_reiniciar"})
	b.bien(pedido{accion: "apagar"})
	ve("recién apagado", "Gi0/5", []string{"prender", "poe_apagar"}, []string{"apagar", "bounce", "probar_cable"})
	b.bien(pedido{accion: "poe_apagar"})
	ve("sin PoE", "Gi0/5", []string{"poe_prender"}, []string{"poe_apagar", "poe_reiniciar"})
	b.bien(pedido{accion: "prender"})
	b.bien(pedido{accion: "poe_prender"})
	ve("de vuelta", "Gi0/5", []string{"apagar", "poe_apagar"}, []string{"prender", "poe_prender"})
}

// Una acción que salió bien dice qué quedó, en «detalle».
func TestDetalleDeLoHecho(t *testing.T) {
	b := nuevoBanco(t)
	for _, c := range []struct {
		p       pedido
		detalle string
	}{
		{pedido{accion: "apagar"}, "arriba → apagado"}, {pedido{accion: "apagar"}, "ya estaba: apagado"}, {pedido{accion: "prender"}, "apagado → arriba"},
		{pedido{accion: "poe_apagar"}, "prendido → apagado"}, {pedido{accion: "poe_prender"}, "apagado → prendido"}, {pedido{accion: "vlan", valor: texto("10")}, "1 → 10"},
		{pedido{accion: "descripcion", valor: texto("AP Sala")}, "(vacía) → AP Sala"}, {pedido{accion: "bounce"}, "reiniciado: arriba"}, {pedido{accion: "poe_reiniciar"}, "reiniciado: prendido"},
		{pedido{accion: "guardar"}, "configuración guardada"},
	} {
		if e := b.bien(c.p); e.Detalle != c.detalle {
			t.Errorf("%s: %q, se esperaba %q", c.p.accion, e.Detalle, c.detalle)
		}
	}
}

func TestReinicioRechazadoNoSeDiceHecho(t *testing.T) {
	for _, a := range []string{"bounce", "poe_reiniciar"} {
		b := nuevoBanco(t)
		b.ag.Reaccionar(func(map[string]any, agentefalso.Escritura) (bool, error) { return false, errors.New("noAccess") })
		if e, err := b.pedir(pedido{accion: a}); err != nil || e.Fase != ordenes.Fallo || !strings.Contains(e.Detalle, "rechazó") {
			t.Fatalf("%s: %+v %v", a, e, err)
		}
		b = nuevoBanco(t)
		b.a.e = sordo{b.a.e} // dice que sí y no hace nada
		if e, err := b.pedir(pedido{accion: a}); err != nil || e.Fase != ordenes.Fallo || !strings.Contains(e.Detalle, "no apagó") {
			t.Fatalf("%s: %+v %v", a, e, err)
		}
	}
}

type sordo struct{ equipo }

func (sordo) Escribir(context.Context, ...snmp.Cambio) error { return nil }

func TestProtegidosConErrorDeDedo(t *testing.T) {
	b := nuevoBanco(t)
	for _, x := range []string{`{"Gi0/5":{"bloquear":["apagar"]}}`, `{"Gi0/5":{"bloquea":["cable"]}}`, `{"gi0/5":{"bloquea":["apagar"]}}`, `{"Gi0/5":{"vpnBloquea":["x"]}}`, `{"Gi0/77":{}}`} {
		os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(x), 0o600)
		if _, err := b.pedir(pedido{accion: "apagar"}); codigo(err) != 503 {
			t.Fatal(x, err)
		}
	}
}

func TestDiarioLlenoNoDejaLaAccionEnCurso(t *testing.T) {
	b := nuevoBanco(t)
	var una sync.Once
	b.a.esperar = func(context.Context, time.Duration) {
		una.Do(func() { b.a.mu.Lock(); b.a.c.Diario = "/no/existe/diario"; b.a.mu.Unlock() })
	}
	if e, err := b.pedir(pedido{accion: "bounce"}); err != nil || e.Fase != ordenes.Hecha {
		t.Fatalf("%+v %v", e, err)
	}
}

func TestQuienPidioYaNoEsta(t *testing.T) {
	b := nuevoBanco(t)
	b.a.Disponibles(ctx)
	c, cortar := context.WithCancel(ctx)
	cortar()
	p := "Gi0/5"
	if _, err := b.a.Ejecutar(c, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &p, PIN: pin, Origen: lan}); err == nil || len(b.ag.Escrituras()) != 0 {
		t.Fatal(err)
	}
}

func TestProtegidoQueNoExisteEnElSwitch(t *testing.T) {
	b := nuevoBanco(t)
	os.WriteFile(filepath.Join(b.dir, "protegidos.json"), []byte(`{"Gi0/01":{"bloquea":["apagar"]}}`), 0o600)
	for _, p := range []pedido{{accion: "apagar", puerto: "Gi0/1", confirmado: true}, {accion: "guardar"}} {
		if _, err := b.pedir(p); codigo(err) != 503 || !strings.Contains(err.Error(), "Gi0/01") {
			t.Fatal("no protege a nadie y nadie lo dice", err)
		}
	}
	if _, err := b.a.Disponibles(ctx); codigo(err) != 503 || !strings.Contains(err.Error(), "Gi0/01") || fallo.De(err).Detalle["motivo"] != "protegidos" {
		t.Fatal(err)
	}
	if len(b.ag.Escrituras()) != 0 {
		t.Fatal()
	}
}

// pausado detiene la primera lectura de una tabla hasta que se le diga.
type pausado struct {
	equipo
	ya           atomic.Bool
	llego, sigue chan struct{}
}

func (p *pausado) Tabla(ctx context.Context, oid string) (map[string]snmp.Valor, error) {
	if oid == oidPoE && p.ya.CompareAndSwap(false, true) {
		close(p.llego)
		<-p.sigue
	}
	return p.equipo.Tabla(ctx, oid)
}

// Una lectura que empezó antes de la acción y acaba después no repone lo viejo.
func TestLaVistaViejaNoVuelve(t *testing.T) {
	b := nuevoBanco(t)
	p := &pausado{equipo: b.a.e, llego: make(chan struct{}), sigue: make(chan struct{})}
	b.a.e = p
	acabo := make(chan error)
	go func() { _, err := b.a.Disponibles(ctx); acabo <- err }()
	<-p.llego // ya leyó que Gi0/5 está prendido
	if e, err := b.pedir(pedido{accion: "apagar"}); err != nil || e.Fase != ordenes.Hecha {
		t.Fatal(e, err)
	}
	close(p.sigue)
	if err := <-acabo; err != nil {
		t.Fatal(err)
	}
	d, err := b.a.Disponibles(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range d {
		if x.Puerto != nil && *x.Puerto == "Gi0/5" && slices.Contains(x.Acciones, "apagar") {
			t.Error("ofrece apagar lo apagado")
		}
	}
}

// sinCable: el puerto se prende y se apaga, pero nunca tiene enlace.
func sinCable(v map[string]any, e agentefalso.Escritura) (bool, error) {
	r, err := reaccion(v, e)
	v[oidOper+"."+idx(5)] = 2
	return r, err
}

func (b *banco) espero() (t time.Duration) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, x := range b.esperas {
		t += x
	}
	b.esperas = nil
	return t
}

func TestSinEnlaceSeDiceComoEsta(t *testing.T) {
	b := nuevoBanco(t)
	b.ag.Reaccionar(sinCable)
	b.ag.Poner(oidOper+"."+idx(5), 2)
	const sin = "prendido, sin enlace"
	for _, c := range []struct {
		accion, antes, despues, detalle string
		maximo                          time.Duration
	}{
		{"bounce", sin, sin, sin + ", como antes", esperaApagado},
		{"apagar", sin, "apagado", sin + " → apagado", 0},
		{"prender", "apagado", sin, "apagado → " + sin, 10 * time.Second},
		{"prender", sin, sin, "ya estaba: " + sin, 0},
	} {
		e := b.bien(pedido{accion: c.accion})
		if ver(e.Antes) != c.antes || ver(e.Despues) != c.despues || e.Detalle != c.detalle {
			t.Errorf("%s: %+v %s → %s", c.accion, e, ver(e.Antes), ver(e.Despues))
		}
		if d := b.espero(); d > c.maximo {
			t.Errorf("%s esperó %s", c.accion, d)
		}
	}
	b.ag.Poner(oidOper+"."+idx(5), 1) // tenía enlace y no vuelve: eso sí es un fallo
	e, err := b.pedir(pedido{accion: "bounce"})
	if err != nil || e.Fase != ordenes.Fallo || ver(e.Antes) != "arriba" || ver(e.Despues) != sin || !strings.Contains(e.Detalle, "60 s") {
		t.Errorf("%+v %v", e, err)
	}
}

// El enlace tarda unos segundos: prender con cable no se anota «sin enlace».
func TestPrenderEsperaAlEnlace(t *testing.T) {
	b := nuevoBanco(t)
	b.bien(pedido{accion: "apagar"})
	b.ag.Reaccionar(sinCable)
	n := 0
	b.a.esperar = func(context.Context, time.Duration) {
		if n++; n == 3 {
			b.ag.Poner(oidOper+"."+idx(5), 1)
		}
	}
	if e := b.bien(pedido{accion: "prender"}); e.Detalle != "apagado → arriba" || n != 3 {
		t.Fatalf("%+v %d", e, n)
	}
}

func TestOcupadoDiceConQue(t *testing.T) {
	b := nuevoBanco(t)
	sigue, entro := make(chan struct{}), make(chan struct{})
	var una sync.Once
	b.a.esperar = func(context.Context, time.Duration) { una.Do(func() { close(entro); <-sigue }) }
	p, otro := "Gi0/5", "Gi0/9"
	o := ordenes.Accion{ID: ids.Nuevo(), Accion: "bounce", Puerto: &p, PIN: pin, Origen: lan}
	if _, err := b.a.Ejecutar(ctx, o); err != nil {
		t.Fatal(err)
	}
	<-entro
	b.reloj.pasa(12 * time.Second)
	_, err := b.a.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &otro, PIN: pin, Origen: lan})
	f := fallo.De(err)
	if f == nil || f.HTTP != 409 || f.Codigo != "ocupado" || !strings.Contains(f.Mensaje, "Reiniciar enlace en Gi0/5") || f.Detalle["id"] != o.ID || f.Detalle["accion"] != "bounce" || f.Detalle["puerto"] != "Gi0/5" {
		t.Fatalf("%+v", f)
	}
	if f.Texto == nil || f.Texto.Clave != "error.accion.ocupado_con" || f.Texto.Datos["restante"] != f.Detalle["restanteS"] {
		t.Errorf("%+v", f.Texto)
	}
	if r, _ := f.Detalle["restanteS"].(int); r < 40 || r > 60 || !strings.Contains(f.Mensaje, fmt.Sprint(r)) {
		t.Fatalf("%+v", f)
	}
	if _, err := b.a.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &otro, PIN: "1", Origen: lan}); codigo(err) != 401 {
		t.Fatal("un PIN malo cuenta aunque esté ocupado", err)
	}
	b.reloj.pasa(5 * time.Minute) // ya pasó de lo que suele tardar: no se inventa cuánto falta
	_, err = b.a.Ejecutar(ctx, ordenes.Accion{ID: ids.Nuevo(), Accion: "apagar", Puerto: &otro, PIN: pin, Origen: lan})
	if f = fallo.De(err); f == nil || f.Detalle["restanteS"] != nil || !strings.Contains(f.Mensaje, "más de lo normal") || f.Texto.Clave != "error.accion.ocupado_de_mas" {
		t.Errorf("%+v", f)
	}
	close(sigue)
	b.a.Esperar()
}

// Cada acción dice en qué va de verdad: el paso se pone antes de hacerlo, y al terminar ya no hay ninguno.
func TestPasosReales(t *testing.T) {
	b := nuevoBanco(t)
	var mu sync.Mutex
	var visto []string
	anota := func() {
		b.a.mu.Lock()
		p := ""
		if b.a.curso != nil {
			p = b.a.curso.Paso
			if e := b.a.estados[b.a.curso.ID]; e.Paso != p || e.Fase != ordenes.EnCurso || e.DuraS < 1 {
				t.Errorf("%+v", e)
			}
		}
		b.a.mu.Unlock()
		mu.Lock()
		defer mu.Unlock()
		if len(visto) == 0 || visto[len(visto)-1] != p {
			visto = append(visto, p)
		}
	}
	b.a.esperar = func(context.Context, time.Duration) { anota() }
	var cable atomic.Bool
	b.ag.Reaccionar(func(v map[string]any, e agentefalso.Escritura) (bool, error) {
		anota()
		if strings.HasPrefix(e.OID, oidCable+".1.") {
			v[e.OID] = 3
			cable.Store(true)
		}
		return sinCable(v, e)
	})
	for _, c := range []struct {
		accion string
		pasos  []string
	}{
		{"bounce", []string{"apagando", "esperando", "prendiendo", "esperando_enlace"}},
		{"apagar", []string{"apagando"}},
		{"prender", []string{"prendiendo", "esperando_enlace"}},
		{"poe_reiniciar", []string{"apagando", "esperando", "prendiendo"}},
		{"poe_apagar", []string{"apagando"}},
		{"poe_prender", []string{"prendiendo"}},
		{"guardar", []string{"guardando"}},
		{"probar_cable", []string{"midiendo"}},
		{"vlan", []string{""}},
	} {
		mu.Lock()
		visto = nil
		mu.Unlock()
		if c.accion == "bounce" {
			b.ag.Poner(oidOper+"."+idx(5), 1)
		}
		p := pedido{accion: c.accion}
		if c.accion == "vlan" {
			p.valor = texto("10")
		}
		e, err := b.pedir(p)
		mu.Lock()
		l := slices.Clone(visto)
		mu.Unlock()
		if err != nil || !slices.Equal(l, c.pasos) || e.Paso != "" || e.DuraS != duraS[c.accion] || e.DuraS < 1 {
			t.Errorf("%s: %v, se esperaba %v; %+v %v", c.accion, l, c.pasos, e, err)
		}
	}
	if !cable.Load() {
		t.Error("no se probó el cable")
	}
	if d, _ := os.ReadFile(filepath.Join(b.dir, "acciones.jsonl")); strings.Contains(string(d), `"paso"`) {
		t.Error("los pasos no van al diario: es un disco, y son de ahora")
	}
}

type conIP struct {
	equipo
	err error
}

func (c conIP) Escribir(context.Context, ...snmp.Cambio) error { return c.err }

// El error crudo de un aparato (con sus direcciones) no se le dice a cualquiera: va aparte, para la bitácora.
func TestElErrorCrudoVaAparte(t *testing.T) {
	b := nuevoBanco(t)
	bueno := b.a.e
	for _, c := range []struct {
		err     error
		detalle string
	}{{errors.New("write udp 192.0.2.61:4000->192.0.2.2:161: i/o timeout"), "el equipo no contesta"}, {fmt.Errorf("%w: notWritable 192.0.2.2", snmp.ErrRechazado), "el equipo rechazó el cambio"}} {
		b.a.e = conIP{bueno, c.err}
		e, err := b.pedir(pedido{accion: "apagar"})
		j, _ := json.Marshal(e.Textos)
		if err != nil || e.Fase != ordenes.Fallo || e.Detalle != c.detalle || strings.Contains(string(j)+e.Detalle, "192.0.2") || e.Crudo != c.err.Error() {
			t.Errorf("%+v %s %v", e, j, err)
		}
	}
	b.a.e = bueno
	if e := b.bien(pedido{accion: "apagar"}); e.Crudo != "" {
		t.Errorf("%+v", e)
	}
}

// B16 (1.16): el índice PoE no sale solo del último número: Gi1/3 no es Gi0/3. Sin saber su grupo PoE, un puerto fuera del módulo 0
// no tiene PoE para el ejecutor, y los dos se listan.
func TestPoEDeOtroModulo(t *testing.T) {
	b := nuevoBanco(t)
	i := "10203"
	for oid, v := range map[string]any{oidNombre: "Gi1/3", oidAdmin: 1, oidOper: 1, oidAlias: "", oidVLAN: 1, oidTroncal: 2} {
		b.ag.Poner(oid+"."+i, v)
	}
	b.reiniciar()
	if _, err := b.pedir(pedido{accion: "poe_apagar", puerto: "Gi1/3", confirmado: true}); err == nil {
		t.Fatal("apagó el PoE de Gi1/3")
	}
	for _, e := range b.ag.Escrituras() {
		if strings.HasPrefix(e.OID, oidPoE) {
			t.Fatal("escribió en el PoE:", e)
		}
	}
	d, err := b.a.Disponibles(ctx)
	if err != nil || !slices.ContainsFunc(d, func(x ordenes.Disponible) bool { return x.Puerto != nil && *x.Puerto == "Gi1/3" }) || !slices.ContainsFunc(d, func(x ordenes.Disponible) bool { return x.Puerto != nil && *x.Puerto == "Gi0/3" }) {
		t.Fatal(d, err)
	}
}
