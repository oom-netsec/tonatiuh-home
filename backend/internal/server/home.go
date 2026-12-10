package server

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/live"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/syslogd"
	"tonatiuh/backend/internal/texts"
)

func (s *Server) present() []api.Presence {
	f := s.LiveHub.Snapshot()
	r := []api.Presence{}
	for _, p := range s.statusReport().Presence(f.Clients(), f.Ports()) {
		r = append(r, api.Presence{Device: uid(p.Device.ID), Name: p.Device.Name, AtHome: p.InHome, Floor: p.Floor, Where: p.Where, View: pDate(p.Seen), Texts: inAPI(p.Texts)})
	}
	return r
}

func (s *Server) Presence(context.Context, api.PresenceRequestObject) (api.PresenceResponseObject, error) {
	return api.Presence200JSONResponse(s.present()), nil
}

func (s *Server) PresenceTimeline(ctx context.Context, q api.PresenceTimelineRequestObject) (api.PresenceTimelineResponseObject, error) {
	e, err := s.find(q.Device)
	if err != nil {
		return nil, err
	}
	l, err := s.statusReport().PresenceTimeline(ctx, e, o(q.Params.Hours, 24))
	if err != nil {
		return nil, err
	}
	r := api.PresenceTimeline200JSONResponse{}
	for _, f := range l {
		r = append(r, struct {
			AtHome bool `json:"atHome"`

			Floor *string   `json:"floor"`
			Since time.Time `json:"since"`

			Until time.Time `json:"until"`
		}{Since: date(f.Since), AtHome: f.InHome, Until: date(f.Until), Floor: f.Floor})
	}
	return r, nil
}

func (s *Server) HomeFloors(context.Context, api.HomeFloorsRequestObject) (api.HomeFloorsResponseObject, error) {
	l := []map[string]any{}
	for _, p := range s.Inventory.Snapshot().Floors {
		l = append(l, apiFloor(p))
	}
	return pass[api.HomeFloors200JSONResponse](l)
}

// apiFloor: a floor in the contract's shape (0.2: with its measurements and its background).
func apiFloor(p inventory.Floor) map[string]any {
	c := []map[string]any{}
	for _, q := range p.Rooms {
		m := map[string]any{"name": q.Name, "x": q.X, "y": q.Y, "width": q.Width, "depth": q.Depth}
		if len(q.Points) > 2 {
			m["points"] = q.Points
		}
		c = append(c, m)
	}
	walls := p.Walls
	if walls == nil {
		walls = [][]float64{}
	}
	return map[string]any{"id": p.ID, "title": p.Title, "heightCm": p.HeightCm, "wallSegments": walls, "rooms": c, "widthCm": p.WidthCm, "depthCm": p.BackgroundCm, "background": p.Background}
}

// InternetNow in the contract's shape (it also goes out on the live stream).
func (s *Server) InternetNow(ctx context.Context) (api.Internet, error) {
	f := s.LiveHub.Snapshot()
	var r api.Internet
	if i := f.Internet; i != nil {
		r.Online, r.Modem, r.LatencyMs, r.LossPct = &i.Online, &i.Modem, f32(i.LatencyMs), f32(i.LossPct)
	}
	if v := f.Speed; v != nil {
		r.DownloadMbps, r.UploadMbps, r.MeasuredSpeed = f32(&v.DownloadMbps), f32(&v.UploadMbps), notZero(f.SpeedIn)
	}
	if c := f.Usage; c != nil {
		r.DownloadUsageBps, r.UploadUsageBps = f32(&c.DownloadBps), f32(&c.UploadBps)
	}
	now := s.c.Now().Unix()
	l, err := s.Series.Outages(ctx, now-30*series.Day)
	if err != nil {
		return r, err
	}
	if c := s.LiveHub.OutageInProgress(); c != nil {
		if len(l) > 0 && l[0].Start == c.Start { // already saved, and still going
			l = l[1:]
		}
		l = append([]series.Outage{*c}, l...)
	}
	for _, c := range l {
		r.Outages30d++
		if c.Start >= now-7*series.Day {
			r.Outages7d++
		}
	}
	down := float32(0)
	for _, c := range l { // of one that started before the 7 days, only what falls inside counts
		down += float32(max(0, c.End-max(c.Start, now-7*series.Day))) / 60
	}
	r.DownMinutes7d = &down
	if len(l) > 0 {
		r.LastOutage = &struct {
			Minutes float32   `json:"minutes"`
			Start   time.Time `json:"start"`
		}{Start: date(l[0].Start), Minutes: float32(l[0].End-l[0].Start) / 60}
	}
	return r, nil
}

