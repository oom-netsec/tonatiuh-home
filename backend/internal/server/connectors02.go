package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"tonatiuh/backend/internal/reading"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/collector"
	"tonatiuh/backend/internal/connector"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/texts"
)

// 0.2, add a device: the core writes the read blocks to settings/connectors.json (without secrets); the secrets go to the
// collector, which stores them encrypted and reloads only that connector.

// testWait: the collector's test (30 s) plus a margin for the answer.
const testWait = 35 * time.Second

var muBlocks sync.Mutex // one change of blocks at a time (read, change, write)

func (s *Server) blocksPath() string {
	return filepath.Join(cmp.Or(s.c.Settings, s.c.Data), connector.BlocksFile)
}

func readingToken(id string) (connector.Token, error) {
	f, there := connector.From(id)
	if !there || !f.FromReading() {
		return f, fault.NotFound("There's no read connector with that name").T("error.connector.not_found")
	}
	return f, nil
}

// textKey of a connector id in the text keys. The speedtest connector's keys stay connector.*.speed (docs/glossary.md).
func textKey(n string) string {
	if n == "speedtest" {
		return "speed"
	}
	return strings.ToLower(strings.ReplaceAll(n, "-", "_"))
}

func (s *Server) ConnectorTypes(context.Context, api.ConnectorTypesRequestObject) (api.ConnectorTypesResponseObject, error) {
	r := api.ConnectorTypes200JSONResponse{}
	for _, f := range connector.List() {
		if !f.FromReading() {
			continue
		}
		x := api.ConnectorType{Id: f.ID, Version: f.Version, Sources: f.Sources, FactoryDefault: f.FactoryDefault(), ReachesInternet: f.InternetToExits(), Unknowns: f.NotKnows,
			Fields: []api.ConnectorField{}}
		x.Limit.ReadingKb, x.Limit.MinIntervalS = f.Limit.ReadingKb, f.Limit.MinS
		for _, q := range f.Recognizes {
			x.Recognizes = append(x.Recognizes, struct {
				Brand string `json:"brand"`
				Model string `json:"model"`
			}{Brand: q.Brand, Model: q.Model})
		}
		if x.Recognizes == nil {
			x.Recognizes = []struct {
				Brand string `json:"brand"`
				Model string `json:"model"`
			}{}
		}
		for _, c := range f.Fields() {
			k := connector.FieldKey(c.Name) // name is the technical key; what is shown is the label
			x.Fields = append(x.Fields, api.ConnectorField{Name: c.Name, Label: connector.Label(k), Type: api.ConnectorFieldType(c.Type), Optional: c.Optional,
				Texts: inAPI(texts.Texts{"label": texts.T(k)}), Items: itemsOf(c.Name, f.Items[c.Name], c.Type == "list")})
		}
		x.Secrets = make([]struct {
			Label    string     `json:"label"`
			Name     string     `json:"name"`
			Optional bool       `json:"optional"`
			Texts    *api.Texts `json:"texts,omitempty"`
		}, len(f.ReadingSecrets()))
		for i, c := range f.ReadingSecrets() {
			k := connector.SecretKey(c.Name)
			x.Secrets[i].Label, x.Secrets[i].Name, x.Secrets[i].Optional, x.Secrets[i].Texts = connector.Label(k), c.Name, c.Optional, inAPI(texts.Texts{"label": texts.T(k)})
		}
		t := texts.Texts{}
		for i := range f.NotKnows {
			t = t.Con(fmt.Sprint("unknowns.", i), texts.T("connector.unknowns."+textKey(f.ID)+"."+fmt.Sprint(i)))
		}
		x.Texts = inAPI(t)
		r = append(r, x)
	}
	return r, nil
}

