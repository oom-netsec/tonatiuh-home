package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/modules/home"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/texts"
)

const daysByApprove = 30

func (s *Server) ListDevices(ctx context.Context, q api.ListDevicesRequestObject) (api.ListDevicesResponseObject, error) {
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	bound, searches := o(q.Params.Limit, 100), strings.ToLower(strings.TrimSpace(o(q.Params.Q, "")))
	role := de(ctx).ses.Role
	var l []*inventory.Device
	for _, e := range s.Inventory.Snapshot().Devices {
		if (q.Params.Type != nil && e.Type != *q.Params.Type) || (q.Params.Stage != nil && e.Stage != *q.Params.Stage) || (q.Params.Stage == nil && e.Stage == inventory.Retired) {
			continue // retired ones only show when asked for
		}
		if searches != "" && !strings.Contains(strings.ToLower(e.Name+" "+e.Model+" "+e.Owner+" "+strings.Join(e.MACs(), " ")+" "+s.LiveHub.IPOf(e)+s.fromToken(e, role)), searches) {
			continue
		}
		if q.Params.Label != nil && (role == sessions.Wall || !allCarries(e, *q.Params.Label)) {
			continue
		}
		l = append(l, e)
	}
	r := api.ListDevices200JSONResponse{Data: []api.Device{}}
	for i := int(min(n, int64(len(l)))); i < len(l) && len(r.Data) < bound; i++ {
		r.Data = append(r.Data, s.device(ctx, l[i]))
	}
	if end := int(n) + len(r.Data); end < len(l) && len(r.Data) > 0 {
		c := strconv.Itoa(end)
		r.Next = &c
	}
	return r, nil
}

func (s *Server) find(id string) (*inventory.Device, error) {
	if e := s.Inventory.Snapshot().Device(id); e != nil {
		return e, nil
	}
	return nil, fault.NotFound("That device doesn't exist").T("error.device.not_found")
}

func (s *Server) Device(ctx context.Context, q api.DeviceRequestObject) (api.DeviceResponseObject, error) {
	e, err := s.find(q.Device)
	if err != nil {
		return nil, err
	}
	return api.Device200JSONResponse(s.device(ctx, e)), nil
}

func (s *Server) CreateDevice(ctx context.Context, q api.CreateDeviceRequestObject) (api.CreateDeviceResponseObject, error) {
	e, err := s.Inventory.Create(ctx, s.actor(ctx), newer(*q.Body, s.interfaces(ctx, "interfaces")))
	if err != nil {
		return nil, err
	}
	return api.CreateDevice201JSONResponse(s.device(ctx, e)), nil
}

func (s *Server) EditDevice(ctx context.Context, q api.EditDeviceRequestObject) (api.EditDeviceResponseObject, error) {
	var n *inventory.New
	if q.Body.Changes != nil {
		x := newer(*q.Body.Changes, s.interfaces(ctx, "changes", "interfaces"))
		n = &x
	}
	if q.Params.XPin != nil { // With a good PIN, changing IP, MAC or stream keeps the video password; a bad one changes nothing
		p := de(ctx)
		if err := s.Actions.PIN(ctx, *q.Params.XPin, p.ses.User, p.ip, "editDevice", "/devices/"+q.Device); err != nil {
			return nil, err
		}
		if n != nil {
			n.KeepSecret = true
		}
	}
	e, err := s.Inventory.Edit(ctx, s.actor(ctx), q.Device, q.Body.Revision, n)
	if err != nil {
		if f := fault.From(err); f != nil && f.Code == "revision" { // so the difference can be seen
			if x := s.Inventory.Snapshot().Device(q.Device); x != nil {
				return nil, f.Con(map[string]any{"current": s.device(ctx, x)})
			}
		}
		return nil, err
	}
	return api.EditDevice200JSONResponse(s.device(ctx, e)), nil
}

func (s *Server) DeleteDevice(ctx context.Context, q api.DeleteDeviceRequestObject) (api.DeleteDeviceResponseObject, error) {
	if err := s.Inventory.Delete(ctx, s.actor(ctx), q.Device, q.Params.Confirm); err != nil {
		return nil, err
	}
	return api.DeleteDevice204Response{}, s.LiveHub.Forget()
}

