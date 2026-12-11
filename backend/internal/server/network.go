package server

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"math"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/google/uuid"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/modules/cisco"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/series"
	"tonatiuh/backend/internal/sessions"
	"tonatiuh/backend/internal/syslogd"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/wifi"
)

func quality(rssi int) string { return wifi.Quality(float64(rssi)) }

// liveLink is a link with what is known about it now.
type liveLink struct {
	inventory.Link
	mbps          *int
	entrance, out *int64 // of the switch port
}

// links made by hand plus those the network discovers: who is on which AP and which port.
func (s *Server) links() []liveLink {
	inv, f := s.Inventory.Snapshot(), s.LiveHub.Snapshot()
	var r []liveLink
	joined := map[[2]string]int{}
	pair := func(a, b string) [2]string {
		if a > b {
			a, b = b, a
		}
		return [2]string{a, b}
	}
	for _, e := range inv.Links {
		a, b := inv.Device(e.A.Device), inv.Device(e.B.Device)
		if a == nil || b == nil || a.Stage == inventory.Retired || b.Stage == inventory.Retired {
			continue
		}
		joined[pair(a.ID, b.ID)] = len(r)
		r = append(r, liveLink{Link: e})
	}
	discover := func(a, b *inventory.Device, port *string, typ string, mbps int, p *reading.Port) {
		if a == nil || b == nil || a == b {
			return
		}
		k := pair(a.ID, b.ID)
		i, there := joined[k]
		if !there {
			i = len(r)
			joined[k] = i
			r = append(r, liveLink{Link: inventory.Link{ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte("tonatiuh enlace "+k[0]+k[1])).String(),
				A: inventory.End{Device: a.ID}, B: inventory.End{Device: b.ID, Port: port}, Type: typ, Origin: "discovered"}})
		}
		if mbps > 0 {
			r[i].mbps = &mbps
		}
		if p != nil {
			r[i].entrance, r[i].out = p.InBps, p.OutBps
		}
	}
	sw := inv.FromType("switch")
	for _, p := range f.Ports() {
		if p.Neighbor != nil {
			discover(inv.FromAP(cisco.APName(p.Neighbor.Name)), sw, &p.Port, "cable", p.Mbps, &p)
			continue
		}
		var owner *inventory.Device // a router on the port: the rest hangs off it
		for _, m := range p.MACs {
			if e := inv.FromMAC(m.MAC); e != nil && (e.Type == "router" || e.Type == "modem" || len(p.MACs) == 1) {
				owner = e
			}
		}
		discover(owner, sw, &p.Port, "cable", p.Mbps, &p)
		for _, m := range p.MACs {
			if e := inv.FromMAC(m.MAC); e != nil && e != owner && owner != nil && owner.Type == "router" {
				discover(e, owner, nil, "logical", 0, nil)
			}
		}
	}
	for _, c := range f.Clients() {
		discover(inv.FromMAC(c.MAC), inv.FromAP(c.AP), nil, "wifi", c.Mbps, nil)
	}
	return r
}

func link(e liveLink) api.Link {
	r := api.Link{Id: uid(e.ID), Type: api.LinkType(e.Type), Origin: api.LinkOrigin(e.Origin), Mbps: e.mbps}
	r.A.Device, r.A.Port, r.B.Device, r.B.Port = uid(e.A.Device), e.A.Port, uid(e.B.Device), e.B.Port
	return r
}

func (s *Server) diagram(d inventory.Diagram) (api.Diagram, error) {
	inv := s.Inventory.Snapshot()
	r, err := pass[api.Diagram](map[string]any{"id": d.ID, "title": d.Title, "revision": d.Revision, "nodes": inv.Visible(d), "groups": d.Groups, "links": []string{}})
	if err != nil {
		return r, err
	}
	if r.Groups == nil {
		r.Groups = []api.Group{}
	}
	inside := map[string]bool{}
	for _, n := range inv.Visible(d) {
		inside[n.Device] = true
	}
	if d.ID == inventory.Main {
		g := s.common(d, inv)
		r.Groups = append(r.Groups, g)
		for _, e := range *g.Devices { // those of the automatic group are also on the diagram, with their links
			inside[e.String()] = true
		}
	}
	for _, e := range s.links() {
		if inside[e.A.Device] && inside[e.B.Device] {
			r.Links = append(r.Links, link(e))
		}
	}
	return r, nil
}

// fitsInCommon: personal, or "other" last seen on Wi-Fi (the controller's or the TP-Link's).
func (s *Server) fitsInCommon(e *inventory.Device) bool {
	if slices.Contains(inventory.Personal, e.Type) {
		return true
	}
	return e.Type == "other" && slices.ContainsFunc(e.MACs(), func(m string) bool {
		v, there := s.Series.Seen(m)
		return there && (strings.HasPrefix(v.Where, "AP ") || v.Where == reading.ViaTplink)
	})
}

