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

const inHealth = 7 * 24 * time.Hour // how long a scheduled change that was not done stays in Health

func run(c scheduled.Run) api.ScheduledChangeRun {
	return api.ScheduledChangeRun{Due: c.Due, When: c.When, Result: api.ScheduledChangeRunResult(c.Result), Action: uidP(c.Action), Reason: c.Reason, Texts: inAPI(c.Texts)}
}

// schedulable: why it could not be done today, and the port's warning. d: what the executor says.
func schedulable(d []orders.Available, errD error, action, port string) (warning *string, no *string, t *texts.Text) {
	say := func(m string, x texts.Text) (*string, *string, *texts.Text) { return warning, &m, &x }
	if errD != nil {
		if f := fault.From(errD); f != nil && f.Text != nil {
			return say(f.Message, *f.Text)
		}
		return say("The executor isn't responding", texts.T("error.executor.not_answering"))
	}
	i := slices.IndexFunc(d, func(x orders.Available) bool { return x.Port != nil && *x.Port == port })
	if i < 0 {
		return say("That port doesn't exist", texts.T("error.action.port_not_found"))
	}
	warning = d[i].Warning
	l := slices.IndexFunc(d[i].Limited, func(x orders.Limited) bool { return x.Action == action && x.State == "rejected" })
	switch {
	case d[i].NotReason != nil:
		return say(*d[i].NotReason, texts.T("action.no_pin"))
	case slices.Contains(d[i].Schedulable, action):
		return warning, nil, nil
	case len(d[i].Schedulable) == 0:
	case l >= 0:
		return say(d[i].Limited[l].Reason, d[i].Limited[l].Texts["reason"])
	case strings.HasPrefix(action, "poe_") && !slices.Contains(d[i].Schedulable, "poe_restart"):
		return say(port+" has no PoE", texts.T("error.action.no_poe", "port", port))
	case action == "vlan" && warning == nil:
		return say(port+" is a trunk: an access VLAN doesn't apply", texts.T("error.action.trunk", "port", port))
	}
	return say("Nothing is scheduled on "+port+": it is protected", texts.T("error.scheduled_change.port", "port", port))
}

// Scheduled gives a scheduled change in the contract's shape (it also goes out on the live stream).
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
			When time.Time `json:"when"`
			Who  string    `json:"who"`
		}{When: c.When, Who: c.Who}
	}
	if len(p.Runs) > 0 {
		c := run(p.Runs[0])
		r.Last = &c
	}
	if p.Active {
		_, no, t := schedulable(d, errD, p.Action, p.Port)
		if no == nil || t.Key == "action.no_pin" { // what does not fix itself comes first
			if said, x := s.Scheduler.NoPermission(p.ID); x != nil {
				no, t = &said, x
			}
		}
		if r.WhyNot = no; t != nil {
			r.Texts = inAPI(texts.Texts{"whyNot": *t})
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
		d, errD := s.Actions.AvailableOf(cmp.Or(p.Switch, main)) // each switch's, with its own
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
	x, err := s.Scheduler.Create(ctx, scheduled.Scheduled{Switch: keyName, Action: string(q.Body.Action), Port: q.Body.Port, Value: q.Body.Value, When: c, Who: p.ses.User, Account: p.ses.Account(), Since: p.ip}, q.Params.XPin, o(q.Body.Confirmed, false))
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
	c := scheduler.When{Type: string(q.Params.Type), Date: o(q.Params.Date, ""), Hour: q.Params.Hour}
	if q.Params.Days != nil {
		c.Days = strings.Split(*q.Params.Days, ",")
	}
	if !c.Valid() {
		return nil, fault.Invalid("when", "The date or the days are missing").T("error.scheduled_change.when")
	}
	now := s.c.Now()
	r := api.SimulateScheduledChange200JSONResponse{Next: []time.Time{}}
	for t, there := c.Next(now, s.c.Timezone); there && len(r.Next) < 5; t, there = c.Next(t, s.c.Timezone) {
		r.Next = append(r.Next, t.UTC())
	}
	if len(r.Next) == 0 {
		return nil, fault.Invalid("when", "That time has already passed").T("error.scheduled_change.past")
	}
	if r.Next[0].Sub(now) > scheduler.MaxDays*24*time.Hour {
		return nil, fault.Invalid("when", "At most %d days ahead", scheduler.MaxDays).T("error.scheduled_change.far", "n", scheduler.MaxDays)
	}
	d, errD := s.Actions.AvailableOf(keyName) // that switch's (B19)
	if errD == nil && !slices.ContainsFunc(d, func(x orders.Available) bool { return x.Port != nil && *x.Port == q.Params.Port }) {
		return nil, fault.NotFound("That port doesn't exist").T("error.action.port_not_found")
	}
	warning, no, t := schedulable(d, errD, string(q.Params.Action), q.Params.Port)
	if r.Warning, r.WhyNot = warning, no; t != nil {
		r.Texts = inAPI(texts.Texts{"whyNot": *t})
	}
	return r, nil
}

func (s *Server) CancelScheduledChange(ctx context.Context, q api.CancelScheduledChangeRequestObject) (api.CancelScheduledChangeResponseObject, error) {
	p := de(ctx)
	return api.CancelScheduledChange204Response{}, s.Scheduler.Cancel(ctx, q.ScheduledChange, p.ses.User, p.ip)
}

func (s *Server) ScheduledChangeRuns(ctx context.Context, q api.ScheduledChangeRunsRequestObject) (api.ScheduledChangeRunsResponseObject, error) {
	p, err := s.Scheduler.Una(ctx, q.ScheduledChange)
	if err != nil {
		return nil, err
	}
	n, err := cursor(q.Params.Cursor) // the last one shown
	if err != nil {
		return nil, err
	}
	bound := o(q.Params.Limit, 50)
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

// scheduledFindings for Health: the latest run that was not done.
func (s *Server) scheduledFindings(ctx context.Context) (l []reports.Finding, err error) {
	ps, err := s.Scheduler.List(ctx)
	for _, p := range ps {
		if len(p.Runs) == 0 || p.Runs[0].Result != scheduled.UnknownDid || s.c.Now().Sub(p.Runs[0].Due) > inHealth {
			continue
		}
		l = append(l, reports.Finding{Level: "review", Rule: "scheduledChange", Object: p.Port, Port: &p.Port, What: "A scheduled change was not done: " + orders.Name(p.Action) + " on " + p.Port, Review: "The reason is under Network › Scheduled",
			Texts: texts.Texts{"what": texts.T("finding.scheduled_change.what", "action", p.Action, "port", p.Port), "review": texts.T("finding.scheduled_change.review")}})
	}
	return l, err
}

// ConfirmScheduledChange confirms one that came in with a warning on import.
func (s *Server) ConfirmScheduledChange(ctx context.Context, q api.ConfirmScheduledChangeRequestObject) (api.ConfirmScheduledChangeResponseObject, error) {
	p := de(ctx)
	x, err := s.Scheduler.Confirm(ctx, q.ScheduledChange, q.Params.XPin, o(q.Body.Confirmed, false), p.ses.User, p.ses.Account(), p.ip)
	if err != nil {
		return nil, err
	}
	r, err := s.Scheduled(x)
	return api.ConfirmScheduledChange200JSONResponse(r), err
}