func (s *Server) RetireDevice(ctx context.Context, q api.RetireDeviceRequestObject) (api.RetireDeviceResponseObject, error) {
	e, err := s.Inventory.Retire(ctx, s.actor(ctx), q.Device)
	if err != nil {
		return nil, err
	}
	return api.RetireDevice200JSONResponse(s.device(ctx, e)), nil
}

func (s *Server) ReactivateDevice(ctx context.Context, q api.ReactivateDeviceRequestObject) (api.ReactivateDeviceResponseObject, error) {
	e, err := s.Inventory.Reactivate(ctx, s.actor(ctx), q.Device)
	if err != nil {
		return nil, err
	}
	return api.ReactivateDevice200JSONResponse(s.device(ctx, e)), nil
}

func (s *Server) MoveDevice(ctx context.Context, q api.MoveDeviceRequestObject) (api.MoveDeviceResponseObject, error) {
	e, err := s.Inventory.Move(ctx, s.actor(ctx), q.Device, *fromLocation(q.Body))
	if err != nil {
		return nil, err
	}
	return api.MoveDevice200JSONResponse(s.device(ctx, e)), nil
}

func (s *Server) RemoveLocation(ctx context.Context, q api.RemoveLocationRequestObject) (api.RemoveLocationResponseObject, error) {
	e, err := s.Inventory.RemoveLocation(ctx, s.actor(ctx), q.Device)
	if err != nil {
		return nil, err
	}
	return api.RemoveLocation200JSONResponse(s.device(ctx, e)), nil
}

func (s *Server) SetSecret(ctx context.Context, q api.SetSecretRequestObject) (api.SetSecretResponseObject, error) {
	e, err := s.find(q.Device)
	if err != nil {
		return nil, err
	}
	if len(e.Streams) == 0 {
		return nil, fault.Conflict("no_video", "That device has no video").T("error.device.no_video")
	}
	if q.Body.User == "" || q.Body.Password == "" || len(q.Body.User) > 64 || len(q.Body.Password) > 128 {
		return nil, fault.Invalid("secret", "User up to 64 characters and password up to 128").T("error.device.secret")
	}
	if err := s.Collector.Request(ctx, "PUT", "/cameras/"+e.ID+"/secret", home.Credential{User: q.Body.User, Password: q.Body.Password}, nil); err != nil {
		return nil, noCollector(err)
	}
	return api.SetSecret204Response{}, s.Inventory.SetSecret(ctx, s.actor(ctx), e.ID)
}

func noCollector(err error) error {
	if f := fault.From(err); f == nil || strings.HasPrefix(f.Code, "signature") {
		return fault.NotAvailable("collector", "The collector isn't responding").T("error.collector.not_answering")
	}
	return err
}

func revision(r inventory.Revision, role string) (api.Revision, error) {
	x := api.Revision{Id: uid(r.ID), When: r.When, Who: r.Who, Object: r.Object, ObjectId: r.ObjectID, Summary: r.Summary, Undone: r.Undone}
	for _, p := range []struct {
		de *string
		a  **map[string]any
	}{{de: r.Before, a: &x.Before}, {de: r.After, a: &x.After}} {
		if p.de != nil {
			m := map[string]any{}
			if err := json.Unmarshal([]byte(*p.de), &m); err != nil {
				return x, err
			}
			noReservation(m, role)
			*p.a = &m
		}
	}
	return x, nil
}

func (s *Server) Revisions(ctx context.Context, q api.RevisionsRequestObject) (api.RevisionsResponseObject, error) {
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	bound := o(q.Params.Limit, 100)
	l, err := s.Inventory.Revisions(ctx, "device", q.Device, n, bound+1)
	if err != nil {
		return nil, err
	}
	if len(l) == 0 && n == 0 { // a deleted device keeps its own
		return nil, fault.NotFound("That device doesn't exist").T("error.device.not_found")
	}
	r := api.Revisions200JSONResponse{Data: []api.Revision{}}
	for i, x := range l {
		if i == bound {
			c := strconv.FormatInt(l[i-1].N, 10)
			r.Next = &c
			break
		}
		y, err := revision(x, de(ctx).ses.Role)
		if err != nil {
			return nil, err
		}
		r.Data = append(r.Data, y)
	}
	return r, nil
}

