// Package servidor es la API del núcleo. Todo entra por la puerta: Host, origen, límite, sesión, rol, PIN y validación, en ese orden,
// con lo que dice el contrato de cada operación. Una operación sin rol en el contrato no se sirve.
package servidor

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"tonatiuh/backend/internal/fondo"
	"tonatiuh/backend/internal/primer"
	"tonatiuh/backend/internal/textos"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/sesiones"
)

const (
	galleta      = "__Host-tonatiuh"
	maxCuerpo    = 64 << 10
	maxDiagrama  = 512 << 10
	maxSubida    = 1_500_000 // 1 MB en base64
	publico      = "publico"
	topePeticion = 100 * time.Second // una copia del switch o del EWC puede tardar
	porSegundo   = 30
	rafaga       = 150
	maxIPs       = 4096
)

var cuerpos = map[string]int64{"ponerFondoPiso": fondo.Max + maxCuerpo, "subirRespaldo": maxSubida, "guardarDiagrama": maxDiagrama, "simularImportacion": int64(topeArchivo) + maxCuerpo, "importar": int64(topeArchivo) + maxCuerpo}

// operacion del contrato.
type operacion struct {
	id    string
	roles []string
	pin   bool
	ruta  *routers.Route
}

type claveCtx struct{}

// peticion es lo que los manejadores saben de quien pide.
type peticion struct {
	id, ip string
	r      *http.Request
	ses    sesiones.Sesion
	cuerpo []byte // JSON ya validado
	hay    bool
}

func de(ctx context.Context) *peticion {
	p, _ := ctx.Value(claveCtx{}).(*peticion)
	if p == nil {
		return &peticion{}
	}
	return p
}

// leerOperaciones saca del contrato incrustado quién puede qué.
func leerOperaciones() (map[string]operacion, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return nil, err
	}
	if spec.Info != nil {
		versionContrato = spec.Info.Version
	}
	r := map[string]operacion{}
	for ruta, item := range spec.Paths.Map() {
		for metodo, op := range item.Operations() {
			o := operacion{id: strings.ToLower(op.OperationID[:1]) + op.OperationID[1:], // el generador la guarda con mayúscula
				ruta: &routers.Route{Spec: spec, Server: &openapi3.Server{URL: prefijo}, Path: ruta, PathItem: item, Method: metodo, Operation: op}}
			lista, _ := op.Extensions["x-roles"].([]any)
			for _, x := range lista {
				s, _ := x.(string)
				if !slices.Contains([]string{sesiones.Admin, sesiones.Lector, sesiones.Pared, publico}, s) {
					return nil, fmt.Errorf("%s: rol desconocido", op.OperationID)
				}
				o.roles = append(o.roles, s)
			}
			pin, hay := op.Extensions["x-pin"].(bool)
			if len(o.roles) == 0 || !hay {
				return nil, fmt.Errorf("%s: sin x-roles o x-pin", op.OperationID)
			}
			o.pin = pin
			r[metodo+" "+prefijo+ruta] = o
		}
	}
	return r, nil
}

const prefijo = "/api/v1"

// rutas recibe las del servidor generado y le pone la puerta a cada una.
type rutas struct {
	mux *http.ServeMux
	s   *Servidor
	ops map[string]operacion
	n   int
}

func (r *rutas) HandleFunc(patron string, h func(http.ResponseWriter, *http.Request)) {
	o, hay := r.ops[patron]
	if !hay {
		panic("operación fuera del contrato: " + patron) // al arrancar, no en marcha
	}
	r.n++
	r.mux.Handle(patron, r.s.puerta(o, h))
}

func (r *rutas) ServeHTTP(w http.ResponseWriter, q *http.Request) { r.mux.ServeHTTP(w, q) }

// contestado recuerda el código para el registro.
type contestado struct {
	http.ResponseWriter
	codigo int
}

func (c *contestado) WriteHeader(n int) {
	if c.codigo == 0 {
		c.codigo = n
	}
	c.ResponseWriter.WriteHeader(n)
}

func (c *contestado) Write(b []byte) (int, error) {
	if c.codigo == 0 {
		c.codigo = http.StatusOK
	}
	return c.ResponseWriter.Write(b)
}