// itemsOf a list field, as the contract declares them (nil for any other field).
func itemsOf(list string, it connector.Items, isList bool) *api.ConnectorItems {
	if !isList {
		return nil
	}
	type field struct {
		Reserved []string          `json:"reserved,omitempty"`
		Name     string            `json:"name"`
		Label    string            `json:"label"`
		Type     string            `json:"type"`
		Optional bool              `json:"optional"`
		Choices  []string          `json:"choices,omitempty"`
		Default  string            `json:"default,omitempty"`
		When     map[string]string `json:"when,omitempty"`
		Texts    *api.Texts        `json:"texts,omitempty"`
	}
	type secret struct {
		Name  string            `json:"name"`
		Label string            `json:"label"`
		When  map[string]string `json:"when,omitempty"`
		Texts *api.Texts        `json:"texts,omitempty"`
	}
	r := struct {
		Fields  []field  `json:"fields"`
		Secrets []secret `json:"secrets"`
	}{Fields: []field{}, Secrets: []secret{}}
	for _, c := range it.Fields {
		k := connector.ItemFieldKey(list, c.Name)
		x := field{nil, c.Name, connector.Label(k), c.Type, c.Optional, c.Choices, c.Default, c.When, inAPI(texts.Texts{"label": texts.T(k)})}
		if c.Type == "key" { // the one list, the contract's (VK5)
			x.Reserved = connector.ReservedKeys()
		}
		r.Fields = append(r.Fields, x)
	}
	for _, c := range it.Secrets {
		k := connector.ItemSecretKey(c.Name)
		r.Secrets = append(r.Secrets, secret{c.Name, connector.Label(k), c.When, inAPI(texts.Texts{"label": texts.T(k)})})
	}
	var x api.ConnectorItems // same shape: the generated one has anonymous structs
	j, _ := json.Marshal(r)
	_ = json.Unmarshal(j, &x)
	return &x
}

// blocks saved. The first time (no file) the ones in collector.json are migrated, only once and into the audit log; without the
// collector there's no knowing which they were and nothing is written (before writing a block, that is a 409).
func (s *Server) blocks(ctx context.Context) (map[string]connector.Block, error) {
	b, there, err := connector.ReadBlocks(s.blocksPath())
	if err != nil || there {
		return b, err
	}
	var h map[string]map[string]any
	c, end := context.WithTimeout(ctx, connectorsWait)
	defer end()
	if err := s.Collector.Request(c, "GET", "/connectors/legacy", nil, &h); err != nil {
		return nil, fault.Conflict("collector", "The collector isn't responding").T("error.collector.not_answering")
	}
	now := s.c.Now().UTC()
	var ids, outside []string
	for _, id := range slices.Sorted(maps.Keys(h)) {
		f, err := readingToken(id)
		if err != nil {
			continue
		}
		x := connector.Block{Fields: h[id], Changed: now, Who: "migration"}
		if err := f.Validate(h[id], nil); err != nil { // saved as is, marked: the collector doesn't set it up and its reload says failed
			x.Dropped = "It didn't pass the migration: " + fault.From(err).Message + "; set it again"
			outside = append(outside, id+" ("+fault.From(err).Message+")")
		} else {
			ids = append(ids, id)
		}
		b[id] = x
	}
	if err := connector.WriteBlocks(s.blocksPath(), b); err != nil {
		return nil, err
	}
	d := "from collector.json to settings/connectors.json: " + cmp.Or(strings.Join(ids, ", "), "none")
	if len(outside) > 0 {
		d += "; dropped: " + strings.Join(outside, ", ")
	}
	return b, s.Book.Append(ctx, auditlog.AuditEntry{Who: "core", Since: "core", What: "connectors migrated", OK: true, Detail: d})
}

// MigrateConnectors, at startup and until it can: the blocks in collector.json move to settings/connectors.json.
func (s *Server) MigrateConnectors(ctx context.Context) error {
	muBlocks.Lock()
	defer muBlocks.Unlock()
	_, err := s.blocks(ctx)
	return err
}

// collectorStates and the secrets set; without the collector, nothing (reload pending, secrets unknown).
func (s *Server) collectorStates(ctx context.Context) (map[string]collector.ConnectorState, bool) {
	var l []collector.ConnectorState
	c, end := context.WithTimeout(ctx, connectorsWait)
	defer end()
	if s.Collector.Request(c, "GET", "/connectors", nil, &l) != nil {
		return nil, false
	}
	r := map[string]collector.ConnectorState{}
	for _, e := range l {
		r[e.ID] = e
	}
	return r, true
}

