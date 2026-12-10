package server

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/syslogd"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/timeline"
)

const (
	timelineWindow     = 30 * 24 * time.Hour  // per round: decompressing syslog is costly
	timelineBackground = 183 * 24 * time.Hour // further back there's no syslog nor anything to compare with
	timelineLimit      = 4 * time.Second      // how long one request decompresses syslog; the rest, in the next one
	timelineMargin     = time.Hour            // around the window, to join what sits on its edge
)

var timelineDevices = []string{"switch", "ewc"}

var timelineTypes = []string{"action", "plan", "session", "lines", "saved", "inventory", "effect", "version"}

// configs remembers the configuration messages of each day already closed: a month of syslog isn't decompressed again.
type configs struct {
	mu   sync.Mutex
	days map[string][]reports.ConfigChange
}

// between two moments, in order. Reads from the newest day to the oldest up to the limit; returns since when everything was read.
func (c *configs) between(ctx context.Context, folder string, since, until, now, limit time.Time) (l []reports.ConfigChange, wasRead time.Time, err error) {
	c.mu.Lock() // one read at a time: the others use what was read
	defer c.mu.Unlock()
	if c.days == nil {
		c.days = map[string][]reports.ConfigChange{}
	}
	day := time.Date(until.Year(), until.Month(), until.Day(), 0, 0, 0, 0, until.Location())
	wasRead = until
	for didRead := false; !day.AddDate(0, 0, 1).Before(since); day = day.AddDate(0, 0, -1) {
		k, closed := day.Format("2006-01-02"), day.AddDate(0, 0, 1).Add(timelineMargin).Before(now)
		x, there := c.days[k]
		if !there {
			if didRead && time.Now().After(limit) {
				break
			}
			didRead = true
			ms, err := syslogd.Between(ctx, folder, day, day.AddDate(0, 0, 1).Add(-time.Nanosecond), reports.ConfigPattern)
			if err != nil {
				return nil, wasRead, err
			}
			x = reports.ConfigChanges(ms)
			if closed {
				c.days[k] = x
			}
		}
		for _, y := range x {
			if !y.When.Before(since) && !y.When.After(until) {
				l = append(l, y)
			}
		}
		wasRead = day
	}
	if len(c.days) > 2*183 {
		clear(c.days)
	}
	slices.Reverse(l)
	if wasRead.Before(since) {
		wasRead = since
	}
	return l, wasRead, nil
}

