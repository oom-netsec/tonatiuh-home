package server

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/scheduled"
	"tonatiuh/backend/internal/scheduler"
	"tonatiuh/backend/internal/texts"
)

const inHealth = 7 * 24 * time.Hour // lo que un programado que no se hizo se queda en Salud

func run(c scheduled.Run) api.ScheduledChangeRun {
	return api.ScheduledChangeRun{Due: c.Due, When: c.When, Result: api.ScheduledChangeRunResult(c.Result), Action: uidP(c.Action), Reason: c.Reason, Texts: inAPI(c.Texts)}
}

// programable: por qué hoy no se podría, y el aviso del puerto. d: lo que dice el ejecutor.
func schedulable(d []orders.Available, errD error, action, port string) (warning *string, not *string, t *texts.Text) {
	say := func(m string, x texts.Text) (*string, *string, *texts.Text) { return warning, &m, &x }
	if errD != nil {
		if f := fault.De(errD); f != nil && f.Text != nil {
			return say(f.Message, *f.Text)
		}
		return say("El ejecutor no contesta", texts.T("error.ejecutor.no_contesta"))
	}
	i := slices.IndexFunc(d, func(x orders.Available) bool { return x.Port != nil && *x.Port == port })
	if i < 0 {
		return say("Puerto inexistente", texts.T("error.accion.puerto_inexistente"))
	}
	warning = d[i].Warning
	l := slices.IndexFunc(d[i].Limited, func(x orders.Limited) bool { return x.Action == action && x.State == "rechazada" })
	switch {
	case d[i].NotReason != nil:
		return say(*d[i].NotReason, texts.T("accion.sin_pin"))
	case slices.Contains(d[i].Schedulable, action):
		return warning, nil, nil
	case len(d[i].Schedulable) == 0:
	case l >= 0:
		return say(d[i].Limited[l].Reason, d[i].Limited[l].Texts["motivo"])
	case strings.HasPrefix(action, "poe_") && !slices.Contains(d[i].Schedulable, "poe_reiniciar"):
		return say(port+" no tiene PoE", texts.T("error.accion.sin_poe", "puerto", port))
	case action == "vlan" && warning == nil:
		return say(port+" es troncal: su VLAN de acceso no aplica", texts.T("error.accion.troncal", "puerto", port))
	}
	return say("En "+port+" no se programa nada: está protegido", texts.T("error.programada.puerto", "puerto", port))
}

// Programada en la forma del contrato (también sale por el flujo en vivo).
func (s *Server) Scheduled(p scheduled.Scheduled) (api.ScheduledChange, error) {
	d, err := s.Actions.AvailableOf(cmp.Or(p.Switch, main))
	return s.scheduled(p, d, err)
}

func (s *Server) scheduled(p scheduled.Scheduled, d []orders.Available, errD error) (r api.ScheduledChange, err error) {
	if r.When, err = pass[api.When](p.When); err != nil {
		return r, err
	}
	r.Id, r.Action, r.Port, r.Value, r.Timezone, r.Who, r.Created, r.Active = uid(p.ID), api.ScheduledChangeAction(p.Action), p.Port, p.Value, p.Timezone, p.Who, p.Created, p.Active
	r.Next = p.Next(s.c.Now(), s.c.Timezone)
	if p.Switch != "" {
		r.Switch = &p.Switch
	}
	if p.ToConfirm {
		r.ToConfirm, r.Warning = &p.ToConfirm, p.Warning
	}
	if c := p.Cancelled; c != nil {
		r.Cancelled = &struct {
			When time.Time `json:"cuando"`
			Who  string    `json:"quien"`
		}{c.When, c.Who}
	}
	if len(p.Runs) > 0 {
		c := run(p.Runs[0])
		r.Last = &c
	}
	if p.Active {
		_, not, t := schedulable(d, errD, p.Action, p.Port)
		if not == nil || t.Key == "accion.sin_pin" { // lo que no se arregla solo, primero
			if said, x := s.Scheduler.NoPermission(p.ID); x != nil {
				not, t = &said, x
			}
		}
		if r.WhyNot = not; t != nil {
			r.Texts = inAPI(texts.Texts{"motivoNo": *t})
		}
	}
	return r, nil
}

func (s *Server) ScheduledChanges(ctx context.Context, _ api.ScheduledChangesRequestObject) (api.ScheduledChangesResponseObject, error) {
	l, err := s.Scheduler.List(ctx)
	if err != nil {
		return nil, err
	}
	r := api.ScheduledChanges200JSONResponse{Data: []api.ScheduledChange{}, Timezone: s.c.Timezone.String(), Max: scheduled.Max}
	for _, p := range l {
		d, errD := s.Actions.AvailableOf(cmp.Or(p.Switch, main)) // las de cada switch, con lo suyo
		x, err := s.scheduled(p, d, errD)
		if err != nil {
			return nil, err
		}
		r.Data = append(r.Data, x)
	}
	return r, nil
}