func (s *Server) Undo(ctx context.Context, q api.UndoRequestObject) (api.UndoResponseObject, error) {
	r, err := s.Inventory.Undo(ctx, s.actor(ctx), q.Revision)
	if err != nil {
		return nil, err
	}
	x, err := revision(r, de(ctx).ses.Role)
	return api.Undo200JSONResponse(x), err
}

// ── pending and replacement ─────────────────────────────────────────────────

// pending: MACs seen in the last 30 days that belong to no current device.
func (s *Server) pending() []series.Seen {
	inv, cut := s.Inventory.Snapshot(), s.c.Now().Unix()-daysByApprove*series.Day
	r := []series.Seen{}
	for m, v := range s.Series.SeenAll() {
		if v.Last >= cut && inv.FromMAC(m) == nil {
			r = append(r, v)
		}
	}
	slices.SortFunc(r, func(a, b series.Seen) int { return cmp.Or(cmp.Compare(b.Last, a.Last), cmp.Compare(a.MAC, b.MAC)) })
	return r
}

// changedMac: a private MAC with no device, on the fixed IP of one no longer seen with its own, is that device with a new MAC. It is offered, never applied on its own.
func (s *Server) changedMac() map[string]*inventory.Device {
	r, inv, seen := map[string]*inventory.Device{}, s.Inventory.Snapshot(), s.Series.SeenAll()
	for _, v := range s.pending() {
		if !reading.PrivateMAC(v.MAC) || v.IP == "" {
			continue
		}
		for _, e := range inv.Current() {
			if e.FixedIP() == v.IP && !slices.ContainsFunc(e.MACs(), func(m string) bool { return seen[m].Last > v.Last-minTen }) {
				r[v.MAC] = e
			}
		}
	}
	return r
}

const minTen = 600

// oddAddresses for Health: at an IP other than its own, or with another MAC.
func (s *Server) oddAddresses() (l []reports.Finding) {
	f := s.LiveHub.Snapshot()
	for _, e := range s.Inventory.Snapshot().Current() {
		if ip, must := f.OtherIP(e); ip != "" {
			l = append(l, reports.Finding{Level: "review", Rule: "different_ip", Object: e.Name, Device: &e.ID, What: "Seen at a different IP: " + ip + "; it should be " + must, Review: "The modem's reservation or the IP set on the device. The expected one is still monitored",
				Texts: texts.Texts{"what": texts.T("finding.different_ip.what", "ip", ip, "must", must), "review": texts.T("finding.different_ip.review")}})
		}
	}
	m := s.changedMac()
	for _, k := range slices.Sorted(maps.Keys(m)) {
		l = append(l, reports.Finding{Level: "review", Rule: "mac_changed", Object: m[k].Name, Device: &m[k].ID, What: "Its MAC seems to have changed: " + k + " (private) is using its IP, " + m[k].FixedIP(), Review: "If it's the same device, assign it that MAC or turn off its private address",
			Texts: texts.Texts{"what": texts.T("finding.mac_changed.what", "mac", k, "ip", m[k].FixedIP()), "review": texts.T("finding.mac_changed.review")}})
	}
	return l
}

func (s *Server) ListPending(context.Context, api.ListPendingRequestObject) (api.ListPendingResponseObject, error) {
	if s.readNothing() {
		return nil, noData("from the network", "error.no_data.network")
	}
	r := api.ListPending200JSONResponse{}
	changed := s.changedMac()
	for _, v := range s.pending() {
		r = append(r, api.Pending{Mac: v.MAC, PrivateMac: reading.PrivateMAC(v.MAC), Vendor: s.OUI.Vendor(v.MAC), Ip: text(v.IP), Where: s.rawWhere(v.MAC, v.Where, v.Last), First: date(v.First), Last: date(v.Last), MacChangedFrom: deviceId(changed[v.MAC]), Texts: inAPI(s.tWhere(s.rawWhere(v.MAC, v.Where, v.Last)))})
	}
	return r, nil
}

func (s *Server) seen(mac string) (inventory.Seen, bool) {
	v, there := s.Series.SeenAll()[mac]
	return inventory.Seen{MAC: mac, IP: v.IP, Where: v.Where, Vendor: s.OUI.Vendor(mac)}, there
}