func (s *Server) findings(ctx context.Context) ([]reports.Finding, error) {
	return remember(&s.memo, "health", 30*time.Second, func() ([]reports.Finding, error) {
		ctx := context.WithoutCancel(ctx)
		m, err := s.messages(ctx, 30, reports.DomainPattern)
		if err != nil {
			return nil, err
		}
		f := s.LiveHub.Snapshot()
		l, err := s.statusReport().Health(ctx, f.Ports(), f.APs(), f.Clients(), m)
		var own []reports.Finding
		if s.Own != nil {
			own = s.Own()
		}
		if _, err := s.Actions.Available(); err != nil {
			if f := fault.From(err); f != nil && f.Detail["reason"] == "protected" {
				h := reports.Finding{Level: "problem", Rule: "protected", Object: "Protected ports", What: f.Message, Review: "Fix protegidos.json on the server; until then, nothing can be changed",
					Texts: texts.Texts{"object": texts.T("finding.object.protected"), "review": texts.T("finding.protected.review")}}
				if f.Text != nil {
					h.Texts = h.Texts.Con("what", texts.T("finding.protected.what", "reason", *f.Text))
				}
				own = append(own, h)
			}
		}
		if y := f.Syslog; y != nil && y.ConfigCapped > s.c.Now().Unix()-series.Day { //
			own = append(own, reports.Finding{Level: "review", Rule: "config_capped", Object: "Syslog", What: fmt.Sprintf("More than %d “CONFIG_I” per minute arrived from one sender: the extra ones were dropped", syslogd.ByConfigMinute),
				Review: "Someone on the network is sending messages with the switch's or the EWC's IP; changes from that minute may be missing from the timeline",
				Texts:  texts.Texts{"what": texts.T("finding.config_capped.what", "n", syslogd.ByConfigMinute), "review": texts.T("finding.config_capped.review")}})
		}
		for _, x := range s.LiveHub.Sources() { // The TP-Link blocked logins (2 h)
			if x.ID == reading.Tplink && x.Error != nil && *x.Error == reading.TplinkBlocked {
				own = append(own, reports.Finding{Level: "problem", Rule: "tplink_blocked", Object: "TP-Link", What: "The TP-Link blocked logins after too many attempts",
					Review: "TPLINK_USUARIO and TPLINK_CONTRASENA on the server; the block lasts 2 h and Tonatiuh doesn't retry meanwhile",
					Texts:  texts.Texts{"what": texts.T("finding.tplink_blocked.what"), "review": texts.T("finding.tplink_blocked.review")}})
			}
			if x.ID == reading.Tplink && x.Error != nil && *x.Error == reading.TplinkPassword { // it doesn't retry by itself
				own = append(own, reports.Finding{Level: "problem", Rule: "tplink_password", Object: "TP-Link", What: "The TP-Link didn't accept the username or password",
					Review: "TPLINK_USUARIO and TPLINK_CONTRASENA on the server; Tonatiuh won't try again until they change, so the owner is never locked out of their TP-Link",
					Texts:  texts.Texts{"what": texts.T("finding.tplink_password.what"), "review": texts.T("finding.tplink_password.review")}})
			}
			if x.ID == reading.Tplink && x.Error != nil && *x.Error == reading.TplinkRejection { // A 403 on login
				own = append(own, reports.Finding{Level: "problem", Rule: "tplink_rejection", Object: "TP-Link", What: "The TP-Link refused the login (password or protocol)",
					Review: "TPLINK_USUARIO and TPLINK_CONTRASENA on the server; if they're right, the device wants another protocol and it should be reported. Tonatiuh won't try again until the secrets change",
					Texts:  texts.Texts{"what": texts.T("finding.tplink_rejection.what"), "review": texts.T("finding.tplink_rejection.review")}})
			}
		}
		own = append(own, s.limitNear(ctx)...)
		own = append(own, s.oddAddresses()...)
		no, errNot := s.scheduledFindings(ctx)
		own, err = append(own, no...), errors.Join(err, errNot)
		l = append(own, l...)
		return l, err
	})
}