func (s *Server) ScheduleChange(ctx context.Context, q api.ScheduleChangeRequestObject) (api.ScheduleChangeResponseObject, error) {
	keyName, err := s.writable(q.Body.Switch)
	if err != nil {
		return nil, err
	}
	if keyName == main {
		keyName = ""
	}
	c, err := pass[scheduler.When](q.Body.When)
	if err != nil {
		return nil, err
	}
	p := de(ctx)
	x, err := s.Scheduler.Create(ctx, scheduled.Scheduled{Switch: keyName, Action: string(q.Body.Action), Port: q.Body.Port, Value: q.Body.Value, When: c, Who: p.ses.User, Account: p.ses.Account(), Since: p.ip}, q.Params.XPin, or(q.Body.Confirmed, false))
	if err != nil {
		return nil, err
	}
	r, err := s.Scheduled(x)
	return api.ScheduleChange201JSONResponse(r), err
}

func (s *Server) SimulateScheduledChange(_ context.Context, q api.SimulateScheduledChangeRequestObject) (api.SimulateScheduledChangeResponseObject, error) {
	keyName, err := s.switchKey(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	c := scheduler.When{Type: string(q.Params.Type), Date: or(q.Params.Date, ""), Hour: q.Params.Hour}
	if q.Params.Days != nil {
		c.Days = strings.Split(*q.Params.Days, ",")
	}
	if !c.Valid() {
		return nil, fault.Invalid("cuando", "Falta la fecha o los días").T("error.programada.cuando")
	}
	now := s.c.Now()
	r := api.SimulateScheduledChange200JSONResponse{Next: []time.Time{}}
	for t, there := c.Next(now, s.c.Timezone); there && len(r.Next) < 5; t, there = c.Next(t, s.c.Timezone) {
		r.Next = append(r.Next, t.UTC())
	}
	if len(r.Next) == 0 {
		return nil, fault.Invalid("cuando", "Esa hora ya pasó").T("error.programada.pasada")
	}
	if r.Next[0].Sub(now) > scheduler.MaxDays*24*time.Hour {
		return nil, fault.Invalid("cuando", "A lo más con %d días de anticipación", scheduler.MaxDays).T("error.programada.lejos", "n", scheduler.MaxDays)
	}
	d, errD := s.Actions.AvailableOf(keyName) // las de ese switch (B19)
	if errD == nil && !slices.ContainsFunc(d, func(x orders.Available) bool { return x.Port != nil && *x.Port == q.Params.Port }) {
		return nil, fault.NotFound("Puerto inexistente").T("error.accion.puerto_inexistente")
	}
	warning, not, t := schedulable(d, errD, string(q.Params.Action), q.Params.Port)
	if r.Warning, r.WhyNot = warning, not; t != nil {
		r.Texts = inAPI(texts.Texts{"motivoNo": *t})
	}
	return r, nil
}

func (s *Server) CancelScheduledChange(ctx context.Context, q api.CancelScheduledChangeRequestObject) (api.CancelScheduledChangeResponseObject, error) {
	p := de(ctx)
	return api.CancelScheduledChange204Response{}, s.Scheduler.Cancel(ctx, q.ScheduledChange, p.ses.User, p.ip)
}

func (s *Server) ScheduledChangeRuns(ctx context.Context, q api.ScheduledChangeRunsRequestObject) (api.ScheduledChangeRunsResponseObject, error) {
	p, err := s.Scheduler.A(ctx, q.ScheduledChange)
	if err != nil {
		return nil, err
	}
	n, err := cursor(q.Params.Cursor) // la última que se enseñó
	if err != nil {
		return nil, err
	}
	bound := or(q.Params.Limit, 50)
	r, last := api.ScheduledChangeRuns200JSONResponse{Data: []api.ScheduledChangeRun{}}, 0
	for _, c := range p.Runs {
		if n > 0 && int64(c.N) >= n {
			continue
		}
		if len(r.Data) == bound {
			x := fmt.Sprint(last)
			r.Next = &x
			break
		}
		r.Data = append(r.Data, run(c))
		last = c.N
	}
	return r, nil
}

// hallazgosProgramadas para Salud: lo último que no se hizo.
func (s *Server) scheduledFindings(ctx context.Context) (l []reports.Finding, err error) {
	ps, err := s.Scheduler.List(ctx)
	for _, p := range ps {
		if len(p.Runs) == 0 || p.Runs[0].Result != scheduled.UnknownDid || s.c.Now().Sub(p.Runs[0].Due) > inHealth {
			continue
		}
		l = append(l, reports.Finding{Level: "revisar", Rule: "programada", Object: p.Port, Port: &p.Port, What: "Un cambio programado no se hizo: " + orders.Name(p.Action) + " en " + p.Port, Review: "El motivo está en Red › Programados",
			Texts: texts.Texts{"que": texts.T("hallazgo.programada.que", "accion", p.Action, "puerto", p.Port), "revisar": texts.T("hallazgo.programada.revisar")}})
	}
	return l, err
}

// ConfirmarProgramada: una que entró al importar con aviso.
func (s *Server) ConfirmScheduledChange(ctx context.Context, q api.ConfirmScheduledChangeRequestObject) (api.ConfirmScheduledChangeResponseObject, error) {
	p := de(ctx)
	x, err := s.Scheduler.Confirm(ctx, q.ScheduledChange, q.Params.XPin, or(q.Body.Confirmed, false), p.ses.User, p.ses.Account(), p.ip)
	if err != nil {
		return nil, err
	}
	r, err := s.Scheduled(x)
	return api.ConfirmScheduledChange200JSONResponse(r), err
}
