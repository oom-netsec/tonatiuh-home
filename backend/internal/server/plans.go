package server

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/actions"
	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/backups"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/templates"
	"tonatiuh/backend/internal/texts"
)

const (
	oldSnapshot      = 5 * time.Minute  // an older one doesn't say how the port is
	fingerprintLasts = 15 * time.Minute // how long a dry run is remembered, to apply exactly that
	maxFingerprints  = 64
	records          = 2 * time.Minute // how long it takes for what a plan wrote to show in the readings
)

// dryRun as computed. The switch has the last word: the executor reads each thing again before writing.
type dryRun struct {
	port, template, fingerprint, backup string
	now                                 bool
	wasRead                             time.Time
	steps                               []templates.Step
	copy, reverse                       []string
	cuts                                bool
	waitS                               int
	neighbor                            *orders.Neighbor
	when                                time.Time
	config                              // what it was computed with
}

// config of a port, with its lines masked for display.
type config struct{ blk, globals, cappedCount []string }

func fromConfig(c backups.Raw, port string) (r config) {
	r.blk, r.globals, _ = c.FromPort(port)
	r.cappedCount = c.PortCapped(port)
	return r
}

func (c config) capped(l string) string {
	if i := slices.Index(c.blk, l); i >= 0 && i < len(c.cappedCount) {
		return c.cappedCount[i]
	}
	return "…"
}

// dryRuns: recent dry runs, by fingerprint.
type dryRuns struct {
	mu sync.Mutex
	m  map[string]dryRun
}

func (l *dryRuns) set(x dryRun) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.m == nil || len(l.m) >= maxFingerprints {
		l.m = map[string]dryRun{}
	}
	l.m[x.fingerprint] = x
}

func (l *dryRuns) take(fingerprint string, now time.Time) (dryRun, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	x, there := l.m[fingerprint]
	return x, there && now.Sub(x.when) < fingerprintLasts
}

func (s *Server) livePort(name string) (reading.Port, error) {
	f := s.LiveHub.Snapshot()
	if f.Switch == nil || s.c.Now().Sub(f.ReadSwitch) > oldSnapshot {
		return reading.Port{}, noData("from the switch", "error.no_data.switch")
	}
	for _, p := range f.Ports() {
		if p.Port == name {
			return p, nil
		}
	}
	return reading.Port{}, fault.NotFound("That port doesn't exist").T("error.network.port")
}

func forbidden(port string) bool { return slices.Contains(templates.All.Forbidden, port) }

// unknownSets says why a template can't be applied to a port; nil if it can.
func (s *Server) unknownSets(id string, p reading.Port, c config) *fault.Failed {
	if forbidden(p.Port) {
		return fault.Forbidden("port", "Templates are not applied on this port").T("port_plan.reason.forbidden")
	}
	if id == "ap" && p.PoE == nil {
		return fault.Forbidden("poe", "This port does not supply power").T("action.not_applicable.no_poe")
	}
	if id == "pc" && p.Trunk {
		return fault.Forbidden("trunk", "It is a trunk: its access VLAN does not apply").T("action.not_applicable.trunk")
	}
	if l := templates.Unknown(c.blk); l != "" {
		l = strings.TrimSpace(c.capped(l))
		return fault.Forbidden("not_recognized", "Port with configuration I do not recognize: %s", l).T("error.plan.not_recognized", "line", l)
	}
	rule := s.Actions.Protected()[p.Port]
	for _, r := range templates.All.Templates[id].Lines {
		if r.Cuts && (slices.Contains(rule.Blocks, "poe_off") || slices.Contains(rule.Blocks, "poe_restart")) { // even if pasted by hand: it may cut what was protected
			return fault.Forbidden("protected", "The port is protected: %s", rule.Warning).T("port_plan.reason.protected", "warning", rule.Warning)
		}
		// reverting it can't touch anything protected either
		if slices.Contains(rule.Blocks, r.Via) || slices.Contains(rule.Blocks, orders.Reverse(r.Via, map[string]string{"on": "off"}[r.Via])) {
			return fault.Forbidden("protected", "The port is protected: %s", rule.Warning).T("port_plan.reason.protected", "warning", rule.Warning)
		}
	}
	return nil
}