// common: the automatic group. Current devices without a node that are personal, or "other" seen on Wi-Fi, by name;
// below the owner's groups, across their width; the frontend sets the height with its grid.
func (s *Server) common(d inventory.Diagram, inv *inventory.Snapshot) api.Group {
	con := map[string]bool{}
	for _, n := range d.Nodes {
		con[n.Device] = true
	}
	var l []*inventory.Device
	for _, e := range inv.Devices {
		if e.Stage != inventory.Retired && !con[e.ID] && s.fitsInCommon(e) {
			l = append(l, e)
		}
	}
	slices.SortFunc(l, func(a, b *inventory.Device) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.ID, b.ID))
	})
	devices := []openapi_types.UUID{}
	for _, e := range l {
		devices = append(devices, uid(e.ID))
	}
	g, si := api.Group{Id: uid(inventory.Common), Title: "Everyday devices", Color: "#e5e7eb", Width: 400, Automatic: new(true), Devices: &devices,
		Texts: inAPI(texts.Texts{"title": texts.T("diagram.group.common")})}, false
	var x0, x1 float64
	for _, x := range d.Groups {
		if !si {
			x0, x1, si = x.X, x.X+x.Width, true
		}
		x0, x1 = min(x0, x.X), max(x1, x.X+x.Width)
		g.Y = max(g.Y, float32(x.Y+x.Height+40))
	}
	if si {
		g.X, g.Width = float32(x0), float32(max(400, x1-x0))
	}
	return g
}

func (s *Server) Diagram(_ context.Context, q api.DiagramRequestObject) (api.DiagramResponseObject, error) {
	d, there := s.Inventory.Snapshot().Diagrams[q.Diagram]
	if !there && q.Diagram == inventory.Main { // no devices yet
		d, there = inventory.Diagram{ID: inventory.Main, Title: "Home network", Nodes: []inventory.Node{}, Groups: []inventory.Group{}}, true
	}
	if !there {
		return nil, fault.NotFound("That diagram doesn't exist").T("error.diagram.not_found")
	}
	r, err := s.diagram(d)
	return api.Diagram200JSONResponse(r), err
}

func (s *Server) SaveDiagram(ctx context.Context, q api.SaveDiagramRequestObject) (api.SaveDiagramResponseObject, error) {
	// the automatic group isn't saved (nor what only it has: automatic, devices, texts)
	q.Body.Groups = slices.DeleteFunc(q.Body.Groups, func(g api.Group) bool {
		return g.Id.String() == inventory.Common || g.Automatic != nil && *g.Automatic
	})
	for i := range q.Body.Groups {
		q.Body.Groups[i].Automatic, q.Body.Groups[i].Devices, q.Body.Groups[i].Texts = nil, nil, nil
	}
	x, err := pass[struct {
		Groups   []inventory.Group `json:"groups"`
		Nodes    []inventory.Node  `json:"nodes"`
		Revision int               `json:"revision"`
	}](q.Body)
	if err != nil {
		return nil, err
	}
	// a node left in the automatic group isn't saved and the device goes back to it; if it doesn't fit there, nothing is saved
	for _, n := range x.Nodes {
		if e := s.Inventory.Snapshot().Device(n.Device); n.Group != nil && *n.Group == inventory.Common && (e == nil || !s.fitsInCommon(e)) {
			return nil, fault.Invalid("common_only", "That group only holds personal devices (and unclassified ones seen on Wi-Fi)").T("error.diagram.common_only")
		}
	}
	x.Nodes = slices.DeleteFunc(x.Nodes, func(n inventory.Node) bool { return n.Group != nil && *n.Group == inventory.Common })
	d, err := s.Inventory.SaveDiagram(ctx, s.actor(ctx), q.Diagram, x.Revision, x.Nodes, x.Groups)
	if f := fault.From(err); f != nil && f.Code == "revision" {
		current, e := s.diagram(s.Inventory.Snapshot().Diagrams[q.Diagram])
		if e != nil {
			return nil, e
		}
		return nil, f.Con(map[string]any{"current": current})
	}
	if err != nil {
		return nil, err
	}
	r, err := s.diagram(d)
	return api.SaveDiagram200JSONResponse(r), err
}

func fromLink(n api.NewLink) inventory.Link {
	return inventory.Link{A: inventory.End{Device: n.A.Device.String(), Port: n.A.Port}, B: inventory.End{Device: n.B.Device.String(), Port: n.B.Port}, Type: string(n.Type)}
}

func (s *Server) CreateLink(ctx context.Context, q api.CreateLinkRequestObject) (api.CreateLinkResponseObject, error) {
	e, err := s.Inventory.CreateLink(ctx, s.actor(ctx), fromLink(*q.Body))
	return api.CreateLink201JSONResponse(link(liveLink{Link: e})), err
}

