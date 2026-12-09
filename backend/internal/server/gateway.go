// Package servidor es la API del núcleo. Todo entra por la puerta: Host, origen, límite, sesión, rol, PIN y validación, en ese orden,
// con lo que dice el contrato de cada operación. Una operación sin rol en el contrato no se sirve.
package server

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
	"tonatiuh/backend/internal/background"
	"tonatiuh/backend/internal/firstrun"
	"tonatiuh/backend/internal/texts"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/sessions"
)

const (
	cookie       = "__Host-tonatiuh"
	maxBody      = 64 << 10
	maxDiagram   = 512 << 10
	maxUpload    = 1_500_000 // 1 MB en base64
	public       = "publico"
	requestLimit = 100 * time.Second // una copia del switch o del EWC puede tardar
	bySecond     = 30
	burst        = 150
	maxIPs       = 4096
)

var bodies = map[string]int64{"ponerFondoPiso": background.Max + maxBody, "subirRespaldo": maxUpload, "guardarDiagrama": maxDiagram, "simularImportacion": int64(fileLimit) + maxBody, "importar": int64(fileLimit) + maxBody}

// operacion del contrato.
type operations struct {
	id    string
	roles []string
	pin   bool
	rpath *routers.Route
}

type ctxKey struct{}

// peticion es lo que los manejadores saben de quien pide.
type request struct {
	id, ip string
	r      *http.Request
	ses    sessions.Session
	body   []byte // JSON ya validado
	there  bool
}

func de(ctx context.Context) *request {
	p, _ := ctx.Value(ctxKey{}).(*request)
	if p == nil {
		return &request{}
	}
	return p
}

// leerOperaciones saca del contrato incrustado quién puede qué.
func readOperations() (map[string]operations, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return nil, err
	}
	if spec.Info != nil {
		contractVersion = spec.Info.Version
	}
	r := map[string]operations{}
	for rpath, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			or := operations{id: strings.ToLower(op.OperationID[:1]) + op.OperationID[1:], // el generador la guarda con mayúscula
				rpath: &routers.Route{Spec: spec, Server: &openapi3.Server{URL: prefix}, Path: rpath, PathItem: item, Method: method, Operation: op}}
			list, _ := op.Extensions["x-roles"].([]any)
			for _, x := range list {
				s, _ := x.(string)
				if !slices.Contains([]string{sessions.Admin, sessions.Viewer, sessions.Wall, public}, s) {
					return nil, fmt.Errorf("%s: rol desconocido", op.OperationID)
				}
				or.roles = append(or.roles, s)
			}
			pin, there := op.Extensions["x-pin"].(bool)
			if len(or.roles) == 0 || !there {
				return nil, fmt.Errorf("%s: sin x-roles o x-pin", op.OperationID)
			}
			or.pin = pin
			r[method+" "+prefix+rpath] = or
		}
	}
	return r, nil
}

const prefix = "/api/v1"

// rutas recibe las del servidor generado y le pone la puerta a cada una.
type routes struct {
	mux *http.ServeMux
	s   *Server
	ops map[string]operations
	n   int
}

func (r *routes) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	or, there := r.ops[pattern]
	if !there {
		panic("operación fuera del contrato: " + pattern) // al arrancar, no en marcha
	}
	r.n++
	r.mux.Handle(pattern, r.s.gateway(or, h))
}

func (r *routes) ServeHTTP(w http.ResponseWriter, q *http.Request) { r.mux.ServeHTTP(w, q) }

// contestado recuerda el código para el registro.
type answered struct {
	http.ResponseWriter
	code int
}

func (c *answered) WriteHeader(n int) {
	if c.code == 0 {
		c.code = n
	}
	c.ResponseWriter.WriteHeader(n)
}

func (c *answered) Write(b []byte) (int, error) {
	if c.code == 0 {
		c.code = http.StatusOK
	}
	return c.ResponseWriter.Write(b)
}

func (c *answered) Unwrap() http.ResponseWriter { return c.ResponseWriter }

func (c *answered) Flush() { _ = http.NewResponseController(c.ResponseWriter).Flush() }

