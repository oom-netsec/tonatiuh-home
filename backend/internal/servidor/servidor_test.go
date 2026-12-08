package servidor

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3filter"

	"tonatiuh/backend/internal/acciones"
	"tonatiuh/backend/internal/agentes"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/auditoria"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/bloqueos"
	"tonatiuh/backend/internal/ejecutor"
	"tonatiuh/backend/internal/eventos"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/migraciones"
	"tonatiuh/backend/internal/modulos/casa"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/oui"
	"tonatiuh/backend/internal/paneles"
	"tonatiuh/backend/internal/primer"
	"tonatiuh/backend/internal/programadas"
	"tonatiuh/backend/internal/recolector"
	"tonatiuh/backend/internal/respaldos"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sesiones"
	"tonatiuh/backend/internal/tareas"
	"tonatiuh/backend/internal/textos"
	"tonatiuh/backend/internal/textos/catalogo"
	"tonatiuh/backend/internal/versiones"
	"tonatiuh/backend/internal/vivo"
	"tonatiuh/backend/internal/wsd"
)

var ctx = context.Background()

const (
	pin   = "482913"
	clave = "una contraseña larga"
	host  = "tonatiuh.local"
)

func mac(n int) string        { return fmt.Sprintf("00:00:5e:00:53:%02x", n) }
func texto_(s string) *string { return &s }

// ejecutorFalso verifica un PIN y acepta acciones.
type ejecutorFalso struct {
	mu       sync.Mutex
	caido    bool
	err      func(ruta string) error // lo que falla
	mudo     bool                    // a las lecturas no contesta: el switch no responde
	pines    int
	wifi     *ejecutor.Bloqueos // nulo: no configurado
	pidio    []string
	plan     ordenes.Plan                            // el último que aceptó
	otros    []string                                // los demás switches a los que escribe
	permisos []ordenes.Permiso                       // los que dio
	acaba    func(ordenes.Plan, *ordenes.EstadoPlan) // cómo termina; nula: sigue en curso
	avisos   map[string]string                       // puertos del principal con aviso: programarlos pide confirmar
	fijado   string                                  // el PIN del primer arranque (0.1)
}

func (e *ejecutorFalso) Pedir(ctx context.Context, metodo, ruta string, datos, destino any) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.err != nil {
		if err := e.err(ruta); err != nil {
			return err
		}
	}
	if e.mudo && metodo == "GET" {
		e.mu.Unlock()
		<-ctx.Done()
		e.mu.Lock()
		return firma.ErrSinRespuesta
	}
	e.pidio = append(e.pidio, metodo+" "+ruta)
	if strings.HasPrefix(ruta, "/wifi") {
		return e.bloqueos(ctx, metodo, ruta, datos, destino)
	}
	if e.caido {
		return firma.ErrSinServicio
	}
	malo := func(p string) error {
		e.pines++
		if p != pin {
			return fallo.SinSesion("pin", "PIN incorrecto").T("error.pin.incorrecto")
		}
		return nil
	}
	if x, es := datos.(ordenes.PIN); es && ruta == "/pin/fijar" {
		if e.fijado != "" { // como el de verdad: con PIN puesto no se cambia por aquí
			return fallo.Conflicto("pin_puesto", "Ya hay PIN: no se cambia desde el asistente").T("error.pin.puesto")
		}
		e.fijado = x.PIN
		return nil
	}
	switch x := datos.(type) {
	case ordenes.PIN:
		return malo(x.PIN)
	case ordenes.Accion:
		if x.Accion == "apagar" && !x.Confirmado && x.Puerto != nil && *x.Puerto == "Gi0/11" {
			return fallo.FaltaConfirmar("se corta internet").T("error.accion.confirmar", "aviso", "se corta internet")
		}
		if err := malo(x.PIN); err != nil {
			return err
		}
		*destino.(*ordenes.Estado) = ordenes.Estado{ID: x.ID, Switch: x.Switch, Accion: x.Accion, Puerto: x.Puerto, Fase: ordenes.EnCurso, Inicio: time.Now().UTC()}
		return nil
	}
	if x, es := datos.(ordenes.PermisoNuevo); es {
		if a, hay := e.avisos[x.Puerto]; hay && !x.Confirmado {
			return fallo.FaltaConfirmar("%s", a).T("error.accion.confirmar", "aviso", a)
		}
		if err := malo(x.PIN); err != nil {
			return err
		}
		x.Creado = time.Now().UTC()
		e.permisos = append(e.permisos, x.Permiso)
		*destino.(*ordenes.Permiso) = x.Permiso
		return nil
	}
	if x, es := datos.(ordenes.Plan); es {
		if err := malo(x.PIN); err != nil {
			return err
		}
		e.plan = x
		*destino.(*ordenes.EstadoPlan) = ordenes.EstadoPlan{ID: x.ID, Puerto: x.Puerto, Fase: ordenes.EnCurso, Paso: "aplicando", DuraS: 30, Inicio: time.Now().UTC()}
		return nil
	}
	if strings.HasSuffix(ruta, "?switch=sotano") {
		switch d := destino.(type) {
		case *[]ordenes.Disponible:
			*d = []ordenes.Disponible{{Acciones: []string{"guardar"}}, {Puerto: texto_("Gi0/9"), Acciones: []string{"apagar"}}, {Puerto: texto_("Gi0/24"), Acciones: []string{}, Aviso: texto_("Enlace con principal.casa")}}
		case *map[string]ordenes.Protegido:
			*d = map[string]ordenes.Protegido{"Gi0/24": {Bloquea: []string{"apagar"}, Aviso: "Enlace con principal.casa", Enlace: "principal.casa"}}
		}
		return nil
	}
	switch d := destino.(type) {
	case *[]string: // GET /switches
		*d = append([]string{"switch"}, e.otros...)
	case *ordenes.EstadoPlan:
		*d = ordenes.EstadoPlan{ID: e.plan.ID, Puerto: e.plan.Puerto, Fase: ordenes.EnCurso, Paso: "aplicando"}
		if e.acaba != nil {
			e.acaba(e.plan, d)
		}
	case *[]ordenes.Disponible:
		*d = []ordenes.Disponible{{Acciones: []string{"guardar"}}, {Puerto: texto_("Gi0/9"), Acciones: []string{"apagar"}, Programables: []string{"apagar", "bounce"}}}
		for p, a := range e.avisos {
			*d = append(*d, ordenes.Disponible{Puerto: texto_(p), Acciones: []string{"apagar"}, Programables: []string{"apagar", "bounce"}, Aviso: texto_(a)})
		}
	case *map[string]ordenes.Protegido:
		*d = map[string]ordenes.Protegido{"Gi0/13": {Bloquea: []string{"apagar"}, Aviso: "x"}}
	case *ordenes.Estado:
		*d = ordenes.Estado{ID: ruta[len("/acciones/"):], Accion: "apagar", Fase: ordenes.Hecha, Despues: texto_("apagado")}
	}
	return nil
}

type recolectorFalso struct {
	pidio      []string
	err        error
	conectores []recolector.EstadoConector
	prueba     casa.Resultado // lo que contesta POST /camaras/probar
	wsd        wsd.Resultado  // lo que contesta descubrir
	probada    []casa.Prueba
	// 0.2, los bloques
	heredados      map[string]map[string]any
	puestos        map[string]bool
	secretos       []map[string]*string // lo que se le mandó a PUT /conectores/secretos
	pruebaConector recolector.Prueba
	probados       []map[string]any // lo que se le mandó a POST /conectores/{id}/probar
}

func (r *recolectorFalso) Pedir(_ context.Context, m, ruta string, datos, destino any) error {
	r.pidio = append(r.pidio, m+" "+ruta)
	if r.err != nil {
		return r.err
	}
	if d, es := destino.(*[]byte); es {
		*d = []byte("\x89PNG")
	}
	switch d := destino.(type) {
	case *map[string]map[string]any:
		*d = r.heredados
	case *map[string]bool:
		*d = r.puestos
	case *recolector.Prueba:
		*d = r.pruebaConector
	}
	if c, es := datos.(map[string]any); es && strings.HasSuffix(ruta, "/probar") && strings.HasPrefix(ruta, "/conectores/") {
		r.probados = append(r.probados, c)
	}
	if c, es := datos.(map[string]*string); es && ruta == "/conectores/secretos" {
		r.secretos = append(r.secretos, c)
		if r.puestos == nil {
			r.puestos = map[string]bool{}
		}
		for n, v := range c {
			r.puestos[n] = v != nil
		}
	}
	if d, es := destino.(*[]recolector.EstadoConector); es {
		*d = r.conectores
	}
	if d, es := destino.(*wsd.Resultado); es {
		*d = r.wsd
	}
	if d, es := destino.(*casa.Resultado); es {
		r.probada = append(r.probada, datos.(casa.Prueba))
		*d = r.prueba
	}
	return nil
}

const cfg = "version 15.2\nhostname SW\nenable secret 9 abc\ninterface GigabitEthernet0/1\n description a\ninterface GigabitEthernet0/2\n description b\nend\n"

type banco struct {
	t         *testing.T
	ajustes   string // carpeta de ajustes.json (0.1)
	s         *Servidor
	h         http.Handler
	ej        *ejecutorFalso
	re        *recolectorFalso
	bit       *bitacora.Bitacora
	galleta   map[string]string // rol → cookie
	pared     string
	v         *vivo.Vivo
	centro    *eventos.Centro
	mu        sync.Mutex
	desfase   time.Duration
	quieto    time.Time // con él, el reloj no corre (solo con pasa)
	conLimite bool
	op        *base.Base
	agentes   string   // la carpeta del archivo del host
	datos     string   // la del núcleo
	cambios   []string // las marcas de cambio que avisó vivo (resumen, internet…)
}

func (b *banco) ahora() time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.quieto.IsZero() {
		return b.quieto.Add(b.desfase)
	}
	return time.Now().Add(b.desfase)
}

// parar el reloj del banco donde va.
func (b *banco) parar() { b.mu.Lock(); b.quieto = time.Now(); b.mu.Unlock() }

func nuevoBanco(t *testing.T) *banco {
	t.Helper()
	log := slog.New(slog.DiscardHandler)
	d := t.TempDir()
	b := &banco{t: t, ej: &ejecutorFalso{}, re: &recolectorFalso{}, galleta: map[string]string{}}
	abrir := func(n string, op bool) *base.Base {
		m := migraciones.Series
		if op {
			m = migraciones.Operacion
		}
		x, err := base.Abrir(ctx, filepath.Join(d, n), m, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { x.Cerrar() })
		return x
	}
	op, se := abrir("o.db", true), abrir("s.db", false)
	b.op = op
	b.bit = bitacora.Nueva(op, filepath.Join(d, "ancla"), b.ahora)
	ses, err := sesiones.Nuevo(ctx, op, b.bit, b.ahora)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := inventario.Abrir(ctx, op, b.bit, b.ahora, func(string, string, int) {})
	if err != nil {
		t.Fatal(err)
	}
	his, err := series.Abrir(ctx, se, b.ahora, log)
	if err != nil {
		t.Fatal(err)
	}
	b.centro = eventos.Nuevo(func(bool) {})
	b.v, err = vivo.Nuevo(ctx, his, inv.Foto, b.ahora, log, vivo.Avisos{Version: func(l []lectura.Version) { b.s.Software.Recibir(ctx, l) }, Estado: func(string, string, time.Time) {}, Trafico: func(time.Time, []lectura.Puerto) {}, Red: func(series.Evento) {}, Cambio: func(q string) { b.mu.Lock(); b.cambios = append(b.cambios, q); b.mu.Unlock() }, Fuente: func(vivo.Fuente) {}})
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(d, "ca.der"), []byte("CA de prueba"), 0o644)
	b.s, err = Nuevo(Config{Hosts: []string{host, "192.0.2.61"}, Puertas: []netip.Prefix{netip.MustParsePrefix("127.0.0.1/32")}, Zona: time.UTC, Syslog: filepath.Join(d, "syslog"), Version: "prueba", Commit: "abc", Ahora: b.ahora, Datos: d, Avisos: filepath.Join(d, "avisos"), CA: filepath.Join(d, "ca.der"), Ajustes: filepath.Join(d, "ajustes")}, log)
	b.ajustes = filepath.Join(d, "ajustes")
	os.MkdirAll(b.ajustes, 0o750)
	b.datos = d
	if err != nil {
		t.Fatal(err)
	}
	c, fin := context.WithCancel(ctx)
	ac := acciones.Nuevas(c, b.ej, op, b.bit, b.ahora, log, func(ordenes.Estado) {})
	t.Cleanup(func() { fin(); ac.Esperar() })
	b.s.Sesiones, b.s.Libro, b.s.Inventario, b.s.Series, b.s.Vivo, b.s.Eventos, b.s.Acciones, b.s.Recolector, b.s.OUI = ses, b.bit, inv, his, b.v, b.centro, ac, b.re, oui.Nueva("")
	b.s.Respaldos = respaldos.Nuevos(filepath.Join(d, "respaldos"), op, b.bit, b.ahora, log,
		map[string]respaldos.Fuente{"switch": func(context.Context) ([]byte, error) { return []byte(cfg), nil }},
		map[string]respaldos.Fuente{"switch": func(context.Context) ([]byte, error) { return []byte(cfg), nil }})
	b.s.Juegos = paneles.Nuevos(op, b.bit)
	b.s.Agenda = programadas.Nuevo(op, b.bit, ac, time.UTC, b.ahora, func() bool { return true }, log)
	b.s.Agenda.EsAdmin = ses.EsAdmin
	ac.AlCerrar = b.s.Agenda.Cerrada
	if b.s.Software, err = versiones.Nuevo(ctx, op, b.ahora, log); err != nil {
		t.Fatal(err)
	}
	b.s.Software.Casar, b.s.Software.Nombre = b.s.Casar, b.s.EnLinea
	b.s.Bloqueos = bloqueos.Nuevo(c, op, b.bit, ac, b.ahora, log)
	carpetaAgentes := filepath.Join(d, "agentes")
	b.agentes = carpetaAgentes
	os.MkdirAll(carpetaAgentes, 0o700)
	if b.s.Agentes, err = agentes.Nuevo(c, op, b.bit, carpetaAgentes, b.ahora); err != nil {
		t.Fatal(err)
	}
	b.v.Agentes = b.s.Agentes.Ordenes
	inv.AlQuitar = func(ctx context.Context, tx base.Consultor, equipo string, a inventario.Actor) (func(), error) {
		return b.s.Agentes.QuitarEn(ctx, tx, equipo, a.Quien, a.Desde)
	}
	t.Cleanup(func() { fin(); b.s.Bloqueos.Esperar() })
	b.s.Silencios = auditoria.NuevosSilencios(op, b.bit, b.ahora)
	if b.s.Primer, err = primer.Abrir(d, b.ahora, true); err != nil { // con admin: el asistente ya no existe
		t.Fatal(err)
	}
	ac.Refrescar()
	if b.h, err = b.s.Manejador(); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{sesiones.Admin, sesiones.Lector} {
		p := clave
		if _, err := ses.Crear(ctx, sesiones.Datos{Usuario: u, Nombre: u, Rol: u, Contrasena: &p}, "prueba", "127.0.0.1"); err != nil {
			t.Fatal(err)
		}
		_, g, err := ses.Entrar(ctx, u, clave, "192.0.2.9", "prueba")
		if err != nil {
			t.Fatal(err)
		}
		b.galleta[u] = g
	}
	_, b.pared, err = ses.CrearLlave(ctx, "Sala", "", "prueba", "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if _, b.galleta[sesiones.Pared], err = ses.EntrarPared(ctx, b.pared, "192.0.2.10", "prueba"); err != nil {
		t.Fatal(err)
	}
	return b
}

type pedido struct {
	metodo, ruta, rol string
	cuerpo            any
	cab               map[string]string
}