func (s *Server) incidents(ctx context.Context, days int) ([]api.Incident, error) {
	return remember(&s.memo, "incidents "+strconv.Itoa(days), 30*time.Second, func() ([]api.Incident, error) {
		ctx := context.WithoutCancel(ctx)
		m, err := s.messages(ctx, days, reports.IncidentsPatterns...)
		if err != nil {
			return nil, err
		}
		a, err := s.Actions.Done(ctx, s.c.Now().Unix()-int64(days)*series.Day)
		if err != nil {
			return nil, err
		}
		l, err := s.statusReport().Incidents(ctx, days, s.LiveHub.Snapshot().Ports(), m, a)
		if err != nil {
			return nil, err
		}
		r := []api.Incident{}
		for _, i := range l {
			x := api.Incident{Id: date(i.Start).Format(time.RFC3339) + "-" + i.Cause, Start: date(i.Start), End: pDate(i.End), Cause: api.IncidentCause(i.Cause), Title: i.Title, Why: i.Why, Texts: inAPI(i.Texts)}
			x.Line = make([]struct {
				Source api.IncidentLineSource `json:"source"`
				Text   string                 `json:"text"`
				Texts  *api.Texts             `json:"texts,omitempty"`
				When   time.Time              `json:"when"`
			}, 0, len(i.Timeline))
			for _, y := range i.Timeline {
				x.Line = append(x.Line, struct {
					Source api.IncidentLineSource `json:"source"`
					Text   string                 `json:"text"`
					Texts  *api.Texts             `json:"texts,omitempty"`
					When   time.Time              `json:"when"`
				}{When: date(y.TS), Source: api.IncidentLineSource(y.Source), Text: y.Text, Texts: inAPI(y.Texts)})
			}
			r = append(r, x)
		}
		return r, nil
	})
}

// Summary of the home page (it also goes out on the live stream).
func (s *Server) Summary(ctx context.Context) (api.Summary, error) {
	r := api.Summary{State: "ok", Presence: s.present(), Clients: len(s.LiveHub.Snapshot().Clients())}
	var err error
	if e := s.Actions.Current(); e != nil {
		x := s.Action(*e)
		r.Action = &x
	}
	if p := s.Actions.CurrentPlan(); p != nil {
		x, err := s.Plan(*p)
		if err != nil {
			return r, err
		}
		r.Plan = &x
	}
	l := []api.Task{}
	for _, t := range s.Tasks.Current() {
		l = append(l, s.Task(t))
	}
	r.Tasks = &l
	if r.Internet, err = s.InternetNow(ctx); err != nil {
		return r, err
	}
	h, err := s.findings(ctx)
	if err != nil {
		return r, err
	}
	for _, x := range h { // «to review» are findings; «problems», devices (the home page's list)
		if x.Level != "info" {
			r.ToReview++
		}
	}
	changed := s.changedMac()
	for _, v := range s.pending() {
		if changed[v.MAC] != nil { // it is known who it looks like: Health says so
			continue
		}
		if s.c.Now().Unix()-v.Last <= series.Day {
			r.UnknownToday++
		}
	}
	r.Devices = []struct {
		Id    openapi_types.UUID      `json:"id"`
		State api.SummaryDevicesState `json:"state"`
	}{}
	if p := s.LiveHub.Snapshot().GatewayProbe; p != nil && !p.OK && s.freshSource(reading.Probes) { // 0.2: with no devices to monitor, the default gateway
		r.Problems++
		r.State = "down"
	}
	for _, e := range s.Inventory.Snapshot().Current() {
		state, _ := s.LiveHub.State(e.ID)
		r.Devices = append(r.Devices, struct {
			Id    openapi_types.UUID      `json:"id"`
			State api.SummaryDevicesState `json:"state"`
		}{State: api.SummaryDevicesState(state), Id: uid(e.ID)})
		if e.Stage != inventory.InUse || state != "down" && state != "warning" {
			continue
		}
		r.Problems++
		if r.State != "down" {
			r.State = api.SummaryState(state)
		}
	}
	r.Traffic = []struct {
		InBps float32            `json:"inBps"`
		Link  openapi_types.UUID `json:"link"`

		OutBps float32 `json:"outBps"`
	}{}
	for _, e := range s.links() {
		if e.entrance != nil && e.out != nil {
			r.Traffic = append(r.Traffic, struct {
				InBps float32            `json:"inBps"`
				Link  openapi_types.UUID `json:"link"`

				OutBps float32 `json:"outBps"`
			}{Link: uid(e.ID), InBps: float32(*e.entrance), OutBps: float32(*e.out)})
		}
	}
	i, err := s.incidents(ctx, 7)
	if err == nil && len(i) > 0 {
		r.LastOutage = &i[0]
	}
	return r, err
}