func (c *contestado) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *contestado) Flush() { _ = http.NewResponseController(c.ResponseWriter).Flush() }

// Manejador completo: lo común a toda petición y luego las rutas.
func (s *Servidor) manejador(rutas http.Handler) http.Handler {
	origen := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inicio := time.Now()
		p := &peticion{id: ids.Nuevo(), ip: s.ipDe(r), r: r}
		c := &contestado{ResponseWriter: w}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(topePeticion + 20*time.Second)) // el flujo en vivo pone el suyo
		h := w.Header()
		h.Set("X-Id-Peticion", p.id)
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		ctx := context.WithValue(r.Context(), claveCtx{}, p)
		r = r.WithContext(ctx)
		p.r = r
		defer func() {
			if x := recover(); x != nil {
				if x == http.ErrAbortHandler {
					panic(x)
				}
				s.log.Error("pánico", "peticion", p.id, "ruta", r.Pattern, "error", fmt.Sprint(x))
				if c.codigo == 0 {
					s.errar(c, r, errors.New("pánico"))
				}
			}
			s.log.Debug("petición", "peticion", p.id, "metodo", r.Method, "ruta", r.Pattern, "codigo", c.codigo, "ms", time.Since(inicio).Milliseconds(), "quien", p.ses.Usuario, "ip", p.ip)
		}()
		if err := func() error {
			if !s.hostPermitido(r.Host) {
				return fallo.Prohibido("host", "Nombre de servidor no permitido").T("error.peticion.host")
			}
			if err := origen.Check(r); err != nil {
				return fallo.Prohibido("origen", "Petición de otra página").T("error.peticion.origen")
			}
			if o := r.Header.Get("Origin"); o != "" && r.Method != http.MethodGet {
				if u, err := url.Parse(o); err != nil || u.Host != r.Host {
					return fallo.Prohibido("origen", "Petición de otra página").T("error.peticion.origen")
				}
			}
			if !s.limite.pasa(p.ip) {
				return fallo.Demasiados("Demasiadas peticiones").T("error.peticion.demasiadas")
			}
			return nil
		}(); err != nil {
			s.errar(c, r, err)
			return
		}
		rutas.ServeHTTP(c, r)
	})
}

// puerta de una operación: sesión → rol → PIN → forma → manejador.
func (s *Servidor) puerta(o operacion, h http.HandlerFunc) http.Handler {
	abierta := slices.Contains(o.roles, publico)
	tope := cuerpos[o.id]
	if tope == 0 {
		tope = maxCuerpo
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := de(r.Context())
		if err := func() error {
			if !abierta {
				if err := s.entrada(r, p, o); err != nil {
					return err
				}
			}
			return s.forma(r, o, w, tope)
		}(); err != nil {
			s.errar(w, r, err)
			return
		}
		if o.id != "eventosVivos" {
			ctx, fin := context.WithTimeout(r.Context(), topePeticion)
			defer fin()
			r = r.WithContext(ctx)
		}
		h(w, r)
	})
}

func (s *Servidor) entrada(r *http.Request, p *peticion, o operacion) error {
	g, err := r.Cookie(galleta)
	if err != nil {
		return fallo.SinSesion("sin_sesion", "Entra primero").T("error.sesion.entra")
	}
	if p.ses, err = s.Sesiones.Validar(r.Context(), g.Value); err != nil {
		return err
	}
	p.hay = true
	if !slices.Contains(o.roles, p.ses.Rol) {
		return fallo.Prohibido("sin_permiso", "Tu cuenta es de solo lectura").T("error.sesion.solo_lectura")
	}
	if !o.pin {
		return nil
	}
	pin := r.Header.Get("X-Pin")
	if pin == "" {
		return fallo.SinSesion("pin", "Falta el PIN").T("error.pin.falta")
	}
	if o.id == "ejecutarAccion" || o.id == "aplicarPlan" || o.id == "prenderPlan" || o.id == "deshacerPlan" || o.id == "regresarPlan" || o.id == "darPorBueno" || o.id == "programar" || o.id == "confirmarProgramada" || o.id == "cambiarBloqueoWifi" { // ahí el PIN viaja con la acción: el ejecutor valida antes de contarlo
		return nil
	}
	return s.Acciones.PIN(r.Context(), pin, p.ses.Usuario, p.ip, o.id, strings.TrimPrefix(r.URL.Path, prefijo))
}