func (s *Server) assigned(ctx context.Context) map[string]bool {
	var p map[string]bool
	c, end := context.WithTimeout(ctx, connectorsWait)
	defer end()
	if s.Collector.Request(c, "GET", "/connectors/secrets", nil, &p) != nil {
		return nil
	}
	return p
}

// reload: up_to_date if the collector set it up with the saved block (or, with no block, with none); failed if it couldn't with that one.
func reload(b *connector.Block, e collector.ConnectorState, there bool) api.Reload {
	r := api.Reload{State: "pending"}
	if b != nil {
		r.Changed = &b.Changed
	}
	if b != nil && b.Dropped != "" {
		r.State, r.Error = "failed", &b.Dropped
		return r
	}
	same := b == nil && e.Block == nil || b != nil && e.Block != nil && e.Block.Equal(b.Changed)
	if !there || !same || e.Armed == nil {
		return r
	}
	r.State, r.Armed = "up_to_date", e.Armed
	if e.Failed != "" {
		r.State, r.Error = "failed", &e.Failed
	}
	return r
}

func apiBlock(f connector.Token, b connector.Block, e collector.ConnectorState, there bool, assigned map[string]bool) api.ConnectorBlock {
	x := api.ConnectorBlock{Id: f.ID, Fields: b.Fields, Changed: b.Changed, Who: b.Who, Secrets: map[string]bool{}, Reload: reload(&b, e, there)}
	if x.Fields == nil {
		x.Fields = map[string]any{}
	}
	if assigned != nil {
		for _, c := range f.ReadingSecrets() {
			x.Secrets[c.Name] = assigned[c.Name]
		}
		for n, v := range assigned { // those of the other switches
			if f.SecretHas(n) {
				x.Secrets[n] = v
			}
		}
	}
	return x
}

func (s *Server) ConnectorBlocks(ctx context.Context, _ api.ConnectorBlocksRequestObject) (api.ConnectorBlocksResponseObject, error) {
	muBlocks.Lock()
	b, err := s.blocks(ctx)
	muBlocks.Unlock()
	if err != nil {
		b = map[string]connector.Block{} // not migrated yet: there are no blocks to show
	}
	states, there := s.collectorStates(ctx)
	p := s.assigned(ctx)
	r := api.ConnectorBlocks200JSONResponse{}
	for _, f := range connector.List() {
		if x, ok := b[f.ID]; ok {
			r = append(r, apiBlock(f, x, states[f.ID], there, p))
		}
	}
	return r, nil
}

// saveBlocks without half states: first connectors.json; then the secrets, and if the collector doesn't take them, the previous file
// comes back (409). If the file can't be written, the secrets aren't even sent.
func (s *Server) saveBlocks(ctx context.Context, newer, old map[string]connector.Block, sec map[string]*string) error {
	if err := connector.WriteBlocks(s.blocksPath(), newer); err != nil {
		return err
	}
	if err := s.sendSecrets(ctx, sec); err != nil {
		return errors.Join(err, connector.WriteBlocks(s.blocksPath(), old))
	}
	return nil
}

// sendSecrets to the collector; without it, 409 and nothing changes.
func (s *Server) sendSecrets(ctx context.Context, c map[string]*string) error {
	if len(c) == 0 {
		return nil
	}
	if err := s.Collector.Request(ctx, "PUT", "/connectors/secrets", c, nil); err != nil {
		return fault.Conflict("collector", "Couldn't save the password").T("error.collector.secret")
	}
	return nil
}

func noNull(m map[string]any) map[string]any {
	r := map[string]any{}
	for k, v := range m {
		if v != nil {
			r[k] = v
		}
	}
	return r
}