func (s *Server) HomeSummary(ctx context.Context, _ api.HomeSummaryRequestObject) (api.HomeSummaryResponseObject, error) {
	r, err := s.Summary(ctx)
	if de(ctx).ses.Role == sessions.Wall {
		r = WallSummary(r)
	}
	return api.HomeSummary200JSONResponse(r), err
}

// WallSummary is the same, without what is written to a port.
func WallSummary(r api.Summary) api.Summary {
	if r.Plan != nil {
		p := WallPlan(*r.Plan)
		r.Plan = &p
	}
	return r
}

// ── cameras ──────────────────────────────────────────────────────────────────

func (s *Server) ListCameras(context.Context, api.ListCamerasRequestObject) (api.ListCamerasResponseObject, error) {
	r, f := api.ListCameras200JSONResponse{}, s.LiveHub.Snapshot()
	for _, e := range s.Inventory.Snapshot().Current() {
		for _, x := range e.Streams {
			c := api.Camera{Id: live.Stream(e, x), Device: uid(e.ID), Channel: o(x.Channel, 1), Name: e.Name, Location: location(e.Location), State: "unknown"}
			if x.Channel != nil {
				c.Name += " " + strconv.Itoa(*x.Channel)
			}
			if d, there := f.Cameras[live.Stream(e, x)]; there {
				c.Codec, c.State = text(d.Codec), "down"
				if d.OK {
					c.State = "ok"
				}
			}
			r = append(r, c)
		}
	}
	return r, nil
}

// CameraStream: {camera} is the id listCameras gives. The permission lasts 2 minutes and only works for this session; the paths carry it.
func (s *Server) CameraStream(ctx context.Context, q api.CameraStreamRequestObject) (api.CameraStreamResponseObject, error) {
	for _, e := range s.Inventory.Snapshot().Current() {
		for _, x := range e.Streams {
			n := live.Stream(e, x)
			if n != q.Camera {
				continue
			}
			if _, there := s.LiveHub.Snapshot().Cameras[n]; !there {
				return nil, fault.NotAvailable("collector", "That camera's video isn't ready yet").T("error.camera.not_ready")
			}
			expires := s.c.Now().Add(lasts)
			k := s.videoSigning(n, de(ctx).ses.ID, expires.Unix())
			v := "?" + url.Values{"src": {n}, "key": {k}}.Encode()
			return api.CameraStream200JSONResponse{Webrtc: "/video/ws" + v, Mse: "/video/mse" + v, Key: k, Expires: expires.UTC()}, nil
		}
	}
	return nil, fault.NotFound("That camera doesn't exist").T("error.camera.not_found")
}

// freshSource: it has read and isn't down (an old one doesn't say how things are now).
func (s *Server) freshSource(id string) bool {
	for _, f := range s.LiveHub.Sources() {
		if f.ID == id {
			return f.State != "down"
		}
	}
	return false
}
