// Package server is the core's API. Everything goes through the gateway: Host, origin, rate limit, session, role, PIN and validation, in
// that order, with what the contract says of each operation. An operation without a role in the contract is not served.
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
	maxUpload    = 1_500_000 // 1 MB in base64
	public       = "public"
	requestLimit = 100 * time.Second // a backup of the switch or the EWC can take a while
	bySecond     = 30
	burst        = 150
	maxIPs       = 4096
)

var bodies = map[string]int64{"setFloorBackground": background.Max + maxBody, "uploadBackup": maxUpload, "saveDiagram": maxDiagram, "simulateImport": int64(fileLimit) + maxBody, "import": int64(fileLimit) + maxBody}

// operations is one operation of the contract.
type operations struct {
	id    string
	roles []string
	pin   bool
	rpath *routers.Route
}

type ctxKey struct{}

// request is what the handlers know about who is asking.
type request struct {
	id, ip string
	r      *http.Request
	ses    sessions.Session
	body   []byte // JSON already validated
	there  bool
}

func de(ctx context.Context) *request {
	p, _ := ctx.Value(ctxKey{}).(*request)
	if p == nil {
		return &request{}
	}
	return p
}

// readOperations takes from the embedded contract who may do what.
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
			o := operations{id: strings.ToLower(op.OperationID[:1]) + op.OperationID[1:], // the generator stores it capitalized
				rpath: &routers.Route{Spec: spec, Server: &openapi3.Server{URL: prefix}, Path: rpath, PathItem: item, Method: method, Operation: op}}
			list, _ := op.Extensions["x-roles"].([]any)
			for _, x := range list {
				s, _ := x.(string)
				if !slices.Contains([]string{sessions.Admin, sessions.Viewer, sessions.Wall, public}, s) {
					return nil, fmt.Errorf("%s: unknown role", op.OperationID)
				}
				o.roles = append(o.roles, s)
			}
			pin, there := op.Extensions["x-pin"].(bool)
			if len(o.roles) == 0 || !there {
				return nil, fmt.Errorf("%s: no x-roles or x-pin", op.OperationID)
			}
			o.pin = pin
			r[method+" "+prefix+rpath] = o
		}
	}
	return r, nil
}

const prefix = "/api/v1"

// routes takes the generated server's routes and puts the gateway on each one.
type routes struct {
	mux *http.ServeMux
	s   *Server
	ops map[string]operations
	n   int
}

func (r *routes) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	o, there := r.ops[pattern]
	if !there {
		panic("operation outside the contract: " + pattern) // at startup, not while running
	}
	r.n++
	r.mux.Handle(pattern, r.s.gateway(o, h))
}

func (r *routes) ServeHTTP(w http.ResponseWriter, q *http.Request) { r.mux.ServeHTTP(w, q) }

// answered remembers the status code for the log.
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

// handler is the complete handler: what is common to every request, then the routes.
func (s *Server) handler(routes http.Handler) http.Handler {
	origin := http.NewCrossOriginProtection()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		p := &request{id: ids.New(), ip: s.ipOf(r), r: r}
		c := &answered{ResponseWriter: w}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(requestLimit + 20*time.Second)) // the live stream sets its own
		h := w.Header()
		h.Set("X-Request-Id", p.id)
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
				s.log.Error("panic", "request", p.id, "path", r.Pattern, "error", fmt.Sprint(x))
				if c.code == 0 {
					s.fail(c, r, errors.New("panic"))
				}
			}
			s.log.Debug("request", "request", p.id, "method", r.Method, "path", r.Pattern, "code", c.code, "ms", time.Since(start).Milliseconds(), "who", p.ses.User, "ip", p.ip)
		}()
		if err := func() error {
			if !s.allowedHost(r.Host) {
				return fault.Forbidden("host", "Server name not allowed").T("error.request.host")
			}
			if err := origin.Check(r); err != nil {
				return fault.Forbidden("origin", "Request from another page").T("error.request.origin")
			}
			if o := r.Header.Get("Origin"); o != "" && r.Method != http.MethodGet {
				if u, err := url.Parse(o); err != nil || u.Host != r.Host {
					return fault.Forbidden("origin", "Request from another page").T("error.request.origin")
				}
			}
			if !s.bound.passes(p.ip) {
				return fault.TooMany("Too many requests").T("error.request.too_many")
			}
			return nil
		}(); err != nil {
			s.fail(c, r, err)
			return
		}
		routes.ServeHTTP(c, r)
	})
}

// gateway of one operation: session → role → PIN → shape → handler.
func (s *Server) gateway(o operations, h http.HandlerFunc) http.Handler {
	open := slices.Contains(o.roles, public)
	limit := bodies[o.id]
	if limit == 0 {
		limit = maxBody
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := de(r.Context())
		if err := func() error {
			if !open {
				if err := s.entrance(r, p, o); err != nil {
					return err
				}
			}
			return s.shape(r, o, w, limit)
		}(); err != nil {
			s.fail(w, r, err)
			return
		}
		if o.id != "liveEvents" {
			ctx, end := context.WithTimeout(r.Context(), requestLimit)
			defer end()
			r = r.WithContext(ctx)
		}
		h(w, r)
	})
}