func (s *Server) SetConnectorBlock(ctx context.Context, q api.SetConnectorBlockRequestObject) (api.SetConnectorBlockResponseObject, error) {
	f, err := readingToken(q.Connector)
	if err != nil {
		return nil, err
	}
	var sec map[string]*string
	if q.Body.Secrets != nil {
		sec = *q.Body.Secrets
	}
	if err := f.Validate(q.Body.Fields, sec); err != nil {
		return nil, err
	}
	muBlocks.Lock()
	defer muBlocks.Unlock()
	b, err := s.blocks(ctx)
	if err != nil {
		return nil, err
	}
	a := s.actor(ctx)
	x := connector.Block{Fields: noNull(q.Body.Fields), Changed: s.c.Now().UTC(), Who: a.Who}
	for id, o := range b { // a key once among every connector's lists: both would read as sw-<key> (VK4, VC5)
		if t, _ := connector.From(id); id != f.ID {
			for _, k := range f.KeysOf(x.Fields) {
				if slices.Contains(t.KeysOf(o.Fields), k) {
					return nil, fault.Invalid("key_used", "The key %s is already %s's", k, id).T("error.connector.key_used", "key", k, "connector", id)
				}
			}
		}
	}
	if sec == nil {
		sec = map[string]*string{}
	}
	for _, n := range f.StaleItemSecrets(b[f.ID].Fields, x.Fields) { // a row gone, or its key now going elsewhere: its saved secrets go (VK3)
		if _, typed := sec[n]; !typed {
			sec[n] = nil
		}
	}
	old := maps.Clone(b)
	b[f.ID] = x
	if err := s.saveBlocks(ctx, b, old, sec); err != nil {
		return nil, err
	}
	var d []string // names only
	for _, n := range slices.Sorted(maps.Keys(x.Fields)) {
		d = append(d, n)
	}
	for _, n := range slices.Sorted(maps.Keys(sec)) {
		if sec[n] == nil {
			d = append(d, n+" removed")
		} else {
			d = append(d, n+" set")
		}
	}
	id := f.ID
	if err := s.Book.Append(ctx, auditlog.AuditEntry{Who: a.Who, Since: a.Since, What: "connector block", Object: &id, OK: true, Detail: strings.Join(d, ", ")}); err != nil {
		return nil, err
	}
	states, there := s.collectorStates(ctx)
	return api.SetConnectorBlock200JSONResponse(apiBlock(f, x, states[f.ID], there, s.assigned(ctx))), nil
}

// RemoveConnectorBlock with its secrets, except those used by another connector that still has a block (MQTT of pc and agent).
func (s *Server) RemoveConnectorBlock(ctx context.Context, q api.RemoveConnectorBlockRequestObject) (api.RemoveConnectorBlockResponseObject, error) {
	f, err := readingToken(q.Connector)
	if err != nil {
		return nil, err
	}
	muBlocks.Lock()
	defer muBlocks.Unlock()
	b, err := s.blocks(ctx)
	if err != nil {
		return nil, err
	}
	if _, there := b[f.ID]; !there {
		return api.RemoveConnectorBlock204Response{}, nil
	}
	old := maps.Clone(b)
	remove := map[string]*string{}
	for _, n := range f.StaleItemSecrets(b[f.ID].Fields, nil) { // every row's own secrets too (VK3)
		remove[n] = nil
	}
	delete(b, f.ID)
	for _, c := range f.ReadingSecrets() {
		used := false
		for id := range b {
			if o, _ := connector.From(id); o.SecretHas(c.Name) {
				used = true
			}
		}
		if !used {
			remove[c.Name] = nil
		}
	}
	if err := s.saveBlocks(ctx, b, old, remove); err != nil {
		return nil, err
	}
	s.LiveHub.ForgetController(f.ID) // its last reading no longer shows as current (VK6)
	a, id := s.actor(ctx), f.ID
	return api.RemoveConnectorBlock204Response{}, s.Book.Append(ctx, auditlog.AuditEntry{Who: a.Who, Since: a.Since, What: "remove connector block", Object: &id, OK: true})
}