func (b *banco) pedir(p pedido) *httptest.ResponseRecorder {
	b.t.Helper()
	var r io.Reader
	if p.cuerpo != nil {
		if t, es := p.cuerpo.(string); es {
			r = strings.NewReader(t)
		} else {
			j, err := json.Marshal(p.cuerpo)
			if err != nil {
				b.t.Fatal(err)
			}
			r = bytes.NewReader(j)
		}
	}
	q := httptest.NewRequest(p.metodo, "http://"+host+p.ruta, r)
	q.RemoteAddr = "127.0.0.1:5000"
	q.Header.Set("X-Forwarded-For", "192.0.2.9")
	if r != nil {
		q.Header.Set("Content-Type", "application/json")
	}
	if g := b.galleta[p.rol]; g != "" {
		q.AddCookie(&http.Cookie{Name: galleta, Value: g})
	}
	for k, v := range p.cab {
		q.Header.Set(k, v)
		if k == "Host" {
			q.Host = v
		}
	}
	if !b.conLimite {
		b.s.limite = &cubeta{porIP: map[string]*gotas{}, ahora: b.ahora}
	}
	w := httptest.NewRecorder()
	b.h.ServeHTTP(w, q)
	b.revisarTextos(w)
	b.revisarCodigo(q, w.Code)
	return w
}

func exacta(t *testing.T, metodo string, partes []string) bool {
	return slices.ContainsFunc(todas(t), func(o operacion) bool { return o.ruta.Method == metodo && o.ruta.Path == strings.Join(partes, "/") })
}

// de toda operación: la forma, la sesión, el permiso, el ritmo y un error propio (contrato/README.md).
var deTodas = []int{400, 401, 403, 429, 500}

// revisarCodigo: lo que contesta cada operación está declarado en el contrato.
func (b *banco) revisarCodigo(q *http.Request, codigo int) {
	b.t.Helper()
	partes := strings.Split(strings.TrimPrefix(q.URL.EscapedPath(), prefijo), "/")
	for _, o := range todas(b.t) {
		l := strings.Split(o.ruta.Path, "/")
		igual := o.ruta.Method == q.Method && len(l) == len(partes)
		for i := 0; igual && i < len(l); i++ {
			igual = strings.HasPrefix(l[i], "{") || l[i] == partes[i]
		}
		if !igual || strings.Contains(o.ruta.Path, "{") && exacta(b.t, q.Method, partes) {
			continue
		}
		if slices.Contains(deTodas, codigo) || o.ruta.Operation.Responses.Status(codigo) != nil {
			return
		}
		b.t.Errorf("%s %s contestó %d y el contrato no lo dice", o.id, q.URL.Path, codigo)
		return
	}
}

func deJSON(x map[string]any) (t textos.Textos) {
	j, _ := json.Marshal(x)
	_ = json.Unmarshal(j, &t)
	return
}

// revisarTextos: los de toda respuesta están en el catálogo, cumplen sus tipos y dicen lo mismo que su campo; y todo error lleva el suyo.
func (b *banco) revisarTextos(w *httptest.ResponseRecorder) {
	b.t.Helper()
	var x any
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") || json.Unmarshal(w.Body.Bytes(), &x) != nil {
		return
	}
	var ver func(x any)
	ver = func(x any) {
		switch x := x.(type) {
		case []any:
			for _, y := range x {
				ver(y)
			}
		case map[string]any:
			l, _ := x["textos"].(map[string]any)
			for k, v := range l {
				j, _ := json.Marshal(v)
				var t textos.Texto
				if err := json.Unmarshal(j, &t); err != nil {
					b.t.Error(k, err)
				} else if err := catalogo.Revisar(t); err != nil {
					b.t.Error(k, err)
				}
				campo, _, _ := strings.Cut(k, ".")
				var err error
				switch es := x[campo].(type) {
				case string:
					err = catalogo.Mismos(deJSON(l), map[string]string{campo: es})
				case []any:
					if i, e := strconv.Atoi(k[len(campo)+1:]); e != nil || i >= len(es) || !catalogo.Dice(es[i].(string), t) {
						err = fmt.Errorf("%v", es)
					}
				default:
					err = errors.New("sin su campo")
				}
				if err != nil {
					b.t.Errorf("textos.%s: %v", k, err)
				}
			}
			for k, y := range x {
				if k != "textos" {
					ver(y)
				}
			}
		}
	}
	ver(x)
	if m, _ := x.(map[string]any); w.Code >= 400 && m["textos"] == nil {
		b.t.Errorf("error sin textos: %d %s", w.Code, w.Body)
	}
}

func (b *banco) bien(p pedido, destino any) {
	b.t.Helper()
	w := b.pedir(p)
	if w.Code/100 != 2 {
		b.t.Fatalf("%s %s: %d %s", p.metodo, p.ruta, w.Code, w.Body)
	}
	if destino != nil {
		if err := json.Unmarshal(w.Body.Bytes(), destino); err != nil {
			b.t.Fatal(err)
		}
	}
}

func codigo(w *httptest.ResponseRecorder) string {
	var e struct{ Codigo, IdPeticion string }
	json.Unmarshal(w.Body.Bytes(), &e)
	if e.IdPeticion == "" {
		return "sin formato"
	}
	return e.Codigo
}

// llenar deja datos de todo para que cada lectura tenga qué contestar. Devuelve ids útiles.
func (b *banco) llenar() map[string]string {
	b.t.Helper()
	if err := b.s.Inventario.Importar(ctx, inventario.Actor{Quien: "p", Desde: "127.0.0.1"}, inventario.Importacion{
		Red: inventario.Red{Prefijo: "192.0.2.0/24", DHCPDesde: "192.0.2.71", Hasta: 80}, Diagrama: inventario.Diagrama{ID: "principal", Titulo: "x", Nodos: []inventario.Nodo{}, Grupos: []inventario.Grupo{}},
		Pisos: []inventario.Piso{{ID: "pb", Titulo: "Planta <baja>", AlturaCm: 260, Muros: [][]float64{{0, 0, 800, 0, 800, 1000}}, Cuartos: []inventario.Cuarto{{Nombre: "Sala & más", Ancho: 10, Fondo: 10, Color: "#dbeafe", Puntos: [][]float64{{0, 0}, {10, 0}, {10, 10}, {5, 12}, {0, 10}}}, {Nombre: "Patio", Color: "\"><script>", Ancho: 300, Fondo: 300, Nota: "sin <techo>"}}, Dibujo: inventario.Dibujo{Escalera: [][]float64{{0, 0}, {5, 0}, {5, 5}}, EscaleraNombre: "a", Entrada: [][]float64{{1, 2}, {3, 2}}}}}}); err != nil {
		b.t.Fatal(err)
	}
	r := map[string]string{}
	alta := func(nombre, tipo string, n int, extra map[string]any) {
		c := map[string]any{"nombre": nombre, "tipo": tipo, "macs": []string{mac(n)}, "lugar": map[string]any{"piso": "pb", "x": 10 * n, "y": 20, "angulo": nil, "etiqueta": nil}}
		for k, v := range extra {
			c[k] = v
		}
		var e struct{ Id string }
		b.bien(pedido{metodo: "POST", ruta: "/api/v1/equipos", rol: "admin", cuerpo: c}, &e)
		r[nombre] = e.Id
	}
	rol := func(ap any, presencia bool, regla any) map[string]any {
		return map[string]any{"rolRed": map[string]any{"emisorSyslog": false, "presencia": presencia, "puntoFijo": !presencia, "ap": ap, "regla": regla}}
	}
	alta("Switch", "switch", 2, rol(nil, false, "switch"))
	alta("AP Norte", "ap", 4, rol("Norte", false, nil))
	alta("Teléfono", "telefono", 1, rol(nil, true, nil))
	alta("PC", "computadora", 5, rol(nil, false, "computadora"))
	alta("HP", "impresora", 6, rol(nil, false, "impresora"))
	alta("3D", "impresora3d", 7, nil)
	alta("Router", "router", 8, nil)
	alta("DVR", "dvr", 9, map[string]any{"flujos": []any{map[string]any{"tipo": "dahua", "canal": 1, "secreto": "falta"}, map[string]any{"tipo": "dahua", "canal": 2, "secreto": "falta"}}})
	n := func(v int64) *int64 { return &v }
	f := func(v float64) *float64 { return &v }
	k, si := func(v int) *int { return &v }, true
	lote := func(fuente string, d any, hace time.Duration) {
		j, _ := json.Marshal(d)
		if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: fuente, Cuando: b.ahora().Add(-hace), CadaS: 60, Datos: j}); err != nil {
			b.t.Fatal(fuente, err)
		}
	}
	for _, hace := range []time.Duration{2 * time.Minute, time.Minute, 0} {
		lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: mac(1), IP: "192.0.2.100", AP: "Norte", SSID: "red", Banda: "5 GHz", Canal: 36, RSSI: -50, SNR: 30, Mbps: 300},
			{MAC: mac(40), AP: "Norte", SSID: "red", Banda: "2.4 GHz", Canal: 6, RSSI: -70}}, APs: []lectura.AP{{Nombre: "Norte", IP: "192.0.2.4", MACRadio: mac(4), Modelo: "EJ", Radios: []lectura.Radio{{Banda: "5 GHz", Canal: k(36), Encendido: true, UsoCanal: k(10), Estaciones: k(1)}, {Banda: "2.4 GHz"}}}}}, hace)
		p := lectura.Puerto{Puerto: "Gi0/9", N: 9, Descripcion: "DVR", Estado: "arriba", Mbps: 100, Duplex: "full", VLAN: k(1), EntradaBps: n(1000), SalidaBps: n(2000), Errores: n(0), Descartes: n(0), Segundos: 60,
			PoE: &lectura.PoE{Estado: "entregando", Clase: 4, Watts: 9.5}, MACs: []lectura.MACPuerto{{MAC: mac(9), IP: "192.0.2.10"}}, CambioHaceS: n(5)}
		q := p
		q.Puerto, q.N, q.Vecino, q.MACs = "Gi0/5", 5, &lectura.VecinoCDP{Nombre: "NORTE"}, []lectura.MACPuerto{}
		z := p
		z.Puerto, z.N, z.MACs = "Gi0/13", 13, []lectura.MACPuerto{{MAC: mac(8)}, {MAC: mac(5), IP: "192.0.2.69"}}
		lote(lectura.Switch, lectura.DatosSwitch{Temperatura: f(50), CPU: f(20), PoEUsadoW: f(38), PoEPresupW: f(240), EncendidoS: n(1000), STPCambios: n(1), VLANs: []int{1}, Puertos: []lectura.Puerto{z, q, p}, ARP: map[string]string{mac(9): "192.0.2.10"}}, hace)
		lote(lectura.Internet, lectura.DatosInternet{EnLinea: true, Modem: true, LatenciaMs: f(12), PerdidaPct: f(0)}, hace)
	}
	lote(lectura.Vecinos, []lectura.Vecino{{MAC: mac(50), SSID: "ajena", RSSI: -60, AP: "Norte", Banda: "2.4 GHz", Canal: 6}}, 0)
	lote(lectura.Velocidad, lectura.DatosVelocidad{BajadaMbps: 95, SubidaMbps: 90}, 0)
	lote(lectura.Consumo, lectura.DatosConsumo{BajadaBps: 1e6, SubidaBps: 2e5}, 0)
	lote(lectura.PC, lectura.DatosPC{MAC: mac(5), CPU: f(2), RAM: f(20), Disco: f(5), EncendidoH: f(5), SSH: &si, Leido: b.ahora().UTC()}, 0)
	lote(lectura.Impresora, lectura.DatosImpresora{Versiones: []lectura.Version{{IP: "192.0.2.6", Version: "1", Fuente: "ipp", Leido: b.ahora()}}, IP: "192.0.2.76", Estado: "lista", Tintas: []lectura.Tinta{{Color: "negro", Porcentaje: k(80)}, {Color: "cian"}}}, 0)
	lote(lectura.Bambu, lectura.DatosBambu{EnLinea: true, Estado: "imprimiendo", Avance: f(42), Portada: true, Luz: &si, AMS: []lectura.Bandeja{{Bandeja: 1, Material: "PLA", Color: "#ff0000", Activa: true}}, Errores: []string{}, Boquilla: &lectura.Temperatura{Actual: 1, Objetivo: 2}}, 0)
	lote(lectura.Host, lectura.DatosHost{Versiones: []lectura.Version{{Version: "6.6", Fuente: "sistema", Leido: b.ahora()}}, Temperatura: new(50.0), DiscoPct: 10, RAMPct: 20, Carga: .5, EncendidoH: 3}, 0)
	lote(lectura.Camaras, []lectura.DatosCamara{{Flujo: r["DVR"] + "-1", OK: true, Codec: "h264"}, {Flujo: r["DVR"] + "-2"}}, 0)
	lote(lectura.Sondas, []lectura.Sonda{{Equipo: r["Switch"], OK: true, LatenciaMs: f(1)}, {Equipo: r["HP"], OK: true}, {Equipo: r["Router"], OK: true}}, 0)
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		b.t.Fatal(err)
	}
	var e struct{ Respaldo struct{ Id string } }
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/respaldos/switch", rol: "admin"}, &e)
	r["respaldo"] = e.Respaldo.Id
	var a struct{ Id string }
	b.bien(pedido{metodo: "POST", ruta: "/api/v1/acciones", rol: "admin", cuerpo: map[string]any{"accion": "apagar", "puerto": "Gi0/9"}, cab: map[string]string{"X-Pin": pin}}, &a)
	r["accion"] = a.Id
	b.s.Acciones.Esperar()
	if c, x := b.fondo("pb", pngConMetadatos(b.t)); c != 200 { // 0.2: que el fondo de pb tenga qué contestar
		b.t.Fatal(c, x)
	}
	return r
}

// rutaDe pone ids reales en una ruta del contrato.
func rutaDe(o operacion, ids map[string]string) string {
	p := map[string]string{"equipo": ids["DVR"], "piso": "pb", "diagrama": "principal", "puerto": "Gi0%2F9", "clave": "sw.cpu", "respaldo": ids["respaldo"], "accion": ids["accion"], "camara": ids["DVR"] + "-1",
		"enlace": "x", "usuario": "x", "sesion": "x", "llave": "x", "revision": "x", "mes": "2026-11", "cambio": ids["accion"]}
	if strings.HasPrefix(o.ruta.Path, "/respaldos") {
		p["equipo"] = "switch"
	}
	if o.id == "expediente" || o.id == "presenciaLinea" {
		p["equipo"] = ids["Teléfono"]
	}
	r := o.ruta.Path
	for k, v := range p {
		if v == "" {
			v = "x"
		}
		r = strings.ReplaceAll(r, "{"+k+"}", v)
	}
	r = strings.ReplaceAll(r, "{mac}", mac(40))
	q := url.Values{}
	for _, x := range o.ruta.Operation.Parameters {
		if x.Value.In == "query" && x.Value.Required {
			q.Set(x.Value.Name, map[string]string{"q": "02:00", "viejo": ids["DVR"], "mac": mac(40), "cuando": time.Now().UTC().Format(time.RFC3339), "a": ids["respaldo"], "b": ids["respaldo"], "confirmo": "si", "respaldo": ids["respaldo"]}[x.Value.Name])
		}
	}
	if o.id == "compararPuertos" {
		q.Set("a", "Gi0/1")
		q.Set("b", "Gi0/2")
	}
	if len(q) > 0 {
		r += "?" + q.Encode()
	}
	return prefijo + r
}

var leidas = sync.OnceValues(leerOperaciones)

func todas(t *testing.T) []operacion {
	ops, err := leidas()
	if err != nil {
		t.Fatal(err)
	}
	var r []operacion
	for _, o := range ops {
		r = append(r, o)
	}
	sort.Slice(r, func(i, j int) bool { return r[i].id < r[j].id })
	return r
}