func (s *Server) Approve(ctx context.Context, q api.ApproveRequestObject) (api.ApproveResponseObject, error) {
	return api.Approve204Response{}, s.Inventory.Approve(ctx, s.actor(ctx), q.Body.Macs, s.seen)
}

// ApproveAll (0.1): everything pending, MaxApprove at a time, each with its suggested name.
func (s *Server) ApproveAll(ctx context.Context, _ api.ApproveAllRequestObject) (api.ApproveAllResponseObject, error) {
	var macs []string
	for _, v := range s.pending() {
		macs = append(macs, v.MAC)
	}
	suggested := func(m string) (inventory.Seen, bool) {
		v, there := s.seen(m)
		v.Name = s.suggestedName(m)
		return v, there
	}
	n := 0
	for l := range slices.Chunk(macs, inventory.MaxApprove) {
		if err := s.Inventory.Approve(ctx, s.actor(ctx), l, suggested); err != nil {
			return nil, err
		}
		n += len(l)
	}
	return api.ApproveAll200JSONResponse{Approved: n}, nil
}

func (s *Server) ReplacementPlan(_ context.Context, q api.ReplacementPlanRequestObject) (api.ReplacementPlanResponseObject, error) {
	f := s.Inventory.Snapshot()
	e, _, err := f.CanReplace(q.Params.Old, q.Params.Mac)
	if err != nil {
		return nil, err
	}
	n, there := s.seen(q.Params.Mac)
	if !there {
		return nil, fault.Invalid("mac", "%s hasn't been seen on the network", q.Params.Mac).T("error.device.not_seen", "mac", q.Params.Mac)
	}
	p := api.Plan{Name: e.Name, Inherits: []string{"name", "type", "notes", "monitoring"}, Steps: []string{}}
	tt := texts.Texts{"inherits.0": texts.T("plan.inherits.name"), "inherits.1": texts.T("plan.inherits.type"), "inherits.2": texts.T("plan.inherits.notes"), "inherits.3": texts.T("plan.inherits.monitoring")}
	inherits := func(si bool, t string, x texts.Text) {
		if si {
			tt["inherits."+strconv.Itoa(len(p.Inherits))] = x
			p.Inherits = append(p.Inherits, t)
		}
	}
	step := func(si bool, t string, x texts.Text) {
		if si {
			tt["steps."+strconv.Itoa(len(p.Steps))] = x
			p.Steps = append(p.Steps, t)
		}
	}
	if ip := s.LiveHub.IPOf(e); ip != "" && !strings.HasPrefix(ip, "169.254.") { // the device makes that one up when there is no DHCP
		step(true, "If "+ip+" is reserved on the modem, move the reservation to MAC "+n.MAC+"; if it's static on the device, set it on the new one.", texts.T("plan.step.ip", "ip", ip, "mac", n.MAC))
	}
	vs := s.Series.SeenAll()
	for _, m := range e.MACs() {
		if v, there := s.seen(m); there && v.Where != n.Where {
			va, nd := s.rawWhere(m, v.Where, vs[m].Last), s.rawWhere(n.MAC, n.Where, vs[n.MAC].Last)
			a, z := s.tWhere(va)["where"], s.tWhere(nd)["where"]
			if t := "The old one was on " + va + " and the new one is on " + nd + ": make sure that's the right place."; a.Key != "" && z.Key != "" {
				step(true, t, texts.T("plan.step.different_location", "before", a, "now", z))
			} else {
				p.Steps = append(p.Steps, t)
			}
			break
		}
	}
	inherits(e.Location != nil, "location on the floor plan", texts.T("plan.inherits.location"))
	step(e.Location != nil, "It inherits the location on the floor plan: make sure it's installed in the same spot.", texts.T("plan.step.location"))
	inherits(e.NetworkRole.Presence, "presence", texts.T("plan.inherits.presence"))
	inherits(len(e.Streams) > 0, "video", texts.T("plan.inherits.video"))
	step(len(e.Streams) > 0, "Set the camera password again: the previous one belonged to the other device.", texts.T("plan.step.video"))
	inherits(slices.ContainsFunc(f.Links, func(x inventory.Link) bool { return x.A.Device == e.ID || x.B.Device == e.ID }), "links and position on the diagram", texts.T("plan.inherits.links"))
	step(reading.PrivateMAC(n.MAC), "The new one uses a private MAC: turn that off on the device, or it'll lose its name when the MAC changes.", texts.T("plan.step.private_mac"))
	p.Texts = inAPI(tt)
	return api.ReplacementPlan200JSONResponse(p), nil
}