// Manejador completo: lo común a toda petición y luego las rutas.
func (s *Server) handler(routes http.Handler) http.Handler {
	origin := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		p := &request{id: ids.New(), ip: s.ipOf(r), r: r}
		c := &answered{ResponseWriter: w}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(requestLimit + 20*time.Second)) // el flujo en vivo pone el suyo
		h := w.Header()
		h.Set("X-Id-Peticion", p.id)
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; frame-ancestors 'none'")
		ctx := context.WithValue(r.Context(), ctxKey{}, p)
		r = r.WithContext(ctx)
		p.r = r
		defer func() {
			if x := recover(); x != nil {
				if x == http.ErrAbortHandler {
					panic(x)
				}
				s.log.Error("pánico", "peticion", p.id, "ruta", r.Pattern, "error", fmt.Sprint(x))
				if c.code == 0 {
					s.fail(c, r, errors.New("pánico"))
				}
			}
			s.log.Debug("petición", "peticion", p.id, "metodo", r.Method, "ruta", r.Pattern, "codigo", c.code, "ms", time.Since(start).Milliseconds(), "quien", p.ses.User, "ip", p.ip)
		}()
		if err := func() error {
			if !s.allowedHost(r.Host) {
				return fault.Forbidden("host", "Nombre de servidor no permitido").T("error.peticion.host")
			}
			if err := origin.Check(r); err != nil {
				return fault.Forbidden("origen", "Petición de otra página").T("error.peticion.origen")
			}
			if or := r.Header.Get("Origin"); or != "" && r.Method != http.MethodGet {
				if u, err := url.Parse(or); err != nil || u.Host != r.Host {
					return fault.Forbidden("origen", "Petición de otra página").T("error.peticion.origen")
				}
			}
			if !s.bound.passes(p.ip) {
				return fault.TooMany("Demasiadas peticiones").T("error.peticion.demasiadas")
			}
			return nil
		}(); err != nil {
			s.fail(c, r, err)
			return
		}
		routes.ServeHTTP(c, r)
	})
}

// puerta de una operación: sesión → rol → PIN → forma → manejador.
func (s *Server) gateway(or operations, h http.HandlerFunc) http.Handler {
	open := slices.Contains(or.roles, public)
	limit := bodies[or.id]
	if limit == 0 {
		limit = maxBody
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := de(r.Context())
		if err := func() error {
			if !open {
				if err := s.in(r, p, or); err != nil {
					return err
				}
			}
			return s.shape(r, or, w, limit)
		}(); err != nil {
			s.fail(w, r, err)
			return
		}
		if or.id != "eventosVivos" {
			ctx, end := context.WithTimeout(r.Context(), requestLimit)
			defer end()
			r = r.WithContext(ctx)
		}
		h(w, r)
	})
}

func (s *Server) in(r *http.Request, p *request, or operations) error {
	g, err := r.Cookie(cookie)
	if err != nil {
		return fault.NoSession("sin_sesion", "Entra primero").T("error.sesion.entra")
	}
	if p.ses, err = s.Sessions.Validate(r.Context(), g.Value); err != nil {
		return err
	}
	p.there = true
	if !slices.Contains(or.roles, p.ses.Role) {
		return fault.Forbidden("sin_permiso", "Tu cuenta es de solo lectura").T("error.sesion.solo_lectura")
	}
	if !or.pin {
		return nil
	}
	pin := r.Header.Get("X-Pin")
	if pin == "" {
		return fault.NoSession("pin", "Falta el PIN").T("error.pin.falta")
	}
	if or.id == "ejecutarAccion" || or.id == "aplicarPlan" || or.id == "prenderPlan" || or.id == "deshacerPlan" || or.id == "regresarPlan" || or.id == "darPorBueno" || or.id == "programar" || or.id == "confirmarProgramada" || or.id == "cambiarBloqueoWifi" { // ahí el PIN viaja con la acción: el ejecutor valida antes de contarlo
		return nil
	}
	return s.Actions.PIN(r.Context(), pin, p.ses.User, p.ip, or.id, strings.TrimPrefix(r.URL.Path, prefix))
}