// Cada operación × cada rol, sacado del contrato: nadie pasa por omisión.
func TestMatrizDeRoles(t *testing.T) {
	b := nuevoBanco(t)
	ops := todas(t)
	if len(ops) < 90 {
		t.Fatal(len(ops))
	}
	ids := map[string]string{"DVR": "0197a000-0000-7000-8000-000000000001"}
	n := 0
	for _, o := range ops {
		for _, rol := range []string{"", sesiones.Lector, sesiones.Pared, sesiones.Admin} {
			if o.id == "eventosVivos" && slices.Contains(o.roles, rol) {
				continue // abierto para siempre: tiene su prueba
			}
			if o.id == "salir" && rol != "" {
				continue // cerraría la sesión de la matriz: tiene su prueba
			}
			w := b.pedir(pedido{metodo: o.ruta.Method, ruta: rutaDe(o, ids), rol: rol})
			n++
			permitido := slices.Contains(o.roles, publico) || slices.Contains(o.roles, rol)
			c := codigo(w)
			switch {
			case permitido && (c == "sin_sesion" || c == "sin_permiso"):
				t.Errorf("%s como %q: %d %s", o.id, rol, w.Code, c)
			case permitido && o.pin && (w.Code != 401 || c != "pin"):
				t.Errorf("%s sin PIN: %d %s", o.id, w.Code, c)
			case !permitido && rol == "" && (w.Code != 401 || c != "sin_sesion"):
				t.Errorf("%s sin sesión: %d %s", o.id, w.Code, c)
			case !permitido && rol != "" && (w.Code != 403 || c != "sin_permiso"):
				t.Errorf("%s como %s: %d %s", o.id, rol, w.Code, c)
			}
			if w.Code >= 500 && w.Code != 503 {
				t.Errorf("%s como %q: %d %s", o.id, rol, w.Code, w.Body)
			}
		}
	}
	if n < 350 || b.ej.pines != 0 {
		t.Fatal(n, b.ej.pines)
	}
}

