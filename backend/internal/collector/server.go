package collector

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/signing"
	"tonatiuh/backend/internal/wsd"
)

// ConnectorState is what the collector knows about a connector: whether it runs and, if it does, its largest delivery.
type ConnectorState struct {
	ID        string   `json:"id"`
	State     string   `json:"state"` // off | incomplete | running
	Missing   []string `json:"missing"`
	Error     string   `json:"error,omitempty"`
	LargestKb *int     `json:"largestKb"`
	// LargestKbSince: since when LargestKb has been measured.
	LargestKbSince *time.Time `json:"largestKbSince,omitempty"`
	// 0.2, the rebuild: Block is the changed time of the block it was built with (null: no block); Armed, when; Failed, why it
	// could not be built with it.
	Block  *time.Time `json:"block"`
	Armed  *time.Time `json:"armed"`
	Failed string     `json:"failed,omitempty"`
}

// Test of a proposed block: one reading, without saving it. Time: it went over its limit. It never carries secrets.
type Test struct {
	OK         bool    `json:"ok"`
	DurationMs int     `json:"durationMs"`
	Read       []Read  `json:"read"`
	Error      *string `json:"error"`
	Time       bool    `json:"time,omitempty"`
}

// Read per source.
type Read struct {
	Source  string  `json:"source"`
	Count   *int    `json:"count"`
	Version *string `json:"version"`
}

// Connectors: what the server needs from the live connectors.
type Connectors interface {
	States() []ConnectorState
	Set() map[string]bool // the secrets with a value, name only
	ChangeSecrets(map[string]*string) error
	RunTest(ctx context.Context, id string, fields map[string]any, secrets map[string]*string) Test
	Legacy() map[string]map[string]any // the collector.json blocks from before 0.2, to migrate them
}