func (s *Server) Replace(ctx context.Context, q api.ReplaceRequestObject) (api.ReplaceResponseObject, error) {
	e, err := s.Inventory.Replace(ctx, s.actor(ctx), q.Body.Old.String(), q.Body.Mac, s.seen)
	if err != nil {
		return nil, err
	}
	return api.Replace200JSONResponse(s.device(ctx, e)), nil
}

func (s *Server) Catalogs(context.Context, api.CatalogsRequestObject) (api.CatalogsResponseObject, error) {
	return api.Catalogs200JSONResponse{Types: inventory.Types, Icons: inventory.Icons}, nil
}

func (s *Server) Guides(_ context.Context, q api.GuidesRequestObject) (api.GuidesResponseObject, error) {
	return api.Guides200JSONResponse(s.guides[string(o(q.Params.Language, "en"))]), nil
}

// ── devices ─────────────────────────────────────────────────────────────────

func (s *Server) fromType(typ, name, keyName string) (*inventory.Device, error) {
	if e := s.Inventory.Snapshot().FromType(typ); e != nil {
		return e, nil
	}
	return nil, fault.NotFound("There is no %s in the inventory", name).T(keyName)
}

func (s *Server) Bambu(context.Context, api.BambuRequestObject) (api.BambuResponseObject, error) {
	r, err := s.BambuNow()
	if err != nil {
		return nil, err
	}
	return api.Bambu200JSONResponse(r), nil
}

// bambu: the device and the last reading. Online also requires the source to still be alive.
func (s *Server) bambu() (e *inventory.Device, d reading.BambuData, rejected bool, err error) {
	if e, err = s.fromType("printer3d", "3D printer", "error.device.no_printer3d"); err != nil {
		return nil, d, false, err
	}
	for _, f := range s.LiveHub.Sources() {
		if f.ID == reading.Bambu {
			rejected = f.Error != nil && *f.Error == bambu.ErrRejected.Error()
			if x := s.LiveHub.Snapshot().Bambu; x != nil {
				d = *x
				d.Online = d.Online && f.State != "down" && !rejected
				return e, d, rejected, nil
			}
		}
	}
	if rejected {
		return nil, d, true, fault.NotAvailable("no_data", "%v", bambu.ErrRejected).T("error.bambu.rejected")
	}
	return nil, d, false, noData("from the 3D printer", "error.no_data.printer3d")
}

// BambuNow in the contract's shape (it also goes out on the live stream).
func (s *Server) BambuNow() (api.Bambu, error) {
	e, d, rejected, err := s.bambu()
	if err != nil {
		return api.Bambu{}, err
	}
	errors := d.Errors
	if rejected {
		errors = append([]string{bambu.ErrRejected.Error()}, errors...)
	}
	var cover *string
	if d.Cover {
		x := "/api/v1/devices/bambu/cover"
		cover = &x
	}
	t := texts.Texts{}
	for i, x := range errors { // each one with its key, so a Spanish screen reads it in Spanish
		if k := bambuText(x); k != nil {
			t = t.Con(fmt.Sprint("errors.", i), *k)
		}
	}
	return pass[api.Bambu](map[string]any{"device": e.ID, "online": d.Online, "state": d.State, "progress": d.Progress, "layer": d.Layer, "layers": d.Layers, "remainingS": d.RemainingS, "ends": d.Ends,
		"task": d.Task, "cover": cover, "camera": nil, "nozzle": d.Nozzle, "bed": d.Bed, "light": d.Light, "ams": d.AMS, "amsHumidity": d.AMSHumidity, "errors": errors, "read": d.Read,
		"texts": inAPI(t)})
}