// forma valida contra el contrato: parámetros, tipos, límites y cuerpo.
func (s *Servidor) forma(r *http.Request, o operacion, w http.ResponseWriter, tope int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, tope)
	if o.ruta.Operation.RequestBody == nil {
		if n, _ := io.CopyN(io.Discard, r.Body, 1); n > 0 {
			return fallo.Invalido("cuerpo", "Esta petición no lleva cuerpo").T("error.peticion.sin_cuerpo")
		}
	}
	binario := o.ruta.Operation.RequestBody != nil && o.ruta.Operation.RequestBody.Value.Content.Get("application/octet-stream") != nil // 0.2: el fondo de un piso
	if o.ruta.Operation.RequestBody != nil {
		quiero := "application/json"
		if binario {
			quiero = "application/octet-stream"
		}
		if t, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); !strings.EqualFold(strings.TrimSpace(t), quiero) {
			return fallo.Invalido("tipo", "Solo JSON").T("error.peticion.solo_json")
		}
	}
	if o.id == "importar" || o.id == "simularImportacion" { // before anything decodes it (audit 0.3 N1)
		b, err := io.ReadAll(r.Body)
		var grande *http.MaxBytesError
		if errors.As(err, &grande) {
			return archivoGrande()
		}
		if err != nil {
			return err
		}
		if err := medirJSON(b); err != nil {
			return err
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
	}
	ruta := map[string]string{}
	for _, q := range append(slices.Clone(o.ruta.PathItem.Parameters), o.ruta.Operation.Parameters...) {
		if q.Value.In == "path" {
			ruta[q.Value.Name] = r.PathValue(q.Value.Name)
		}
	}
	err := openapi3filter.ValidateRequest(r.Context(), &openapi3filter.RequestValidationInput{Request: r, PathParams: ruta, Route: o.ruta,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, SkipSettingDefaults: true, ExcludeRequestBody: binario}}) // lo binario lo revisa su manejador
	if err == nil {
		p := de(r.Context())
		if p.cuerpo, err = io.ReadAll(r.Body); err == nil {
			r.Body = io.NopCloser(bytes.NewReader(p.cuerpo))
			return nil
		}
	}
	var grande *http.MaxBytesError
	if errors.As(err, &grande) && (o.id == "simularImportacion" || o.id == "importar") {
		return archivoGrande()
	}
	if errors.As(err, &grande) {
		return fallo.Invalido("muy_grande", "La petición es muy grande").T("error.peticion.muy_grande")
	}
	var q *openapi3filter.RequestError
	campo := ""
	if errors.As(err, &q) && q.Parameter != nil {
		campo = q.Parameter.Name
	}
	var e *openapi3.SchemaError
	if errors.As(err, &e) && len(e.JSONPointer()) > 0 {
		campo = strings.Join(e.JSONPointer(), ".")
	}
	if campo == "" {
		return fallo.Invalido("forma", "La petición no cumple lo que se espera").T("error.peticion.no_cumple") // sin el valor: pudo ser una contraseña
	}
	f := fallo.Invalido("forma", "«%s» no cumple lo que se espera", campo).T("error.peticion.no_cumple")
	if formaCampo.MatchString(campo) {
		f = f.T("error.peticion.campo", "campo", campo)
	}
	return f
}

var formaCampo = regexp.MustCompile(`^[\w.-]+$`)

// enAPI: los textos en la forma del contrato; nulo si no hay.
func enAPI(t textos.Textos) *api.Textos {
	if len(t) == 0 {
		return nil
	}
	r := api.Textos{}
	for k, x := range t {
		r[k] = api.Texto{Clave: x.Clave, Datos: x.Datos}
	}
	return &r
}

