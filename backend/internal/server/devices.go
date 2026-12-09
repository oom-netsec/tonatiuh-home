package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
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
	bound, searches := or(q.Params.Limit, 100), strings.ToLower(strings.TrimSpace(or(q.Params.Q, "")))
	role := de(ctx).ses.Role
	var l []*inventory.Device
	for _, e := range s.Inventory.Snapshot().Devices {
		if (q.Params.Type != nil && e.Type != *q.Params.Type) || (q.Params.Stage != nil && e.Stage != *q.Params.Stage) || (q.Params.Stage == nil && e.Stage == inventory.Retired) {
			continue // los retirados salen solo si se piden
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
	return nil, fault.NotFound("Ese equipo no existe").T("error.equipo.no_existe")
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
		x := newer(*q.Body.Changes, s.interfaces(ctx, "cambios", "interfaces"))
		n = &x
	}
	if q.Params.XPin != nil { // Con PIN bueno, cambiar IP, MAC o flujo no quita la contraseña de video; uno malo no cambia nada
		p := de(ctx)
		if err := s.Actions.PIN(ctx, *q.Params.XPin, p.ses.User, p.ip, "editarEquipo", "/equipos/"+q.Device); err != nil {
			return nil, err
		}
		if n != nil {
			n.KeepSecret = true
		}
	}
	e, err := s.Inventory.Edit(ctx, s.actor(ctx), q.Device, q.Body.Revision, n)
	if err != nil {
		if f := fault.De(err); f != nil && f.Code == "revision" { // para que se vea la diferencia
			if x := s.Inventory.Snapshot().Device(q.Device); x != nil {
				return nil, f.With(map[string]any{"actual": s.device(ctx, x)})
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
		return nil, fault.Conflict("sin_video", "Ese equipo no tiene video").T("error.equipo.sin_video")
	}
	if q.Body.User == "" || q.Body.Password == "" || len(q.Body.User) > 64 || len(q.Body.Password) > 128 {
		return nil, fault.Invalid("secreto", "Usuario hasta 64 y contraseña hasta 128 caracteres").T("error.equipo.secreto")
	}
	if err := s.Collector.Request(ctx, "PUT", "/camaras/"+e.ID+"/secreto", home.Credential{User: q.Body.User, Password: q.Body.Password}, nil); err != nil {
		return nil, noCollector(err)
	}
	return api.SetSecret204Response{}, s.Inventory.SetSecret(ctx, s.actor(ctx), e.ID)
}

func noCollector(err error) error {
	if f := fault.De(err); f == nil || strings.HasPrefix(f.Code, "firma") {
		return fault.NotAvailable("recolector", "El recolector no contesta").T("error.recolector.no_contesta")
	}
	return err
}

func revision(r inventory.Revision, role string) (api.Revision, error) {
	x := api.Revision{Id: uid(r.ID), When: r.When, Who: r.Who, Object: r.Object, ObjectId: r.ObjectID, Summary: r.Summary, Undone: r.Undone}
	for _, p := range []struct {
		de *string
		a  **map[string]any
	}{{r.Before, &x.Before}, {r.After, &x.After}} {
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
	bound := or(q.Params.Limit, 100)
	l, err := s.Inventory.Revisions(ctx, "equipo", q.Device, n, bound+1)
	if err != nil {
		return nil, err
	}
	if len(l) == 0 && n == 0 { // un equipo borrado conserva las suyas
		return nil, fault.NotFound("Ese equipo no existe").T("error.equipo.no_existe")
	}
	r := api.Revisions200JSONResponse{Data: []api.Revision{}}
	for i, x := range l {
		if i == bound {
			c := strconv.FormatInt(l[i-1].N, 10)
			r.Next = &c
			break
		}
		and, err := revision(x, de(ctx).ses.Role)
		if err != nil {
			return nil, err
		}
		r.Data = append(r.Data, and)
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

// ── por aprobar y reemplazo ─────────────────────────────────────────────────

// porAprobar: MAC vistas en 30 días que no son de ningún equipo vigente.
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

// macCambiadas: una MAC privada sin equipo, en la IP fija de uno que ya no se ve con la suya, es ese equipo con MAC nueva. Se ofrece; no se aplica sola.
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

// direccionesRaras para Salud: en otra IP que la suya, o con otra MAC.
func (s *Server) oddAddresses() (l []reports.Finding) {
	f := s.LiveHub.Snapshot()
	for _, e := range s.Inventory.Snapshot().Current() {
		if ip, must := f.OtherIP(e); ip != "" {
			l = append(l, reports.Finding{Level: "revisar", Rule: "ip_distinta", Object: e.Name, Device: &e.ID, What: "Se ve en otra IP: " + ip + "; debe tener " + must, Review: "La reserva del módem o la IP puesta en el equipo. Se sigue vigilando la que debe tener",
				Texts: texts.Texts{"que": texts.T("hallazgo.ip_distinta.que", "ip", ip, "debe", must), "revisar": texts.T("hallazgo.ip_distinta.revisar")}})
		}
	}
	m := s.changedMac()
	for _, k := range slices.Sorted(maps.Keys(m)) {
		l = append(l, reports.Finding{Level: "revisar", Rule: "mac_cambiada", Object: m[k].Name, Device: &m[k].ID, What: "Parece que cambió de MAC: " + k + " (privada) usa su IP " + m[k].FixedIP(), Review: "Si es el mismo aparato, pon esa MAC en su ficha o desactiva la MAC privada en él",
			Texts: texts.Texts{"que": texts.T("hallazgo.mac_cambiada.que", "mac", k, "ip", m[k].FixedIP()), "revisar": texts.T("hallazgo.mac_cambiada.revisar")}})
	}
	return l
}

func (s *Server) ListPending(context.Context, api.ListPendingRequestObject) (api.ListPendingResponseObject, error) {
	if s.readNothing() {
		return nil, noData("de la red", "error.sin_datos.red")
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

// AprobarTodos (0.1): lo pendiente, de maxAprobar en maxAprobar, cada uno con su nombre sugerido.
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
		return nil, fault.Invalid("mac", "%s no se ha visto en la red", q.Params.Mac).T("error.equipo.no_visto", "mac", q.Params.Mac)
	}
	p := api.Plan{Name: e.Name, Inherits: []string{"nombre", "tipo", "notas", "vigilancia"}, Steps: []string{}}
	tt := texts.Texts{"hereda.0": texts.T("plan.hereda.nombre"), "hereda.1": texts.T("plan.hereda.tipo"), "hereda.2": texts.T("plan.hereda.notas"), "hereda.3": texts.T("plan.hereda.vigilancia")}
	inherits := func(yes bool, t string, x texts.Text) {
		if yes {
			tt["hereda."+strconv.Itoa(len(p.Inherits))] = x
			p.Inherits = append(p.Inherits, t)
		}
	}
	step := func(yes bool, t string, x texts.Text) {
		if yes {
			tt["pasos."+strconv.Itoa(len(p.Steps))] = x
			p.Steps = append(p.Steps, t)
		}
	}
	if ip := s.LiveHub.IPOf(e); ip != "" && !strings.HasPrefix(ip, "169.254.") { // esa se la inventa el equipo cuando no hay DHCP
		step(true, "Si "+ip+" está reservada en el módem, cambia la reserva a la MAC "+n.MAC+"; si es fija en el equipo, ponla en el nuevo.", texts.T("plan.paso.ip", "ip", ip, "mac", n.MAC))
	}
	vs := s.Series.SeenAll()
	for _, m := range e.MACs() {
		if v, there := s.seen(m); there && v.Where != n.Where {
			goes, nd := s.rawWhere(m, v.Where, vs[m].Last), s.rawWhere(n.MAC, n.Where, vs[n.MAC].Last)
			a, z := s.tWhere(goes)["donde"], s.tWhere(nd)["donde"]
			if t := "El anterior estaba en " + goes + " y el nuevo está en " + nd + ": revisa que sea el lugar correcto."; a.Key != "" && z.Key != "" {
				step(true, t, texts.T("plan.paso.lugar_distinto", "antes", a, "ahora", z))
			} else {
				p.Steps = append(p.Steps, t)
			}
			break
		}
	}
	inherits(e.Location != nil, "lugar en el plano", texts.T("plan.hereda.lugar"))
	step(e.Location != nil, "Hereda su lugar en el plano: que quede instalado en el mismo sitio.", texts.T("plan.paso.lugar"))
	inherits(e.NetworkRole.Presence, "presencia", texts.T("plan.hereda.presencia"))
	inherits(len(e.Streams) > 0, "video", texts.T("plan.hereda.video"))
	step(len(e.Streams) > 0, "Vuelve a poner la contraseña de la cámara: la anterior era del otro aparato.", texts.T("plan.paso.video"))
	inherits(slices.ContainsFunc(f.Links, func(x inventory.Link) bool { return x.A.Device == e.ID || x.B.Device == e.ID }), "enlaces y sitio en el diagrama", texts.T("plan.hereda.enlaces"))
	step(reading.PrivateMAC(n.MAC), "El nuevo usa MAC privada: desactívala en el equipo o su nombre se perderá cuando cambie.", texts.T("plan.paso.mac_privada"))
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
	return api.Guides200JSONResponse(s.guides[string(or(q.Params.Language, "en"))]), nil
}

// ── aparatos ────────────────────────────────────────────────────────────────

func (s *Server) fromType(typ, name, keyName string) (*inventory.Device, error) {
	if e := s.Inventory.Snapshot().FromType(typ); e != nil {
		return e, nil
	}
	return nil, fault.NotFound("No hay %s en el inventario", name).T(keyName)
}

func (s *Server) Bambu(context.Context, api.BambuRequestObject) (api.BambuResponseObject, error) {
	r, err := s.BambuNow()
	if err != nil {
		return nil, err
	}
	return api.Bambu200JSONResponse(r), nil
}

// bambu: el equipo y lo último leído. EnLinea exige además que la fuente siga viva.
func (s *Server) bambu() (e *inventory.Device, d reading.BambuData, rejected bool, err error) {
	if e, err = s.fromType("impresora3d", "impresora 3D", "error.equipo.no_hay_impresora3d"); err != nil {
		return nil, d, false, err
	}
	for _, f := range s.LiveHub.Sources() {
		if f.ID == reading.Bambu {
			rejected = f.Error != nil && *f.Error == bambu.ErrRejected.Error()
			if x := s.LiveHub.Snapshot().Bambu; x != nil {
				d = *x
				d.Online = d.Online && f.State != "caido" && !rejected
				return e, d, rejected, nil
			}
		}
	}
	if rejected {
		return nil, d, true, fault.NotAvailable("sin_datos", "%v", bambu.ErrRejected).T("error.bambu.rechazada")
	}
	return nil, d, false, noData("de la impresora 3D", "error.sin_datos.impresora3d")
}

// BambuAhora en la forma del contrato (también sale por el flujo en vivo).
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
		x := "/api/v1/equipos/bambu/portada"
		cover = &x
	}
	return pass[api.Bambu](map[string]any{"equipo": e.ID, "enLinea": d.Online, "estado": d.State, "avance": d.Progress, "capa": d.Layer, "capas": d.Layers, "restanteS": d.RemainingS, "termina": d.Ends,
		"tarea": d.Task, "portada": cover, "camara": nil, "boquilla": d.Nozzle, "cama": d.Bed, "luz": d.Light, "ams": d.AMS, "humedadAms": d.AMSHumidity, "errores": errors, "leido": d.Read})
}

func (s *Server) BambuCover(ctx context.Context, _ api.BambuCoverRequestObject) (api.BambuCoverResponseObject, error) {
	_, d, _, err := s.bambu()
	if err != nil {
		return nil, err
	}
	if !d.Cover {
		return nil, fault.NotFound("Lo que imprime no tiene portada").T("error.bambu.sin_portada")
	}
	ctx, end := context.WithTimeout(ctx, 30*time.Second)
	defer end()
	var img []byte
	if err := s.Collector.Request(ctx, "GET", "/bambu/portada", nil, &img); err != nil {
		return nil, noCollector(err)
	}
	return api.BambuCover200ImagepngResponse{Body: bytes.NewReader(img), ContentLength: int64(len(img))}, nil
}

// LuzBambu va por el ejecutor, como todo cambio; sin PIN (§7), solo admin.
func (s *Server) BambuLight(ctx context.Context, q api.BambuLightRequestObject) (api.BambuLightResponseObject, error) {
	e, d, _, err := s.bambu()
	if err != nil {
		return nil, err
	}
	if !d.Online {
		return nil, fault.Conflict("desconectada", "La impresora 3D está desconectada").T("error.bambu.desconectada")
	}
	p := de(ctx)
	return api.BambuLight204Response{}, s.Actions.Light(ctx, q.Body.On, d.Light, p.ses.User, p.ip, e.ID, e.Name)
}

func (s *Server) Printer(context.Context, api.PrinterRequestObject) (api.PrinterResponseObject, error) {
	e, err := s.fromType("impresora", "impresora", "error.equipo.no_hay_impresora")
	if err != nil {
		return nil, err
	}
	d := s.LiveHub.Snapshot().Printer
	if d == nil {
		return nil, noData("de la impresora", "error.sin_datos.impresora")
	}
	// en línea = contesta; detenida o sin papel es otra cosa (eso va en su estado)
	sources := map[string]string{}
	for _, f := range s.LiveHub.Sources() {
		sources[f.ID] = f.State
	}
	online := sources[reading.Printer] == "ok"
	if x, there := s.LiveHub.Snapshot().Probes[e.ID]; there && sources[reading.Probes] != "caido" {
		online = x.OK
	}
	return pass[api.Printer200JSONResponse](map[string]any{"equipo": e.ID, "estado": d.State, "enLinea": online, "tintas": d.Inks})
}

func (s *Server) Computers(context.Context, api.ComputersRequestObject) (api.ComputersResponseObject, error) {
	r, f := api.Computers200JSONResponse{}, s.LiveHub.Snapshot()
	for _, e := range s.Inventory.Snapshot().Current() {
		_, withAgent := f.Agents[e.ID]
		if !withAgent && e.Rule() != "computadora" && (e.NetworkRole.Rule != nil || e.Type != "computadora") { // el alta de la interfaz no pone regla
			continue
		}
		x := api.Computer{Device: uid(e.ID)}
		if d, there := f.PC(e); there {
			x.Cpu, x.Ram, x.Disk, x.UptimeH, x.Ssh, x.Read = f32(d.CPU), f32(d.RAM), f32(d.Disk), f32(d.OnH), d.SSH, notZero(d.Read)
			disks := make([]struct {
				Name string   `json:"nombre"`
				Pct  *float32 `json:"pct"`
			}, len(d.Disks))
			for i, and := range d.Disks {
				disks[i].Name, disks[i].Pct = and.Name, f32(and.Pct)
			}
			x.Disks = &disks
		}
		if d, there := f.Agent(e); there { // lo del agente va sobre lo de la PC por MQTT
			x.Cpu, x.Ram, x.UptimeH, x.Read, x.Patches, x.PatchesCheckedAt = f32(d.CPU), f32(d.RAM), f32(d.OnH), notZero(d.Read), d.Patches, d.ReviewedPatches
			if d.OS != "" {
				x.Os = &d.OS
			}
			disks := make([]struct {
				Name string   `json:"nombre"`
				Pct  *float32 `json:"pct"`
			}, len(d.Disks))
			for i, and := range d.Disks {
				disks[i].Name, disks[i].Pct = and.Name, f32(and.Pct)
			}
			x.Disks = &disks
			var services []struct {
				Active bool   `json:"activo"`
				Name   string `json:"nombre"`
			}
			for _, and := range d.Services {
				if slices.Contains(e.Token.Services, and.Name) {
					services = append(services, struct {
						Active bool   `json:"activo"`
						Name   string `json:"nombre"`
					}{and.Active, and.Name})
				}
			}
			if d.Services != nil {
				x.Services = &services
			}
		}
		r = append(r, x)
	}
	return r, nil // una que no ha reportado va con todo nulo: `leido` nulo es «sin reportar»
}

// RouterTplink: sus clientes son las MAC que el switch aprendió por su puerto, sin contarlo a él.
func (s *Server) RouterTplink(context.Context, api.RouterTplinkRequestObject) (api.RouterTplinkResponseObject, error) {
	e, err := s.fromType("router", "router", "error.equipo.no_hay_router")
	if err != nil {
		return nil, err
	}
	if s.LiveHub.Snapshot().Switch == nil {
		return nil, noData("del switch", "error.sin_datos.switch")
	}
	state, _ := s.LiveHub.State(e.ID)
	r := api.RouterTplink200JSONResponse{Device: uid(e.ID), Online: state == "ok" || state == "aviso"}
	theirs := e.MACs()
	for _, p := range s.LiveHub.Snapshot().Ports() {
		n, is := 0, false
		for _, m := range p.MACs {
			if slices.Contains(theirs, m.MAC) {
				is = true
			} else {
				n++
			}
		}
		if is {
			r.Clients = &n
		}
	}
	return r, nil
}

// historia de unas MAC en la forma del contrato. Vacía, con primera y última nulas, si nunca se han visto.
func (s *Server) history(ctx context.Context, macs []string, days *int) (api.Record, error) {
	r := api.Record{Days: or(days, 7)}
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
			Max float32 `json:"max"`
			Min float32 `json:"min"`
			Avg float32 `json:"prom"`
		}{float32(v.Max), float32(v.Min), float32(v.Avg)}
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
		err = fault.NotFound("Eso nunca se ha visto en la red").T("error.equipo.nunca_visto")
	}
	if err != nil {
		return nil, err
	}
	return api.MacRecord200JSONResponse{Mac: q.Mac, Days: r.Days, First: *r.First, Last: *r.Last, Minutes: r.Minutes, ByAp: r.ByAp, ByBand: r.ByBand, Ssids: r.Ssids, Signal: r.Signal,
		PerHour: r.PerHour, Hops: r.Hops, Exits: r.Exits, Ips: r.Ips, Ports: r.Ports}, nil
}
