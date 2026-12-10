package server

import (
	"context"
	"net/netip"
	"strings"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/audit"
	"tonatiuh/backend/internal/backups"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/modules/cisco"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/texts"
)

var auditReasons = map[string]string{
	audit.Factory:       "IOS does not write the factory value: it is not known which one this has",
	audit.TwoBackups:    "The startup configuration is also needed",
	audit.UnknownSees:   "That does not appear in the configuration",
	audit.NotRecognized: "There is something in the configuration this rule does not recognize",
}

// auditedPorts: what is known about each port besides its configuration. Nil if the switch has not been read.
func (s *Server) auditedPorts() map[string]audit.Port {
	f, inv := s.LiveHub.Snapshot(), s.Inventory.Snapshot()
	if f.Switch == nil || s.c.Now().Sub(f.ReadSwitch) > oldSnapshot {
		return nil
	}
	fromNetwork := map[string]bool{"router": true, "modem": true, "switch": true}
	r := map[string]audit.Port{}
	for _, p := range f.Ports() {
		x := audit.Port{Up: p.State == "up", Untouchable: forbidden(p.Port)}
		if p.State == "down" && p.ChangeAgoS != nil {
			x.DownS = *p.ChangeAgoS
		}
		if p.Neighbor != nil {
			x.IsAP = inv.FromAP(cisco.APName(p.Neighbor.Name)) != nil
			x.FromNetwork = !x.IsAP
		}
		for _, m := range p.MACs {
			e := inv.FromMAC(m.MAC)
			x.FromNetwork = x.FromNetwork || e != nil && fromNetwork[e.Type]
			x.Final = len(p.MACs) == 1 && e != nil && !fromNetwork[e.Type] && e.Type != "ap" && p.Neighbor == nil
		}
		r[p.Port] = x
	}
	return r
}

// pi: the addresses that reach the server.
func (s *Server) pi() (l []string) {
	for _, h := range s.c.Hosts {
		if ip, err := netip.ParseAddr(h); err == nil && ip.Is4() {
			l = append(l, h)
		}
	}
	return l
}

func (s *Server) audit(ctx context.Context) (backups.Raw, []audit.Result, error) {
	c, err := s.Backups.Config(ctx, reading.Switch, false, "")
	if err != nil || len(c.Lines) == 0 {
		return c, nil, err
	}
	return c, audit.Review(audit.Data{Lines: c.Lines, Capped: c.Capped, Ports: s.auditedPorts(), Pi: s.pi(), Protected: s.auditedProtected()}), nil
}

// Audit of the last saved configuration. Only the switch: the EWC has no tested rules.
func (s *Server) Audit(ctx context.Context, _ api.AuditRequestObject) (api.AuditResponseObject, error) {
	c, l, err := s.audit(ctx)
	if err != nil {
		return nil, err
	}
	name := ""
	for _, e := range backups.Devices {
		if e.ID == reading.Switch {
			name = e.Name
		}
	}
	m := map[string]any{"device": reading.Switch, "name": name, "backup": text(c.ID), "taken": notZero(c.Taken), "rating": nil, "reason": nil, "reviewed": 0, "total": len(audit.Rules), "pass": 0}
	hs, no, tt := []map[string]any{}, []map[string]any{}, texts.Texts{}
	if l == nil {
		m["reason"], tt["reason"] = "There is no backup yet", texts.T("audit.reason.no_backup")
	} else {
		muted, err := s.Silences.From(ctx, reading.Switch)
		if err != nil {
			return nil, err
		}
		reviewed, pass, note := audit.Account(l, func(h audit.Finding) bool { return muted[h.ID].Fingerprint == h.Fingerprint })
		m["reviewed"], m["pass"], m["rating"] = reviewed, pass, note
		if note == nil {
			m["reason"], tt["reason"] = "No rule could be checked", texts.T("audit.reason.nothing_reviewed")
		}
		for _, r := range l {
			if r.Reason != "" {
				no = append(no, map[string]any{"rule": r.ID, "what": r.Title, "reason": auditReasons[r.Reason], "texts": inAPI(texts.Texts{"what": texts.T(r.TitleKey), "reason": texts.T(r.Reason)})})
			}
			for _, h := range r.Findings {
				var mute any
				if x := muted[h.ID]; x.Fingerprint == h.Fingerprint { // if the lines changed, it is something else
					mute = map[string]any{"reason": x.Reason, "who": x.Who, "when": x.When}
				}
				lines := []map[string]any{}
				for _, x := range h.Lines {
					lines = append(lines, map[string]any{"n": x.N, "text": x.Text})
				}
				hs = append(hs, map[string]any{"id": h.ID, "rule": r.ID, "severity": r.Severity, "what": r.Title, "why": r.Why, "object": h.Object, "port": text(h.Port), "block": text(h.Block), "lines": lines, "missing": h.Missing,
					"command": h.Command, "review": nil, "template": text(h.Template), "silenced": mute, "texts": inAPI(texts.Texts{"what": texts.T(r.TitleKey), "why": texts.T(r.WhyKey)})})
			}
		}
	}
	if m["findings"], m["unknown"] = hs, no; len(tt) > 0 {
		m["texts"] = inAPI(tt)
	}
	return pass[api.Audit200JSONResponse]([]any{m})
}

func noFinding() error {
	return fault.NotFound("That finding does not exist").T("error.audit.not_found")
}

// SilenceFinding silences a finding that exists today.
func (s *Server) SilenceFinding(ctx context.Context, q api.SilenceFindingRequestObject) (api.SilenceFindingResponseObject, error) {
	if q.Device != reading.Switch {
		return nil, noFinding()
	}
	_, l, err := s.audit(ctx)
	if err != nil {
		return nil, err
	}
	reason := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return ' '
		}
		return r
	}, q.Body.Reason))
	if len([]rune(reason)) < 3 {
		return nil, fault.Invalid("reason", "Invalid request").T("error.request.shape")
	}
	for _, r := range l {
		for _, h := range r.Findings {
			if h.ID != q.Finding {
				continue
			}
			p := de(ctx)
			err := s.Silences.Set(ctx, q.Device, h.ID, h.Fingerprint, reason, p.ses.User, p.ip)
			if err == nil {
				s.Change("audit", q.Device)
			}
			return api.SilenceFinding204Response{}, err
		}
	}
	return nil, noFinding()
}

// UnsilenceFinding: also one that no longer exists, to clean up.
func (s *Server) UnsilenceFinding(ctx context.Context, q api.UnsilenceFindingRequestObject) (api.UnsilenceFindingResponseObject, error) {
	p := de(ctx)
	err := s.Silences.Remove(ctx, q.Device, q.Finding, p.ses.User, p.ip)
	if err == nil {
		s.Change("audit", q.Device)
	}
	return api.UnsilenceFinding204Response{}, err
}

// Change announces that something outside the inventory must be fetched again (audit, timeline).
func (s *Server) Change(object, id string) {
	s.Events.Publish("inventory", map[string]any{"object": object, "id": id, "revision": 0})
}

// auditedProtected: the main switch's protected ports (the executor's list), with the ifIndex the collector read. No list, none.
func (s *Server) auditedProtected() map[string]audit.Protected {
	r := map[string]audit.Protected{}
	prot := s.Actions.Protected()
	for _, p := range s.LiveHub.Snapshot().Ports() {
		if x, there := prot[p.Port]; there {
			r[p.Port] = audit.Protected{IfIndex: p.IfIndex, N: p.N, Blocks: x.Blocks}
		}
	}
	return r
}