// Ninguna lectura de la API espera a un aparato: con el switch mudo contestan todas.
func TestNingunaLecturaEsperaAUnAparato(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	b.ej.mu.Lock()
	b.ej.mudo = true
	b.ej.mu.Unlock()
	go b.s.Acciones.Refrescar() // y alguien ya está preguntando
	n := 0
	for _, o := range todas(t) {
		b.mu.Lock()
		b.desfase += 3 * time.Minute // nada de lo recordado sirve ya
		b.mu.Unlock()
		// el flujo queda abierto; la portada de la impresora se baja al pedirla
		if o.ruta.Method != "GET" || o.id == "eventosVivos" || o.id == "portadaBambu" {
			continue
		}
		n++
		ini := time.Now()
		w := b.pedir(pedido{metodo: "GET", ruta: rutaDe(o, ids), rol: "admin", cab: map[string]string{"X-Pin": pin}})
		if d := time.Since(ini); d > 2*time.Second {
			t.Errorf("%s tardó %v (%d)", o.id, d.Round(time.Millisecond), w.Code)
		}
	}
	if n < 40 {
		t.Fatal(n)
	}
	var p struct {
		Puerto struct{ Protegido *struct{ Bloquea []string } }
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/switch/puertos/Gi0%2F13", rol: "lector"}, &p)
	if p.Puerto.Protegido == nil {
		t.Error("un puerto protegido no deja de verse protegido porque el switch no conteste")
	}
}

// El lector y la pared no pueden cambiar nada, aunque manden un cuerpo perfecto y el PIN.
func TestLectorNoCambiaNada(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	antes := b.foto()
	for _, o := range todas(t) {
		if o.ruta.Method == "GET" || slices.Contains(o.roles, publico) || slices.Contains(o.roles, sesiones.Lector) {
			continue
		}
		for _, rol := range []string{sesiones.Lector, sesiones.Pared} {
			w := b.pedir(pedido{metodo: o.ruta.Method, ruta: rutaDe(o, ids), rol: rol, cuerpo: map[string]any{"nombre": "x", "tipo": "tv", "accion": "guardar"}, cab: map[string]string{"X-Pin": pin}})
			if w.Code != 403 {
				t.Errorf("%s como %s: %d", o.id, rol, w.Code)
			}
		}
	}
	if d := b.foto(); d != antes {
		t.Fatal("algo cambió")
	}
}

func (b *banco) foto() string {
	j, _ := json.Marshal(b.s.Inventario.Foto())
	p, _ := b.bit.Pagina(ctx, 0, 1)
	k, _ := json.Marshal(p)
	return string(j) + string(k)
}

// conforme: la respuesta tiene la forma exacta del contrato.
func (b *banco) conforme(o operacion, ruta string, w *httptest.ResponseRecorder) {
	b.t.Helper()
	q := httptest.NewRequest("GET", "http://"+host+ruta, nil)
	if err := openapi3filter.ValidateResponse(ctx, &openapi3filter.ResponseValidationInput{RequestValidationInput: &openapi3filter.RequestValidationInput{Request: q, Route: o.ruta}, Status: 200, Header: w.Header(),
		Body: io.NopCloser(bytes.NewReader(w.Body.Bytes())), Options: &openapi3filter.Options{IncludeResponseStatus: true, ExcludeResponseBody: !strings.Contains(w.Header().Get("Content-Type"), "json") || strings.Contains(w.Header().Get("Content-Type"), "ndjson")}}); err != nil {
		b.t.Errorf("%s: %.600v", o.id, err)
	}
}

// Cada lectura contesta 200 con la forma exacta del contrato.
func TestRespuestasCumplenElContrato(t *testing.T) {
	b := nuevoBanco(t)
	for _, vacio := range []bool{true, false} {
		ids := map[string]string{"DVR": "0197a000-0000-7000-8000-000000000001"}
		if !vacio {
			ids = b.llenar()
		}
		n := 0
		for _, o := range todas(t) {
			if o.ruta.Method != "GET" || o.id == "eventosVivos" {
				continue
			}
			rol := "admin"
			if !slices.Contains(o.roles, rol) { // lo de la pared
				rol = o.roles[0]
			}
			w := b.pedir(pedido{metodo: "GET", ruta: rutaDe(o, ids), rol: rol, cab: map[string]string{"X-Pin": pin}})
			if w.Code != 200 {
				if !vacio && o.id != "planEstado" && o.id != "simulacro" && o.id != "reporte" && o.id != "corridasProgramada" && o.id != "simularProgramada" && o.id != "cambioBloqueoWifi" && o.id != "agente" { // piden un plan y un puerto de la configuración: planes_test.go
					t.Errorf("%s: %d %s", o.id, w.Code, w.Body)
				}
				if vacio && w.Code != 404 && w.Code != 400 && w.Code != 503 && w.Code != 409 {
					t.Errorf("%s vacío: %d %s", o.id, w.Code, w.Body)
				}
				continue
			}
			n++
			b.conforme(o, rutaDe(o, ids), w)
			if o.id != "acerca" && strings.Contains(w.Body.String(), pin) {
				t.Errorf("%s: salió el PIN", o.id)
			}
		}
		if n < 30 {
			t.Fatal(n)
		}
	}
}

func TestEntrarYSalir(t *testing.T) {
	b := nuevoBanco(t)
	w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/sesion", cuerpo: map[string]string{"usuario": "admin", "contrasena": clave}})
	g := w.Result().Cookies()
	if w.Code != 200 || len(g) != 1 || g[0].Name != "__Host-tonatiuh" || !g[0].Secure || !g[0].HttpOnly || g[0].SameSite != http.SameSiteStrictMode || g[0].Path != "/" || g[0].Domain != "" {
		t.Fatal(w.Code, g)
	}
	if strings.Contains(w.Body.String(), g[0].Value) {
		t.Fatal("el secreto salió en el cuerpo")
	}
	b.galleta["yo"] = g[0].Value
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/sesion", rol: "yo"}, nil)
	w = b.pedir(pedido{metodo: "DELETE", ruta: prefijo + "/sesion", rol: "yo"})
	if c := w.Result().Cookies(); w.Code != 204 || c[0].MaxAge >= 0 {
		t.Fatal(w.Code, c)
	}
	if w = b.pedir(pedido{metodo: "GET", ruta: prefijo + "/sesion", rol: "yo"}); w.Code != 401 {
		t.Fatal(w.Code)
	}
	for i := range 6 {
		w = b.pedir(pedido{metodo: "POST", ruta: prefijo + "/sesion", cuerpo: map[string]string{"usuario": "admin", "contrasena": "mala"}})
		if w.Code != map[bool]int{true: 401, false: 429}[i < 5] {
			t.Fatal(i, w.Code)
		}
	}
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("sin Retry-After")
	}
	w = b.pedir(pedido{metodo: "POST", ruta: prefijo + "/sesion/pared", cuerpo: map[string]string{"llave": b.pared}})
	if c := w.Result().Cookies(); len(c) != 1 || time.Duration(c[0].MaxAge)*time.Second <= sesiones.MaximaVida {
		t.Fatal("la cookie de la pared caduca a los 30 días", c)
	}
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"rol":"pared"`) {
		t.Fatal(w.Code, w.Body)
	}
	var p struct{ Tema string }
	b.bien(pedido{metodo: "PUT", ruta: prefijo + "/sesion/preferencias", rol: "lector", cuerpo: map[string]any{"tema": "marfil", "nivel": "base", "reducirMovimiento": true}}, &p)
	if p.Tema != "marfil" {
		t.Fatal(p)
	}
}

func TestOrigenHostYTipo(t *testing.T) {
	b := nuevoBanco(t)
	n := map[string]string{"usuario": "admin", "contrasena": clave}
	for i, c := range []struct {
		cab map[string]string
		w   int
	}{{map[string]string{"Host": "malo.example"}, 403}, {map[string]string{"Origin": "https://malo.example"}, 403}, {map[string]string{"Sec-Fetch-Site": "cross-site"}, 403}, {map[string]string{"Sec-Fetch-Site": "same-site"}, 403},
		{map[string]string{"Content-Type": "text/plain"}, 400}, {map[string]string{"Content-Type": "application/x-www-form-urlencoded"}, 400}, {map[string]string{"Origin": "null"}, 403},
		{map[string]string{"Origin": "https://" + host, "Sec-Fetch-Site": "same-origin"}, 200}, {map[string]string{"Host": host + ":8443", "Origin": "https://" + host + ":8443"}, 200}, {map[string]string{"Host": "192.0.2.61"}, 200}} {
		if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/sesion", cuerpo: n, cab: c.cab}); w.Code != c.w {
			t.Errorf("%d: %d %s", i, w.Code, w.Body)
		}
	}
	w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/viva"})
	for k, v := range map[string]string{"Cache-Control": "no-store", "X-Content-Type-Options": "nosniff"} {
		if w.Header().Get(k) != v {
			t.Error(k)
		}
	}
	if !strings.Contains(w.Header().Get("Content-Security-Policy"), "default-src 'none'") || w.Header().Get("X-Id-Peticion") == "" {
		t.Error(w.Header())
	}
	for _, r := range []string{"/", "/api/v1/no-existe", "/api/v2/equipos", "/api/v1/../../etc/passwd"} {
		if w := b.pedir(pedido{metodo: "GET", ruta: r, rol: "admin"}); w.Code == 200 || w.Code >= 500 {
			t.Error(r, w.Code)
		}
	}
}

func TestIPDeQuienPide(t *testing.T) {
	b := nuevoBanco(t)
	for _, c := range [][3]string{{"127.0.0.1:1", "192.0.2.7", "192.0.2.7"}, {"127.0.0.1:1", "203.0.113.9, 192.0.2.7", "192.0.2.7"}, {"127.0.0.1:1", "", "127.0.0.1"}, {"198.51.100.3:1", "192.0.2.7", "198.51.100.3"},
		{"127.0.0.1:1", "basura", "127.0.0.1"}, {"127.0.0.1:1", "::ffff:192.0.2.8", "192.0.2.8"}} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c[0]
		if c[1] != "" {
			r.Header.Set("X-Forwarded-For", c[1])
		}
		if ip := b.s.ipDe(r); ip != c[2] {
			t.Error(c, ip)
		}
	}
}

func TestValidaContraElContrato(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	for _, p := range []pedido{
		{metodo: "POST", ruta: prefijo + "/equipos", cuerpo: "{mal"},
		{metodo: "POST", ruta: prefijo + "/equipos", cuerpo: map[string]any{"tipo": "tv"}},
		{metodo: "POST", ruta: prefijo + "/equipos", cuerpo: map[string]any{"nombre": "x", "tipo": "tv", "deMas": 1}},
		{metodo: "POST", ruta: prefijo + "/equipos", cuerpo: map[string]any{"nombre": 5, "tipo": "tv"}},
		{metodo: "POST", ruta: prefijo + "/equipos", cuerpo: map[string]any{"nombre": "x", "tipo": "tv", "macs": []string{"AA:BB"}}},
		{metodo: "POST", ruta: prefijo + "/equipos", cuerpo: map[string]any{"nombre": strings.Repeat("x", 100_000), "tipo": "tv"}},
		{metodo: "POST", ruta: prefijo + "/equipos"},
		{metodo: "GET", ruta: prefijo + "/equipos?limite=0"}, {metodo: "GET", ruta: prefijo + "/equipos?limite=9999"}, {metodo: "GET", ruta: prefijo + "/equipos?limite=x"}, {metodo: "GET", ruta: prefijo + "/equipos?cursor=x"},
		{metodo: "GET", ruta: prefijo + "/operacion/foto"}, {metodo: "GET", ruta: prefijo + "/operacion/foto?cuando=ayer"}, {metodo: "GET", ruta: prefijo + "/operacion/foto?cuando=2020-01-01T00:00:00Z"},
		{metodo: "GET", ruta: prefijo + "/operacion/incidentes?dias=31"}, {metodo: "GET", ruta: prefijo + "/operacion/syslog?severidad=9"}, {metodo: "GET", ruta: prefijo + "/operacion/syslog?cursor=zz"},
		{metodo: "POST", ruta: prefijo + "/acciones", cuerpo: map[string]any{"accion": "formatear"}, cab: map[string]string{"X-Pin": pin}},
		{metodo: "POST", ruta: prefijo + "/acciones", cuerpo: map[string]any{"accion": "guardar"}, cab: map[string]string{"X-Pin": "1"}},
		{metodo: "PUT", ruta: prefijo + "/sesion/preferencias", cuerpo: map[string]any{"tema": "rosa", "nivel": "base", "reducirMovimiento": true}},
		{metodo: "PUT", ruta: prefijo + "/respaldos/modem", cuerpo: map[string]any{"base64": "***"}},
		{metodo: "POST", ruta: prefijo + "/equipos/por-aprobar", cuerpo: map[string]any{"macs": []string{}}},
		{metodo: "GET", ruta: prefijo + "/equipos", cuerpo: map[string]any{"x": 1}},
	} {
		p.rol = "admin"
		w := b.pedir(p)
		if w.Code != 400 || codigo(w) == "sin formato" {
			t.Errorf("%s %s %.60v: %d %s", p.metodo, p.ruta, p.cuerpo, w.Code, w.Body)
		}
	}
	w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/ajustes/usuarios", rol: "admin", cab: map[string]string{"X-Pin": pin}, cuerpo: map[string]any{"usuario": "ana", "nombre": "Ana", "rol": "lector", "contrasena": "Secreta-1"}})
	if w.Code != 400 || strings.Contains(w.Body.String(), "Secreta-1") {
		t.Error("el error repitió la contraseña", w.Body)
	}
	_ = ids
}

func TestPINEnLoQueToca(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	r := prefijo + "/respaldos/switch/" + ids["respaldo"]
	if w := b.pedir(pedido{metodo: "GET", ruta: r + "/archivo", rol: "admin", cab: map[string]string{"X-Pin": "999999"}}); w.Code != 401 || codigo(w) != "pin" {
		t.Fatal(w.Code, w.Body)
	}
	w := b.pedir(pedido{metodo: "GET", ruta: r + "/archivo", rol: "admin", cab: map[string]string{"X-Pin": pin}})
	if w.Code != 200 || w.Body.String() != cfg || !strings.Contains(w.Header().Get("Content-Disposition"), "switch-") {
		t.Fatal(w.Code, w.Header())
	}
	b.ej.mu.Lock()
	b.ej.caido = true
	b.ej.mu.Unlock()
	for _, p := range []pedido{{metodo: "DELETE", ruta: r}, {metodo: "POST", ruta: prefijo + "/ajustes/paredes", cuerpo: map[string]any{"nombre": "x"}}} {
		p.rol, p.cab = "admin", map[string]string{"X-Pin": pin}
		if w := b.pedir(p); w.Code != 503 {
			t.Error("sin ejecutor no hay PIN que valga", p.ruta, w.Code)
		}
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: r, rol: "lector"}); w.Code != 200 || strings.Contains(w.Body.String(), "abc") {
		t.Error("el lector ve, sin secretos", w.Body)
	}
	b.ej.mu.Lock()
	b.ej.caido = false
	b.ej.mu.Unlock()
	b.bien(pedido{metodo: "DELETE", ruta: r, rol: "admin", cab: map[string]string{"X-Pin": pin}}, nil)
	var rastro strings.Builder
	if err := b.bit.Exportar(ctx, &rastro); err != nil || strings.Contains(rastro.String(), pin) || strings.Contains(rastro.String(), "999999") || !strings.Contains(rastro.String(), "PIN incorrecto") {
		t.Fatal(err)
	}
	if v, err := b.bit.Verificar(ctx); err != nil || !v.Integra {
		t.Fatal(v, err)
	}
}

func TestAcciones(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	a := func(c map[string]any, p string) *httptest.ResponseRecorder {
		return b.pedir(pedido{metodo: "POST", ruta: prefijo + "/acciones", rol: "admin", cuerpo: c, cab: map[string]string{"X-Pin": p}})
	}
	if w := a(map[string]any{"accion": "apagar", "puerto": "Gi0/11"}, pin); w.Code != 428 || codigo(w) != "falta_confirmar" {
		t.Fatal(w.Code, w.Body)
	}
	if w := a(map[string]any{"accion": "apagar", "puerto": "Gi0/11", "confirmado": true}, "000000"); w.Code != 401 {
		t.Fatal(w.Code)
	}
	w := a(map[string]any{"accion": "apagar", "puerto": "Gi0/11", "confirmado": true}, pin)
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	var e struct{ Id, Fase string }
	json.Unmarshal(w.Body.Bytes(), &e)
	for range 40 {
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/acciones/" + e.Id, rol: "lector"}, &e)
		if e.Fase == "hecha" {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	var sw struct{ SinGuardar bool }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/switch", rol: "lector"}, &sw)
	if e.Fase != "hecha" || !sw.SinGuardar {
		t.Fatal(e, sw)
	}
}

func TestInventarioPorLaAPI(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	var e struct {
		Id, Nombre, Etapa string
		Revision          int
		Interfaces        []struct{ Ip *string }
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/" + ids["DVR"], rol: "pared"}, &e)
	if e.Interfaces[0].Ip == nil || *e.Interfaces[0].Ip != "192.0.2.10" {
		t.Fatal(e)
	}
	b.bien(pedido{metodo: "PATCH", ruta: prefijo + "/equipos/" + ids["DVR"], rol: "admin", cuerpo: map[string]any{"revision": e.Revision, "cambios": map[string]any{"nombre": "DVR 2", "tipo": "dvr"}}}, &e)
	if e.Nombre != "DVR 2" {
		t.Fatal(e)
	}
	w := b.pedir(pedido{metodo: "PATCH", ruta: prefijo + "/equipos/" + ids["DVR"], rol: "admin", cuerpo: map[string]any{"revision": 1, "cambios": map[string]any{"nombre": "X", "tipo": "dvr"}}})
	if w.Code != 409 || !strings.Contains(w.Body.String(), "DVR 2") {
		t.Fatal(w.Code, w.Body)
	}
	var rv struct {
		Datos []struct {
			Id    string
			Antes map[string]any
		}
		Siguiente *string
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/" + ids["DVR"] + "/revisiones?limite=1", rol: "lector"}, &rv)
	if len(rv.Datos) != 1 || rv.Siguiente == nil || rv.Datos[0].Antes["nombre"] != "DVR" {
		t.Fatalf("%+v", rv)
	}
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/revisiones/" + rv.Datos[0].Id + "/deshacer", rol: "admin"}, nil)
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/" + ids["DVR"], rol: "lector"}, &e)
	if e.Nombre != "DVR" {
		t.Fatal(e)
	}
	b.bien(pedido{metodo: "PUT", ruta: prefijo + "/equipos/" + ids["DVR"] + "/secreto", rol: "admin", cuerpo: map[string]any{"usuario": "u", "contrasena": "muy-secreta"}}, nil)
	if len(b.re.pidio) != 1 || b.re.pidio[0] != "PUT /camaras/"+ids["DVR"]+"/secreto" {
		t.Fatal(b.re.pidio)
	}
	var rastro strings.Builder
	b.bit.Exportar(ctx, &rastro)
	if strings.Contains(rastro.String(), "muy-secreta") {
		t.Fatal("la contraseña quedó en la bitácora")
	}
	var pa []struct{ Mac string }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/por-aprobar", rol: "lector"}, &pa)
	if len(pa) != 1 || pa[0].Mac != mac(40) {
		t.Fatal(pa)
	}
	var plan struct{ Pasos, Hereda []string }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/reemplazo?viejo=" + ids["DVR"] + "&mac=" + mac(40), rol: "lector"}, &plan)
	if len(plan.Pasos) < 3 {
		t.Fatal(plan)
	}
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos/reemplazo", rol: "admin", cuerpo: map[string]any{"viejo": ids["DVR"], "mac": mac(40)}}, &e)
	if e.Nombre != "DVR" || e.Id == ids["DVR"] {
		t.Fatal(e)
	}
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos/" + e.Id + "/retiro", rol: "admin"}, &e)
	b.bien(pedido{metodo: "DELETE", ruta: prefijo + "/equipos/" + e.Id + "/retiro", rol: "admin"}, &e)
	if e.Etapa != "en_uso" {
		t.Fatal(e)
	}
	b.bien(pedido{metodo: "DELETE", ruta: prefijo + "/equipos/" + e.Id + "?confirmo=DVR", rol: "admin"}, nil)
	var todos struct {
		Datos     []struct{ Nombre string }
		Siguiente *string
	}
	vistos := 0
	for ruta := prefijo + "/equipos?limite=3"; ; ruta = prefijo + "/equipos?limite=3&cursor=" + *todos.Siguiente {
		todos.Siguiente = nil
		b.bien(pedido{metodo: "GET", ruta: ruta, rol: "lector"}, &todos)
		vistos += len(todos.Datos)
		if todos.Siguiente == nil {
			break
		}
	}
	if vistos != 7 {
		t.Fatal(vistos)
	}
}

func TestDiagramaDescubreEnlaces(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	var d struct {
		Revision int
		Nodos    []map[string]any
		Grupos   []map[string]any
		Enlaces  []struct {
			Id, Tipo, Origen string
			A, B             struct {
				Equipo string
				Puerto *string
			}
			Mbps *int
		}
	}
	leer := func() { b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/diagramas/principal", rol: "lector"}, &d) }
	leer()
	uno := func(a, z string) bool {
		for _, e := range d.Enlaces {
			if e.A.Equipo == a && e.B.Equipo == z && e.Origen == "descubierto" {
				return true
			}
		}
		return false
	}
	if !uno(ids["DVR"], ids["Switch"]) || !uno(ids["AP Norte"], ids["Switch"]) || !uno(ids["Teléfono"], ids["AP Norte"]) || !uno(ids["Router"], ids["Switch"]) || !uno(ids["PC"], ids["Router"]) || len(d.Enlaces) != 5 {
		t.Fatalf("%+v", d.Enlaces)
	}
	id := d.Enlaces[0].Id
	leer()
	if d.Enlaces[0].Id != id {
		t.Fatal("el id de un enlace descubierto no cambia")
	}
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/red/enlaces", rol: "admin", cuerpo: map[string]any{"a": map[string]any{"equipo": ids["DVR"], "puerto": nil}, "b": map[string]any{"equipo": ids["Switch"], "puerto": "Gi0/9"}, "tipo": "cable"}}, nil)
	leer()
	if len(d.Enlaces) != 5 || uno(ids["DVR"], ids["Switch"]) {
		t.Fatalf("hecho a mano gana: %+v", d.Enlaces)
	}
	var r struct{ Trafico []struct{ Enlace string } }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/casa", rol: "pared"}, &r)
	if len(r.Trafico) != 3 {
		t.Fatal(r)
	}
	b.bien(pedido{metodo: "PUT", ruta: prefijo + "/red/diagramas/principal", rol: "admin", cuerpo: map[string]any{"revision": d.Revision, "nodos": d.Nodos[:2], "grupos": []any{}}}, nil)
	if w := b.pedir(pedido{metodo: "PUT", ruta: prefijo + "/red/diagramas/principal", rol: "admin", cuerpo: map[string]any{"revision": d.Revision, "nodos": d.Nodos, "grupos": []any{}}}); w.Code != 409 || !strings.Contains(w.Body.String(), `"actual"`) {
		t.Fatal(w.Code, w.Body)
	}
}

// Un aparato que nadie dio de alta también tiene historia; uno nunca visto, no.
func TestExpedienteDeUnaMAC(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var e struct {
		Mac            string
		Dias, Minutos  int
		PorAp          map[string]int
		Ssids, Puertos []string
		PorHora        []int
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/expediente/" + mac(40) + "?dias=3", rol: "lector"}, &e)
	if e.Mac != mac(40) || e.Dias != 3 || e.Minutos < 2 || e.PorAp["Norte"] < 2 || !slices.Equal(e.Ssids, []string{"red"}) || len(e.PorHora) != 24 {
		t.Fatalf("%+v", e)
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/expediente/" + mac(9), rol: "pared"}, &e) // con alta y por cable
	if !slices.Equal(e.Puertos, []string{"Gi0/9"}) {
		t.Fatalf("%+v", e)
	}
	for ruta, c := range map[string]int{mac(99): 404, "00:00:5E:00:53:28": 400, "x": 400} {
		if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/red/expediente/" + ruta, rol: "lector"}); w.Code != c {
			t.Error(ruta, w.Code, w.Body)
		}
	}
}

// Hallazgos y eventos traen con qué mostrarlos: el nombre del equipo o la descripción del puerto.
func TestNombreEnHallazgosYEventos(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	type con struct {
		Regla, Objeto, Tipo string
		Nombre              *string
	}
	de := func(l []con, objeto string) *string {
		for _, x := range l {
			if x.Objeto == objeto {
				return x.Nombre
			}
		}
		t.Fatal("no está ", objeto, l)
		return nil
	}
	var h []con
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/salud", rol: "lector"}, &h)
	if n := de(h, "Gi0/9"); n == nil || *n != "DVR" {
		t.Error("puerto: ", h)
	}
	if n := de(h, "AP Norte · 2.4 GHz"); n == nil || *n != "AP Norte" {
		t.Error("equipo: ", h)
	}
	var ev struct{ Datos []con }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/eventos", rol: "lector"}, &ev)
	if n := de(ev.Datos, mac(1)); n == nil || *n != "Teléfono" {
		t.Error("evento de un equipo: ", ev)
	}
	if n := de(ev.Datos, mac(40)); n != nil {
		t.Error("sin alta no hay nombre: ", *n)
	}
	if x := b.s.EventoRed(series.Evento{TS: 1, Tipo: "puerto", Objeto: "Gi0/9"}); x.Nombre == nil || *x.Nombre != "DVR" {
		t.Error("evento de un puerto")
	}
}

func TestPlanoEscapaTexto(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/casa/planos/pb?idioma=es", rol: "pared"}) // the Spanish labels; the default is en since 0.3
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Planta &lt;baja&gt;") || !strings.Contains(w.Body.String(), "Sala &amp; más") || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatal(w.Body)
	}
	for _, x := range []string{`points="0,0 10,0 10,10 5,12 0,10" fill="#dbeafe"`, "sin &lt;techo&gt;", "≈ 9.0 m²", "Escalera a", "entrada", "url(#rayas)", "Teléfono"} {
		if !strings.Contains(w.Body.String(), x) {
			t.Error("falta", x)
		}
	}
	if strings.Contains(w.Body.String(), "<script") {
		t.Error("un color no es un color")
	}
	var p []struct {
		Cuartos []struct{ Puntos [][]float64 }
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/casa/pisos", rol: "pared"}, &p)
	if len(p[0].Cuartos[0].Puntos) != 5 || p[0].Cuartos[1].Puntos != nil {
		t.Error(p)
	}
	_ = ids
}

func TestMetricasDescartesYSenal(t *testing.T) {
	l := []series.MuestraPuerto{}
	for i := range int64(70) { // 1 descarte por minuto, y un hueco al final
		l = append(l, series.MuestraPuerto{TS: 3600 + 60*i, Segundos: 60, Descartes: 1})
	}
	r := descartes(api.Serie{}, l, 3600, 3600+60*71)
	if len(r.Puntos) != 70 || *r.Puntos[69].V != 60 || *r.Puntos[0].V != 60 {
		t.Fatalf("por hora, con la ventana de 15 min de hoy: %v %v", *r.Puntos[0].V, *r.Puntos[69].V)
	}
	l = append(l, series.MuestraPuerto{TS: 3600 + 60*70, Segundos: 60, Descartes: 301})
	if r = descartes(api.Serie{}, l, 3600, 3600+60*71); *r.Puntos[70].V != (14+301)*4 {
		t.Fatal(*r.Puntos[70].V)
	}
	if r = descartes(api.Serie{PorHora: true}, l, 3600, 3600+60*71); len(r.Puntos) != 2 || *r.Puntos[0].V != 60 || *r.Puntos[0].Max != 60 || *r.Puntos[1].Max != (14+301)*4 {
		t.Fatalf("%+v", r)
	}
	if r = descartes(api.Serie{}, l, 3600+60*60, 3600+60*71); len(r.Puntos) != 11 {
		t.Fatal("lo de antes solo sirve para la ventana", len(r.Puntos))
	}
	b := nuevoBanco(t)
	b.llenar()
	var s struct {
		Unidad string
		Puntos []struct{ V *float64 }
	}
	for _, h := range []string{"24", "48"} {
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/metricas/wifi." + mac(1) + ".rssi?horas=" + h, rol: "lector"}, &s)
		if s.Unidad != "dBm" || len(s.Puntos) == 0 || *s.Puntos[0].V != -50 {
			t.Fatal(h, s)
		}
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/metricas/sw.Gi0%2F9.descartes?horas=" + h, rol: "lector"}, &s)
		if s.Unidad != "paquetes/h" || len(s.Puntos) == 0 || *s.Puntos[0].V != 0 {
			t.Fatal(h, s)
		}
	}
}

func (b *banco) lote(fuente string, d any, hace time.Duration) {
	b.t.Helper()
	j, _ := json.Marshal(d)
	if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: fuente, Cuando: b.ahora().Add(-hace), CadaS: 60, Datos: j}); err != nil {
		b.t.Fatal(fuente, err)
	}
}

// Detenida (sin papel, atascada) pero contestando: pide atención, no está fuera de línea.
func TestImpresoraDetenidaSigueEnLinea(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	var i struct {
		Estado  string
		EnLinea bool
	}
	ve := func(que, estado string, enLinea bool) {
		t.Helper()
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/impresora", rol: "lector"}, &i)
		if i.Estado != estado || i.EnLinea != enLinea {
			t.Error(que, i)
		}
	}
	ve("lista", "lista", true)
	b.lote(lectura.Impresora, lectura.DatosImpresora{Estado: "detenida", Tintas: []lectura.Tinta{}}, 0)
	ve("detenida", "detenida", true)
	if e, _ := b.v.Estado(ids["HP"]); e != "aviso" {
		t.Error("pide atención", e)
	}
	b.lote(lectura.Sondas, []lectura.Sonda{{Equipo: ids["HP"], PerdidaPct: 100}}, 0)
	ve("no contesta", "detenida", false)
	b.lote(lectura.Sondas, []lectura.Sonda{{Equipo: ids["Switch"], OK: true}}, 0)
	ve("sin ping, pero contesta su estado", "detenida", true)
	b.mu.Lock()
	b.desfase = 2 * time.Hour
	b.mu.Unlock()
	ve("hace mucho que no se lee nada", "detenida", false)
}

// «Piden atención» cuenta equipos en uso caídos o en aviso: la misma lista que se enseña.
func TestResumenCuentaEquipos(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	ve := func(que string, hay int) {
		t.Helper()
		var r struct {
			Estado                string
			Problemas, PorRevisar int
		}
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/casa", rol: "pared"}, &r)
		var l struct {
			Datos []struct{ Etapa, Estado string }
		}
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos", rol: "pared"}, &l)
		var h []struct{ Nivel string }
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/salud", rol: "pared"}, &h)
		n, rev, peor := 0, 0, "ok"
		for _, e := range l.Datos {
			if e.Etapa == "en_uso" && (e.Estado == "caido" || e.Estado == "aviso") {
				n++
				if peor != "caido" {
					peor = e.Estado
				}
			}
		}
		for _, x := range h {
			if x.Nivel != "info" {
				rev++
			}
		}
		if n != hay || rev == 0 || r.Problemas != n || r.PorRevisar != rev || r.Estado != peor {
			t.Errorf("%s: %+v, en la lista %d, hallazgos %d, peor %s", que, r, n, rev, peor)
		}
	}
	ve("todo bien, con hallazgos por revisar", 0)
	no := false
	b.lote(lectura.PC, lectura.DatosPC{MAC: mac(5), SSH: &no, Leido: b.ahora().UTC()}, 0)
	ve("uno en aviso", 1)
	b.lote(lectura.Sondas, []lectura.Sonda{{Equipo: ids["Switch"], OK: true}, {Equipo: ids["Router"]}}, 0)
	ve("y uno caído", 2)
}

func TestMinutosCaidoEnSieteDias(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.parar() // la ventana de 7 días se corre con el reloj: un segundo de más cambiaba el resultado
	a := b.ahora().Unix()
	for _, c := range []series.Caida{{Inicio: a - 10*series.Dia, Fin: a - 10*series.Dia + 600}, {Inicio: a - 7*series.Dia - 300, Fin: a - 7*series.Dia + 600}, {Inicio: a - 3600, Fin: a - 3600 + 90}} {
		b.s.Series.PonerCaida(c)
	}
	if err := b.s.Series.Vaciar(ctx, true); err != nil {
		t.Fatal(err)
	}
	var i struct {
		CaidoMin7d *float64
		Caidas7d   int
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/internet", rol: "lector"}, &i)
	if i.CaidoMin7d == nil || *i.CaidoMin7d != 11.5 {
		t.Fatal("10 min de la que empezó antes de los 7 días y 1.5 de la otra: ", i.CaidoMin7d)
	}
}

func TestHojaDePlanos(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	pide := func(ruta string) string {
		t.Helper()
		w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/casa/planos" + ruta, rol: "pared"})
		if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Type"), "image/svg+xml") {
			t.Fatal(ruta, w.Code, w.Body)
		}
		if err := xml.Unmarshal(w.Body.Bytes(), new(any)); err != nil {
			t.Error(ruta, err)
		}
		return w.Body.String()
	}
	con, sin := pide("?idioma=es"), pide("?equipos=false&idioma=es") // the Spanish labels; the default is en since 0.3
	for _, x := range []string{"Planta &lt;baja&gt;", "frente 8.00 m · fondo 10.00 m", "CALLE ↓", "muro con la casa vecina", ">fondo<", "Sala &amp; más", "Rayado rojo"} {
		if !strings.Contains(con, x) || !strings.Contains(sin, x) {
			t.Error("falta", x)
		}
	}
	if !strings.Contains(con, "Teléfono") || !strings.Contains(con, "puntos azules") || strings.Contains(sin, "Teléfono") || strings.Contains(sin, "puntos azules") {
		t.Error("equipos")
	}
	if x := pide("/pb?equipos=false"); strings.Contains(x, "Teléfono") || !strings.Contains(x, "Patio") {
		t.Error("un piso sin equipos")
	}
	p := inventario.Piso{Titulo: "Alta", Muros: [][]float64{{0, 0, 400, 900}}}
	dos := hoja([]inventario.Piso{b.s.Inventario.Foto().Pisos[0], p}, nil, rotulosDe["es"])
	if strings.Count(dos, "CALLE ↓") != 2 || strings.Count(dos, "frente 8.00 m · fondo 10.00 m") != 2 || !strings.Contains(dos, `translate(90 120)`) || !strings.Contains(dos, `translate(1065 120)`) || strings.Count(dos, "<defs>") != 1 {
		t.Error("los pisos van lado a lado, con el terreno entero", dos)
	}
	if w := nuevoBanco(t).pedir(pedido{metodo: "GET", ruta: prefijo + "/casa/planos", rol: ""}); w.Code != 401 {
		t.Error(w.Code)
	}
}

func TestVideo(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	var f struct{ Clave, Webrtc string }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/camaras/" + ids["DVR"] + "-2/flujo", rol: "pared"}, &f)
	pide := func(rol, uri string) int {
		return b.pedir(pedido{metodo: "GET", ruta: "/interno/video", rol: rol, cab: map[string]string{"X-Forwarded-Uri": uri}}).Code
	}
	uri := f.Webrtc // ya lleva la clave: se usa tal cual
	if c := pide("pared", uri); c != 204 {
		t.Fatal(c)
	}
	for _, x := range []struct {
		rol, uri string
		w        int
	}{{"", uri, 401}, {"lector", uri, 403}, {"pared", strings.Replace(uri, "-2", "-1", 1), 403}, {"pared", strings.Split(f.Webrtc, "?")[0] + "?src=" + ids["DVR"] + "-2", 403}, {"pared", "/otra" + strings.TrimPrefix(f.Webrtc, "/video"), 403}} {
		if c := pide(x.rol, x.uri); c != x.w {
			t.Error(x, c)
		}
	}
	b.mu.Lock()
	b.desfase = 3 * time.Minute
	b.mu.Unlock()
	if c := pide("pared", uri); c != 403 {
		t.Fatal("el permiso no venció", c)
	}
}

func TestLimitePorIP(t *testing.T) {
	b := nuevoBanco(t)
	b.conLimite = true
	n := 0
	for range rafaga + 50 {
		if b.pedir(pedido{metodo: "GET", ruta: prefijo + "/viva"}).Code == 429 {
			n++
		}
	}
	if n < 20 {
		t.Fatal(n)
	}
	if b.pedir(pedido{metodo: "GET", ruta: prefijo + "/viva", cab: map[string]string{"X-Forwarded-For": "192.0.2.200"}}).Code != 200 {
		t.Fatal("otro aparato no debe quedar fuera")
	}
}

func TestFlujoEnVivo(t *testing.T) {
	b := nuevoBanco(t)
	srv := httptest.NewServer(b.h)
	defer srv.Close()
	abrir := func(rol, ultimo string) (*http.Response, *bufio.Reader) {
		q, _ := http.NewRequest("GET", srv.URL+prefijo+"/eventos", nil)
		q.Host = host
		q.AddCookie(&http.Cookie{Name: galleta, Value: b.galleta[rol]})
		if ultimo != "" {
			q.Header.Set("Last-Event-ID", ultimo)
		}
		r, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		return r, bufio.NewReader(r.Body)
	}
	hasta := func(r *bufio.Reader, tipo string) (id, datos string) {
		for {
			l, err := r.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			switch {
			case strings.HasPrefix(l, "id: "):
				id = strings.TrimSpace(l[4:])
			case l == "event: "+tipo+"\n":
				d, _ := r.ReadString('\n')
				return id, strings.TrimSpace(strings.TrimPrefix(d, "data: "))
			}
		}
	}
	r, f := abrir("lector", "")
	if r.StatusCode != 200 || r.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(r.StatusCode, r.Header)
	}
	f.ReadString('\n')
	b.centro.Publicar("estado", map[string]string{"equipo": "a"})
	id, d := hasta(f, "estado")
	if d != `{"equipo":"a"}` || id == "" {
		t.Fatal(id, d)
	}
	r.Body.Close()
	b.centro.Publicar("estado", map[string]string{"equipo": "b"}) // mientras no estaba
	r, f = abrir("lector", id)
	if _, d = hasta(f, "estado"); d != `{"equipo":"b"}` {
		t.Fatal(d)
	}
	r.Body.Close()
	r, f = abrir("pared", "otro-99")
	if _, d = hasta(f, "inventario"); d != `{"objeto":"todo","id":"","revision":0}` {
		t.Fatal(d)
	}
	b.s.Terminar()
	if _, err := io.ReadAll(f); err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
}

func TestPanicoNoTiraElServicio(t *testing.T) {
	b := nuevoBanco(t)
	b.s.Vivo = nil
	w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/red/switch", rol: "admin"})
	if w.Code != 500 || codigo(w) != "interno" || strings.Contains(w.Body.String(), "nil") {
		t.Fatal(w.Code, w.Body)
	}
}

func TestCompararContraElEquipoEsSoloDeAdmin(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	r := prefijo + "/respaldos/switch/"
	for _, x := range []string{"comparar?a=ahora&b=" + ids["respaldo"], "comparar?b=arranque&a=" + ids["respaldo"], "puertos?respaldo=ahora&a=Gi0%2F1&b=Gi0%2F2", "puertos?respaldo=arranque&a=Gi0%2F1&b=Gi0%2F2"} {
		for rol, w := range map[string]int{"admin": 200, "lector": 403, "pared": 403} {
			if d := b.pedir(pedido{metodo: "GET", ruta: r + x, rol: rol}); d.Code != w || w == 403 && codigo(d) != "sin_permiso" {
				t.Error(x, rol, d.Code, d.Body)
			}
		}
	}
	for _, rol := range []string{"lector", "pared"} {
		for _, x := range []string{"comparar?a=" + ids["respaldo"] + "&b=" + ids["respaldo"], "puertos?respaldo=" + ids["respaldo"] + "&a=Gi0%2F1&b=Gi0%2F2"} {
			b.bien(pedido{metodo: "GET", ruta: r + x, rol: rol}, nil)
		}
	}
}

func TestSinDatosYCodigos(t *testing.T) {
	b := nuevoBanco(t)
	for _, r := range []string{"/red/wifi/clientes", "/red/wifi/aps", "/red/wifi/vecinos", "/red/wifi/mapa", "/red/wifi/sin-identificar", "/red/switch", "/red/switch/puertos/Gi0%2F9", "/red/direcciones", "/red/buscar?q=xx",
		"/equipos/por-aprobar", "/red/observados", "/operacion/internet", "/operacion/host"} {
		if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + r, rol: "lector"}); w.Code != 503 || codigo(w) != "sin_datos" {
			t.Error(r, w.Code, w.Body)
		}
	}
	for _, r := range []string{"/equipos/bambu", "/equipos/bambu/portada", "/equipos/impresora", "/equipos/router"} {
		if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + r, rol: "lector"}); w.Code != 404 {
			t.Error(r, w.Code)
		}
	}
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "3D", "tipo": "impresora3d"}}, nil)
	if w := b.pedir(pedido{metodo: "PUT", ruta: prefijo + "/equipos/bambu/luz", rol: "admin", cuerpo: map[string]any{"encendida": true}}); w.Code != 503 || codigo(w) != "sin_datos" {
		t.Error(w.Code, w.Body)
	}
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/sesion", cuerpo: map[string]string{"usuario": "admin", "contrasena": "x"}}); w.Code != 401 || codigo(w) != "credencial" {
		t.Error(w.Code, w.Body)
	}
	b.ej.mu.Lock()
	b.ej.caido = true
	b.ej.mu.Unlock()
	b.s.Acciones.Refrescar()
	if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/acciones", rol: "lector"}); w.Code != 503 || codigo(w) != "ejecutor" {
		t.Error(w.Code, w.Body)
	}
}

func TestInterfacesYLugarPorLaAPI(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	type eq struct {
		Id         string
		Revision   int
		Lugar      *struct{ Piso string }
		Interfaces []struct {
			Mac, ModoIp string
			IpEsperada  *string
		}
	}
	var e eq
	edita := func(l ...map[string]any) int {
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/" + ids["DVR"], rol: "lector"}, &e)
		w := b.pedir(pedido{metodo: "PATCH", ruta: prefijo + "/equipos/" + ids["DVR"], rol: "admin", cuerpo: map[string]any{"revision": e.Revision, "cambios": map[string]any{"nombre": "DVR", "tipo": "dvr", "macs": []string{mac(77)}, "interfaces": l}}})
		e = eq{}
		json.Unmarshal(w.Body.Bytes(), &e)
		return w.Code
	}
	if c := edita(map[string]any{"mac": mac(9), "modoIp": "fija", "ipEsperada": "192.0.2.10"}); c != 200 || len(e.Interfaces) != 1 || *e.Interfaces[0].IpEsperada != "192.0.2.10" {
		t.Fatal(c, e)
	}
	if c := edita(map[string]any{"mac": mac(9)}); c != 200 || e.Interfaces[0].ModoIp != "fija" || e.Interfaces[0].IpEsperada == nil {
		t.Fatal("lo que no se manda se conserva", c, e)
	}
	if c := edita(map[string]any{"mac": mac(9), "ipEsperada": nil}); c != 400 {
		t.Fatal("fija sin IP", c)
	}
	if c := edita(map[string]any{"mac": mac(9), "modoIp": "dhcp", "ipEsperada": nil}); c != 200 || e.Interfaces[0].IpEsperada != nil {
		t.Fatal(c, e)
	}
	b.bien(pedido{metodo: "DELETE", ruta: prefijo + "/equipos/" + ids["DVR"] + "/lugar", rol: "admin"}, &e)
	if e.Lugar != nil {
		t.Fatal(e)
	}
	if w := b.pedir(pedido{metodo: "DELETE", ruta: prefijo + "/equipos/" + ids["DVR"] + "?confirmo=si", rol: "admin"}); w.Code != 409 || codigo(w) != "confirmacion" {
		t.Fatal(w.Code)
	}
}

func TestBambu(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	const r = prefijo + "/equipos/bambu"
	var d struct {
		EnLinea bool
		Estado  string
		Portada *string
		Errores []string
	}
	lote := func(x lectura.DatosBambu, e string) {
		t.Helper()
		x.AMS, x.Errores = []lectura.Bandeja{}, []string{}
		j, _ := json.Marshal(x)
		l := lectura.Lote{Fuente: lectura.Bambu, Cuando: b.ahora().UTC(), CadaS: 60, Error: e, Datos: j}
		if e != "" {
			l.Datos = nil
		}
		if _, err := b.v.Recibir(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	ver := func() {
		t.Helper()
		d.Errores, d.Portada = nil, nil
		b.bien(pedido{metodo: "GET", ruta: r, rol: "pared"}, &d)
	}
	if ver(); !d.EnLinea || d.Estado != "imprimiendo" || d.Portada == nil || *d.Portada != r+"/portada" {
		t.Fatalf("%+v", d)
	}
	w := b.pedir(pedido{metodo: "GET", ruta: r + "/portada", rol: "pared"})
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != "\x89PNG" {
		t.Fatal(w.Code, w.Header())
	}
	for _, c := range []struct {
		e    error
		http int
	}{{firma.ErrSinServicio, 503}, {fallo.NoDisponible("bambu", "x").T("error.bambu.otro", "motivo", "x"), 503}, {fallo.NoExiste("Lo que imprime no tiene portada").T("error.bambu.sin_portada"), 404}} {
		b.re.err = c.e
		if w := b.pedir(pedido{metodo: "GET", ruta: r + "/portada", rol: "lector"}); w.Code != c.http {
			t.Error(c.e, w.Code)
		}
	}
	luz := func(rol string) *httptest.ResponseRecorder {
		return b.pedir(pedido{metodo: "PUT", ruta: r + "/luz", rol: rol, cuerpo: map[string]any{"encendida": false}})
	}
	for rol, c := range map[string]int{"": 401, "lector": 403, "pared": 403} {
		if w := luz(rol); w.Code != c {
			t.Error(rol, w.Code)
		}
	}
	if len(b.ej.pidio) > 0 && strings.Contains(strings.Join(b.ej.pidio, " "), "/luz") {
		t.Fatal("llegó al ejecutor sin ser admin")
	}
	if w := luz("admin"); w.Code != 204 {
		t.Fatal(w.Code, w.Body)
	}
	p, _ := b.bit.Pagina(ctx, 0, 1)
	if p[0].Que != "luz de la impresora 3D" || p[0].Quien != "admin" || *p[0].Antes != "encendida" || *p[0].Despues != "apagada" || *p[0].Objeto != ids["3D"] {
		t.Fatalf("%+v", p[0])
	}
	lote(lectura.DatosBambu{Estado: "en espera"}, "")
	if w := luz("admin"); w.Code != 409 || codigo(w) != "desconectada" {
		t.Error(w.Code, w.Body)
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: r + "/portada", rol: "lector"}); w.Code != 404 {
		t.Error(w.Code)
	}
	lote(lectura.DatosBambu{EnLinea: true, Estado: "en espera"}, "")
	lote(lectura.DatosBambu{}, bambu.ErrRechazada.Error())
	if ver(); d.EnLinea || len(d.Errores) != 1 || !strings.Contains(d.Errores[0], "Vuelve a vincular") {
		t.Fatalf("%+v", d)
	}
	lote(lectura.DatosBambu{EnLinea: true, Estado: "en espera"}, "")
	if ver(); !d.EnLinea || len(d.Errores) != 0 {
		t.Fatalf("%+v", d)
	}
	b.mu.Lock()
	b.desfase += 30 * time.Minute // dejó de llegar
	b.mu.Unlock()
	if ver(); d.EnLinea {
		t.Fatal("sin lecturas y conectada")
	}
}

func TestBambuRechazadaDesdeElArranque(t *testing.T) {
	b := nuevoBanco(t)
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "3D", "tipo": "impresora3d"}}, nil)
	if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Bambu, Cuando: b.ahora().UTC(), CadaS: 60, Error: bambu.ErrRechazada.Error()}); err != nil {
		t.Fatal(err)
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/equipos/bambu", rol: "lector"}); w.Code != 503 || codigo(w) != "sin_datos" || !strings.Contains(w.Body.String(), "Vuelve a vincular") {
		t.Fatal(w.Code, w.Body)
	}
}

// Una computadora dada de alta en la interfaz (sin regla) sale en la lista; con otra regla elegida a mano, no.
func TestComputadoraSinRegla(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	alta := func(n int, regla any) (e struct{ Id string }) {
		b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "PC " + mac(n), "tipo": "computadora", "macs": []string{mac(n)},
			"rolRed": map[string]any{"emisorSyslog": false, "presencia": false, "puntoFijo": false, "ap": nil, "regla": regla}}}, &e)
		return
	}
	sin, otra := alta(61, nil), alta(62, "en_linea")
	b.lote(lectura.PC, lectura.DatosPC{MAC: mac(61), CPU: func() *float64 { v := 7.0; return &v }(), Leido: b.ahora().UTC()}, 0)
	var l []struct {
		Equipo string
		Cpu    *float64
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/computadoras", rol: "lector"}, &l)
	var esta bool
	for _, x := range l {
		if x.Equipo == sin.Id {
			esta = x.Cpu != nil && *x.Cpu == 7
		}
		if x.Equipo == otra.Id {
			t.Error("su regla dice que no es la que reporta")
		}
	}
	if !esta || len(l) != 2 {
		t.Errorf("%+v", l)
	}
}

// Un cliente del que el AP aún no da su señal no cuenta como uno de −100 dBm.
func TestClienteSinSenal(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	datos := func(conSenal bool) lectura.DatosWiFi {
		l := []lectura.Cliente{{MAC: mac(40), AP: "Norte", Banda: "5 GHz", RSSI: -100}, {MAC: mac(41), AP: "Norte", Banda: "5 GHz", RSSI: -100}}
		if conSenal {
			l = append(l, lectura.Cliente{MAC: mac(1), AP: "Norte", SSID: "red", Banda: "5 GHz", Canal: 36, RSSI: -50, SNR: 30})
		}
		return lectura.DatosWiFi{Clientes: l, APs: []lectura.AP{{Nombre: "Norte", IP: "192.0.2.4", MACRadio: mac(4), Radios: []lectura.Radio{}}}}
	}
	type ap struct {
		Clientes      int
		SenalPromedio *int
		Calidad       string
	}
	var aps []ap
	for _, si := range []bool{false, true} {
		b.lote(lectura.WiFi, datos(si), 0)
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/wifi/aps", rol: "lector"}, &aps)
		x := aps[0]
		if !si && (x.Clientes != 2 || x.SenalPromedio != nil || x.Calidad != "sin_senal") {
			t.Errorf("nadie con señal: %+v", x)
		}
		if si && (x.Clientes != 3 || x.SenalPromedio == nil || *x.SenalPromedio != -50 || x.Calidad != "buena") {
			t.Errorf("el promedio los contó: %+v", x)
		}
	}
	var m struct{ Anillos []struct{ Mac string } }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/wifi/mapa", rol: "lector"}, &m)
	for _, a := range m.Anillos {
		if a.Mac == mac(41) {
			t.Error("le inventó una distancia")
		}
	}
	if len(m.Anillos) == 0 {
		t.Error("los demás sí tienen anillo")
	}
	var e struct{ Senal *struct{ Min float64 } }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/expediente/" + mac(41), rol: "lector"}, &e)
	if e.Senal != nil {
		t.Error("señal en el expediente:", *e.Senal)
	}
	var s struct{ Puntos []struct{ V *float64 } }
	for _, h := range []string{"24", "48"} {
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/metricas/wifi." + mac(41) + ".rssi?horas=" + h, rol: "lector"}, &s)
		for _, p := range s.Puntos {
			if p.V != nil && *p.V <= -100 {
				t.Error("punto en la gráfica de", h, "h:", *p.V)
			}
		}
	}
}

// Lo que el AP no ha medido sale en null, no con forma de medición; lo medido, igual que siempre.
func TestClienteSinMedirSaleNull(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: mac(41), IP: "192.0.2.141", AP: "Norte", Banda: "5 GHz", RSSI: -100}, {MAC: mac(42), AP: "Norte", SSID: "red", Banda: "6 GHz", RSSI: -60, SNR: 20, Mbps: 100},
		{MAC: mac(43), AP: "Norte", SSID: "red", Banda: "2.4 GHz", Canal: 6, RSSI: -80, SNR: 9, Mbps: 20}},
		APs: []lectura.AP{{Nombre: "Norte", IP: "192.0.2.4", MACRadio: mac(4), Radios: []lectura.Radio{}}}}, 0)
	quiero := map[string]string{
		mac(41): `null null null null null null null`,
		mac(42): `"red" "6 GHz" null -60 20 100 "regular"`, // Gana la peor (SNR 20 es regular)
		mac(43): `"red" "2.4 GHz" 6 -80 9 20 "mala"`,
	}
	var vivo []map[string]any
	var foto struct{ Clientes []map[string]any }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/wifi/clientes", rol: "lector"}, &vivo)
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/foto?cuando=" + b.ahora().UTC().Format(time.RFC3339), rol: "lector"}, &foto)
	for donde, l := range map[string][]map[string]any{"clientes": vivo, "foto": foto.Clientes} {
		n := 0
		for _, c := range l {
			w, es := quiero[c["mac"].(string)]
			if !es {
				continue
			}
			n++
			var p []string
			for _, k := range []string{"ssid", "banda", "canal", "rssi", "snr", "mbps", "calidad"} {
				j, _ := json.Marshal(c[k])
				p = append(p, string(j))
			}
			if v := strings.Join(p, " "); v != w {
				t.Errorf("%s: %s, se esperaba %s", donde, v, w)
			}
		}
		if n != 3 && donde == "clientes" || n == 0 {
			t.Errorf("%s: solo %d", donde, n)
		}
	}
	var e struct {
		PorBanda map[string]int
		Ssids    []string
		Minutos  int
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/expediente/" + mac(41), rol: "lector"}, &e)
	if len(e.PorBanda) != 0 || len(e.Ssids) != 0 || e.Minutos == 0 {
		t.Errorf("expediente: %+v", e)
	}
	var d []struct{ Donde string }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/red/buscar?q=" + mac(41), rol: "lector"}, &d)
	if len(d) != 1 || d[0].Donde != "AP Norte" {
		t.Errorf("buscar: %+v", d)
	}
}

func TestExpedienteSinHistoria(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var id struct{ Id string }
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Nunca visto", "tipo": "tv", "macs": []string{mac(90)}}}, &id)
	var e map[string]any
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/" + id.Id + "/expediente", rol: "lector"}, &e)
	j, _ := json.Marshal(e)
	if w := `{"dias":7,"equipo":"` + id.Id + `","ips":[],"minutos":0,"porAp":{},"porBanda":{},"porHora":[` + strings.TrimSuffix(strings.Repeat("0,", 24), ",") +
		`],"primera":null,"puertos":[],"salidas":0,"saltos":0,"senal":null,"ssids":[],"ultima":null}`; string(j) != w {
		t.Errorf("\n%s\n%s", j, w)
	}
	for ruta, c := range map[string]int{"/equipos/01a22cb7-2a65-7000-8000-000000000000/expediente": 404, "/red/expediente/" + mac(90): 404} {
		if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + ruta, rol: "lector"}); w.Code != c {
			t.Error(ruta, w.Code, w.Body)
		}
	}
}

// El estado de la portada sale de los equipos que enseña: un hallazgo de problema sin equipos mal no lo cambia.
func TestResumenNoAvisaSinNadaQueEnsenar(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	d := *b.v.Foto().Switch
	d.Puertos = slices.Clone(d.Puertos)
	d.Puertos[0].Duplex = "half"
	b.lote(lectura.Switch, d, -time.Second)
	var h []struct{ Nivel string }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/salud", rol: "lector"}, &h)
	if !slices.ContainsFunc(h, func(x struct{ Nivel string }) bool { return x.Nivel == "problema" }) {
		t.Fatal("falta el hallazgo", h)
	}
	var r struct {
		Estado                string
		Problemas, PorRevisar int
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/casa", rol: "pared"}, &r)
	if r.Estado != "ok" || r.Problemas != 0 || r.PorRevisar == 0 {
		t.Errorf("%+v", r)
	}
}

func (b *banco) salud() (l []struct {
	Regla, Objeto, Que string
	Textos             map[string]any
}) {
	clear(b.s.memo.m)
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/salud", rol: "lector"}, &l)
	for _, h := range l {
		if h.Textos["que"] == nil || h.Textos["revisar"] == nil {
			b.t.Errorf("hallazgo sin clave: %+v", h)
		}
	}
	return
}

func TestDireccionesRaras(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	fija := func(n int, ip string) string {
		var e struct{ Id string }
		b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Fijo " + ip, "tipo": "telefono",
			"interfaces": []any{map[string]any{"mac": mac(n), "modoIp": "fija", "ipEsperada": ip}}}}, &e)
		return e.Id
	}
	cambiada := fija(71, "192.0.2.60")
	fija(72, "192.0.2.7")
	fija(73, "192.0.2.61")
	const privada, otra, sinIP = "02:00:5e:00:53:01", "02:00:5e:00:53:02", "00:00:5e:00:53:c3"
	b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: privada, IP: "192.0.2.60", AP: "Norte"}, {MAC: otra, IP: "192.0.2.61", AP: "Norte"}, {MAC: mac(73), IP: "192.0.2.61", AP: "Norte"},
		{MAC: mac(72), IP: "192.0.2.155", AP: "Norte"}, {MAC: sinIP, IP: "192.0.2.60", AP: "Norte"}}}, 0)
	hay := map[string]string{}
	for _, h := range b.salud() {
		if h.Regla == "mac_cambiada" || h.Regla == "ip_distinta" {
			hay[h.Regla+" "+h.Objeto] = h.Que
		}
	}
	if len(hay) != 2 || !strings.Contains(hay["mac_cambiada Fijo 192.0.2.60"], privada) || !strings.Contains(hay["ip_distinta Fijo 192.0.2.7"], "192.0.2.155; debe tener 192.0.2.7") {
		t.Errorf("%v", hay)
	}
	var pa []struct {
		Mac, Donde    string
		MacCambiadaDe *string
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/por-aprobar", rol: "lector"}, &pa)
	vistas := 0
	for _, x := range pa {
		if x.Mac == privada {
			vistas++
		}
		if x.Mac == privada != (x.MacCambiadaDe != nil && *x.MacCambiadaDe == cambiada) || x.Mac != privada && x.MacCambiadaDe != nil || x.Donde != "AP Norte" {
			t.Errorf("%+v", x)
		}
	}
	if vistas != 1 {
		t.Error(pa)
	}
}

func TestComputadorasSinReportar(t *testing.T) {
	b := nuevoBanco(t)
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "PC", "tipo": "computadora", "macs": []string{mac(61)}}}, nil)
	var l []struct {
		Equipo string
		Leido  *time.Time
	}
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/computadoras", rol: "lector"}, &l)
	if len(l) != 1 || l[0].Leido != nil {
		t.Fatalf("%+v", l)
	}
}

type direccion struct {
	Ip, Modo                string
	Nombre, Mac, Diferencia *string
	Vista                   *time.Time
}

func (b *banco) direcciones() (red string, m map[string]direccion) {
	b.t.Helper()
	var d struct {
		Red         string
		Direcciones []direccion
	}
	r, err := b.s.Direcciones(ctx, api.DireccionesRequestObject{}) // sin sesión: la prueba adelanta días
	if err != nil {
		b.t.Fatal(err)
	}
	crudo, _ := json.Marshal(r)
	if err := json.Unmarshal(crudo, &d); err != nil {
		b.t.Fatal(err)
	}
	m = map[string]direccion{}
	var antes netip.Addr
	for _, x := range d.Direcciones {
		a := netip.MustParseAddr(x.Ip)
		if antes.IsValid() && !antes.Less(a) {
			b.t.Error("repetida o sin orden", x.Ip)
		}
		antes, m[x.Ip] = a, x
	}
	return d.Red, m
}

// La tabla es la red entera, no lo que cabía en la pantalla de la app anterior.
func TestDireccionesTodaLaRed(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar() // /24, con «tabla hasta» 80
	_, m := b.direcciones()
	if len(m) != 254 || m["192.0.2.1"].Ip == "" || m["192.0.2.254"].Modo != "libre" || m["192.0.2.0"].Ip != "" || m["192.0.2.255"].Ip != "" {
		t.Fatal(len(m))
	}
}

func TestUtiles(t *testing.T) {
	for _, c := range []struct {
		red, dhcp, primera, ultima string
		n                          int
		corta                      bool
	}{{"192.0.2.0/24", "192.0.2.71", "192.0.2.1", "192.0.2.254", 254, false}, {"192.0.2.77/24", "192.0.2.71", "192.0.2.1", "192.0.2.254", 254, false},
		{"192.0.2.64/26", "192.0.2.71", "192.0.2.65", "192.0.2.126", 62, false}, {"10.0.0.0/8", "10.0.5.100", "10.0.5.0", "10.0.5.255", 256, true},
		{"192.0.2.0/23", "192.0.3.9", "192.0.3.0", "192.0.3.254", 255, true}, {"192.0.2.4/31", "192.0.2.4", "192.0.2.4", "192.0.2.5", 2, false}, {"192.0.2.4/32", "192.0.2.4", "192.0.2.4", "192.0.2.4", 1, false}} {
		p, lista := netip.MustParsePrefix(c.red), []netip.Addr{}
		de, hay := utiles(p, netip.MustParseAddr(c.dhcp))
		for a := de.Addr(); de.Contains(a); a = a.Next() {
			if util(p, a) {
				lista = append(lista, a)
			}
		}
		if len(lista) != c.n || lista[0].String() != c.primera || lista[len(lista)-1].String() != c.ultima || hay != c.corta {
			t.Error(c, len(lista), lista[0], hay)
		}
	}
}

// Una IP de hace días no está en uso ahora; y lo que se ve ahora manda sobre lo recordado.
func TestDireccionesDeHaceDias(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Fija", "tipo": "telefono",
		"interfaces": []any{map[string]any{"mac": mac(70), "modoIp": "fija", "ipEsperada": "192.0.2.50"}}}}, nil)
	wifi := func(c ...lectura.Cliente) { b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: c}, 0) }
	cl := func(n, ip int) lectura.Cliente {
		return lectura.Cliente{MAC: mac(n), IP: fmt.Sprintf("192.0.2.%d", ip), AP: "Norte"}
	}
	wifi(cl(71, 92), cl(72, 93), cl(73, 92), cl(74, 95), cl(75, 50), cl(70, 51))
	_, m := b.direcciones()
	if d := m["192.0.2.92"]; d.Diferencia == nil || !strings.Contains(*d.Diferencia, "dos") || !strings.Contains(*d.Diferencia, mac(71)) && !strings.Contains(*d.Diferencia, mac(73)) {
		t.Errorf("dos a la vez: %+v", d)
	}
	if d := m["192.0.2.50"]; d.Diferencia == nil || *d.Diferencia != "Se ve en 192.0.2.51" {
		t.Errorf("%+v", d)
	}
	if d := m["192.0.2.93"]; d.Diferencia != nil || d.Mac == nil {
		t.Errorf("recién vista: %+v", d)
	}
	b.mu.Lock()
	b.desfase += 3 * 24 * time.Hour
	b.mu.Unlock()
	wifi(cl(71, 94), cl(74, 96), cl(72, 92))
	_, m = b.direcciones()
	for ip, w := range map[string]string{"192.0.2.94": mac(71), "192.0.2.96": mac(74), "192.0.2.92": mac(72)} {
		if d := m[ip]; d.Mac == nil || *d.Mac != w || d.Diferencia != nil {
			t.Errorf("%s: %+v", ip, d)
		}
	}
	for _, ip := range []string{"192.0.2.93", "192.0.2.95"} { // sus aparatos están ahora en otra
		if d := m[ip]; d.Modo != "libre" || d.Mac != nil {
			t.Errorf("%s: %+v", ip, d)
		}
	}
	if d := m["192.0.2.50"]; d.Diferencia == nil || *d.Diferencia != "Se vio en 192.0.2.51 hace 3 días" {
		t.Errorf("%+v", d)
	}
	wifi()
	b.mu.Lock()
	b.desfase += 2 * 24 * time.Hour
	b.mu.Unlock()
	wifi()
	_, m = b.direcciones()
	if d := m["192.0.2.94"]; d.Modo != "dhcp" || d.Mac == nil || d.Diferencia == nil || *d.Diferencia != "No se ve desde hace 2 días: quizá ya está libre" {
		t.Errorf("%+v %s", d, ver(d.Diferencia))
	}
}

func ver(p *string) string {
	if p == nil {
		return "nulo"
	}
	return *p
}

// El idioma es de cada cuenta y de cada llave de pared; guardar lo demás no lo cambia.
func TestIdioma(t *testing.T) {
	b := nuevoBanco(t)
	var s struct{ Preferencias struct{ Tema, Idioma string } }
	soy := func(rol, quiero string) {
		t.Helper()
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/sesion", rol: rol}, &s)
		if s.Preferencias.Idioma != quiero {
			t.Error(rol, s)
		}
	}
	pon := func(rol, idioma, quiero string) {
		t.Helper()
		c := map[string]any{"tema": "marfil", "nivel": "base", "reducirMovimiento": true}
		if idioma != "" {
			c["idioma"] = idioma
		}
		var p struct{ Idioma string }
		b.bien(pedido{metodo: "PUT", ruta: prefijo + "/sesion/preferencias", rol: rol, cuerpo: c}, &p)
		if p.Idioma != quiero {
			t.Error(rol, idioma, p)
		}
		soy(rol, quiero)
	}
	soy("admin", "en") // English is the default since 0.3
	pon("admin", "", "en")
	pon("admin", "es", "es")
	pon("admin", "", "es")
	soy("lector", "en")
	if w := b.pedir(pedido{metodo: "PUT", ruta: prefijo + "/sesion/preferencias", rol: "admin", cuerpo: map[string]any{"tema": "oro", "nivel": "auto", "reducirMovimiento": false, "idioma": "fr"}}); w.Code != 400 {
		t.Error(w.Code)
	}
	var l struct {
		Llave string
		Datos struct{ Idioma string }
	}
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/ajustes/paredes", rol: "admin", cuerpo: map[string]any{"nombre": "Cocina", "idioma": "es"}, cab: map[string]string{"X-Pin": "482913"}}, &l)
	var todas []struct{ Nombre, Idioma string }
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/ajustes/paredes", rol: "admin"}, &todas)
	if l.Datos.Idioma != "es" || len(todas) != 2 || todas[0].Idioma != "en" || todas[1].Idioma != "es" {
		t.Error(l, todas)
	}
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/sesion/pared", cuerpo: map[string]any{"llave": l.Llave}}, &s)
	if s.Preferencias.Idioma != "es" {
		t.Error(s)
	}
	soy("pared", "en")
	pon("pared", "es", "es")
}

// Cada error lleva su frase por clave, también los que vienen del ejecutor o del recolector.
func TestErroresConClave(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	pide := func(p pedido, clave string, datos map[string]any) {
		t.Helper()
		var e struct {
			Textos map[string]struct {
				Clave string
				Datos map[string]any
			}
		}
		w := b.pedir(p)
		json.Unmarshal(w.Body.Bytes(), &e)
		if x := e.Textos["mensaje"]; x.Clave != clave || !reflect.DeepEqual(x.Datos, datos) {
			t.Errorf("%s %s: %d %s", p.metodo, p.ruta, w.Code, w.Body)
		}
	}
	nada := map[string]any{}
	pide(pedido{metodo: "GET", ruta: prefijo + "/equipos"}, "error.sesion.entra", nada)
	pide(pedido{metodo: "GET", ruta: prefijo + "/no-hay", rol: "admin"}, "error.peticion.no_existe", nada)
	pide(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Otro", "tipo": "tv", "macs": []string{mac(9)}}}, "error.equipo.mac_repetida", map[string]any{"mac": mac(9), "de": "DVR"})
	pide(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: map[string]any{"nombre": 3, "tipo": "tv"}}, "error.peticion.campo", map[string]any{"campo": "nombre"})
	pide(pedido{metodo: "GET", ruta: prefijo + "/operacion/metricas/no.hay", rol: "lector"}, "error.operacion.metrica", nada)
	b.re.err = fallo.NoDisponible("recolector", "No se pudo guardar la contraseña").T("error.recolector.secreto")
	pide(pedido{metodo: "PUT", ruta: prefijo + "/equipos/" + ids["DVR"] + "/secreto", rol: "admin", cuerpo: map[string]any{"usuario": "u", "contrasena": "c"}}, "error.recolector.secreto", nada)
}

func TestErrorEntreServiciosConservaSuClave(t *testing.T) {
	w := httptest.NewRecorder()
	firma.Responder(w, fallo.Conflicto("x", "y").T("error.accion.vlan_no_existe", "vlan", 7))
	var f fallo.Fallo
	if err := json.Unmarshal(w.Body.Bytes(), &f); err != nil || f.Texto == nil || catalogo.Revisar(*f.Texto) != nil {
		t.Fatalf("%s %v", w.Body, err)
	}
}

// Lugares, direcciones, reemplazo y respaldos: cada texto que arma el servidor va también por clave. Que digan lo mismo lo revisa cada respuesta.
func TestTextosEnCadaPantalla(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	b.bien(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: map[string]any{"nombre": "Fija", "tipo": "telefono",
		"interfaces": []any{map[string]any{"mac": mac(70), "modoIp": "fija", "ipEsperada": "192.0.2.50"}}}}, nil)
	b.lote(lectura.WiFi, lectura.DatosWiFi{Clientes: []lectura.Cliente{{MAC: mac(70), IP: "192.0.2.51", AP: "Norte", SSID: "red", Canal: 36, Banda: "5 GHz"}, {MAC: mac(41), IP: "192.0.2.41", AP: "Norte"}}}, 0)
	cuenta := func(ruta string, campos ...string) {
		t.Helper()
		var x any
		b.bien(pedido{metodo: "GET", ruta: prefijo + ruta, rol: "admin"}, &x)
		hay := map[string]int{}
		var ver func(any)
		ver = func(x any) {
			switch x := x.(type) {
			case []any:
				for _, y := range x {
					ver(y)
				}
			case map[string]any:
				l, _ := x["textos"].(map[string]any)
				for k := range l {
					campo, _, _ := strings.Cut(k, ".")
					hay[campo]++
				}
				for _, y := range x {
					ver(y)
				}
			}
		}
		ver(x)
		for _, c := range campos {
			if hay[c] == 0 {
				t.Errorf("%s: ningún texto de %s: %v", ruta, c, hay)
			}
		}
	}
	cuenta("/red/direcciones", "diferencia")
	cuenta("/red/buscar?q=00:00", "donde")
	cuenta("/equipos/por-aprobar", "donde")
	cuenta("/equipos/"+ids["Teléfono"], "donde")
	cuenta("/casa/presencia", "donde")
	cuenta("/equipos/reemplazo?viejo="+ids["DVR"]+"&mac="+mac(41), "hereda", "pasos")
	cuenta("/respaldos", "nombre")
}

// Guías y planos en el idioma que se pide; sin pedirlo, en inglés (el canónico desde 0.3). Lo que escribió el dueño no cambia.
func TestGuiasYPlanosPorIdioma(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var es, en, sin []struct {
		Equipo string
		Pasos  []string
	}
	for q, d := range map[string]any{"?idioma=es": &es, "?idioma=en": &en, "": &sin} {
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/guias" + q, rol: "lector"}, d)
	}
	if !reflect.DeepEqual(en, sin) || len(es) == 0 || len(en) != len(es) {
		t.Fatal(len(es), len(en), len(sin))
	}
	for i := range es {
		if len(es[i].Pasos) != len(en[i].Pasos) {
			t.Errorf("%s: %d pasos y %d", es[i].Equipo, len(es[i].Pasos), len(en[i].Pasos))
		}
		for j, p := range en[i].Pasos {
			if p == "" || p == es[i].Pasos[j] {
				t.Errorf("sin traducir: %s", p)
			}
		}
	}
	svg := func(ruta string) string {
		w := b.pedir(pedido{metodo: "GET", ruta: prefijo + ruta, rol: "lector"})
		if w.Code != 200 {
			t.Fatal(ruta, w.Code)
		}
		return w.Body.String()
	}
	for _, r := range []string{"/casa/planos", "/casa/planos/pb"} {
		a, z := svg(r), svg(r+"?idioma=en")
		if a != z || !strings.Contains(svg(r+"?idioma=es"), "CALLE ↓") || !strings.Contains(z, "STREET ↓") {
			t.Error(r)
		}
		for _, p := range []string{"CALLE", "fondo<", "entrada<", "muro con", "frente ", "Cuartos aproximados", "Rayado rojo", "Cuadros azules", "Escalera "} {
			if strings.Contains(z, p) {
				t.Errorf("%s: quedó %q", r, p)
			}
		}
		if !strings.Contains(z, "Planta &lt;baja&gt;") || !strings.Contains(z, "Sala &amp; más") {
			t.Error("los nombres son del dueño", r)
		}
	}
	if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/casa/planos?idioma=fr", rol: "lector"}); w.Code != 400 {
		t.Error(w.Code)
	}
}

// Con los otros servicios caídos o el aparato mudo, cada operación contesta algo que el contrato declara.
func TestCodigosConServiciosCaidos(t *testing.T) {
	equipo := fallo.Equipo("El switch no contesta: x").T("error.switch.no_contesta", "motivo", "x")
	ocupado := fallo.Conflicto("ocupado", "Hay otra copia en curso").T("error.switch.copia_ocupada")
	sinPIN := fallo.NoDisponible("ejecutor", "No hay PIN configurado en el ejecutor: las acciones están desactivadas").T("error.ejecutor.sin_pin")
	bloqueado := fallo.Bloqueado("Demasiados intentos: bloqueado %d min", 3).T("error.pin.bloqueado", "n", 3)
	sinRecolector := fallo.NoDisponible("recolector", "El EWC no está configurado").T("error.recolector.ewc")
	for _, c := range []struct{ pin, resto, copia, recolector error }{
		{firma.ErrSinServicio, firma.ErrSinServicio, firma.ErrSinServicio, firma.ErrSinServicio},
		{firma.ErrSinRespuesta, firma.ErrSinRespuesta, firma.ErrSinRespuesta, firma.ErrSinRespuesta},
		{sinPIN, sinPIN, ocupado, sinRecolector}, {bloqueado, equipo, equipo, sinRecolector}, {nil, equipo, equipo, sinRecolector},
	} {
		b := nuevoBanco(t)
		ids := b.llenar()
		b.ej.mu.Lock()
		b.ej.err = func(ruta string) error {
			switch {
			case ruta == "/pin" || ruta == "/acciones" && c.pin != nil:
				return c.pin
			case ruta == "/luz": // su dominio es la nube de Bambu: no da 423 ni 502
				return firma.ErrSinServicio
			}
			return c.resto
		}
		b.ej.mu.Unlock()
		b.re.err = c.recolector
		falla := map[string]respaldos.Fuente{"switch": func(context.Context) ([]byte, error) { return nil, c.copia }}
		b.s.Respaldos = respaldos.Nuevos(t.TempDir(), b.op, b.bit, b.ahora, slog.New(slog.DiscardHandler), falla, falla)
		b.s.Acciones.Refrescar()
		for _, o := range todas(t) {
			if o.id == "eventosVivos" || o.id == "salir" {
				continue
			}
			p := pedido{metodo: o.ruta.Method, ruta: rutaDe(o, ids), rol: "admin", cab: map[string]string{"X-Pin": pin}}
			if o.ruta.Operation.RequestBody != nil {
				p.cuerpo = map[string]any{"accion": "guardar", "encendida": true, "usuario": "u", "contrasena": "c", "nombre": "x"}
				switch o.id {
				case "ejecutarAccion":
					p.cuerpo = map[string]any{"accion": "guardar"}
				case "luzBambu":
					p.cuerpo = map[string]any{"encendida": true}
				case "ponerSecreto":
					p.cuerpo = map[string]any{"usuario": "u", "contrasena": "c"}
				}
			}
			b.pedir(p)
		}
		for _, r := range []string{"/respaldos/switch/comparar?a=ahora&b=arranque", "/respaldos/switch/puertos?respaldo=ahora&a=Gi0%2F1&b=Gi0%2F2", "/equipos/reemplazo?viejo=" + ids["DVR"] + "&mac=" + mac(9), "/equipos/reemplazo?viejo=" + ids["DVR"] + "&mac=" + mac(99)} {
			b.pedir(pedido{metodo: "GET", ruta: prefijo + r, rol: "admin"})
		}
	}
}

// Una MAC que solo se ve tras un vecino no se recuerda: su hora es la de la lectura, no 1970.
func TestDireccionDeMACQueNoSeRecuerda(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	hace := 2 * time.Minute
	b.lote(lectura.Switch, lectura.DatosSwitch{VLANs: []int{}, ARP: map[string]string{mac(88): "192.0.2.88"}, Puertos: []lectura.Puerto{{Puerto: "Gi0/5", N: 5, Estado: "arriba", Duplex: "full",
		Vecino: &lectura.VecinoCDP{Nombre: "NORTE"}, MACs: []lectura.MACPuerto{{MAC: mac(88), IP: "192.0.2.88"}}}}}, hace)
	if _, hay := b.s.Series.Vistos()[mac(88)]; hay {
		t.Fatal("ya no sirve la prueba")
	}
	_, m := b.direcciones()
	d := m["192.0.2.88"]
	if d.Vista == nil || d.Mac == nil || *d.Mac != mac(88) || b.ahora().Sub(*d.Vista) < hace-time.Second || b.ahora().Sub(*d.Vista) > hace+5*time.Second {
		t.Fatalf("%+v %v", d, d.Vista)
	}
}

// Quien entra a media ve lo que corre, también el lector y la pared, y nada que no deba.
func TestLoQueCorreEnElResumen(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.s.Tareas = tareas.Nuevo(b.ahora, func(tareas.Tarea) {})
	ver := func(rol string) (r struct {
		Accion *struct{ Accion, Fase, Paso, Quien string }
		Tareas []struct{ Tarea, Equipo, Nombre, Fase, Paso, Quien string }
	}, crudo string) {
		t.Helper()
		w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/casa", rol: rol})
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil || w.Code != 200 {
			t.Fatal(w.Code, err)
		}
		return r, w.Body.String()
	}
	if r, c := ver("pared"); r.Accion != nil || len(r.Tareas) != 0 || !strings.Contains(c, `"accion":null`) || !strings.Contains(c, `"tareas":[]`) {
		t.Fatal(c)
	}
	v := b.s.Tareas.Empezar(tareas.Tarea{Clase: tareas.Respaldo, Equipo: "switch", Nombre: "Switch", Quien: "admin", Textos: textos.Textos{"nombre": textos.T("respaldo.equipo.switch")}})
	v.Paso("leyendo")
	if w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/acciones", rol: "admin", cuerpo: map[string]any{"accion": "vlan", "puerto": "Gi0/9", "valor": "10"}, cab: map[string]string{"X-Pin": pin}}); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	for _, rol := range []string{"admin", "lector", "pared"} {
		r, c := ver(rol)
		if r.Accion == nil || r.Accion.Quien != "admin" || r.Accion.Fase != "en_curso" || len(r.Tareas) != 1 || r.Tareas[0].Paso != "leyendo" || r.Tareas[0].Quien != "admin" {
			t.Errorf("%s: %s", rol, c)
		}
		for _, no := range []string{pin, "192.0.2.9", `"valor"`, `"desde"`, `"pin"`} {
			if strings.Contains(c, no) {
				t.Errorf("%s ve %s", rol, no)
			}
		}
	}
	v.Terminar(nil, "guardado x", textos.T("tarea.respaldo.guardado", "respaldo", "x"))
	b.s.Acciones.Esperar()
	if r, c := ver("pared"); r.Accion != nil || len(r.Tareas) != 0 {
		t.Error(c)
	}
}

// Cerrar la app a medio respaldo no lo corta.
func TestCerrarLaAppNoCortaElRespaldo(t *testing.T) {
	b := nuevoBanco(t)
	sigue, entro := make(chan struct{}), make(chan struct{})
	b.s.Tareas = tareas.Nuevo(b.ahora, func(tareas.Tarea) {})
	b.s.Respaldos = respaldos.Nuevos(t.TempDir(), b.op, b.bit, b.ahora, slog.New(slog.DiscardHandler), map[string]respaldos.Fuente{"switch": func(c context.Context) ([]byte, error) {
		close(entro)
		<-sigue
		return []byte(cfg), c.Err()
	}}, nil)
	b.s.Respaldos.Tareas = b.s.Tareas
	c, cerrar := context.WithCancel(ctx)
	q := httptest.NewRequest("POST", "http://"+host+prefijo+"/respaldos/switch", nil).WithContext(c)
	q.RemoteAddr = "127.0.0.1:5000"
	q.Header.Set("X-Forwarded-For", "192.0.2.9")
	q.AddCookie(&http.Cookie{Name: galleta, Value: b.galleta["admin"]})
	w, listo := httptest.NewRecorder(), make(chan struct{})
	go func() { b.h.ServeHTTP(w, q); close(listo) }()
	<-entro
	cerrar()
	if l := b.s.Tareas.Actuales(); len(l) != 1 || l[0].Quien != "admin" {
		t.Errorf("%+v", l)
	}
	close(sigue)
	<-listo
	l, err := b.s.Respaldos.Lista(ctx)
	if err != nil || len(l[0].Respaldos) != 1 || len(b.s.Tareas.Actuales()) != 0 {
		t.Fatalf("%+v %v %s", l, err, w.Body)
	}
}

// Lo que dice un aparato con sus direcciones solo lo lee quien administra. Y a la pared no le llega lo que se escribió en un puerto.
func TestQuienLeeQue(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	b.ej.mu.Lock()
	b.ej.err = func(string) error {
		return fallo.Equipo("El switch no contesta: 192.0.2.2 timeout").T("error.switch.no_contesta", "motivo", "192.0.2.2 timeout")
	}
	b.ej.mu.Unlock()
	b.s.Acciones.Refrescar()
	for rol, ve := range map[string]bool{"admin": true, "lector": false, "pared": false} {
		w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/acciones", rol: rol})
		if w.Code != 502 || strings.Contains(w.Body.String(), "192.0.2.2") != ve {
			t.Errorf("%s: %d %s", rol, w.Code, w.Body)
		}
	}
	b.ej.mu.Lock()
	b.ej.err = nil
	b.ej.mu.Unlock()
	de := func(accion, antes, despues, fase string) ordenes.Estado {
		e := ordenes.Estado{ID: "0197a000-0000-7000-8000-000000000008", Accion: accion, Fase: fase, Antes: &antes, Despues: &despues, Detalle: antes + " → " + despues,
			Textos: textos.Textos{"detalle": textos.T("accion.cambio_valor", "antes", antes, "despues", despues)}}
		return e
	}
	for _, c := range []struct {
		e   ordenes.Estado
		ve  bool
		det string
	}{{de("descripcion", "uno", "secreto", "hecha"), false, ""}, {de("vlan", "uno", "secreto", "hecha"), false, ""}, {de("descripcion", "uno", "secreto", "fallo"), false, ""}, {de("apagar", "arriba", "secreto", "hecha"), true, "arriba → secreto"}} {
		j, _ := json.Marshal(b.s.AccionPared(c.e))
		if strings.Contains(string(j), "secreto") != c.ve {
			t.Errorf("%s", j)
		}
		if j, _ := json.Marshal(b.s.Accion(c.e)); !strings.Contains(string(j), "secreto") {
			t.Error("al lector y al admin sí", string(j))
		}
	}
	for rol, ve := range map[string]bool{"lector": true, "pared": false} {
		c, fin := context.WithCancel(ctx)
		q := httptest.NewRequest("GET", "http://"+host+prefijo+"/eventos", nil).WithContext(c)
		q.RemoteAddr = "127.0.0.1:5000"
		q.Header.Set("X-Forwarded-For", "192.0.2.9")
		q.AddCookie(&http.Cookie{Name: galleta, Value: b.galleta[rol]})
		w := httptest.NewRecorder()
		go func() {
			time.Sleep(200 * time.Millisecond)
			b.centro.PublicarPara("accion", b.s.Accion(de("vlan", "uno", "secreto", "hecha")), b.s.AccionPared(de("vlan", "uno", "secreto", "hecha")))
			time.Sleep(200 * time.Millisecond)
			fin()
		}()
		b.h.ServeHTTP(w, q)
		if s := w.Body.String(); !strings.Contains(s, "event: accion") || strings.Contains(s, "secreto") != ve {
			t.Errorf("%s: %s", rol, s)
		}
	}
}

// Mutación operacion.go: la pared que pide el estado de una acción de descripción no ve los valores; el admin sí.
func TestAccionEstadoALaPared(t *testing.T) {
	b := nuevoBanco(t)
	b.llenar()
	var e struct{ Id string }
	w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/acciones", rol: "admin", cuerpo: map[string]any{"accion": "descripcion", "puerto": "Gi0/9", "valor": "secreta"}, cab: map[string]string{"X-Pin": pin}})
	if w.Code != 202 || json.Unmarshal(w.Body.Bytes(), &e) != nil {
		t.Fatal(w.Code, w.Body)
	}
	b.s.Acciones.Esperar()
	for rol, ve := range map[string]bool{"admin": true, "pared": false} { // el ejecutor falso contesta «apagado» como lo que quedó
		w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/acciones/" + e.Id, rol: rol})
		if w.Code != 200 || strings.Contains(w.Body.String(), `"despues":"apagado"`) != ve {
			t.Errorf("%s: %d %s", rol, w.Code, w.Body)
		}
	}
}

// Mutación puerta.go: un cuerpo de más de 64 KB se rechaza en el núcleo (afuera solo está Caddy, que deja más).
func TestCuerpoMuyGrande(t *testing.T) {
	b := nuevoBanco(t)
	w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/equipos", rol: "admin", cuerpo: `{"x":"` + strings.Repeat("a", 64<<10) + `"}`})
	if w.Code != 400 || !strings.Contains(w.Body.String(), "muy_grande") {
		t.Fatal(w.Code, w.Body)
	}
}

// B9: el error de una fuente lleva direcciones y usuarios del recolector. Completo, solo al admin; al lector y a la pared, el
// texto público. Igual en GET /ajustes/fuentes y en el evento `fuente`.
func TestErrorDeFuentePublico(t *testing.T) {
	b := nuevoBanco(t)
	crudo := "snmp 192.0.2.2 usuario monitor: timeout"
	if _, err := b.v.Recibir(ctx, lectura.Lote{Fuente: lectura.Switch, Cuando: b.ahora(), CadaS: 60, Error: crudo}); err != nil {
		t.Fatal(err)
	}
	for rol, ve := range map[string]bool{"admin": true, "lector": false, "pared": false} {
		w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/ajustes/fuentes", rol: rol})
		if w.Code != 200 || strings.Contains(w.Body.String(), "192.0.2.2") != ve || !strings.Contains(w.Body.String(), `"error":"`) {
			t.Errorf("%s: %d %s", rol, w.Code, w.Body)
		}
	}
	for rol, ve := range map[string]bool{"admin": true, "lector": false, "pared": false} {
		c, fin := context.WithCancel(ctx)
		q := httptest.NewRequest("GET", "http://"+host+prefijo+"/eventos", nil).WithContext(c)
		q.RemoteAddr = "127.0.0.1:5000"
		q.Header.Set("X-Forwarded-For", "192.0.2.9")
		q.AddCookie(&http.Cookie{Name: galleta, Value: b.galleta[rol]})
		w := httptest.NewRecorder()
		go func() {
			time.Sleep(200 * time.Millisecond)
			b.s.PublicarFuente(vivo.Fuente{ID: "switch", Estado: "caido", Error: &crudo, CadaS: 60})
			time.Sleep(200 * time.Millisecond)
			fin()
		}()
		b.h.ServeHTTP(w, q)
		if s := w.Body.String(); !strings.Contains(s, "event: fuente") || strings.Contains(s, "192.0.2.2") != ve {
			t.Errorf("evento a %s: %s", rol, s)
		}
	}
}