// forma valida contra el contrato: parámetros, tipos, límites y cuerpo.
func (s *Server) shape(r *http.Request, or operations, w http.ResponseWriter, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if or.rpath.Operation.RequestBody == nil {
		if n, _ := io.CopyN(io.Discard, r.Body, 1); n > 0 {
			return fault.Invalid("cuerpo", "Esta petición no lleva cuerpo").T("error.peticion.sin_cuerpo")
		}
	}
	binary := or.rpath.Operation.RequestBody != nil && or.rpath.Operation.RequestBody.Value.Content.Get("application/octet-stream") != nil // 0.2: el fondo de un piso
	if or.rpath.Operation.RequestBody != nil {
		want := "application/json"
		if binary {
			want = "application/octet-stream"
		}
		if t, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); !strings.EqualFold(strings.TrimSpace(t), want) {
			return fault.Invalid("tipo", "Solo JSON").T("error.peticion.solo_json")
		}
	}
	if or.id == "importar" || or.id == "simularImportacion" { // before anything decodes it (audit 0.3 N1)
		b, err := io.ReadAll(r.Body)
		var large *http.MaxBytesError
		if errors.As(err, &large) {
			return largeFile()
		}
		if err != nil {
			return err
		}
		if err := measureJSON(b); err != nil {
			return err
		}
		r.Body = io.NopCloser(bytes.NewReader(b))
	}
	rpath := map[string]string{}
	for _, q := range append(slices.Clone(or.rpath.PathItem.Parameters), or.rpath.Operation.Parameters...) {
		if q.Value.In == "path" {
			rpath[q.Value.Name] = r.PathValue(q.Value.Name)
		}
	}
	err := openapi3filter.ValidateRequest(r.Context(), &openapi3filter.RequestValidationInput{Request: r, PathParams: rpath, Route: or.rpath,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, SkipSettingDefaults: true, ExcludeRequestBody: binary}}) // lo binario lo revisa su manejador
	if err == nil {
		p := de(r.Context())
		if p.body, err = io.ReadAll(r.Body); err == nil {
			r.Body = io.NopCloser(bytes.NewReader(p.body))
			return nil
		}
	}
	var large *http.MaxBytesError
	if errors.As(err, &large) && (or.id == "simularImportacion" || or.id == "importar") {
		return largeFile()
	}
	if errors.As(err, &large) {
		return fault.Invalid("muy_grande", "La petición es muy grande").T("error.peticion.muy_grande")
	}
	var q *openapi3filter.RequestError
	field := ""
	if errors.As(err, &q) && q.Parameter != nil {
		field = q.Parameter.Name
	}
	var e *openapi3.SchemaError
	if errors.As(err, &e) && len(e.JSONPointer()) > 0 {
		field = strings.Join(e.JSONPointer(), ".")
	}
	if field == "" {
		return fault.Invalid("forma", "La petición no cumple lo que se espera").T("error.peticion.no_cumple") // sin el valor: pudo ser una contraseña
	}
	f := fault.Invalid("forma", "«%s» no cumple lo que se espera", field).T("error.peticion.no_cumple")
	if fieldShape.MatchString(field) {
		f = f.T("error.peticion.campo", "campo", field)
	}
	return f
}

var fieldShape = regexp.MustCompile(`^[\w.-]+$`)

// enAPI: los textos en la forma del contrato; nulo si no hay.
func inAPI(t texts.Texts) *api.Texts {
	if len(t) == 0 {
		return nil
	}
	r := api.Texts{}
	for k, x := range t {
		r[k] = api.Text{Key: x.Key, Data: x.Data}
	}
	return &r
}