// segment of the timeline: everything known between two moments. Remembered for a while: several screens and every filter ask for it.
func (s *Server) segment(ctx context.Context, ini, end, limit time.Time) ([]timeline.Change, error) {
	k := "timeline " + strconv.FormatInt(ini.Unix(), 10) + " " + strconv.FormatInt(end.Unix(), 10)
	return remember(&s.memo, k, 15*time.Second, func() ([]timeline.Change, error) {
		ctx := context.WithoutCancel(ctx)
		var f timeline.Sources
		since, until := ini.Add(-timelineMargin), end.Add(timelineMargin)
		suelo := s.c.Now().Add(-timelineBackground)
		for _, e := range timelineDevices {
			// a change in the window may need the backup that follows
			cs, _, err := s.Backups.Changes(ctx, e, ini, s.c.Now().Add(timelineMargin))
			if err != nil {
				return nil, err
			}
			for i, c := range cs {
				if c.TakenBefore.Before(since) && c.Before != "" && i == 0 { // and what happened since the previous one
					since = c.TakenBefore
				}
				f.Backups = append(f.Backups, timeline.Backup{Device: e, ID: c.ID, Taken: c.Taken, Before: c.Before, Same: c.TakenBefore, Blocks: c.Blocks})
				if c.Taken.After(end) { // the first one after is enough
					if c.Taken.After(until) {
						until = c.Taken.Add(timelineMargin) // whoever was still inside «conf t» leaves later
					}
					break
				}
			}
		}
		if since.Before(suelo) {
			since = suelo
		}
		for _, e := range timelineDevices {
			l, err := s.Book.From(ctx, "backup: take", e, since)
			if err != nil {
				return nil, err
			}
			for _, a := range l {
				t, err := time.Parse(time.RFC3339Nano, a.When)
				if err != nil || !a.OK || !strings.HasPrefix(a.Detail, "no changes since ") && !strings.HasPrefix(a.Detail, "sin cambios desde ") { // the detail backups stores; 0.3 data has it in Spanish
					continue
				}
				f.SeenAll = append(f.SeenAll, timeline.Seen{Device: e, When: t})
				for i := range f.Backups { // still the same as the previous one
					if r := &f.Backups[i]; r.Device == e && strings.HasSuffix(a.Detail, " "+r.Before) && t.Before(r.Taken) && t.After(r.Same) {
						r.Same = t
					}
				}
			}
		}
		var err error
		if f.Actions, err = s.Actions.Between(ctx, since, until); err != nil {
			return nil, err
		}
		if f.Others, err = s.Blocks.Between(ctx, ini, end); err != nil {
			return nil, err
		}
		f.Others = append(f.Others, s.Software.Between(ini, end)...)
		cs, wasRead, err := s.configs.between(ctx, s.c.Syslog, since.In(s.c.Timezone), until.In(s.c.Timezone), s.c.Now().In(s.c.Timezone), limit)
		if err != nil {
			return nil, err
		}
		f.Pi, f.ReadSince = s.pi(), wasRead
		for _, c := range cs {
			x := timeline.Config{Device: c.Sender, When: c.When, Who: c.Who, Since: c.Since}
			if !slices.Contains(timelineDevices, x.Device) {
				continue
			}
			if x.SNMP = c.Who != nil && *c.Who == "snmp"; x.Since != nil && !ipv4(*x.Since) {
				x.Since = nil
			}
			f.Configs = append(f.Configs, x)
		}
		rs, err := s.Inventory.RevisionsBetween(ctx, ini, end)
		if err != nil {
			return nil, err
		}
		for _, r := range rs {
			f.Revisions = append(f.Revisions, timeline.Revision{ID: r.ID, Who: r.Who, Summary: r.Summary, When: r.When})
		}
		es, err := s.Series.Events(ctx, series.EventsFilter{Since: ini.Add(-timelineMargin).Unix(), Until: end.Add(timelineMargin).Unix(), Types: []string{"port", "speed", "poe"}, Ascending: true})
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			if strings.HasPrefix(e.Object, "Gi") {
				f.Effects = append(f.Effects, timeline.Effect{N: e.N, Port: e.Object, From: o(e.From, "?"), A: o(e.A, "?"), When: date(e.TS)})
			}
		}
		l := timeline.Join(f)
		return slices.DeleteFunc(l, func(c timeline.Change) bool { t := c.Order(); return t.Before(ini) || !t.Before(end) }), nil
	})
}

// Timeline: what changed, when and by whom, newest first.
func (s *Server) Timeline(ctx context.Context, q api.TimelineRequestObject) (api.TimelineResponseObject, error) {
	p := q.Params
	now := s.c.Now().UTC().Truncate(time.Minute).Add(time.Minute) // the same segment for those asking at the same time
	end, suelo := now, now.Add(-timelineBackground)
	if p.Until != nil && p.Until.Before(end) {
		end = p.Until.UTC().Add(1) // also what happened at that instant
	}
	if p.Since != nil && p.Since.After(suelo) {
		suelo = p.Since.UTC()
	}
	after := "" // the last one already delivered, of that same moment
	if c := o(p.Cursor, ""); c != "" {
		moment, id, there := strings.Cut(c, "~")
		n, err := strconv.ParseInt(moment, 10, 64)
		if err != nil || !there || n <= 0 {
			return nil, fault.Invalid("cursor", "Invalid cursor").T("error.request.cursor")
		}
		t := time.Unix(0, n).UTC()
		if id != "" {
			t = t.Add(1)
		}
		if t.Before(end) || t.Equal(end) { // one after «until» (or from the future) doesn't reopen what was closed
			end, after = t, id
		}
	}
	r := api.Timeline200JSONResponse{Data: []api.TimelineChange{}, ComparableSince: now}
	r.Options.Devices, r.Options.Who, r.Options.Types = timelineDevices, []string{}, timelineTypes
	for _, e := range timelineDevices {
		if _, t, err := s.Backups.Changes(ctx, e, now, now); err != nil {
			return nil, err
		} else if !t.IsZero() && t.Before(r.ComparableSince) {
			r.ComparableSince = t
		}
	}
	bound := o(p.Limit, 100)
	limit := time.Now().Add(timelineLimit)
	for n := 0; len(r.Data) == 0 && end.After(suelo) && (n == 0 || time.Now().Before(limit)); n++ {
		ini := end.Add(-timelineWindow)
		if ini.Before(suelo) {
			ini = suelo
		}
		l, err := s.segment(ctx, ini, end, limit)
		if err != nil {
			return nil, err
		}
		for _, c := range l {
			for _, q := range who(c) {
				if !slices.Contains(r.Options.Who, q) {
					r.Options.Who = append(r.Options.Who, q)
				}
			}
		}
		for _, c := range l {
			if after != "" && c.Order().Add(1).Equal(end) && c.ID >= after { // those of that moment already delivered
				continue
			}
			if !passes(c, p) || c.T.Key == "timeline.version.serial" && de(ctx).ses.Role != sessions.Admin {
				continue
			}
			x, err := apiChange(c)
			if err != nil {
				return nil, err
			}
			if r.Data = append(r.Data, x); len(r.Data) == bound {
				u := strconv.FormatInt(c.Order().UnixNano(), 10) + "~" + c.ID
				r.Next = &u
				break
			}
		}
		end, after = ini, ""
	}
	if r.Next == nil && end.After(suelo) {
		u := strconv.FormatInt(end.UnixNano(), 10) + "~"
		r.Next = &u
	}
	slices.Sort(r.Options.Who)
	return r, nil
}