// errar contesta con el único formato de error.
func (s *Servidor) errar(w http.ResponseWriter, r *http.Request, err error) {
	p := de(r.Context())
	f := fallo.De(err)
	switch {
	case f != nil:
	case errors.Is(err, context.Canceled) && r.Context().Err() != nil:
		return // se fue: no hay a quién contestar
	case errors.Is(err, context.DeadlineExceeded):
		f = fallo.Equipo("Tardó demasiado").T("error.peticion.tardo")
	default:
		s.log.Error("error interno", "peticion", p.id, "ruta", r.Pattern, "error", err)
		f = &fallo.Fallo{HTTP: http.StatusInternalServerError, Codigo: "interno", Mensaje: "Error interno"}
		f = f.T("error.peticion.interno")
	}
	if p.ses.Rol != sesiones.Admin {
		f = f.Publico()
	}
	e := api.Error{Codigo: f.Codigo, Mensaje: f.Mensaje, IdPeticion: p.id}
	if f.Texto != nil {
		e.Textos = enAPI(textos.Textos{"mensaje": *f.Texto})
	}
	if f.Detalle != nil {
		e.Detalle = &f.Detalle
	}
	if f.HTTP == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", strconv.Itoa(cmp.Or(primer.Espera(f), 60)))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(f.HTTP)
	_ = json.NewEncoder(w).Encode(e)
}

func (s *Servidor) hostPermitido(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	return slices.Contains(s.c.Hosts, strings.ToLower(strings.Trim(h, "[]")))
}

// ipDe quien pide. Solo se cree X-Forwarded-For si quien conecta es la puerta (Caddy), y de él, solo el último tramo.
func (s *Servidor) ipDe(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = "127.0.0.1" // socket Unix
	}
	ip, err := netip.ParseAddr(h)
	if err != nil {
		return "0.0.0.0"
	}
	ip = ip.Unmap()
	if slices.ContainsFunc(s.c.Puertas, func(p netip.Prefix) bool { return p.Contains(ip) }) {
		t := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		if x, err := netip.ParseAddr(strings.TrimSpace(t[len(t)-1])); err == nil {
			return x.Unmap().String()
		}
	}
	return ip.String()
}

// cubeta por IP: ráfagas cortas sí, un bucle sin fin no.
type cubeta struct {
	mu    sync.Mutex
	porIP map[string]*gotas
	ahora func() time.Time
}

type gotas struct {
	n float64
	t time.Time
}

func (c *cubeta) pasa(ip string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.ahora()
	g := c.porIP[ip]
	if g == nil {
		if len(c.porIP) >= maxIPs {
			clear(c.porIP) // acotado: se empieza de nuevo antes que crecer sin fin
		}
		g = &gotas{rafaga, t}
		c.porIP[ip] = g
	}
	g.n = min(rafaga, g.n+t.Sub(g.t).Seconds()*porSegundo)
	g.t = t
	if g.n < 1 {
		return false
	}
	g.n--
	return true
}

// What an import file may become once decoded: a few MB of «{}» turn into gigabytes of maps and structs (audit 0.3 N1).
const (
	maxElementos = 5000    // items in one list or members in one object (a house has at most 500 devices)
	maxValores   = 300_000 // values in the whole file
	maxHondo     = 64      // nesting
)

// medirJSON walks the tokens without building anything and says no past the limits. Malformed JSON is left to the decoder after it.
func medirJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	type abierto struct {
		objeto bool
		n      int // tokens so far: in an object, key and value
	}
	var pila []abierto
	demasiados := fallo.Invalido("demasiados", "El archivo trae una lista o un objeto de más de %d elementos, o demasiados valores: no es una exportación de Tonatiuh", maxElementos).
		T("error.importar.demasiados", "n", maxElementos)
	for n := 0; ; n++ {
		t, err := d.Token()
		if err != nil {
			return nil
		}
		if n > maxValores {
			return demasiados
		}
		if c, es := t.(json.Delim); es && (c == '}' || c == ']') {
			pila = pila[:max(0, len(pila)-1)]
			continue
		}
		if len(pila) > 0 {
			a := &pila[len(pila)-1]
			if a.n++; a.objeto && (a.n+1)/2 > maxElementos || !a.objeto && a.n > maxElementos {
				return demasiados
			}
		}
		if c, es := t.(json.Delim); es && (c == '{' || c == '[') {
			if pila = append(pila, abierto{objeto: c == '{'}); len(pila) > maxHondo {
				return demasiados
			}
		}
	}
}