func (s *Server) EditLink(ctx context.Context, q api.EditLinkRequestObject) (api.EditLinkResponseObject, error) {
	e, err := s.Inventory.EditLink(ctx, s.actor(ctx), q.Link, fromLink(*q.Body))
	return api.EditLink200JSONResponse(link(liveLink{Link: e})), err
}

func (s *Server) DeleteLink(ctx context.Context, q api.DeleteLinkRequestObject) (api.DeleteLinkResponseObject, error) {
	return api.DeleteLink204Response{}, s.Inventory.DeleteLink(ctx, s.actor(ctx), q.Link)
}

// ── Wi-Fi ───────────────────────────────────────────────────────────────────

func (s *Server) clients(l []reading.Client) []api.WifiClient {
	r := []api.WifiClient{}
	for _, c := range l {
		r = append(r, s.client(c))
	}
	return r
}

// forWall: the same rule as the detail view: the wall gets no IP, VLAN or authentication of a client.
func forWall(ctx context.Context, r []api.WifiClient) []api.WifiClient {
	if de(ctx).ses.Role == sessions.Wall {
		for i := range r {
			r[i].Ip, r[i].Vlan, r[i].Authentication = nil, nil, nil
		}
	}
	return r
}

func (s *Server) WifiClients(ctx context.Context, q api.WifiClientsRequestObject) (api.WifiClientsResponseObject, error) {
	f := s.LiveHub.Snapshot()
	tplink := f.Tplink != nil && s.c.Now().Sub(f.TplinkRead) <= 2*everyTplink
	if f.WiFi == nil && !tplink { // without the EWC, the TP-Link's clients show anyway (the ewc source's state says the rest)
		return nil, noData("from the Wi-Fi", "error.no_data.wifi")
	}
	l := f.Clients()
	if q.Params.Ap != nil {
		l = slices.DeleteFunc(slices.Clone(l), func(c reading.Client) bool { return !strings.EqualFold(c.AP, *q.Params.Ap) })
	}
	r := s.clients(l)
	if tplink && (q.Params.Ap == nil || strings.EqualFold(*q.Params.Ap, apTplink)) {
		for _, c := range f.Tplink.Clients {
			if !slices.ContainsFunc(l, func(x reading.Client) bool { return x.MAC == c.MAC }) { // if the controller sees it too, the controller wins
				r = append(r, s.tplinkClient(c, f.TplinkRead))
			}
		}
	}
	return api.WifiClients200JSONResponse(forWall(ctx, r)), nil
}

func (s *Server) Unidentified(ctx context.Context, _ api.UnidentifiedRequestObject) (api.UnidentifiedResponseObject, error) {
	if s.LiveHub.Snapshot().WiFi == nil {
		return nil, noData("from the Wi-Fi", "error.no_data.wifi")
	}
	return api.Unidentified200JSONResponse(forWall(ctx, s.clients(s.statusReport().Unidentified(s.LiveHub.Snapshot().Clients())))), nil
}

// syslog messages of the last days matching any of the patterns; decompressing is costly, so it is shared among viewers.
func (s *Server) messages(ctx context.Context, days int, patterns ...string) ([]syslogd.Message, error) {
	return remember(&s.memo, "syslog "+strconv.Itoa(days)+strings.Join(patterns, "|"), 2*time.Minute, func() ([]syslogd.Message, error) {
		h := s.c.Now().In(s.c.Timezone)
		return syslogd.Between(context.WithoutCancel(ctx), s.c.Syslog, h.AddDate(0, 0, -days), h, patterns...)
	})
}

func (s *Server) Aps(ctx context.Context, _ api.ApsRequestObject) (api.ApsResponseObject, error) {
	if s.LiveHub.Snapshot().WiFi == nil {
		return nil, noData("from the Wi-Fi", "error.no_data.wifi")
	}
	m, err := s.messages(ctx, 30, reports.DomainPattern)
	if err != nil {
		return nil, err
	}
	reasons, inv, f := reports.OffReasons(m), s.Inventory.Snapshot(), s.LiveHub.Snapshot()
	r := api.Aps200JSONResponse{}
	for _, a := range f.APs() {
		x := map[string]any{"name": a.Name, "device": deviceId(inv.FromAP(a.Name)), "model": a.Model, "ip": a.IP, "quality": "no_clients", "averageSignal": nil}
		n, measured, sum := 0, 0, 0
		for _, c := range f.Clients() {
			if c.AP == a.Name {
				n++
				if c.WithSignal() {
					measured++
					sum += c.RSSI
				}
			}
		}
		x["clients"] = n
		if n > 0 {
			x["quality"] = "no_signal"
		}
		if measured > 0 {
			p := int(math.Round(float64(sum) / float64(measured)))
			x["averageSignal"], x["quality"] = p, quality(p)
		}
		var rad []map[string]any
		for _, y := range a.Radios {
			var reason *string
			var tt texts.Texts
			if t, there := reasons[strings.ReplaceAll(a.MACRadio, ":", "")]; !y.On && there {
				reason, tt = &t.Said, texts.Texts{"offReason": t.Text}
			}
			rad = append(rad, map[string]any{"texts": inAPI(tt), "band": y.Band, "channel": y.Channel, "widthMhz": y.WidthMHz, "on": y.On, "channelUtilization": y.ChannelUse, "stations": y.Stations, "offReason": reason})
		}
		if x["radios"] = rad; rad == nil {
			x["radios"] = []string{}
		}
		y, err := pass[api.Ap](x)
		if err != nil {
			return nil, err
		}
		r = append(r, y)
	}
	return r, nil
}