// who: the author, or those who could have been.
func who(c timeline.Change) (l []string) {
	if c.Who != nil {
		l = append(l, *c.Who)
	}
	for _, x := range c.Candidates {
		if x.Who != nil {
			l = append(l, *x.Who)
		}
	}
	return l
}

// passes the filters. Port effects only if asked for: there are many and they are already linked to their change.
func passes(c timeline.Change, p api.TimelineParams) bool {
	if p.Device != nil && string(*p.Device) != c.Device || p.Who != nil && !slices.ContainsFunc(who(c), func(q string) bool { return q == *p.Who }) {
		return false
	}
	if t := string(o(p.Type, "")); t != "" && t != c.Type || t == "" && c.Type == "effect" {
		return false
	}
	searches := strings.ToLower(strings.TrimSpace(o(p.Q, "")))
	if searches == "" {
		return true
	}
	has := func(l ...*string) bool {
		return slices.ContainsFunc(l, func(x *string) bool { return x != nil && strings.Contains(strings.ToLower(*x), searches) })
	}
	if has(&c.What, &c.Port, c.Who, c.Since) {
		return true
	}
	for _, x := range c.Candidates {
		if has(x.Who, x.Since) {
			return true
		}
	}
	for _, b := range c.Blocks {
		if has(&b.Name) || slices.ContainsFunc(b.Rows, func(f timeline.Row) bool { return has(f.A, f.B) }) {
			return true
		}
	}
	return false
}

func apiChange(c timeline.Change) (api.TimelineChange, error) {
	list := func() []map[string]any { return []map[string]any{} }
	or, ca, bl, no, en := list(), list(), list(), list(), list()
	for _, x := range c.Origins {
		or = append(or, map[string]any{"type": x.Type, "ref": x.Ref, "when": x.When})
	}
	for _, x := range c.Candidates {
		ca = append(ca, map[string]any{"who": x.Who, "since": x.Since, "when": x.When})
	}
	for _, x := range c.Blocks {
		fs := list()
		for _, f := range x.Rows {
			fs = append(fs, map[string]any{"t": f.T, "a": f.A, "b": f.B, "na": f.NA, "nb": f.NB})
		}
		bl = append(bl, map[string]any{"block": x.Name, "rows": fs})
	}
	for _, x := range c.Unknown {
		no = append(no, map[string]any{"field": x.Field, "reason": x.Reason, "texts": inAPI(texts.Texts{"reason": x.T})})
	}
	for _, x := range c.Linked {
		en = append(en, map[string]any{"when": x.When, "type": x.Type, "port": text(x.Port), "text": x.Text, "texts": inAPI(texts.Texts{"text": x.T})})
	}
	return pass[api.TimelineChange](map[string]any{"id": c.ID, "when": c.When.UTC(), "until": c.Until, "device": c.Device, "deviceId": text(c.DeviceID), "lane": c.Lane, "type": c.Type, "what": c.What, "who": c.Who, "since": c.Since, "port": text(c.Port),
		"origins": or, "candidates": ca, "unchanged": c.Same, "unchecked": c.NoCheck, "blocks": bl, "cuts": c.Cuts, "backupA": text(c.A), "backupB": text(c.B), "unknown": no, "linked": en, "texts": inAPI(texts.Texts{"what": c.T})})
}
