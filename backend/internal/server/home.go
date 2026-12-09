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
	l, err := s.statusReport().PresenceTimeline(ctx, e, or(q.Params.Hours, 24))
	if err != nil {
		return nil, err
	}
	r := api.PresenceTimeline200JSONResponse{}
	for _, f := range l {
		r = append(r, struct {
			Since  time.Time `json:"desde"`
			AtHome bool      `json:"enCasa"`
			Until  time.Time `json:"hasta"`
			Floor  *string   `json:"piso"`
		}{date(f.Since), f.InHome, date(f.Until), f.Floor})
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

// pisoAPI: un piso en la forma del contrato (0.2: con sus medidas y su fondo).
func apiFloor(p inventory.Floor) map[string]any {
	c := []map[string]any{}
	for _, q := range p.Rooms {
		m := map[string]any{"nombre": q.Name, "x": q.X, "y": q.And, "ancho": q.Width, "fondo": q.Background}
		if len(q.Points) > 2 {
			m["puntos"] = q.Points
		}
		c = append(c, m)
	}
	walls := p.Walls
	if walls == nil {
		walls = [][]float64{}
	}
	return map[string]any{"id": p.ID, "titulo": p.Title, "alturaCm": p.HeightCm, "muros": walls, "cuartos": c, "anchoCm": p.WidthCm, "fondoCm": p.BackgroundCm, "fondo": p.Background}
}

// Internet en la forma del contrato (también sale por el flujo en vivo).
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
		if len(l) > 0 && l[0].Start == c.Start { // ya está guardada, y sigue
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
	for _, c := range l { // de la que empezó antes de los 7 días solo cuenta lo de dentro
		down += float32(max(0, c.End-max(c.Start, now-7*series.Day))) / 60
	}
	r.DownMinutes7d = &down
	if len(l) > 0 {
		r.LastOutage = &struct {
			Start   time.Time `json:"inicio"`
			Minutes float32   `json:"minutos"`
		}{date(l[0].Start), float32(l[0].End-l[0].Start) / 60}
	}
	return r, nil
}

func (s *Server) findings(ctx context.Context) ([]reports.Finding, error) {
	return remember(&s.memo, "salud", 30*time.Second, func() ([]reports.Finding, error) {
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
			if f := fault.De(err); f != nil && f.Detail["motivo"] == "protegidos" {
				h := reports.Finding{Level: "problema", Rule: "protegidos", Object: "Puertos protegidos", What: f.Message, Review: "Corregir protegidos.json en el servidor; mientras, no se puede cambiar nada",
					Texts: texts.Texts{"objeto": texts.T("hallazgo.objeto.protegidos"), "revisar": texts.T("hallazgo.protegidos.revisar")}}
				if f.Text != nil {
					h.Texts = h.Texts.With("que", texts.T("hallazgo.protegidos.que", "motivo", *f.Text))
				}
				own = append(own, h)
			}
		}
		if and := f.Syslog; and != nil && and.ConfigCapped > s.c.Now().Unix()-series.Day { //
			own = append(own, reports.Finding{Level: "revisar", Rule: "config_topado", Object: "Syslog", What: fmt.Sprintf("Llegaron más de %d «CONFIG_I» por minuto de un emisor: se descartaron los de más", syslogd.ByConfigMinute),
				Review: "Alguien en la red manda mensajes con la IP del switch o del EWC; los cambios de ese minuto pueden faltar en la línea de tiempo",
				Texts:  texts.Texts{"que": texts.T("hallazgo.config_topado.que", "n", syslogd.ByConfigMinute), "revisar": texts.T("hallazgo.config_topado.revisar")}})
		}
		for _, x := range s.LiveHub.Sources() { // El TP-Link bloqueó la entrada (2 h)
			if x.ID == reading.Tplink && x.Error != nil && *x.Error == reading.TplinkBlocked {
				own = append(own, reports.Finding{Level: "problema", Rule: "tplink_bloqueado", Object: "TP-Link", What: "El TP-Link bloqueó la entrada por demasiados intentos",
					Review: "TPLINK_USUARIO y TPLINK_CONTRASENA en el servidor; el bloqueo dura 2 h y Tonatiuh no reintenta mientras",
					Texts:  texts.Texts{"que": texts.T("hallazgo.tplink_bloqueado.que"), "revisar": texts.T("hallazgo.tplink_bloqueado.revisar")}})
			}
			if x.ID == reading.Tplink && x.Error != nil && *x.Error == reading.TplinkPassword { //: no reintenta solo
				own = append(own, reports.Finding{Level: "problema", Rule: "tplink_contrasena", Object: "TP-Link", What: "El TP-Link no aceptó el usuario o la contraseña",
					Review: "TPLINK_USUARIO y TPLINK_CONTRASENA en el servidor; Tonatiuh no vuelve a intentar hasta que cambien, para no bloquear al dueño fuera de su TP-Link",
					Texts:  texts.Texts{"que": texts.T("hallazgo.tplink_contrasena.que"), "revisar": texts.T("hallazgo.tplink_contrasena.revisar")}})
			}
			if x.ID == reading.Tplink && x.Error != nil && *x.Error == reading.TplinkRejection { // Un 403 al entrar
				own = append(own, reports.Finding{Level: "problema", Rule: "tplink_rechazo", Object: "TP-Link", What: "El TP-Link rechazó la entrada (la contraseña o el protocolo)",
					Review: "TPLINK_USUARIO y TPLINK_CONTRASENA en el servidor; si están bien, el aparato pide otro protocolo y hay que reportarlo. Tonatiuh no vuelve a intentar hasta que cambien los secretos",
					Texts:  texts.Texts{"que": texts.T("hallazgo.tplink_rechazo.que"), "revisar": texts.T("hallazgo.tplink_rechazo.revisar")}})
			}
		}
		own = append(own, s.limitNear(ctx)...)
		own = append(own, s.oddAddresses()...)
		not, errNot := s.scheduledFindings(ctx)
		own, err = append(own, not...), errors.Join(err, errNot)
		l = append(own, l...)
		return l, err
	})
}