func (s *Server) TestConnector(ctx context.Context, q api.TestConnectorRequestObject) (api.TestConnectorResponseObject, error) {
	f, err := readingToken(q.Connector)
	if err != nil {
		return nil, err
	}
	var sec map[string]*string
	if q.Body.Secrets != nil {
		sec = *q.Body.Secrets
	}
	if err := f.Validate(q.Body.Fields, sec); err != nil {
		return nil, err
	}
	if sec, err = s.testSecrets(ctx, f, q.Body.Fields, sec); err != nil {
		return nil, err
	}
	c, end := context.WithTimeout(ctx, testWait)
	defer end()
	var p collector.Test
	if err := s.Collector.Request(c, "POST", "/connectors/"+f.ID+"/test", map[string]any{"fields": noNull(q.Body.Fields), "secrets": sec}, &p); err != nil {
		return nil, noCollector(err)
	}
	r := api.TestConnector200JSONResponse{Ok: p.OK, DurationMs: p.DurationMs, Error: p.Error}
	r.Read = make([]struct {
		Count   *int    `json:"count"`
		Source  string  `json:"source"`
		Version *string `json:"version"`
	}, len(p.Read))
	for i, l := range p.Read {
		r.Read[i].Count, r.Read[i].Source, r.Read[i].Version = l.Count, l.Source, l.Version
	}
	if p.Time {
		r.Texts = inAPI(texts.Texts{"error": texts.T("error.connector.test_timeout")})
	}
	if plainHTTP(f, q.Body.Fields) { // the login already went over it, whatever the result (VC4)
		r.Unknowns = &[]api.ConnectorTestUnknowns{"http_clear_text"}
	}
	return r, nil
}

// plainHTTP: a router or controller connector whose address is http://: its login and what it reads travel unencrypted.
func plainHTTP(f connector.Token, fields map[string]any) bool {
	if !slices.Contains(reading.Controllers, f.ID) {
		return false
	}
	for _, c := range f.Fields() {
		if u, ok := fields[c.Name].(string); ok && c.Type == "url" && strings.HasPrefix(strings.ToLower(u), "http:") {
			return true
		}
	}
	return false
}

// testSecrets: with the saved block's destination, the ones that don't come are taken from what is saved. With another destination,
// never: the required ones have to come (otherwise 400 without opening anything) and the other saved ones are sent null, so the
// collector doesn't use them. That way a test can't carry the saved passwords to another device.
func (s *Server) testSecrets(ctx context.Context, f connector.Token, fields map[string]any, sec map[string]*string) (map[string]*string, error) {
	b, _, _ := connector.ReadBlocks(s.blocksPath())
	g, there := b[f.ID]
	r := maps.Clone(sec)
	if r == nil {
		r = map[string]*string{}
	}
	// a list's rows are judged one by one (VK8): untouched rows lend their saved secrets; a new row, or one whose key goes elsewhere,
	// has to bring its own, and the saved ones of a changed row are not sent
	var lacking []string
	for _, n := range f.NeededItemSecrets(g.Fields, fields) {
		if _, comes := r[n]; !comes {
			lacking = append(lacking, n)
		}
	}
	for _, n := range f.StaleItemSecrets(g.Fields, fields) {
		if _, comes := r[n]; !comes {
			r[n] = nil
		}
	}
	if there && f.SameDestination(g.Fields, fields) {
		if len(lacking) > 0 {
			l := strings.Join(lacking, ", ")
			return nil, fault.Invalid("other_destination", "With a different destination, type its secrets to test (%s): saved ones only go where they already went", l).
				T("error.connector.other_destination", "secrets", l)
		}
		return r, nil
	}
	for _, x := range f.ReadingSecrets() {
		if _, comes := r[x.Name]; !comes {
			if !x.Optional {
				lacking = append(lacking, x.Name)
			}
			r[x.Name] = nil
		}
	}
	if len(lacking) > 0 {
		l := strings.Join(lacking, ", ")
		return nil, fault.Invalid("other_destination", "With a different destination, type its secrets to test (%s): saved ones only go where they already went", l).
			T("error.connector.other_destination", "secrets", l)
	}
	for n := range s.assigned(ctx) { // whole destination changed: no saved one of its rows goes either
		if _, comes := r[n]; !comes && f.SecretHas(n) {
			r[n] = nil
		}
	}
	return r, nil
}