func (s *Server) Neighbors(context.Context, api.NeighborsRequestObject) (api.NeighborsResponseObject, error) {
	f, inv := s.LiveHub.Snapshot(), s.Inventory.Snapshot()
	if f.ReadNeighbors.IsZero() {
		return nil, noData("from neighboring networks", "error.no_data.neighbors")
	}
	names := map[string]string{}
	for _, e := range inv.Current() {
		for _, m := range e.MACs() {
			names[m] = inv.Name(m)
		}
	}
	v, c, sug := wifi.Neighbors(f.Neighbors, f.APs(), names)
	m := map[string]any{"read": notZero(f.ReadNeighbors)}
	lv, lc, ls := []map[string]any{}, []map[string]any{}, []map[string]any{}
	for _, x := range v {
		lv = append(lv, map[string]any{"mac": x.MAC, "ssid": x.SSID, "rssi": x.RSSI, "ap": x.AP, "band": x.Band, "channel": x.Channel, "own": x.Own})
	}
	for _, x := range c {
		lc = append(lc, map[string]any{"band": x.Band, "channel": x.Channel, "networks": x.Networks, "strongest": x.Strongest})
	}
	for _, x := range sug {
		ls = append(ls, map[string]any{"ap": x.AP, "channel": x.Channel, "suggested": x.Suggested, "load": x.Load})
	}
	m["neighbors"], m["channels"], m["suggestions"] = lv, lc, ls
	return pass[api.Neighbors200JSONResponse](m)
}

func rings(inv *inventory.Snapshot, l []wifi.Ring) []api.Ring {
	r := []api.Ring{}
	for _, a := range l {
		r = append(r, api.Ring{Mac: a.MAC, Device: deviceId(inv.FromMAC(a.MAC)), Ap: a.AP, DCm: float32(a.D), DMinCm: float32(a.DMin), DMaxCm: float32(a.DMax), RealCm: f32(a.Real)})
	}
	return r
}

// median of the last hour: a single reading jumps several dB.
func (s *Server) median(ctx context.Context) func(reading.Client) float64 {
	end := s.c.Now().Unix() + 1
	return func(c reading.Client) float64 {
		tr, err := s.Series.FromClient(ctx, c.MAC, end-3600, end)
		if err != nil || len(tr) == 0 {
			return float64(c.RSSI)
		}
		tr = slices.DeleteFunc(tr, func(t series.WiFiSegment) bool { return !t.WithSignal() })
		slices.SortFunc(tr, func(a, b series.WiFiSegment) int { return a.RSSI - b.RSSI })
		var total, va int64
		for _, t := range tr {
			total += t.Seconds(end-3600, end)
		}
		for _, t := range tr {
			if va += t.Seconds(end-3600, end); 2*va >= total {
				return float64(t.RSSI)
			}
		}
		return float64(c.RSSI)
	}
}

func (s *Server) DistanceMap(ctx context.Context, _ api.DistanceMapRequestObject) (api.DistanceMapResponseObject, error) {
	if s.LiveHub.Snapshot().WiFi == nil {
		return nil, noData("from the Wi-Fi", "error.no_data.wifi")
	}
	inv := s.Inventory.Snapshot()
	aps, an := wifi.Map(inv, s.LiveHub.Snapshot().Clients(), s.median(ctx))
	la := []map[string]any{}
	for _, a := range aps {
		la = append(la, map[string]any{"ap": a.AP, "location": location(&a.Location), "p0": a.P0, "n": a.N, "source": a.Source})
	}
	return pass[api.DistanceMap200JSONResponse](map[string]any{"aps": la, "rings": rings(inv, an)})
}

// ── switch ──────────────────────────────────────────────────────────────────

