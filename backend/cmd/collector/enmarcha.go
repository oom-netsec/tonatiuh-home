package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/bootstrap"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/logging"
	"tonatiuh/backend/internal/modules/cisco"
	"tonatiuh/backend/internal/modules/home"
)

// running: the connectors in operation (0.2). Each round (review) rereads settings/connectors.json, the saved secrets and the answer
// about the speed test, and rebuilds only the connector whose configuration changed; the others keep reading without noticing.
type running struct {
	log    *slog.Logger
	base   map[string]any // collector.json
	c0     config
	file   map[string]logging.Secret // the installation's secrets file (or the one from before 0.2)
	saved  collector.Saved
	store  home.Store
	engine *collector.Engine
	blocks string // settings/connectors.json; empty without a settings folder

	hung atomic.Int32 // test readings still alive (a module that does not honour ctx)

	mu         sync.Mutex
	states     map[string]collector.ConnectorState
	signatures map[string]string
	ewc        *cisco.EWC
	cover      func(context.Context) ([]byte, error)
}

func newInRunning(log *slog.Logger, rpath string, file map[string]logging.Secret, m *collector.Engine) (*running, error) {
	v := &running{log: log, file: file, engine: m, states: map[string]collector.ConnectorState{}, signatures: map[string]string{}}
	if err := bootstrap.ReadConfig(rpath, &v.c0); err != nil {
		return nil, err
	}
	d, _ := os.ReadFile(rpath)
	if err := json.Unmarshal(d, &v.base); err != nil {
		return nil, err
	}
	v.store, v.saved = home.Store{Folder: v.c0.Store}, collector.Saved{Folder: v.c0.Store}
	if v.c0.Settings != "" {
		v.blocks = filepath.Join(filepath.Dir(v.c0.Settings), connector.BlocksFile)
	}
	return v, nil
}

func (v *running) readBlocks() (map[string]connector.Block, bool, error) {
	if v.blocks == "" {
		return map[string]connector.Block{}, false, nil
	}
	return connector.ReadBlocks(v.blocks)
}

// configOf a connector: collector.json with its block on top (migrated) and, as a map, for the hash.
func (v *running) configOf(f connector.Token, fields map[string]any, migrated bool) (config, map[string]any) {
	m := f.Mix(v.base, fields, migrated)
	var c config
	j, _ := json.Marshal(m)
	_ = json.Unmarshal(j, &c)
	return c, m
}

