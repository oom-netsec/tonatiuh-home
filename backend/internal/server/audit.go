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
	audit.Factory:       "IOS no escribe el valor de fábrica: no se sabe cuál es en este",
	audit.TwoBackups:    "Hace falta también la configuración de arranque",
	audit.UnknownSees:   "Eso no sale en la configuración",
	audit.NotRecognized: "Hay algo en la configuración que esta regla no reconoce",
}

// puertosAuditados: lo que se sabe de cada puerto además de su configuración. Nulo si no se ha leído el switch.
func (s *Server) auditedPorts() map[string]audit.Port {
	f, inv := s.LiveHub.Snapshot(), s.Inventory.Snapshot()
	if f.Switch == nil || s.c.Now().Sub(f.ReadSwitch) > oldSnapshot {
		return nil
	}
	fromNetwork := map[string]bool{"router": true, "modem": true, "switch": true}
	r := map[string]audit.Port{}
	for _, p := range f.Ports() {
		x := audit.Port{Up: p.State == "arriba", Untouchable: forbidden(p.Port)}
		if p.State == "abajo" && p.ChangeAgoS != nil {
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

// pi: con qué direcciones se llega al servidor.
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

// Auditoria de la última configuración guardada. Solo el switch: el EWC no tiene reglas probadas.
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
	m := map[string]any{"equipo": reading.Switch, "nombre": name, "respaldo": text(c.ID), "tomado": notZero(c.Taken), "calificacion": nil, "motivo": nil, "revisadas": 0, "total": len(audit.Rules), "cumplen": 0}
	hs, not, tt := []map[string]any{}, []map[string]any{}, texts.Texts{}
	if l == nil {
		m["motivo"], tt["motivo"] = "Todavía no hay un respaldo", texts.T("auditoria.motivo.sin_respaldo")
	} else {
		muted, err := s.Silences.De(ctx, reading.Switch)
		if err != nil {
			return nil, err
		}
		reviewed, pass, note := audit.Account(l, func(h audit.Finding) bool { return muted[h.ID].Fingerprint == h.Fingerprint })
		m["revisadas"], m["cumplen"], m["calificacion"] = reviewed, pass, note
		if note == nil {
			m["motivo"], tt["motivo"] = "No se pudo revisar ninguna regla", texts.T("auditoria.motivo.nada_revisado")
		}
		for _, r := range l {
			if r.Reason != "" {
				not = append(not, map[string]any{"regla": r.ID, "que": r.Title, "motivo": auditReasons[r.Reason], "textos": inAPI(texts.Texts{"que": texts.T(r.TitleKey), "motivo": texts.T(r.Reason)})})
			}
			for _, h := range r.Findings {
				var mute any
				if x := muted[h.ID]; x.Fingerprint == h.Fingerprint { // si los renglones cambiaron, es otra cosa
					mute = map[string]any{"motivo": x.Reason, "quien": x.Who, "cuando": x.When}
				}
				lines := []map[string]any{}
				for _, x := range h.Lines {
					lines = append(lines, map[string]any{"n": x.N, "texto": x.Text})
				}
				hs = append(hs, map[string]any{"id": h.ID, "regla": r.ID, "gravedad": r.Severity, "que": r.Title, "porque": r.Why, "objeto": h.Object, "puerto": text(h.Port), "bloque": text(h.Block), "lineas": lines, "falta": h.Missing,
					"comando": h.Command, "revisar": nil, "plantilla": text(h.Template), "silenciado": mute, "textos": inAPI(texts.Texts{"que": texts.T(r.TitleKey), "porque": texts.T(r.WhyKey)})})
			}
		}
	}
	if m["hallazgos"], m["noSeSabe"] = hs, not; len(tt) > 0 {
		m["textos"] = inAPI(tt)
	}
	return pass[api.Audit200JSONResponse]([]any{m})
}

func noFinding() error {
	return fault.NotFound("Ese hallazgo no existe").T("error.auditoria.no_existe")
}

// SilenciarHallazgo que hoy existe.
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
		return nil, fault.Invalid("motivo", "Petición inválida").T("error.peticion.forma")
	}
	for _, r := range l {
		for _, h := range r.Findings {
			if h.ID != q.Finding {
				continue
			}
			p := de(ctx)
			err := s.Silences.Set(ctx, q.Device, h.ID, h.Fingerprint, reason, p.ses.User, p.ip)
			if err == nil {
				s.Change("auditoria", q.Device)
			}
			return api.SilenceFinding204Response{}, err
		}
	}
	return nil, noFinding()
}

// OirHallazgo: también uno que ya no existe, para limpiar.
func (s *Server) UnsilenceFinding(ctx context.Context, q api.UnsilenceFindingRequestObject) (api.UnsilenceFindingResponseObject, error) {
	p := de(ctx)
	err := s.Silences.Remove(ctx, q.Device, q.Finding, p.ses.User, p.ip)
	if err == nil {
		s.Change("auditoria", q.Device)
	}
	return api.UnsilenceFinding204Response{}, err
}

// Cambio avisa que hay que volver a pedir algo que no es del inventario (auditoría, línea de tiempo).
func (s *Server) Change(object, id string) {
	s.Events.Publish("inventario", map[string]any{"objeto": object, "id": id, "revision": 0})
}

// protegidosAuditados: los de protegidos.json del switch principal, con el ifIndex que leyó el recolector. Sin lista, ninguno.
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