// PortTemplates: the templates that can be applied, and the last one applied.
func (s *Server) PortTemplates(ctx context.Context, q api.PortTemplatesRequestObject) (api.PortTemplatesResponseObject, error) {
	keyName, err := s.switchKey(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	if keyName != main {
		return s.templatesWithoutWrite(keyName, q.Port, s.writes(keyName))
	}
	p, err := s.livePort(q.Port)
	if err != nil {
		return nil, err
	}
	r := api.PortTemplates200JSONResponse{Templates: []api.PortTemplate{}}
	c, err := s.Backups.Config(ctx, "switch", false, "")
	if err != nil {
		return nil, err
	}
	cf := fromConfig(c, p.Port)
	for _, id := range templates.IDs {
		fields := []map[string]any{}
		for _, v := range templates.All.Templates[id].Variables {
			if v == "vlan" {
				var today *string
				if p.VLAN != nil {
					today = text(strconv.Itoa(*p.VLAN))
				}
				vlans := append([]int{}, s.LiveHub.Snapshot().Switch.VLANs...)
				fields = append(fields, map[string]any{"id": v, "type": "vlan", "today": today, "options": vlans})
				continue
			}
			d := templates.All.Variables.Description
			fields = append(fields, map[string]any{"id": v, "type": "string", "today": text(p.Description), "max": d.Max, "pattern": d.Pattern})
		}
		name, tt := templates.TemplateName(id)
		t := texts.Texts{"name": tt}
		var reason *string
		if f := s.unknownSets(id, p, cf); f != nil {
			reason, t["whyNot"] = &f.Message, *f.Text
		}
		x, err := pass[api.PortTemplate](map[string]any{"id": id, "name": name, "fields": fields, "whyNot": reason, "texts": inAPI(t)})
		if err != nil {
			return nil, err
		}
		r.Templates = append(r.Templates, x)
	}
	last, err := s.Actions.PlanOf(ctx, p.Port)
	if err != nil {
		return nil, err
	}
	if last != nil {
		x, err := s.Plan(*last)
		if err != nil {
			return nil, err
		}
		r.Last = &x
	}
	return r, nil
}

// templatesWithoutWrite: the templates of a switch that isn't written to (batch A), with what is there today and why not.
func (s *Server) templatesWithoutWrite(keyName, port string, writes bool) (api.PortTemplatesResponseObject, error) {
	reason, t := "This switch is read-only: the executor is not set up to write to it", texts.T("action.why_not.no_write_access")
	if writes {
		reason, t = "On “"+keyName+"” there are no port plans for now: only on the main switch", texts.T("error.switch.actions_only", "key", keyName)
	}
	d, _ := s.LiveHub.Snapshot().FromSwitch(keyName)
	if d == nil {
		return nil, noData("from the switch", "error.no_data.switch")
	}
	i := slices.IndexFunc(d.Ports, func(p reading.Port) bool { return p.Port == port })
	if i < 0 {
		return nil, fault.NotFound("That port doesn't exist").T("error.network.port")
	}
	p := d.Ports[i]
	r := api.PortTemplates200JSONResponse{Templates: []api.PortTemplate{}}
	for _, id := range templates.IDs {
		fields := []map[string]any{}
		for _, v := range templates.All.Templates[id].Variables {
			if v == "vlan" {
				var today *string
				if p.VLAN != nil {
					today = text(strconv.Itoa(*p.VLAN))
				}
				fields = append(fields, map[string]any{"id": v, "type": "vlan", "today": today, "options": append([]int{}, d.VLANs...)})
				continue
			}
			dd := templates.All.Variables.Description
			fields = append(fields, map[string]any{"id": v, "type": "string", "today": text(p.Description), "max": dd.Max, "pattern": dd.Pattern})
		}
		name, tt := templates.TemplateName(id)
		x, err := pass[api.PortTemplate](map[string]any{"id": id, "name": name, "fields": fields, "whyNot": reason,
			"texts": inAPI(texts.Texts{"name": tt, "whyNot": t})})
		if err != nil {
			return nil, err
		}
		r.Templates = append(r.Templates, x)
	}
	return r, nil
}

func variable(field string) error {
	return fault.Invalid("variable", "“%s” is missing or not valid", field).T("error.plan.variable", "field", field)
}

// simulate with the configuration of the last backup, the current one (read) or the same one as another dry run (from). Everything else, always with the current snapshot.
func (s *Server) simulate(ctx context.Context, port, id string, description *string, vlan *int, read bool, de *dryRun, who string) (dryRun, error) {
	m := dryRun{port: port, template: id, now: read, when: s.c.Now()}
	if forbidden(port) {
		return m, fault.Forbidden("port", "Templates are not applied on %s", port).T("error.plan.port", "port", port)
	}
	p, err := s.livePort(port)
	if err != nil {
		return m, err
	}
	v := templates.Values{Description: o(description, p.Description), VLAN: templates.All.Variables.VLAN.Default}
	if !templates.ValidDescription(v.Description) {
		return m, variable("description")
	}
	if slices.Contains(templates.All.Templates[id].Variables, "vlan") {
		if p.VLAN != nil {
			v.VLAN = *p.VLAN // unless another is given, today's
		}
		if v.VLAN = o(vlan, v.VLAN); !slices.Contains(s.LiveHub.Snapshot().Switch.VLANs, v.VLAN) {
			return m, variable("vlan")
		}
	}
	if f := s.unknownSets(id, p, config{}); f != nil {
		return m, f
	}
	if de == nil {
		c, err := s.Backups.Config(ctx, "switch", read, who)
		if err != nil {
			return m, err
		}
		if len(c.Lines) == 0 {
			return m, fault.Conflict("no_config", "There is no saved switch configuration: read the current one").T("error.plan.no_config")
		}
		if _, _, there := c.FromPort(port); !there {
			return m, fault.Conflict("no_port", "%s is not in that configuration", port).T("error.plan.no_port", "port", port)
		}
		m.backup, m.wasRead, m.config = c.ID, c.Taken, fromConfig(c, port)
		if p, err = s.livePort(port); err != nil { // reading takes a while: what is there now
			return m, err
		}
	} else {
		m.now, m.backup, m.wasRead, m.config = de.now, de.backup, de.wasRead, de.config
	}
	if f := s.unknownSets(id, p, m.config); f != nil {
		return m, f
	}
	m.steps = templates.Simulate(id, v, templates.Config{Block: m.blk, General: m.globals},
		templates.Today{VLANs: s.LiveHub.Snapshot().Switch.VLANs, Description: p.Description, VLAN: p.VLAN, Off: p.State == "off", PoE: p.PoE != nil, PoEOff: p.PoE != nil && p.PoE.State == "off"})
	m.copy, m.reverse = templates.Copy(port, m.steps)
	m.neighbor = s.neighbor(p, v.VLAN)
	for _, x := range m.steps {
		if x.State == templates.AlreadyIs || x.ID == "on" {
			continue
		}
		if m.neighbor == nil || (x.Manual || x.Action == "description") && !x.Cuts {
			continue
		}
		m.cuts = true
		m.waitS = max(m.waitS, templates.All.Waits.Neighbor)
		if x.Cuts {
			m.waitS = templates.All.Waits.WithPoE
		}
	}
	m.fingerprint = templates.Fingerprint(port, id, m.steps, m.neighbor, m.cuts, m.waitS)
	return m, nil
}

// neighbor: what is behind the port and how to recognize it. Nil if there is no link. MACs are only seen on VLAN 1.
func (s *Server) neighbor(p reading.Port, vlan int) *orders.Neighbor {
	if p.State != "up" {
		return nil
	}
	if p.Neighbor != nil && p.Neighbor.Name != "" {
		return &orders.Neighbor{Type: "cdp", Name: p.Neighbor.Name}
	}
	if vlan == 1 && len(p.MACs) > 0 {
		inv := s.Inventory.Snapshot()
		mac := p.MACs[0].MAC
		for _, m := range p.MACs {
			if inv.FromMAC(m.MAC) != nil {
				mac = m.MAC
				break
			}
		}
		return &orders.Neighbor{Type: "mac", Name: o(text(inv.Name(mac)), mac), MAC: mac}
	}
	return &orders.Neighbor{Type: "link", Name: o(text(p.Description), p.Port)}
}

func apiNeighbor(v *orders.Neighbor) map[string]any {
	if v == nil {
		return nil
	}
	return map[string]any{"type": v.Type, "name": v.Name}
}

func (s *Server) noticesOf(m dryRun) (l []string, tt texts.Texts) {
	tt = texts.Texts{}
	set := func(t string, x texts.Text) { tt["notices."+strconv.Itoa(len(l))] = x; l = append(l, t) }
	if n := int(s.c.Now().Sub(m.wasRead) / (24 * time.Hour)); !m.now && n >= 1 {
		t := fmt.Sprintf("The configuration is %d days old: it may not be the current one", n)
		if n == 1 {
			t = "The configuration is 1 day old: it may not be the current one"
		}
		set(t, texts.T("port_plan.warning.old", "n", n))
	}
	changes := func(f func(templates.Step) bool) bool {
		return slices.ContainsFunc(m.steps, func(p templates.Step) bool { return p.State != templates.AlreadyIs && f(p) })
	}
	if m.neighbor == nil {
		set("Nothing is connected: only what was written is verified", texts.T("port_plan.warning.no_neighbor"))
	} else if m.cuts {
		set(fmt.Sprintf("%s is there: it waits up to %d s for it to come back; otherwise everything is undone", m.neighbor.Name, m.waitS), texts.T("port_plan.warning.neighbor", "neighbor", m.neighbor.Name, "n", m.waitS))
		set("The port goes down for a moment", texts.T("port_plan.warning.cuts"))
		if changes(func(p templates.Step) bool { return p.Cuts }) {
			set("It may cut power to whatever is connected: on this switch it is not known", texts.T("port_plan.warning.power"))
		}
	}
	if changes(func(p templates.Step) bool { return p.Manual && p.Doubt }) {
		set("Some commands are from memory: check them with “?” before pasting", texts.T("port_plan.warning.check"))
	}
	if changes(func(p templates.Step) bool { return p.ID == "on" }) {
		set("Turning it on is separate, after verifying what you pasted", texts.T("port_plan.warning.enable_separately"))
	}
	set("It is not saved on the switch: saving is separate", texts.T("port_plan.warning.unsaved"))
	return l, tt
}

// DryRun changes nothing.
func (s *Server) DryRun(ctx context.Context, q api.DryRunRequestObject) (api.DryRunResponseObject, error) {
	if err := s.actionsOnly(q.Params.Switch); err != nil {
		return nil, err
	}
	p := de(ctx)
	read := o(q.Params.Read, false)
	if read && p.ses.Role != sessions.Admin { // it writes to the switch (the copy) and opens TFTP
		return nil, fault.Forbidden("no_permission", "Only an administrator can request the device's configuration; compare stored backups instead").T("error.backup.admin_only")
	}
	if read {
		s.Backups.Forget("switch") // what will be applied is decided with the current state, not the one from a moment ago
	}
	m, err := s.simulate(ctx, q.Port, string(q.Params.Template), q.Params.Description, q.Params.Vlan, read, nil, p.ses.User)
	if err != nil {
		return nil, err
	}
	var fingerprint *string // with a backup it is only a look; applying needs what is read now
	if m.now {
		s.dryRuns.set(m)
		fingerprint = &m.fingerprint
	}
	rs := []map[string]any{}
	for _, x := range m.steps {
		r := line(x)
		r["state"] = x.State
		t := r["texts"].(texts.Texts)
		reason, tm := templates.Said(x.Reason)
		if reason != "" {
			t["reason"] = tm
		}
		r["reason"], r["texts"] = text(reason), inAPI(t)
		rs = append(rs, r)
	}
	av, tt := s.noticesOf(m)
	origin := "backup"
	if m.now {
		origin = "now"
	}
	return pass[api.DryRun200JSONResponse](map[string]any{"port": m.port, "template": m.template, "fingerprint": fingerprint, "origin": origin, "backup": text(m.backup), "read": notZero(m.wasRead), "lines": rs,
		"copy": m.copy, "reverse": m.reverse, "cuts": m.cuts, "waitS": m.waitS, "neighbor": apiNeighbor(m.neighbor), "notices": av, "texts": inAPI(tt)})
}

func line(x templates.Step) map[string]any {
	what, t := templates.Name(x.ID)
	ago := "tonatiuh"
	if x.Manual {
		ago = "manual"
	}
	return map[string]any{"id": x.ID, "doneBy": ago, "what": what, "command": x.Command, "before": x.Before, "after": x.Command, "texts": texts.Texts{"what": t}}
}

// ── plans ───────────────────────────────────────────────────────────────────

func runs() *fault.Failed {
	return fault.Conflict("cannot", "The plan is still running").T("port_plan.reason.running")
}

func undone() *fault.Failed {
	return fault.Conflict("cannot", "The plan was undone").T("port_plan.reason.undone")
}

func noResolve() *fault.Failed {
	return fault.Conflict("cannot", "Undo it or accept it first").T("port_plan.reason.unresolved")
}

func closed() *fault.Failed {
	return fault.Conflict("cannot", "It was already accepted").T("port_plan.reason.closed")
}

func afterChange() *fault.Failed {
	return fault.Conflict("change", "The port changed afterwards").T("port_plan.reason.change")
}

// canCheck, canOn and canUndo: nil if it can.
func canCheck(p actions.Plan) *fault.Failed {
	switch {
	case p.Phase == orders.InProgress:
		return runs()
	case p.Closed != nil:
		return closed()
	case !slices.ContainsFunc(p.Lines, func(r actions.PlanLine) bool { return r.Manual }):
		return fault.Conflict("cannot", "There is nothing to verify").T("port_plan.reason.nothing_applied")
	}
	return nil
}

// canRevert what was left unreverted, or unknown.
func canRevert(p actions.Plan) *fault.Failed {
	switch {
	case p.Phase == orders.InProgress:
		return runs()
	case p.Closed != nil:
		return closed()
	case p.Phase != orders.Failed && p.Phase != orders.Review || !did(p):
		return fault.Conflict("cannot", "There is nothing left to undo").T("port_plan.reason.nothing_to_revert")
	}
	return nil
}

func canClose(p actions.Plan) *fault.Failed {
	switch {
	case p.Phase == orders.InProgress:
		return runs()
	case p.Closed != nil:
		return closed()
	case p.Phase == orders.Undone:
		return undone()
	}
	return nil
}

func did(p actions.Plan) bool {
	return slices.ContainsFunc(p.Lines, func(r actions.PlanLine) bool { return r.Did })
}

func fromOn(p actions.Plan) *actions.PlanLine {
	for i := range p.Lines {
		if p.Lines[i].ID == actions.On {
			return &p.Lines[i]
		}
	}
	return nil
}

func (s *Server) canOn(p actions.Plan, anyway bool) *fault.Failed {
	r := fromOn(p)
	switch {
	case p.Phase == orders.InProgress:
		return runs()
	case r == nil || r.Result == orders.Remained:
		return fault.Conflict("cannot", "The port is already on").T("port_plan.reason.already_on")
	case p.Closed != nil:
		return closed()
	case p.Phase == orders.Undone:
		return undone()
	case p.Phase != orders.Done:
		return noResolve()
	case !anyway && p.PasteMissing(s.c.Now()):
		return fault.Conflict("missing_check", "What you paste has not been verified yet; verify it, or turn it on anyway").T("error.plan.missing_check")
	}
	return nil
}

func (s *Server) canUndo(p actions.Plan) *fault.Failed {
	switch {
	case p.Phase == orders.InProgress:
		return runs()
	case p.Phase == orders.Undone:
		return undone()
	case p.Closed != nil:
		return closed()
	case p.Phase != orders.Done:
		return noResolve()
	case !did(p):
		return fault.Conflict("cannot", "Tonatiuh changed nothing to undo").T("port_plan.reason.nothing_done")
	}
	f := s.LiveHub.Snapshot()
	if p.End == nil || f.ReadSwitch.Sub(*p.End) < records {
		return nil // not yet visible in the readings: the executor checks it when writing
	}
	for _, x := range f.Ports() {
		if x.Port != p.Port {
			continue
		}
		for _, r := range p.Lines {
			if !r.Did {
				continue
			}
			equal := true
			switch r.Action {
			case "description":
				equal = x.Description == *r.Value
			case "vlan":
				equal = x.VLAN != nil && strconv.Itoa(*x.VLAN) == *r.Value
			case "poe_off":
				equal = x.PoE != nil && x.PoE.State == "off"
			case "on":
				equal = x.State != "off"
			}
			if !equal {
				return afterChange()
			}
		}
	}
	return nil
}

// Plan in the contract's shape.
func (s *Server) Plan(p actions.Plan) (api.PlanState, error) {
	rs := []map[string]any{}
	for _, x := range p.Lines {
		r := line(x.Step)
		r["result"], r["read"], r["when"], r["texts"] = x.Result, x.Read, x.When, inAPI(r["texts"].(texts.Texts))
		rs = append(rs, r)
	}
	can, no := []string{}, []map[string]any{}
	view := func(what string, n *fault.Failed) {
		if n == nil {
			can = append(can, what)
		} else {
			no = append(no, map[string]any{"what": what, "reason": n.Message, "texts": inAPI(texts.Texts{"reason": *n.Text})})
		}
	}
	view("check", canCheck(p))
	if fromOn(p) != nil { // the AP template doesn't turn on
		view("on", s.canOn(p, false))
	}
	view("undo", s.canUndo(p))
	view("revert", canRevert(p))
	view("acceptPlan", canClose(p))
	m := map[string]any{"id": p.ID, "port": p.Port, "template": p.Template, "phase": p.Phase, "lines": rs, "copy": p.Copy, "reverse": p.Reverse, "neighbor": apiNeighbor(p.Neighbor), "detail": p.Detail,
		"start": p.Start, "end": p.End, "can": can, "cannot": no, "who": text(p.Who)}
	if t := inAPI(p.Texts); t != nil {
		m["texts"] = t
	}
	if p.Closed != nil {
		m["closed"] = p.Closed
	}
	if p.LastsS > 0 {
		m["durationS"] = p.LastsS
	}
	if p.Phase == orders.InProgress {
		m["step"], m["line"] = text(p.Step), text(p.Line)
	}
	return pass[api.PlanState](m)
}

// WallPlan: how far along it is and how it ended, not what is written to a port.
func WallPlan(p api.PlanState) api.PlanState {
	p.Lines, p.Copy, p.Reverse, p.Neighbor, p.Detail, p.Texts = []api.PlanLine{}, []string{}, []string{}, nil, "", nil
	return p
}

func (s *Server) PlanState(ctx context.Context, q api.PlanStateRequestObject) (api.PlanStateResponseObject, error) {
	p, err := s.Actions.Plan(ctx, q.Plan)
	if err != nil {
		return nil, err
	}
	x, err := s.Plan(p)
	return api.PlanState200JSONResponse(x), err
}

// ApplyPlan: Tonatiuh's part of the approved dry run, except turning on.
func (s *Server) ApplyPlan(ctx context.Context, q api.ApplyPlanRequestObject) (api.ApplyPlanResponseObject, error) {
	if err := s.actionsOnly(q.Params.Switch); err != nil {
		return nil, err
	}
	x, err := s.run(ctx, actions.Apply, q.Params.XPin, q.Body.Confirmed, func() (actions.Request, error) { return s.requestApply(ctx, q) })
	return api.ApplyPlan202JSONResponse(x), err
}

func (s *Server) requestApply(ctx context.Context, q api.ApplyPlanRequestObject) (r actions.Request, err error) {
	p, b := de(ctx), *q.Body
	m, there := s.dryRuns.take(b.Fingerprint, s.c.Now())
	// only a recent dry run read live; it is computed again with the current snapshot and that same configuration. The fingerprint includes what is behind
	if !there || !m.now || m.port != q.Port || m.template != string(b.Template) || s.c.Now().Sub(m.wasRead) > fingerprintLasts {
		return r, fault.Conflict("no_config", "Applying needs the dry run with the configuration read now").T("error.plan.not_live")
	}
	n, err := s.simulate(ctx, q.Port, string(b.Template), b.Description, b.Vlan, false, &m, p.ses.User)
	if err != nil {
		return r, err
	}
	if n.fingerprint != b.Fingerprint {
		return r, fault.Conflict("change", "The port is no longer as it was in the dry run: run it again").T("error.plan.change")
	}
	if n.cuts && !o(b.Confirmed, false) {
		return r, fault.ConfirmMissing("The port goes down for a moment").T("port_plan.warning.cuts")
	}
	r = actions.Request{Neighbor: n.neighbor, NeighborS: n.waitS,
		Plan: actions.Plan{ID: ids.New(), Port: n.port, Template: n.template, Who: p.ses.User, Copy: n.copy, Reverse: n.reverse, Neighbor: n.neighbor, Start: s.c.Now().UTC(), Lines: []actions.PlanLine{}}}
	missing := false
	for _, x := range n.steps {
		y := actions.PlanLine{Step: x, Result: orders.Pending}
		switch {
		case x.State != templates.AlreadyIs:
			missing = true
			if !x.Manual && x.ID != actions.On {
				r.Changes = append(r.Changes, orders.PlanChange{Line: x.ID, Action: x.Action, Value: x.Value, Si: x.Si})
			}
		case !x.Manual: // what is pasted is described by a configuration from before applying: it still needs verifying
			y.Result = orders.Remained
		}
		r.Plan.Lines = append(r.Plan.Lines, y)
	}
	if !missing {
		return r, fault.Conflict("nothing", "There is nothing to apply: it is all in place").T("error.plan.nothing")
	}
	return r, nil
}

func (s *Server) run(ctx context.Context, part, pin string, confirmed *bool, decide func() (actions.Request, error)) (api.PlanState, error) {
	p := de(ctx)
	g, err := s.Actions.RunPlan(ctx, part, pin, p.ses.User, p.ip, o(confirmed, false), decide)
	if err != nil {
		return api.PlanState{}, err
	}
	return s.Plan(g)
}

// EnablePlan: the last step.
func (s *Server) EnablePlanPort(ctx context.Context, q api.EnablePlanPortRequestObject) (api.EnablePlanPortResponseObject, error) {
	x, err := s.run(ctx, actions.On, q.Params.XPin, q.Body.Confirmed, func() (r actions.Request, err error) {
		if r.Plan, err = s.Actions.Plan(ctx, q.Plan); err != nil {
			return r, err
		}
		if n := s.canOn(r.Plan, o(q.Body.Anyway, false)); n != nil {
			return r, n
		}
		r.Changes = []orders.PlanChange{{Line: actions.On, Action: "on", Si: "off"}}
		return r, nil
	})
	return api.EnablePlanPort202JSONResponse(x), err
}

// understoodAsks asks for "I understand" if reverting that turns off, changes power or changes VLAN.
func understoodAsks(p actions.Plan, confirmed *bool) error {
	if !o(confirmed, false) && slices.ContainsFunc(p.Lines, func(r actions.PlanLine) bool { return r.Did && r.Action != "description" }) {
		return fault.ConfirmMissing("The port goes down for a moment").T("port_plan.warning.cuts")
	}
	return nil
}

// UndoPlan: reverts Tonatiuh's part, last to first, if it is still as the plan left it.
func (s *Server) UndoPlan(ctx context.Context, q api.UndoPlanRequestObject) (api.UndoPlanResponseObject, error) {
	x, err := s.run(ctx, actions.Undo, q.Params.XPin, q.Body.Confirmed, func() (r actions.Request, err error) {
		if r.Plan, err = s.Actions.Plan(ctx, q.Plan); err != nil {
			return r, err
		}
		if n := s.canUndo(r.Plan); n != nil {
			return r, n
		}
		if err := understoodAsks(r.Plan, q.Body.Confirmed); err != nil {
			return r, err
		}
		v, err := s.livePort(r.Plan.Port)
		if err != nil {
			return r, err
		}
		vlan := 0
		if v.VLAN != nil {
			vlan = *v.VLAN
		}
		r.Neighbor = s.neighbor(v, vlan)
		for _, x := range slices.Backward(r.Plan.Lines) {
			if !x.Did {
				continue
			}
			c := orders.PlanChange{Line: x.ID, Action: orders.Reverse(x.Action, x.Si), Si: orders.Target(x.Action, x.Value)}
			if x.Value != nil {
				before := x.Si
				c.Value = &before
			}
			switch c.Action {
			case "vlan":
				r.NeighborS = max(r.NeighborS, templates.All.Waits.Neighbor)
				if r.Neighbor != nil && r.Neighbor.Type == "mac" && x.Si != "1" { // MACs aren't seen on another VLAN
					r.Neighbor = &orders.Neighbor{Type: "link", Name: r.Neighbor.Name}
				}
			case "poe_on":
				r.NeighborS = max(r.NeighborS, templates.All.Waits.WithPoE)
			}
			r.Changes = append(r.Changes, c)
		}
		if r.Changes[0].Action == "off" { // it is turned off on purpose: nothing to wait for
			r.Neighbor = nil
		}
		return r, nil
	})
	if f := fault.From(err); f != nil && f.Code == "change" {
		err = fault.Conflict("change", "The port changed after that plan: it is not undone automatically").T("error.plan.no_undo")
	}
	return api.UndoPlan202JSONResponse(x), err
}

// RevertPlan retries what was left unreverted: it goes as it was done, and the executor checks each thing before touching it.
func (s *Server) RevertPlan(ctx context.Context, q api.RevertPlanRequestObject) (api.RevertPlanResponseObject, error) {
	x, err := s.run(ctx, actions.Revert, q.Params.XPin, q.Body.Confirmed, func() (r actions.Request, err error) {
		if r.Plan, err = s.Actions.Plan(ctx, q.Plan); err != nil {
			return r, err
		}
		if n := canRevert(r.Plan); n != nil {
			return r, n
		}
		if err := understoodAsks(r.Plan, q.Body.Confirmed); err != nil {
			return r, err
		}
		for _, x := range r.Plan.Lines {
			if x.Did {
				r.Changes = append(r.Changes, orders.PlanChange{Line: x.ID, Action: x.Action, Value: x.Value, Si: x.Si})
			}
		}
		return r, nil
	})
	return api.RevertPlan202JSONResponse(x), err
}

// AcceptPlan closes a plan as it is.
func (s *Server) AcceptPlan(ctx context.Context, q api.AcceptPlanRequestObject) (api.AcceptPlanResponseObject, error) {
	p := de(ctx)
	g, err := s.Actions.Close(ctx, q.Plan, q.Params.XPin, p.ses.User, p.ip, func(p actions.Plan) error {
		if n := canClose(p); n != nil {
			return n
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	x, err := s.Plan(g)
	return api.AcceptPlan200JSONResponse(x), err
}

// CheckPlan asks the switch for its configuration and says how each line ended up.
func (s *Server) CheckPlan(ctx context.Context, q api.CheckPlanRequestObject) (api.CheckPlanResponseObject, error) {
	g, err := s.Actions.Plan(ctx, q.Plan)
	if err != nil {
		return nil, err
	}
	if n := canCheck(g); n != nil {
		return nil, n
	}
	s.Backups.Forget("switch") // just pasted: what was read a minute ago is no use
	c, err := s.Backups.Config(ctx, "switch", true, de(ctx).ses.User)
	if err != nil {
		return nil, err
	}
	blk, globals, there := c.FromPort(g.Port)
	if !there {
		return nil, fault.Conflict("no_port", "%s is not in that configuration", g.Port).T("error.plan.no_port", "port", g.Port)
	}
	now := s.c.Now().UTC()
	g, err = s.Actions.Checked(ctx, g.ID, func(p *actions.Plan) {
		p.Checked = &now
		var remain []templates.Step
		for i := range p.Lines {
			r := &p.Lines[i]
			if !r.Manual && p.Phase != orders.Done { // what was undone stays undone
				continue
			}
			r.Result, r.Read = templates.Check(p.Template, r.Step, templates.Config{Block: blk, General: globals})
			if r.When = &now; r.Result == orders.Pending {
				r.When, r.Read = nil, nil
			}
			x := r.Step
			if x.State = templates.Changes; r.Result == orders.Remained {
				x.State = templates.AlreadyIs
			}
			remain = append(remain, x)
		}
		p.Copy, _ = templates.Copy(p.Port, remain)
	})
	if err != nil {
		return nil, err
	}
	x, err := s.Plan(g)
	return api.CheckPlan200JSONResponse(x), err
}