// portAPI of a switch; protected ports are the main switch's (the others aren't written to).
func (s *Server) apiPort(keyName string, p reading.Port) (api.Port, error) {
	inv := s.Inventory.Snapshot()
	macs := []map[string]any{}
	for _, m := range p.MACs {
		macs = append(macs, map[string]any{"mac": m.MAC, "device": deviceId(inv.FromMAC(m.MAC)), "ip": text(m.IP)})
	}
	if p.Neighbor != nil && p.Neighbor.Via == "" { // saved before 0.4: only cisco-ios gave neighbours, by CDP
		n := *p.Neighbor
		n.Via, p.Neighbor = "cdp", &n
	}
	var state, mbps any = p.State, p.Mbps // not known (an snmp switch without ifOperStatus or ifHighSpeed): null, not «down» or 0
	if p.State == "" {
		state = nil
	}
	if p.SpeedUnknown || p.State == "" {
		mbps = nil
	}
	x := map[string]any{"port": p.Port, "description": p.Description, "state": state, "mbps": mbps, "duplex": p.Duplex, "vlan": p.VLAN, "trunk": p.Trunk, "inBps": p.InBps,
		"outBps": p.OutBps, "errors": p.Errors, "discards": p.Discards, "poe": p.PoE, "neighbor": p.Neighbor, "macs": macs, "changedAgoS": p.ChangeAgoS, "protected": nil,
		"slow": p.State == "up" && p.Mbps > 0 && p.Mbps < 1000}
	if r, there := s.Actions.ProtectedOf(keyName)[p.Port]; there {
		b := r.Blocks
		if b == nil {
			b = []string{}
		}
		x["protected"] = map[string]any{"blocks": b, "warning": r.Warning}
	}
	return pass[api.Port](x)
}