// review and rebuild what changed. A half-written file or a secret that can't be decrypted turns nothing off: what was there stays.
func (v *running) review() {
	blocks, migrated, err := v.readBlocks()
	if err != nil {
		v.log.Warn("the connector blocks can't be read: what was there stays", "error", err)
		return
	}
	s, err := v.saved.Merge(v.file)
	if err != nil {
		v.log.Warn("the saved secrets can't be read: what was there stays", "error", err)
		return
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, id := range order {
		f, _ := connector.From(id)
		var fields map[string]any
		var changed *time.Time
		if b, there := blocks[id]; there && b.Dropped == "" { // one dropped during migration is not built
			fields, changed = b.Fields, &b.Changed
			if fields == nil {
				fields = map[string]any{}
			}
		}
		if id == "tapo" { // builds the module of all the cameras
			fields, changed = camerasOf(blocks)
		}
		c, m := v.configOf(f, fields, migrated)
		h := sha256.New()
		_ = json.NewEncoder(h).Encode([]any{f.Its(m), changed, v.signatures[share[id]]})
		for _, n := range slices.Sorted(maps.Keys(s)) {
			if f.SecretHas(n) {
				fmt.Fprintf(h, "%s=%s\n", n, s[n].Value())
			}
		}
		if id == "speedtest" {
			si, said := saidSpeed(c)
			fmt.Fprint(h, si, said)
		}
		signing := hex.EncodeToString(h.Sum(nil))
		if signing == v.signatures[id] {
			continue
		}
		var x exits
		mods, e := buildOne(v.log, id, c, s, v.store, &x, v.states)
		if builders[id].build != nil && !v.engine.Build(id, mods) {
			return // the engine is not running yet: next round
		}
		now := time.Now().UTC()
		e.Block, e.Armed = changed, &now
		switch id {
		case "cisco-ewc":
			v.ewc = x.ewc
		case "bambu":
			v.cover = x.cover
		}
		v.states[id], v.signatures[id] = e, signing
	}
}

// States in contract order, with each one's largest delivery.
func (v *running) States() []collector.ConnectorState {
	v.mu.Lock()
	defer v.mu.Unlock()
	var r []collector.ConnectorState
	for _, id := range order {
		e, there := v.states[id]
		if !there {
			continue
		}
		if k, ok := v.engine.LargestKb(id); ok {
			d, _ := v.engine.LargestSince(id)
			e.LargestKb, e.LargestKbSince = &k, &d
		}
		r = append(r, e)
	}
	return r
}

func (v *running) Set() map[string]bool {
	s, err := v.saved.Merge(v.file)
	r := map[string]bool{}
	if err != nil {
		return r
	}
	for n, x := range s {
		if x.Value() != "" {
			r[n] = true
		}
	}
	return r
}

func (v *running) ChangeSecrets(c map[string]*string) error { return v.saved.Change(c) }

func (v *running) Legacy() map[string]map[string]any { return connector.Legacy(v.base) }

func (v *running) configEWC(ctx context.Context) ([]byte, error) {
	v.mu.Lock()
	e := v.ewc
	v.mu.Unlock()
	if e == nil {
		return nil, errNoEWC
	}
	return e.Config(ctx)
}

var errNoEWC = fault.NotAvailable("collector", "The EWC isn't configured").T("error.collector.ewc")

func (v *running) fetchCover(ctx context.Context) ([]byte, error) {
	v.mu.Lock()
	p := v.cover
	v.mu.Unlock()
	if p == nil {
		return nil, errNoCover
	}
	return p(ctx)
}

var errNoCover = fault.NotAvailable("bambu", "The 3D printer isn't configured").T("error.bambu.not_configured")

// testWait: the longest a block test may take.
var testWait = 30 * time.Second

// RunTest tests a reading with the proposed block, saving nothing: the secrets not given are the saved ones. What it says never
// carries a secret (like a connector's error).
func (v *running) RunTest(ctx context.Context, id string, fields map[string]any, secrets map[string]*string) (p collector.Test) {
	start := time.Now()
	p.Read = []collector.Read{}
	defer func() { p.DurationMs = int(time.Since(start) / time.Millisecond) }()
	bad := func(m string) collector.Test { // as a batch's error: never a device's whole message (audit 0.4, C2)
		if r := []rune(m); len(r) > 300 {
			m = string(r[:300]) + "…"
		}
		p.Error = &m
		return p
	}
	if v.hung.Load() > 0 { // a reading that ignored the limit is still alive: no other one is launched on top
		return bad("a previous test is still hung: wait for it to finish")
	}
	f, there := connector.From(id)
	if !there || !f.FromReading() {
		return bad("there is no reading connector with that name")
	}
	s, err := v.saved.Merge(v.file)
	if err != nil {
		return bad("the saved secrets can't be read")
	}
	for n, x := range secrets {
		if x == nil {
			delete(s, n)
		} else {
			s[n] = logging.Secret(*x)
		}
	}
	if fields == nil {
		fields = map[string]any{}
	}
	c, m := v.configOf(f, fields, true)
	assigned := map[string]bool{}
	for n, x := range s {
		assigned[n] = x.Value() != ""
	}
	if missing := f.Missing(m, assigned); len(missing) > 0 {
		return bad(lacking(missing))
	}
	who := id
	if builders[id].build == nil {
		who = share[id]
	}
	a := builders[who]
	if !a.present(c) {
		return bad("with this block it stays off")
	}
	var x exits
	mods, err := buildSafe(a, v.log, c, s, v.store, &x)
	if err != nil {
		return bad(err.Error())
	}
	ctx, end := context.WithTimeout(ctx, testWait)
	defer end()
	views := map[string]bool{}
	for _, mod := range mods {
		if views[mod.Source] {
			continue
		}
		views[mod.Source] = true
		data, err := v.readA(ctx, mod)
		if ctx.Err() != nil {
			p.Time = true
			return bad("The test took longer than 30 s")
		}
		if err != nil {
			return bad(err.Error())
		}
		j, _ := json.Marshal(data)
		if f.Limit.ReadingKb > 0 && len(j) > f.Limit.ReadingKb*1024 {
			return bad(fmt.Sprintf("reading of %d KB, limit %d", (len(j)+1023)/1024, f.Limit.ReadingKb))
		}
		n, view := count(data)
		p.Read = append(p.Read, collector.Read{Source: mod.Source, Count: n, Version: view})
	}
	p.OK = true
	return p
}

// readA reads a module once: Read, or Run until its first delivery. A panic is an error; if it hangs, ctx cuts it.
func (v *running) readA(ctx context.Context, m collector.Module) (any, error) {
	type wasRead struct {
		data any
		err  error
	}
	r, done := make(chan wasRead, 1), make(chan struct{})
	ctx, end := context.WithCancel(ctx)
	defer end()
	v.hung.Add(1)
	go func() {
		defer close(done)
		defer v.hung.Add(-1)
		defer func() {
			if x := recover(); x != nil {
				select { // it may already have delivered
				case r <- wasRead{err: fmt.Errorf("internal module error: %v", x)}:
				default:
				}
			}
		}()
		if m.Read != nil {
			d, err := m.Read(ctx, v.engine.Orders())
			r <- wasRead{d, err}
			return
		}
		var one sync.Once
		err := m.Run(ctx, v.engine.Orders, func(d any, err error) { one.Do(func() { r <- wasRead{d, err} }) })
		one.Do(func() { r <- wasRead{nil, err} })
	}()
	select {
	case x := <-r:
		// it delivered: told to stop, it is done once it returns. Waiting a moment for that keeps «hung» for one that really
		// ignores its context; without it, the next test found this one's counter still up and was refused (seen under load).
		end()
		select {
		case <-done:
		case <-time.After(stopGrace):
		}
		return x.data, x.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// stopGrace: how long a module that delivered gets to return once told to stop.
const stopGrace = 2 * time.Second

// count what was read: if it is a list, how many; if it is an object, its longest list. version: the one the object gives (version or firmware).
// shortcut: each source has its own shape and this guesses; if a test needs to say something precise, the module should say it.
func count(data any) (n *int, version *string) {
	var x any
	j, _ := json.Marshal(data)
	_ = json.Unmarshal(j, &x)
	switch v := x.(type) {
	case []any:
		k := len(v)
		return &k, nil
	case map[string]any:
		for _, c := range []string{"version", "firmware"} {
			if s, ok := v[c].(string); ok && s != "" {
				version = &s
				break
			}
		}
		for _, y := range v {
			if l, ok := y.([]any); ok && (n == nil || len(l) > *n) {
				k := len(l)
				n = &k
			}
		}
	}
	return n, version
}

// camerasOf: the block the camera module is built with: the cameraSources of every camera connector with a block (tapo and
// dahua ask for it; onvif and rtsp have no fields) and the most recent change. With none, nil: no block.
func camerasOf(blocks map[string]connector.Block) (map[string]any, *time.Time) {
	var fields map[string]any
	var changed *time.Time
	for _, id := range []string{"tapo", "dahua", "onvif", "rtsp"} {
		b, there := blocks[id]
		if !there || b.Dropped != "" {
			continue
		}
		if fields == nil {
			fields = map[string]any{}
		}
		if changed == nil || b.Changed.After(*changed) {
			c := b.Changed
			changed = &c
		}
		if f, ok := b.Fields["cameraSources"].(map[string]any); ok {
			all, _ := fields["cameraSources"].(map[string]any)
			if all == nil {
				all = map[string]any{}
				fields["cameraSources"] = all
			}
			for k, v := range f {
				all[k] = v
			}
		}
	}
	return fields, changed
}