func (s *Server) entrance(r *http.Request, p *request, o operations) error {
	g, err := r.Cookie(cookie)
	if err != nil {
		return fault.NoSession("no_session", "Sign in first").T("error.session.login")
	}
	if p.ses, err = s.Sessions.Validate(r.Context(), g.Value); err != nil {
		return err
	}
	p.there = true
	if !slices.Contains(o.roles, p.ses.Role) {
		return fault.Forbidden("no_permission", "Your account is read-only").T("error.session.read_only")
	}
	if !o.pin {
		return nil
	}
	pin := r.Header.Get("X-Pin")
	if pin == "" {
		return fault.NoSession("pin", "PIN missing").T("error.pin.missing")
	}
	if o.id == "runAction" || o.id == "applyPlan" || o.id == "enablePlanPort" || o.id == "undoPlan" || o.id == "revertPlan" || o.id == "acceptPlan" || o.id == "scheduleChange" || o.id == "confirmScheduledChange" || o.id == "changeWifiBlock" { // there the PIN travels with the action: the executor validates it before counting it
		return nil
	}
	return s.Actions.PIN(r.Context(), pin, p.ses.User, p.ip, o.id, strings.TrimPrefix(r.URL.Path, prefix))
}

// shape validates against the contract: parameters, types, limits and body.
func (s *Server) shape(r *http.Request, o operations, w http.ResponseWriter, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if o.rpath.Operation.RequestBody == nil {
		if n, _ := io.CopyN(io.Discard, r.Body, 1); n > 0 {
			return fault.Invalid("body", "This request takes no body").T("error.request.no_body")
		}
	}
	binary := o.rpath.Operation.RequestBody != nil && o.rpath.Operation.RequestBody.Value.Content.Get("application/octet-stream") != nil // 0.2: a floor's background
	if o.rpath.Operation.RequestBody != nil {
		want := "application/json"
		if binary {
			want = "application/octet-stream"
		}
		if t, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";"); !strings.EqualFold(strings.TrimSpace(t), want) {
			return fault.Invalid("type", "JSON only").T("error.request.json_only")
		}
	}
	if o.id == "import" || o.id == "simulateImport" { // before anything decodes it (audit 0.3 N1)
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
	for _, q := range append(slices.Clone(o.rpath.PathItem.Parameters), o.rpath.Operation.Parameters...) {
		if q.Value.In == "path" {
			rpath[q.Value.Name] = r.PathValue(q.Value.Name)
		}
	}
	err := openapi3filter.ValidateRequest(r.Context(), &openapi3filter.RequestValidationInput{Request: r, PathParams: rpath, Route: o.rpath,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc, SkipSettingDefaults: true, ExcludeRequestBody: binary}}) // binary bodies are checked by their handler
	if err == nil {
		p := de(r.Context())
		if p.body, err = io.ReadAll(r.Body); err == nil {
			r.Body = io.NopCloser(bytes.NewReader(p.body))
			return nil
		}
	}
	var large *http.MaxBytesError
	if errors.As(err, &large) && (o.id == "simulateImport" || o.id == "import") {
		return largeFile()
	}
	if errors.As(err, &large) {
		return fault.Invalid("too_large", "The request is too large").T("error.request.too_large")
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
		return fault.Invalid("shape", "The request isn't what was expected").T("error.request.invalid") // without the value: it could have been a password
	}
	f := fault.Invalid("shape", "“%s” isn't what was expected", field).T("error.request.invalid")
	if fieldShape.MatchString(field) {
		f = f.T("error.request.field", "field", field)
	}
	return f
}

var fieldShape = regexp.MustCompile(`^[\w.-]+$`)

// inAPI: the texts in the contract's shape; nil if there are none.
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

// fail answers with the one error format.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	p := de(r.Context())
	f := fault.From(err)
	switch {
	case f != nil:
	case errors.Is(err, context.Canceled) && r.Context().Err() != nil:
		return // gone: there's no one to answer
	case errors.Is(err, context.DeadlineExceeded):
		f = fault.Device("It took too long").T("error.request.timeout")
	default:
		s.log.Error("internal error", "request", p.id, "path", r.Pattern, "error", err)
		f = &fault.Failed{HTTP: http.StatusInternalServerError, Code: "internal", Message: "Internal error"}
		f = f.T("error.request.internal")
	}
	if p.ses.Role != sessions.Admin {
		f = f.Public()
	}
	e := api.Error{Code: f.Code, Message: f.Message, RequestId: p.id}
	if f.Text != nil {
		e.Texts = inAPI(texts.Texts{"message": *f.Text})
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

// ipOf who is asking. X-Forwarded-For is trusted only if the one connecting is the edge (Caddy), and of it, only the last hop.
func (s *Server) ipOf(r *http.Request) string {
	h, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		h = "127.0.0.1" // Unix socket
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

// bucket per IP: short bursts yes, an endless loop no.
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
			clear(c.byIP) // bounded: start over rather than grow without end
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

// measureJSON walks the tokens without building anything and says no past the limits. Malformed JSON is left to the decoder after it.
func measureJSON(b []byte) error {
	d := json.NewDecoder(bytes.NewReader(b))
	type open struct {
		object bool
		n      int // tokens so far: in an object, key and value
	}
	var stack []open
	tooMany := fault.Invalid("too_many", "The file has a list or an object with more than %d items, or too many values: it is not a Tonatiuh export", maxItems).
		T("error.import.too_many", "n", maxItems)
	for n := 0; ; n++ {
		t, err := d.Token()
		if err != nil {
			return nil
		}
		if n > maxValues {
			return tooMany
		}
		if c, es := t.(json.Delim); es && (c == '}' || c == ']') {
			stack = stack[:max(0, len(stack)-1)]
			continue
		}
		if len(stack) > 0 {
			a := &stack[len(stack)-1]
			if a.n++; a.object && (a.n+1)/2 > maxItems || !a.object && a.n > maxItems {
				return tooMany
			}
		}
		if c, es := t.(json.Delim); es && (c == '{' || c == '[') {
			if stack = append(stack, open{object: c == '{'}); len(stack) > maxDeep {
				return tooMany
			}
		}
	}
}