// La pared ya no lee las computadoras (sistema, servicios y parches).
func TestParedSinComputadoras(t *testing.T) {
	b := nuevoBanco(t)
	for rol, k := range map[string]int{"admin": 200, "lector": 200, "pared": 403} {
		if w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/equipos/computadoras", rol: rol}); w.Code != k {
			t.Errorf("%s: %d %s", rol, w.Code, w.Body)
		}
	}
}

// B13: la energía trae sus huecos (aquí, todo: no hay lecturas).
func TestEnergiaDiceSusHuecos(t *testing.T) {
	b := nuevoBanco(t)
	var e api.Energia
	b.bien(pedido{metodo: "GET", ruta: prefijo + "/operacion/energia", rol: "lector"}, &e)
	if e.Huecos == nil || len(*e.Huecos) != 1 || e.Horas != 0 {
		t.Fatalf("%+v", e)
	}
}

// Cambiar el flujo de un equipo con contraseña de video sin PIN la deja en «falta»; con PIN bueno se queda; con uno malo no
// cambia nada.
func TestEditarCamaraSinPINQuitaElSecreto(t *testing.T) {
	b := nuevoBanco(t)
	ids := b.llenar()
	id := ids["DVR"]
	editar := func(pin string) (int, api.Equipo) {
		b.bien(pedido{metodo: "PUT", ruta: prefijo + "/equipos/" + id + "/secreto", rol: "admin", cuerpo: map[string]any{"usuario": "u", "contrasena": "c"}}, nil)
		var e api.Equipo
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/" + id, rol: "admin"}, &e)
		fl := []map[string]any{}
		for _, f := range e.Flujos {
			c := 2
			if f.Canal != nil && *f.Canal == 2 {
				c = 3
			}
			fl = append(fl, map[string]any{"tipo": f.Tipo, "canal": c, "secreto": f.Secreto})
		}
		q := pedido{metodo: "PATCH", ruta: prefijo + "/equipos/" + id, rol: "admin", cuerpo: map[string]any{"revision": e.Revision, "cambios": map[string]any{"nombre": e.Nombre, "tipo": e.Tipo, "flujos": fl}}}
		if pin != "" {
			q.cab = map[string]string{"X-Pin": pin}
		}
		w := b.pedir(q)
		b.bien(pedido{metodo: "GET", ruta: prefijo + "/equipos/" + id, rol: "admin"}, &e)
		return w.Code, e
	}
	if k, e := editar(""); k != 200 || e.Flujos[0].Secreto != "falta" {
		t.Fatal("sin PIN:", k, e.Flujos)
	}
	if k, e := editar(pin); k != 200 || e.Flujos[0].Secreto != "puesto" {
		t.Fatal("con PIN:", k, e.Flujos)
	}
	if k, e := editar("000000"); k == 200 || e.Flujos[0].Secreto != "puesto" { // sin cambiar nada
		t.Fatal("PIN malo:", k, e.Flujos)
	}
}