func (s *Server) Switch(ctx context.Context, q api.SwitchRequestObject) (api.SwitchResponseObject, error) {
	keyName, err := s.switchKey(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	d, wasRead := s.LiveHub.Snapshot().FromSwitch(keyName)
	r := api.Switch200JSONResponse{Ports: []api.Port{}, Vlans: []int{}, Read: notZero(wasRead)}
	if keyName == main { // the executor knows what is unsaved, and only writes to the main switch
		if r.Unsaved, err = s.Actions.NoSave(ctx); err != nil {
			return nil, err
		}
	}
	for _, x := range s.LiveHub.Sources() {
		if x.ID == reading.SwitchSource(keyName) {
			r.Error = x.Error
		}
	}
	if d == nil {
		return nil, noData("from the switch", "error.no_data.switch")
	}
	r.Name, r.Model, r.Description = d.Name, d.Model, d.Description
	if len(d.Unknowns) > 0 {
		u := make([]api.SwitchUnknowns, len(d.Unknowns)) // keys: their text is switch.unknown.<key>
		for i, x := range d.Unknowns {
			u[i] = api.SwitchUnknowns(x)
		}
		r.Unknowns = &u
	}
	r.Temperature, r.Cpu, r.PoeUsedW, r.PoeBudgetW, r.UptimeS, r.StpChanges = f32(d.Temperature), f32(d.CPU), f32(d.PoEUsedW), f32(d.PoEBudgetW), ent(d.OnS), ent(d.STPChanges)
	r.Vlans = append(r.Vlans, d.VLANs...)
	for _, p := range d.Ports {
		x, err := s.apiPort(keyName, p)
		if err != nil {
			return nil, err
		}
		r.Ports = append(r.Ports, x)
	}
	return r, nil
}

func (s *Server) Port(ctx context.Context, q api.PortRequestObject) (api.PortResponseObject, error) {
	keyName, err := s.switchKey(q.Params.Switch)
	if err != nil {
		return nil, err
	}
	d, _ := s.LiveHub.Snapshot().FromSwitch(keyName)
	if d == nil {
		return nil, noData("from the switch", "error.no_data.switch")
	}
	pre := "sw."
	if keyName != main {
		pre = "sw-" + keyName + "."
	}
	for _, p := range d.Ports {
		if p.Port != q.Port {
			continue
		}
		x, err := s.apiPort(keyName, p)
		if err != nil {
			return nil, err
		}
		r := api.Port200JSONResponse{Port: x}
		for _, k := range []string{"in", "out"} {
			se, err := s.serial(ctx, pre+p.Port+"."+k, o(q.Params.Hours, 24))
			if err != nil {
				return nil, err
			}
			r.Series = append(r.Series, se)
		}
		return r, nil
	}
	return nil, fault.NotFound("That port doesn't exist").T("error.network.port")
}

func (s *Server) NetworkEvents(ctx context.Context, q api.NetworkEventsRequestObject) (api.NetworkEventsResponseObject, error) {
	n, err := cursor(q.Params.Cursor)
	if err != nil {
		return nil, err
	}
	bound := o(q.Params.Limit, 100)
	var objects []string
	if x := o(q.Params.Object, ""); x != "" { // a device (with all its MACs), a MAC or a port
		objects = []string{x}
		if e := s.Inventory.Snapshot().Device(x); e != nil {
			objects = append(objects, e.MACs()...)
		}
	}
	l, err := s.Series.Events(ctx, series.EventsFilter{Objects: objects, Before: n, Limit: bound + 1})
	if err != nil {
		return nil, err
	}
	r := api.NetworkEvents200JSONResponse{Data: []api.NetworkEvent{}}
	for i, e := range l {
		if i == bound {
			c := strconv.FormatInt(l[i-1].N, 10)
			r.Next = &c
			break
		}
		r.Data = append(r.Data, s.NetworkEvent(e.Event))
	}
	return r, nil
}

// ── addresses and search ────────────────────────────────────────────────────

func (s *Server) Addresses(context.Context, api.AddressesRequestObject) (api.AddressesResponseObject, error) {
	inv, seen := s.Inventory.Snapshot(), s.Series.SeenAll()
	network, err := netip.ParsePrefix(inv.Network.Prefix)
	if err != nil {
		return nil, fault.NotAvailable("no_data", "The inventory hasn't been imported yet: the home network is unknown").T("error.inventory.not_imported")
	}
	dhcp, _ := netip.ParseAddr(inv.Network.DHCPSince)
	list, cuts := helpers(network, dhcp)
	all := map[netip.Addr]api.Address{}
	for a := list.Addr(); list.Contains(a); a = a.Next() {
		if useful(network, a) {
			all[a] = api.Address{Ip: a.String(), Mode: "free"}
		}
	}
	now, readItem := s.ipsNow()
	today := s.c.Now().Unix()
	use := map[netip.Addr][]string{} // MACs that have it right now
	for _, m := range slices.Sorted(maps.Keys(now)) {
		for _, ip := range now[m] {
			if a, err := netip.ParseAddr(ip); err == nil && useful(network, a) {
				use[a] = append(use[a], m)
			}
		}
	}
	set := func(a netip.Addr, mac string, seen int64) {
		d := api.Address{Ip: a.String(), Mode: "dhcp", Mac: text(mac), View: pDate(&seen)}
		if e := inv.FromMAC(mac); e != nil {
			d.Device, d.Name = deviceId(e), text(e.Name)
		}
		all[a] = d
	}
	for _, m := range slices.Sorted(maps.Keys(seen)) { // what is remembered: if it is at another IP now, this one is no longer its
		v := seen[m]
		a, err := netip.ParseAddr(v.IP)
		if err != nil || !useful(network, a) || today-v.Last > 7*series.Day || len(now[m]) > 0 || len(use[a]) > 0 {
			continue
		}
		if x, there := all[a]; there && x.View != nil && x.View.Unix() >= v.Last {
			continue
		}
		set(a, m, v.Last)
		if days := (today - v.Last) / series.Day; days >= 1 {
			d := all[a]
			differs(&d, "Not seen for "+agoDays(days)+": it may be free", texts.T("address.not_visible", "n", days))
			all[a] = d
		}
	}
	for a, l := range use {
		set(a, l[0], max(seen[l[0]].Last, readItem[l[0]])) // behind a neighbor it is seen, but not remembered
		if len(l) > 1 {
			d := all[a]
			differs(&d, "Two devices are using it at once: also "+strings.Join(l[1:], ", "), texts.T("address.used_by_two", "macs", l[1:]))
			all[a] = d
		}
	}
	for _, e := range inv.Current() {
		for _, i := range e.Interfaces {
			d := api.Address{Device: deviceId(e), Name: text(e.Name), Mac: i.MAC, Mode: api.AddressMode(i.IPMode)}
			current := ""
			if i.MAC != nil {
				if v, there := seen[*i.MAC]; there {
					d.View, current = pDate(&v.Last), v.IP
				}
			}
			if i.ExpectedIP == nil {
				continue // DHCP: already listed from what was observed
			}
			if i.MAC != nil { // it is flagged, never corrected on its own
				switch l := now[*i.MAC]; {
				case slices.Contains(l, *i.ExpectedIP):
				case len(l) > 0:
					differs(&d, "Seen at "+l[0], texts.T("address.visible", "ip", l[0]))
				case current != "" && current != *i.ExpectedIP && d.View != nil:
					differs(&d, "Seen at "+current+" recently", texts.T("address.was_seen", "ip", current))
					if days := (today - d.View.Unix()) / series.Day; days >= 1 {
						differs(&d, "Seen at "+current+" "+agoDays(days)+" ago", texts.T("address.seen_ago", "ip", current, "n", days))
					}
				}
			}
			if a, err := netip.ParseAddr(*i.ExpectedIP); err == nil {
				d.Ip = a.String()
				if i.MAC != nil && d.Difference == nil {
					if others := slices.DeleteFunc(slices.Clone(use[a]), func(m string) bool { return m == *i.MAC }); len(others) > 0 {
						differs(&d, "In use by "+strings.Join(others, ", "), texts.T("address.used_by", "macs", others))
					}
				}
				all[a] = d
			}
		}
	}
	name := network.String()
	if cuts {
		name += " (only " + list.String() + " is listed)"
	}
	r := api.Addresses200JSONResponse{Network: name, DhcpStart: inv.Network.DHCPSince, Addresses: []api.Address{}}
	keys := make([]netip.Addr, 0, len(all))
	for a := range all {
		keys = append(keys, a)
	}
	slices.SortFunc(keys, netip.Addr.Compare)
	for _, a := range keys {
		r.Addresses = append(r.Addresses, all[a])
	}
	return r, nil
}

func differs(d *api.Address, said string, t texts.Text) {
	d.Difference, d.Texts = text(said), inAPI(texts.Texts{"difference": t})
}

// tWhere is the stored location ("AP Norte", "switch Gi0/9") as a key; nil if it is anything else.
func (s *Server) tWhere(where string) texts.Texts {
	if ap, es := strings.CutPrefix(where, "AP "); es {
		return texts.Texts{"where": texts.T("location.ap", "ap", ap)}
	}
	if where == viaTplink {
		return texts.Texts{"where": texts.T("location.tplink")}
	}
	if where == series.InNetwork {
		return texts.Texts{"where": texts.T("location.network")}
	}
	if p, es := strings.CutPrefix(where, "switch "); es && portShape.MatchString(p) {
		return texts.Texts{"where": texts.T("location.switch", "port", p)}
	}
	return nil
}

var portShape = regexp.MustCompile(`^Gi\d+/\d+$`)

const (
	viaTplink   = reading.ViaTplink
	everyTplink = 15 * time.Minute // read every 15 min: older than two rounds is no longer "now"
)

// rawWhere: what is seen behind the port the TP-Link hangs off is not "cable to the switch". Only
// with the port deduced (no TP-Link reading, nothing), never the TP-Link itself, and only what was seen there since it was deduced.
func (s *Server) rawWhere(mac, where string, seen int64) string {
	f := s.LiveHub.Snapshot()
	if p, es := strings.CutPrefix(where, "switch "); es && p != "" && p == f.TplinkPort && mac != f.TplinkMAC && seen >= f.TplinkSince.Unix() {
		return viaTplink
	}
	return where
}

const whileAgo = 10 * time.Minute // older than this is no longer "now"

// ipsNow of each MAC on the network right now, and when that reading is from; the ARP table alone doesn't prove it is there.
func (s *Server) ipsNow() (r map[string][]string, readItem map[string]int64) {
	f, t := s.LiveHub.Snapshot(), s.c.Now()
	r, readItem = map[string][]string{}, map[string]int64{}
	set := func(wasRead time.Time, m string, l ...string) {
		for _, ip := range l {
			if ip != "" && !slices.Contains(r[m], ip) {
				r[m], readItem[m] = append(r[m], ip), max(readItem[m], wasRead.Unix())
			}
		}
	}
	if t.Sub(f.ReadWiFi) <= whileAgo {
		for _, c := range f.Clients() {
			set(f.ReadWiFi, c.MAC, c.IP)
		}
	}
	if f.Switch != nil && t.Sub(f.ReadSwitch) <= whileAgo {
		for _, p := range f.Ports() {
			for _, m := range p.MACs {
				if len(r[m.MAC]) == 0 || len(f.Switch.IPs[m.MAC]) > 0 { // if the Wi-Fi already gave its IP, the ARP one may be the old one
					set(f.ReadSwitch, m.MAC, append([]string{m.IP}, f.Switch.IPs[m.MAC]...)...)
				}
			}
		}
	}
	return r, readItem
}

func agoDays(n int64) string {
	if n == 1 {
		return "1 day"
	}
	return fmt.Sprintf("%d days", n)
}

// helpers is what is listed: the whole network or, if it is larger than a /24, the /24 where the modem hands out addresses.
func helpers(network netip.Prefix, dhcp netip.Addr) (list netip.Prefix, cuts bool) {
	network = network.Masked()
	if network.Bits() >= 24 {
		return network, false
	}
	if !network.Contains(dhcp) {
		dhcp = network.Addr()
	}
	return netip.PrefixFrom(dhcp, 24).Masked(), true
}

// useful: in the network, excluding the network and broadcast addresses.
func useful(network netip.Prefix, a netip.Addr) bool {
	if network = network.Masked(); !network.Contains(a) || network.Bits() >= 31 {
		return network.Contains(a)
	}
	return a != network.Addr() && network.Contains(a.Next())
}

const maxFound = 50

// readNothing: neither now nor ever.
func (s *Server) readNothing() bool {
	f := s.LiveHub.Snapshot()
	return f.WiFi == nil && f.Switch == nil && len(s.Series.SeenAll()) == 0
}

func (s *Server) Search(_ context.Context, q api.SearchRequestObject) (api.SearchResponseObject, error) {
	t := strings.ToLower(strings.TrimSpace(q.Params.Q))
	r := api.Search200JSONResponse{}
	if len([]rune(t)) < 2 || len(t) > 64 {
		return r, nil
	}
	inv, f, now := s.Inventory.Snapshot(), s.LiveHub.Snapshot(), s.c.Now().UTC()
	if s.readNothing() {
		return nil, noData("from the network", "error.no_data.network")
	}
	ya := map[string]bool{}
	set := func(typ, mac, ip, where string, tt texts.Texts, seen *time.Time) {
		e := inv.FromMAC(mac)
		name := ""
		if e != nil {
			name = e.Name
		}
		if ya[mac] || !strings.Contains(strings.ToLower(name+"\n"+mac+"\n"+ip), t) {
			return
		}
		ya[mac] = true
		r = append(r, api.SearchMatch{Type: api.SearchMatchType(typ), Device: deviceId(e), Name: name, Mac: mac, Ip: text(ip), Where: where, View: seen, Texts: inAPI(tt)})
	}
	for _, c := range f.Clients() {
		where, detail := "AP "+c.AP, []string{}
		for _, x := range []string{c.SSID, c.KnownBand()} {
			if x != "" {
				where += " · " + x
				detail = append(detail, x)
			}
		}
		t := s.tWhere(where)
		if len(detail) > 0 {
			t = texts.Texts{"where": texts.T("location.ap_detail", "ap", c.AP, "detail", detail)}
		}
		set("wifi", c.MAC, c.IP, where, t, &now)
	}
	for _, p := range f.Ports() {
		for _, m := range p.MACs {
			where := s.rawWhere(m.MAC, "switch "+p.Port, now.Unix())
			t := s.tWhere(where)
			switch {
			case where == viaTplink:
			case p.Neighbor != nil:
				where += " (behind " + p.Neighbor.Name + ")"
				t = texts.Texts{"where": texts.T("location.behind_switch", "port", p.Port, "from", p.Neighbor.Name)}
			case p.Description != "":
				where += " · " + p.Description
				t = texts.Texts{"where": texts.T("location.switch_description", "port", p.Port, "description", p.Description)}
			}
			set("cable", m.MAC, m.IP, where, t, &now)
		}
	}
	seen := []series.Seen{}
	for _, v := range s.Series.SeenAll() {
		seen = append(seen, v)
	}
	slices.SortFunc(seen, func(a, b series.Seen) int { return cmp.Or(cmp.Compare(b.Last, a.Last), cmp.Compare(a.MAC, b.MAC)) })
	for _, v := range seen {
		t := s.tWhere(s.rawWhere(v.MAC, v.Where, v.Last))
		if t != nil {
			t = texts.Texts{"where": texts.T("location.absent", "where", t["where"])}
		}
		set("seen", v.MAC, v.IP, "not here; last seen on "+s.rawWhere(v.MAC, v.Where, v.Last), t, pDate(&v.Last))
	}
	return r[:min(len(r), maxFound)], nil
}

// Observed (0.1, "On your network"): everything seen in the last days, whether in the inventory or not.
func (s *Server) Observed(context.Context, api.ObservedRequestObject) (api.ObservedResponseObject, error) {
	if s.readNothing() {
		return nil, noData("from the network", "error.no_data.network")
	}
	inv, now := s.Inventory.Snapshot(), s.c.Now().Unix()
	r := api.Observed200JSONResponse{}
	for m, v := range s.Series.SeenAll() {
		if v.Last < now-daysByApprove*series.Day {
			continue
		}
		r = append(r, api.Observed{Mac: m, Ip: text(v.IP), Vendor: text(s.OUI.Vendor(m)), SuggestedName: text(s.suggestedName(m)),
			LastSeen: date(v.Last), Connected: v.Last >= now-minTen, InInventory: inv.FromMAC(m) != nil})
	}
	slices.SortFunc(r, func(a, b api.Observed) int {
		return cmp.Or(b.LastSeen.Compare(a.LastSeen), cmp.Compare(a.Mac, b.Mac))
	})
	return r, nil
}

// suggestedName of a MAC: what the device said about itself (mDNS, via discovery); otherwise the vendor; otherwise empty.
func (s *Server) suggestedName(mac string) string {
	return cmp.Or(s.LiveHub.Snapshot().Names[mac], s.OUI.Vendor(mac))
}