// Server serves what the core asks for: saving a camera's password, the EWC's heavy reading, the 3D printer's preview and how
// each connector is doing. It sits behind signing.Require.
func Server(a home.Store, configEWC, cover func(context.Context) ([]byte, error), connectors Connectors, wsdFolder string) http.Handler {
	m := http.NewServeMux()
	noWSD := fault.NotAvailable("collector", "Camera discovery is not set up in this installation").T("error.camera.unavailable")
	m.HandleFunc("GET /cameras/discovered", func(w http.ResponseWriter, _ *http.Request) { // The last thing the LAN answered
		if wsdFolder == "" {
			signing.Respond(w, noWSD)
			return
		}
		r, err := wsd.Read(wsdFolder)
		if errors.Is(err, os.ErrNotExist) {
			r, err = wsd.Result{Cameras: []wsd.Camera{}}, nil
		}
		if err != nil {
			signing.Respond(w, fault.NotAvailable("collector", "Could not ask on the LAN").T("error.camera.discovery_unavailable"))
			return
		}
		signing.Respond(w, r)
	})
	var asking sync.Mutex
	m.HandleFunc("POST /cameras/discover", func(w http.ResponseWriter, r *http.Request) { // leaves «request»; whoever asks on the server's network writes
		if wsdFolder == "" {
			signing.Respond(w, noWSD)
			return
		}
		asking.Lock()
		defer asking.Unlock()
		if x, err := wsd.Read(wsdFolder); err == nil && time.Since(x.Asked) < time.Minute {
			signing.Respond(w, fault.TooMany("Already asked less than a minute ago: wait a little").T("error.camera.discover_limit"))
			return
		}
		since := time.Now().Add(-time.Second)
		if err := os.WriteFile(filepath.Join(wsdFolder, wsd.Request), nil, 0o660); err != nil {
			signing.Respond(w, fault.NotAvailable("collector", "Could not ask on the LAN").T("error.camera.discovery_unavailable"))
			return
		}
		for end := time.Now().Add(6 * time.Second); time.Now().Before(end) && r.Context().Err() == nil; time.Sleep(200 * time.Millisecond) {
			if x, err := wsd.Read(wsdFolder); err == nil && x.Asked.After(since) {
				signing.Respond(w, x)
				return
			}
		}
		signing.Respond(w, fault.NotAvailable("collector", "Could not ask on the LAN").T("error.camera.discovery_unavailable"))
	})
	var underTest sync.Mutex
	m.HandleFunc("POST /cameras/test", func(w http.ResponseWriter, r *http.Request) { // One at a time, at most 10 s, only those ports
		var p home.Test
		if err := signing.Read(r, &p); err != nil {
			signing.Respond(w, err)
			return
		}
		if !underTest.TryLock() {
			signing.Respond(w, fault.TooMany("A test is already running: wait for it to finish").T("error.camera.test_one"))
			return
		}
		defer underTest.Unlock()
		ports := slices.Clone(home.TestPorts)
		if p.Port > 0 {
			ports = append(ports, p.Port)
		}
		signing.Respond(w, home.RunTest(r.Context(), p, ports))
	})
	m.HandleFunc("GET /connectors", func(w http.ResponseWriter, _ *http.Request) { signing.Respond(w, connectors.States()) })
	m.HandleFunc("GET /connectors/secrets", func(w http.ResponseWriter, _ *http.Request) { signing.Respond(w, connectors.Set()) })
	m.HandleFunc("GET /connectors/legacy", func(w http.ResponseWriter, _ *http.Request) { signing.Respond(w, connectors.Legacy()) })
	m.HandleFunc("PUT /connectors/secrets", func(w http.ResponseWriter, r *http.Request) {
		var c map[string]*string
		if err := signing.Read(r, &c); err != nil {
			signing.Respond(w, err)
			return
		}
		if err := connectors.ChangeSecrets(c); err != nil {
			signing.Respond(w, fault.NotAvailable("collector", "Couldn't save the password").T("error.collector.secret"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	var blockTesting sync.Mutex
	m.HandleFunc("POST /connectors/{connector}/test", func(w http.ResponseWriter, r *http.Request) { // one at a time
		var b struct {
			Fields  map[string]any     `json:"fields"`
			Secrets map[string]*string `json:"secrets"`
		}
		if err := signing.Read(r, &b); err != nil {
			signing.Respond(w, err)
			return
		}
		if !blockTesting.TryLock() {
			signing.Respond(w, fault.TooMany("A test is already running: wait for it to finish").T("error.connector.test_busy"))
			return
		}
		defer blockTesting.Unlock()
		signing.Respond(w, connectors.RunTest(r.Context(), r.PathValue("connector"), b.Fields, b.Secrets))
	})
	var one sync.Mutex
	m.HandleFunc("PUT /cameras/{device}/secret", func(w http.ResponseWriter, r *http.Request) {
		var c home.Credential
		if err := signing.Read(r, &c); err != nil {
			signing.Respond(w, err)
			return
		}
		if err := a.Set(r.PathValue("device"), c); err != nil {
			signing.Respond(w, fault.NotAvailable("collector", "Couldn't save the password").T("error.collector.secret"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	m.HandleFunc("POST /ewc/config", func(w http.ResponseWriter, r *http.Request) {
		if configEWC == nil {
			signing.Respond(w, fault.NotAvailable("collector", "The EWC isn't configured").T("error.collector.ewc"))
			return
		}
		if !one.TryLock() {
			signing.Respond(w, fault.Conflict("busy", "The EWC is already being read").T("error.collector.ewc_busy"))
			return
		}
		defer one.Unlock()
		ctx, end := context.WithTimeout(r.Context(), 80*time.Second)
		defer end()
		d, err := configEWC(ctx)
		var f *fault.Failed
		if errors.As(err, &f) { // it already says what happened (not configured)
			signing.Respond(w, f)
			return
		}
		if err != nil {
			signing.Respond(w, fault.Device("%v", err).T("error.collector.other", "reason", err.Error()))
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(d)
	})
	m.HandleFunc("GET /bambu/cover", func(w http.ResponseWriter, r *http.Request) {
		if cover == nil {
			signing.Respond(w, fault.NotAvailable("bambu", "The 3D printer isn't configured").T("error.bambu.not_configured"))
			return
		}
		d, err := cover(r.Context())
		if err != nil {
			signing.Respond(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		_, _ = w.Write(d)
	})
	return m
}