// bambuText: the key of one of the printer's notices or errors (the reading carries them in English).
func bambuText(x string) *texts.Text {
	var t texts.Text
	switch {
	case x == bambu.ErrRejected.Error():
		t = texts.T("error.bambu.rejected")
	case strings.HasPrefix(x, "Warning HMS_"):
		t = texts.T("bambu.hms", "code", strings.TrimPrefix(x, "Warning "))
	case strings.HasPrefix(x, "Error "):
		t = texts.T("bambu.error", "code", strings.TrimPrefix(x, "Error "))
	default:
		return nil
	}
	return &t
}

func (s *Server) BambuCover(ctx context.Context, _ api.BambuCoverRequestObject) (api.BambuCoverResponseObject, error) {
	_, d, _, err := s.bambu()
	if err != nil {
		return nil, err
	}
	if !d.Cover {
		return nil, fault.NotFound("This print has no preview").T("error.bambu.no_cover")
	}
	ctx, end := context.WithTimeout(ctx, 30*time.Second)
	defer end()
	var img []byte
	if err := s.Collector.Request(ctx, "GET", "/bambu/cover", nil, &img); err != nil {
		return nil, noCollector(err)
	}
	return api.BambuCover200ImagepngResponse{Body: bytes.NewReader(img), ContentLength: int64(len(img))}, nil
}

// BambuLight goes through the executor, like every change; no PIN (§7), admin only.
func (s *Server) BambuLight(ctx context.Context, q api.BambuLightRequestObject) (api.BambuLightResponseObject, error) {
	e, d, _, err := s.bambu()
	if err != nil {
		return nil, err
	}
	if !d.Online {
		return nil, fault.Conflict("disconnected", "The 3D printer is offline").T("error.bambu.disconnected")
	}
	p := de(ctx)
	return api.BambuLight204Response{}, s.Actions.Light(ctx, q.Body.On, d.Light, p.ses.User, p.ip, e.ID, e.Name)
}

func (s *Server) Printer(context.Context, api.PrinterRequestObject) (api.PrinterResponseObject, error) {
	e, err := s.fromType("printer", "printer", "error.device.no_printer")
	if err != nil {
		return nil, err
	}
	d := s.LiveHub.Snapshot().Printer
	if d == nil {
		return nil, noData("from the printer", "error.no_data.printer")
	}
	// online = it answers; stopped or out of paper is something else (that goes in its state)
	sources := map[string]string{}
	for _, f := range s.LiveHub.Sources() {
		sources[f.ID] = f.State
	}
	online := sources[reading.Printer] == "ok"
	if x, there := s.LiveHub.Snapshot().Probes[e.ID]; there && sources[reading.Probes] != "down" {
		online = x.OK
	}
	return pass[api.Printer200JSONResponse](map[string]any{"device": e.ID, "state": d.State, "online": online, "inks": d.Inks})
}

func (s *Server) Computers(context.Context, api.ComputersRequestObject) (api.ComputersResponseObject, error) {
	r, f := api.Computers200JSONResponse{}, s.LiveHub.Snapshot()
	for _, e := range s.Inventory.Snapshot().Current() {
		_, withAgent := f.Agents[e.ID]
		if !withAgent && e.Rule() != "computer" && (e.NetworkRole.Rule != nil || e.Type != "computer") { // enrolling from the UI sets no rule
			continue
		}
		x := api.Computer{Device: uid(e.ID)}
		if d, there := f.PC(e); there {
			x.Cpu, x.Ram, x.Disk, x.UptimeH, x.Ssh, x.Read = f32(d.CPU), f32(d.RAM), f32(d.Disk), f32(d.OnH), d.SSH, notZero(d.Read)
			disks := make([]struct {
				Name string   `json:"name"`
				Pct  *float32 `json:"pct"`
			}, len(d.Disks))
			for i, y := range d.Disks {
				disks[i].Name, disks[i].Pct = y.Name, f32(y.Pct)
			}
			x.Disks = &disks
		}
		if d, there := f.Agent(e); there { // the agent's data goes over the PC's MQTT data
			x.Cpu, x.Ram, x.UptimeH, x.Read, x.Patches, x.PatchesCheckedAt = f32(d.CPU), f32(d.RAM), f32(d.OnH), notZero(d.Read), d.Patches, d.ReviewedPatches
			if d.SO != "" {
				x.Os = &d.SO
			}
			disks := make([]struct {
				Name string   `json:"name"`
				Pct  *float32 `json:"pct"`
			}, len(d.Disks))
			for i, y := range d.Disks {
				disks[i].Name, disks[i].Pct = y.Name, f32(y.Pct)
			}
			x.Disks = &disks
			var services []struct {
				Active bool   `json:"active"`
				Name   string `json:"name"`
			}
			for _, y := range d.Services {
				if slices.Contains(e.Token.Services, y.Name) {
					services = append(services, struct {
						Active bool   `json:"active"`
						Name   string `json:"name"`
					}{Active: y.Active, Name: y.Name})
				}
			}
			if d.Services != nil {
				x.Services = &services
			}
		}
		r = append(r, x)
	}
	return r, nil // one that hasn't reported goes with everything null: a null `read` means "not reported"
}