func (s *Server) incidents(ctx context.Context, days int) ([]api.Incident, error) {
	return remember(&s.memo, "incidentes "+strconv.Itoa(days), 30*time.Second, func() ([]api.Incident, error) {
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
				When   time.Time              `json:"cuando"`
				Source api.IncidentLineSource `json:"fuente"`
				Text   string                 `json:"texto"`
				Texts  *api.Texts             `json:"textos,omitempty"`
			}, 0, len(i.Timeline))
			for _, and := range i.Timeline {
				x.Line = append(x.Line, struct {
					When   time.Time              `json:"cuando"`
					Source api.IncidentLineSource `json:"fuente"`
					Text   string                 `json:"texto"`
					Texts  *api.Texts             `json:"textos,omitempty"`
				}{date(and.TS), api.IncidentLineSource(and.Source), and.Text, inAPI(and.Texts)})
			}
			r = append(r, x)
		}
		return r, nil
	})
}

// Resumen de la portada (también sale por el flujo en vivo).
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
	for _, x := range h { // «por revisar» son hallazgos; «problemas», equipos (la lista de la portada)
		if x.Level != "info" {
			r.ToReview++
		}
	}
	changed := s.changedMac()
	for _, v := range s.pending() {
		if changed[v.MAC] != nil { // se sabe quién parece: lo dice Salud
			continue
		}
		if s.c.Now().Unix()-v.Last <= series.Day {
			r.UnknownToday++
		}
	}
	r.Devices = []struct {
		State api.SummaryDevicesState `json:"estado"`
		Id    openapi_types.UUID      `json:"id"`
	}{}
	if p := s.LiveHub.Snapshot().GatewayProbe; p != nil && !p.OK && s.freshSource(reading.Probes) { // 0.2: sin equipos que vigilar, la puerta de enlace
		r.Problems++
		r.State = "caido"
	}
	for _, e := range s.Inventory.Snapshot().Current() {
		state, _ := s.LiveHub.State(e.ID)
		r.Devices = append(r.Devices, struct {
			State api.SummaryDevicesState `json:"estado"`
			Id    openapi_types.UUID      `json:"id"`
		}{api.SummaryDevicesState(state), uid(e.ID)})
		if e.Stage != inventory.InUse || state != "caido" && state != "aviso" {
			continue
		}
		r.Problems++
		if r.State != "caido" {
			r.State = api.SummaryState(state)
		}
	}
	r.Traffic = []struct {
		Link   openapi_types.UUID `json:"enlace"`
		InBps  float32            `json:"entradaBps"`
		OutBps float32            `json:"salidaBps"`
	}{}
	for _, e := range s.links() {
		if e.in != nil && e.out != nil {
			r.Traffic = append(r.Traffic, struct {
				Link   openapi_types.UUID `json:"enlace"`
				InBps  float32            `json:"entradaBps"`
				OutBps float32            `json:"salidaBps"`
			}{uid(e.ID), float32(*e.in), float32(*e.out)})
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

// ResumenPared es el mismo, sin lo que se escribe en un puerto.
func WallSummary(r api.Summary) api.Summary {
	if r.Plan != nil {
		p := WallPlan(*r.Plan)
		r.Plan = &p
	}
	return r
}

// ── cámaras ─────────────────────────────────────────────────────────────────

func (s *Server) ListCameras(context.Context, api.ListCamerasRequestObject) (api.ListCamerasResponseObject, error) {
	r, f := api.ListCameras200JSONResponse{}, s.LiveHub.Snapshot()
	for _, e := range s.Inventory.Snapshot().Current() {
		for _, x := range e.Streams {
			c := api.Camera{Id: live.Stream(e, x), Device: uid(e.ID), Channel: or(x.Channel, 1), Name: e.Name, Location: location(e.Location), State: "desconocido"}
			if x.Channel != nil {
				c.Name += " " + strconv.Itoa(*x.Channel)
			}
			if d, there := f.Cameras[live.Stream(e, x)]; there {
				c.Codec, c.State = text(d.Codec), "caido"
				if d.OK {
					c.State = "ok"
				}
			}
			r = append(r, c)
		}
	}
	return r, nil
}

// FlujoCamara: {camara} es el id que da listarCamaras. El permiso dura 2 minutos y solo sirve a esta sesión; las rutas ya lo llevan.
func (s *Server) CameraStream(ctx context.Context, q api.CameraStreamRequestObject) (api.CameraStreamResponseObject, error) {
	for _, e := range s.Inventory.Snapshot().Current() {
		for _, x := range e.Streams {
			n := live.Stream(e, x)
			if n != q.Camera {
				continue
			}
			if _, there := s.LiveHub.Snapshot().Cameras[n]; !there {
				return nil, fault.NotAvailable("recolector", "El video de esa cámara todavía no está listo").T("error.camara.no_lista")
			}
			expires := s.c.Now().Add(lasts)
			k := s.videoSigning(n, de(ctx).ses.ID, expires.Unix())
			v := "?" + url.Values{"src": {n}, "clave": {k}}.Encode()
			return api.CameraStream200JSONResponse{Webrtc: "/video/ws" + v, Mse: "/video/mse" + v, Key: k, Expires: expires.UTC()}, nil
		}
	}
	return nil, fault.NotFound("Esa cámara no existe").T("error.camara.no_existe")
}

// fuenteFresca: ya leyó y no está caída (una vieja no dice cómo están las cosas ahora).
func (s *Server) freshSource(id string) bool {
	for _, f := range s.LiveHub.Sources() {
		if f.ID == id {
			return f.State != "caido"
		}
	}
	return false
}