// Menor: entrar con una cookie vigente cierra la sesión de esa cookie: no se quedan dos abiertas por el mismo aparato.
func TestEntrarCierraLaAnterior(t *testing.T) {
	b := nuevoBanco(t)
	vieja := b.galleta["lector"]
	w := b.pedir(pedido{metodo: "POST", ruta: prefijo + "/sesion", rol: "lector", cuerpo: map[string]any{"usuario": "lector", "contrasena": clave}})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if _, err := b.s.Sesiones.Validar(ctx, vieja); err == nil {
		t.Fatal("la anterior sigue abierta")
	}
}

// Si en las últimas 24 h se descartó un CONFIG_I por su tope por minuto, Salud lo dice.
func TestSaludAvisaElTopeDelConfig(t *testing.T) {
	b := nuevoBanco(t)
	hay := func() bool {
		b.pasa(31 * time.Second) // lo recordado
		w := b.pedir(pedido{metodo: "GET", ruta: prefijo + "/operacion/salud", rol: "lector"})
		return strings.Contains(w.Body.String(), `"regla":"config_topado"`)
	}
	if hay() {
		t.Fatal("sin tope no avisa")
	}
	b.lote(lectura.Syslog, lectura.DatosSyslog{Guardados: 1, ConfigTopado: b.ahora().Unix() - 60}, 0)
	if !hay() {
		t.Fatal("no avisó")
	}
}