// RouterTplink: its clients are the MACs the switch learned on its port, not counting the router itself.
func (s *Server) RouterTplink(context.Context, api.RouterTplinkRequestObject) (api.RouterTplinkResponseObject, error) {
	e, err := s.fromType("router", "router", "error.device.no_router")
	if err != nil {
		return nil, err
	}
	if s.LiveHub.Snapshot().Switch == nil {
		return nil, noData("from the switch", "error.no_data.switch")
	}
	state, _ := s.LiveHub.State(e.ID)
	r := api.RouterTplink200JSONResponse{Device: uid(e.ID), Online: state == "ok" || state == "warning"}
	theirs := e.MACs()
	for _, p := range s.LiveHub.Snapshot().Ports() {
		n, es := 0, false
		for _, m := range p.MACs {
			if slices.Contains(theirs, m.MAC) {
				es = true
			} else {
				n++
			}
		}
		if es {
			r.Clients = &n
		}
	}
	return r, nil
}

// history of some MACs in the contract's shape. Empty, with null first and last, if they have never been seen.
func (s *Server) history(ctx context.Context, macs []string, days *int) (api.Record, error) {
	r := api.Record{Days: o(days, 7)}
	x, err := s.statusReport().Record(ctx, macs, r.Days)
	if err != nil {
		return r, err
	}
	if x == nil {
		x = &reports.Record{ByAP: map[string]int{}, ByBand: map[string]int{}, SSIDs: []string{}, IPs: []string{}, Ports: []string{}}
	} else {
		r.First, r.Last = pDate(&x.First), pDate(&x.Last)
	}
	r.Minutes, r.ByAp, r.ByBand, r.Ssids = x.Minutes, x.ByAP, x.ByBand, x.SSIDs
	r.PerHour, r.Hops, r.Exits, r.Ips, r.Ports = x.ByHour[:], x.Jumps, x.Exits, x.IPs, x.Ports
	if v := x.Signal; v != nil {
		r.Signal = &struct {
			Avg float32 `json:"avg"`
			Max float32 `json:"max"`
			Min float32 `json:"min"`
		}{Max: float32(v.Max), Min: float32(v.Min), Avg: float32(v.Avg)}
	}
	return r, nil
}

func (s *Server) Record(ctx context.Context, q api.RecordRequestObject) (api.RecordResponseObject, error) {
	e, err := s.find(q.Device)
	if err != nil {
		return nil, err
	}
	r, err := s.history(ctx, e.MACs(), q.Params.Days)
	r.Device = uid(e.ID)
	return api.Record200JSONResponse(r), err
}

func (s *Server) MacRecord(ctx context.Context, q api.MacRecordRequestObject) (api.MacRecordResponseObject, error) {
	r, err := s.history(ctx, []string{q.Mac}, q.Params.Days)
	if err == nil && r.First == nil {
		err = fault.NotFound("That has never been seen on the network").T("error.device.never_seen")
	}
	if err != nil {
		return nil, err
	}
	return api.MacRecord200JSONResponse{Mac: q.Mac, Days: r.Days, First: *r.First, Last: *r.Last, Minutes: r.Minutes, ByAp: r.ByAp, ByBand: r.ByBand, Ssids: r.Ssids, Signal: r.Signal,
		PerHour: r.PerHour, Hops: r.Hops, Exits: r.Exits, Ips: r.Ips, Ports: r.Ports}, nil
}