// errar contesta con el único formato de error.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	p := de(r.Context())
	f := fault.De(err)
	switch {
	case f != nil:
	case errors.Is(err, context.Canceled) && r.Context().Err() != nil:
		return // se fue: no hay a quién contestar
	case errors.Is(err, context.DeadlineExceeded):
		f = fault.Device("Tardó demasiado").T("error.peticion.tardo")
	default:
		s.log.Error("error interno", "peticion", p.id, "ruta", r.Pattern, "error", err)
		f = &fault.Failed{HTTP: http.StatusInternalServerError, Code: "interno", Message: "Error interno"}
		f = f.T("error.peticion.interno")
	}
	if p.ses.Role != sessions.Admin {
		f = f.Public()
	}
	e := api.Error{Code: f.Code, Message: f.Message, RequestId: p.id}
	if f.Text != nil {
		e.Texts = inAPI(texts.Texts{"mensaje": *f.Text})
	}
	if f.Detail != nil {
		e.Detail = &f.Detail
	}
	if f.HTTP == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", strconv.Itoa(cmp.Or(firstrun.Wait(f), 60)))
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(f.HTTP)
	_ = json.NewEncoder(w).Encode(e)
}

func (s *Server) allowedHost(host string) bool {
	h, _, err := net.SplitHostPort(host)
	if err != nil {
		h = host
	}
	return slices.Contains(s.c.Hosts, strings.ToLower(strings.Trim(h, "[]")))
}

// ipDe quien pide. Solo se cree X-Forwarded-For si quien conecta es la puerta (Caddy), y de él, solo el último tramo.
func (s *Server) ipOf(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = "127.0.0.1" // socket Unix
	}
	ip, err := netip.ParseAddr(h)
	if err != nil {
		return "0.0.0.0"
	}
	ip = ip.Unmap()
	if slices.ContainsFunc(s.c.TrustedProxies, func(p netip.Prefix) bool { return p.Contains(ip) }) {
		t := strings.Split(r.Header.Get("X-Forwarded-For"), ",")
		if x, err := netip.ParseAddr(strings.TrimSpace(t[len(t)-1])); err == nil {
			return x.Unmap().String()
		}
	}
	return ip.String()
}

// cubeta por IP: ráfagas cortas sí, un bucle sin fin no.
type bucket struct {
	mu   sync.Mutex
	byIP map[string]*drops
	now  func() time.Time
}

type drops struct {
	n float64
	t time.Time
}

func (c *bucket) passes(ip string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.now()
	g := c.byIP[ip]
	if g == nil {
		if len(c.byIP) >= maxIPs {
			clear(c.byIP) // acotado: se empieza de nuevo antes que crecer sin fin
		}
		g = &drops{burst, t}
		c.byIP[ip] = g
	}
	g.n = min(burst, g.n+t.Sub(g.t).Seconds()*bySecond)
	g.t = t
	if g.n < 1 {
		return false
	}
	g.n--
	return true
}

// What an import file may become once decoded: a few MB of «{}» turn into gigabytes of maps and structs (audit 0.3 N1).
const (
	maxItems  = 5000    // items in one list or members in one object (a house has at most 500 devices)
	maxValues = 300_000 // values in the whole file
	maxDeep   = 64      // nesting
)

// medirJSON walks the tokens without building anything and says no past the limits. Malformed JSON is left to the decoder after it.
func measureJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	type open struct {
		object bool
		n      int // tokens so far: in an object, key and value
	}
	var stack []open
	tooMany := fault.Invalid("demasiados", "El archivo trae una lista o un objeto de más de %d elementos, o demasiados valores: no es una exportación de Tonatiuh", maxItems).
		T("error.importar.demasiados", "n", maxItems)
	for n := 0; ; n++ {
		t, err := d.Token()
		if err != nil {
			return nil
		}
		if n > maxValues {
			return tooMany
		}
		if c, is := t.(json.Delim); is && (c == '}' || c == ']') {
			stack = stack[:max(0, len(stack)-1)]
			continue
		}
		if len(stack) > 0 {
			a := &stack[len(stack)-1]
			if a.n++; a.object && (a.n+1)/2 > maxItems || !a.object && a.n > maxItems {
				return tooMany
			}
		}
		if c, is := t.(json.Delim); is && (c == '{' || c == '[') {
			if stack = append(stack, open{object: c == '{'}); len(stack) > maxDeep {
				return tooMany
			}
		}
	}
}
