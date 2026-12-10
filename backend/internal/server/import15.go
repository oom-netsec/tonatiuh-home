package server

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/audit"
	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/ids"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/scheduled"
	"tonatiuh/backend/internal/texts"
)

// Exportar e importar lo que escribió el dueño.

const (
	formatToday = 1  // el de Exportacion; cada uno nuevo trae su conversión desde el anterior
	saveBefore  = 10 // antes-*.json que se quedan
)

var fileLimit = 8 << 20 // lo que acepta importar; exportar no da más (variable: las pruebas lo bajan)

// ── exportar ────────────────────────────────────────────────────────────────

func (s *Server) export(ctx context.Context, f *inventory.Snapshot, sils []audit.Silenced, progs []scheduled.Scheduled) (api.Export, error) {
	var x api.Export
	x.Format, x.Exported, x.Who = formatToday, s.c.Now().UTC(), de(ctx).ses.User
	x.Tonatiuh.Version, x.Tonatiuh.Commit, x.Tonatiuh.Contract = s.c.Version, s.c.Commit, contractVersion
	d := f.Data()
	x.Data.Network.Prefix, x.Data.Network.DhcpStart, x.Data.Network.Until = d.Network.Prefix, d.Network.DHCPSince, d.Network.Until
	x.Data.Devices, x.Data.Links, x.Data.ScheduledChanges, x.Data.Silences = []api.Device{}, []api.Link{}, []api.ScheduledChange{}, []api.ExportedSilence{}
	for _, e := range d.Devices {
		x.Data.Devices = append(x.Data.Devices, s.device(ctx, e))
	}
	for _, e := range d.Links {
		x.Data.Links = append(x.Data.Links, link(liveLink{Link: e}))
	}
	var err error
	nodes := d.Diagram.Nodes // todos: los retirados guardan su sitio
	if nodes == nil {
		nodes = []inventory.Node{}
	}
	if x.Data.Diagram, err = pass[api.Diagram](map[string]any{"id": d.Diagram.ID, "title": d.Diagram.Title, "revision": d.Diagram.Revision, "nodes": nodes,
		"groups": orCmp(d.Diagram.Groups), "links": []string{}}); err != nil {
		return x, err
	}
	floors := slices.Clone(d.Floors)
	for i := range floors { // el fondo es una imagen aparte y no viaja en el archivo
		floors[i].Background = nil
	}
	if x.Data.Floors, err = pass[[]api.ExportedFloor](floors); err != nil {
		return x, err
	}
	for _, p := range progs {
		if p.Active || p.ToConfirm {
			r, err := s.Scheduled(p)
			if err != nil {
				return x, err
			}
			x.Data.ScheduledChanges = append(x.Data.ScheduledChanges, r)
		}
	}
	for _, m := range sils {
		h := m.Fingerprint
		x.Data.Silences = append(x.Data.Silences, api.ExportedSilence{Device: m.Device, Finding: m.Finding, Reason: m.Reason, Who: m.Who, Since: m.When, Fingerprint: &h})
	}
	return x, nil
}

func orCmp[T any](l []T) []T {
	if l == nil {
		return []T{}
	}
	return l
}

type download struct {
	data []byte
	name string
}

func (d download) VisitExportResponse(w http.ResponseWriter) error {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", `attachment; filename="`+d.name+`"`)
	w.WriteHeader(200)
	_, err := w.Write(d.data)
	return err
}

func (s *Server) Export(ctx context.Context, _ api.ExportRequestObject) (api.ExportResponseObject, error) {
	sils, err := s.Silences.All(ctx, nil)
	if err != nil {
		return nil, err
	}
	progs, err := s.Scheduler.List(ctx)
	if err != nil {
		return nil, err
	}
	f := s.Inventory.Snapshot()
	x, err := s.export(ctx, f, sils, progs)
	if err != nil {
		return nil, err
	}
	j, err := json.Marshal(x)
	if err != nil {
		return nil, err
	}
	if len(j) > fileLimit { // uno que no se puede volver a meter no sale
		return nil, fault.Conflict("large", "Lo exportado pasa de %d MB y no se podría volver a importar", fileLimit>>20).T("error.export.large", "mb", fileLimit>>20)
	}
	p := de(ctx)
	if err := s.Book.Append(ctx, auditlog.AuditEntry{Who: p.ses.User, Since: p.ip, What: "export", OK: true, Detail: fmt.Sprintf("%d equipos", len(f.Devices))}); err != nil {
		return nil, err
	}
	return download{j, "tonatiuh-" + x.Exported.In(s.c.Timezone).Format("2006-01-02") + ".json"}, nil
}

// ── leer un archivo ─────────────────────────────────────────────────────────

type fileDevice struct {
	inventory.Device
	WatchedServices []string `json:"watchedServices"`
}

type exported struct {
	Format   int `json:"format"`
	Tonatiuh struct {
		Contract string `json:"contract"`
		Version  string `json:"version"`
	} `json:"tonatiuh"`
	Exported time.Time `json:"exported"`
	Who      string    `json:"who"`
	Data     struct {
		Devices []fileDevice `json:"devices"`

		Diagram inventory.Diagram `json:"diagram"`
		Floors  []inventory.Floor `json:"floors"`
		Links   []inventory.Link  `json:"links"`
		Network inventory.Network `json:"network"`

		Scheduled []scheduled.Scheduled `json:"scheduledChanges"`
		Silences  []api.ExportedSilence `json:"silences"`
	} `json:"data"`
}

func (a exported) inventory() inventory.Data {
	d := inventory.Data{Network: a.Data.Network, Links: a.Data.Links, Diagram: a.Data.Diagram, Floors: a.Data.Floors, Devices: []*inventory.Device{}}
	for _, e := range a.Data.Devices {
		x := e.Device
		x.Services = e.WatchedServices
		d.Devices = append(d.Devices, &x)
	}
	return d
}

var exportShape = sync.OnceValues(func() (*openapi3.Schema, error) {
	spec, err := api.GetSpec()
	if err != nil {
		return nil, err
	}
	return spec.Components.Schemas["Export"].Value, nil
})

func notIsExport() error {
	return fault.Invalid("format", "No es un archivo exportado de Tonatiuh, o está dañado").T("error.import.format")
}

func largeFile() error {
	return fault.Invalid("large", "El archivo pasa de %d MB", fileLimit>>20).T("error.import.large", "mb", fileLimit>>20)
}

// leerArchivo: uno más nuevo se rechaza diciendo de cuál es; uno de este formato debe tener su forma entera.
func (s *Server) readFile(raw []byte) (a exported, err error) {
	if len(raw) > fileLimit {
		return a, largeFile()
	}
	if json.Unmarshal(raw, &a) != nil && a.Format == 0 {
		return a, notIsExport()
	}
	if a.Format > formatToday {
		return a, fault.Conflict("newer", "Es de Tonatiuh %s (formato %d), más nueva que esta (%s): pon esta al día antes de importarlo", a.Tonatiuh.Version, a.Format, s.c.Version).
			T("error.import.newer", "format", a.Format, "version", a.Tonatiuh.Version, "current", s.c.Version)
	}
	shape, err := exportShape()
	if err != nil {
		return a, err
	}
	var v any
	if json.Unmarshal(raw, &v) != nil || shape.VisitJSON(v) != nil {
		return a, notIsExport()
	}
	a = exported{}
	if json.Unmarshal(raw, &a) != nil {
		return a, notIsExport()
	}
	return a, nil
}

// ── simulacro y aplicación ──────────────────────────────────────────────────

type application struct {
	large       bool // lo de antes no se podría volver a importar
	fingerprint string
	dice        map[string]time.Time // permisos que dio el ejecutor
	before      string               // archivo con lo que había
}

type imp struct {
	r            api.ImportDryRun
	enter, leave []scheduled.Scheduled // las que reciben y pierden su permiso
	toConfirm    []scheduled.Scheduled // con aviso: entran sin permiso
	nScheduled   int                   // cambios de programadas
	setSil       []audit.Silenced
	removeSil    []audit.Silenced
	setProg      []scheduled.Scheduled
	cancelProg   []scheduled.Scheduled
	changesTotal [3]int
	plan         inventory.Plan
}

// palabra: un id de equipo o de hallazgo, sin espacios ni nada raro.
func word(t string) bool {
	return t != "" && len(t) <= 64 && !strings.ContainsFunc(t, func(r rune) bool { return r <= ' ' || r == 127 })
}

func importedChange(c inventory.Change) api.ImportedChange {
	r := api.ImportedChange{Object: api.ImportedChangeObject(c.Object), Id: c.ID, Name: c.Name, Fields: orCmp(c.Fields), Message: text(c.Message)}
	if c.Text != nil {
		r.Texts = inAPI(texts.Texts{"message": *c.Text})
	}
	return r
}

func scheduledName(p scheduled.Scheduled) string {
	n := p.Action + " " + p.Port
	if p.Switch != "" {
		n += " en " + p.Switch
	}
	return n
}

// mismaProgramada: lo que hace y cuándo; lo demás es de su historia.
func sameScheduled(a, b scheduled.Scheduled) bool {
	return a.Switch == b.Switch && a.Action == b.Action && a.Port == b.Port && textOf(a.Value) == textOf(b.Value) && a.When.Same(b.When)
}

func textOf(t *string) string {
	if t == nil {
		return "\x00"
	}
	return *t
}

// importar compara el archivo con lo guardado, en una transacción; con ap, además lo aplica. Simulacro y aplicación pasan por aquí: misma huella.
func (s *Server) imp(ctx context.Context, a exported, con bool, ap *application) (im imp, err error) {
	p := de(ctx)
	data := a.inventory()
	_, err = s.Inventory.Fetch(ctx, s.actor(ctx), data, ap != nil, func(tx db.Querier, f *inventory.Snapshot, plan inventory.Plan) error {
		sils, err := s.Silences.All(ctx, tx)
		if err != nil {
			return err
		}
		progs, err := s.Scheduler.ReadIn(ctx, tx)
		if err != nil {
			return err
		}
		im = imp{plan: plan}
		adds, changes, removes, conflicts := slices.Clone(plan.Adds), slices.Clone(plan.Changes), slices.Clone(plan.Removes), slices.Clone(plan.Conflicts)

		// silencios: por equipo y hallazgo
		name := func(device string) string {
			if e := f.Device(device); e != nil {
				return e.Name
			}
			return device
		}
		here := map[string]audit.Silenced{}
		for _, x := range sils {
			here[x.Device+" "+x.Finding] = x
		}
		came, fetched := map[string]bool{}, map[string]bool{}
		for _, e := range data.Devices {
			fetched[e.ID] = true
		}
		for _, x := range a.Data.Silences {
			k := x.Device + " " + x.Finding
			if came[k] || !word(x.Device) || !word(x.Finding) || strings.TrimSpace(x.Reason) == "" {
				return notIsExport()
			}
			came[k] = true
			// entra a nombre de quien importa, como si lo silenciara ahora
			n := audit.Silenced{Device: x.Device, Finding: x.Finding, Silence: audit.Silence{Reason: x.Reason, Who: p.ses.User, When: s.c.Now().UTC(), Fingerprint: o(x.Fingerprint, "")}}
			c := inventory.Change{Object: "silence", ID: k, Name: x.Finding + " · " + name(x.Device)}
			if x.Device != reading.Switch && !fetched[x.Device] {
				c.Fields, c.Message = []string{"device"}, "No hay equipo «"+x.Device+"» aquí"
				c.Text = &texts.Text{Key: "import.conflict.device", Data: map[string]any{"device": x.Device}}
				conflicts = append(conflicts, c)
				continue
			}
			h, there := here[k]
			switch {
			case !there:
				adds = append(adds, c)
			case h.Reason != n.Reason || h.Fingerprint != n.Fingerprint:
				for _, field := range []struct {
					si  bool
					how string
				}{{si: h.Fingerprint != n.Fingerprint, how: "fingerprint"}, {si: h.Reason != n.Reason, how: "reason"}} {
					if field.si {
						c.Fields = append(c.Fields, field.how)
					}
				}
				changes = append(changes, c)
			default:
				continue
			}
			im.setSil = append(im.setSil, n)
		}
		for k, h := range here {
			if !came[k] {
				removes = append(removes, inventory.Change{Object: "silence", ID: k, Name: h.Finding + " · " + name(h.Device)})
				im.removeSil = append(im.removeSil, h)
			}
		}

		// programadas: sin la bandera, ni las de aquí ni las del archivo
		active := map[string]scheduled.Scheduled{} // y las por confirmar: también están vigentes
		for _, x := range progs {
			if x.Active || x.ToConfirm {
				active[x.ID] = x
			}
		}
		fetchedItems := []scheduled.Scheduled{}
		for _, x := range a.Data.Scheduled {
			if x.Active || x.ToConfirm {
				fetchedItems = append(fetchedItems, x)
			}
		}
		detail := map[string]*api.ImportedScheduledChange{}
		im.r.ScheduledChanges = len(fetchedItems)
		var keys []scheduled.Scheduled // lo que cuenta para la huella
		if con {
			for _, x := range progs {
				if x.Active || x.ToConfirm {
					keys = append(keys, scheduled.Scheduled{ID: x.ID, Switch: x.Switch, Action: x.Action, Port: x.Port, Value: x.Value, When: x.When, ToConfirm: x.ToConfirm})
				}
			}
			ya := map[string]bool{}
			for _, x := range fetchedItems {
				if ya[x.ID] {
					return notIsExport()
				}
				ya[x.ID] = true
				n := scheduled.Scheduled{ID: x.ID, Switch: x.Switch, Action: x.Action, Port: x.Port, Value: x.Value, When: x.When, Timezone: s.c.Timezone.String(),
					Who: p.ses.User, Account: p.ses.Account(), Since: p.ip, Active: true, Runs: []scheduled.Run{}}
				c := inventory.Change{Object: "scheduledChange", ID: x.ID, Name: scheduledName(x)}
				field, m, tx, warning := s.schedulable(x)
				if tx != nil { // lo mismo que pide Programar
					c.Fields, c.Message, c.Text = []string{field}, m, tx
					conflicts = append(conflicts, c)
					continue
				}
				n.ToConfirm, n.Warning, n.Active = warning != nil, warning, warning == nil // lo que Programar pediría confirmar, lo confirma el dueño
				d := &api.ImportedScheduledChange{Switch: cmp.Or(x.Switch, main), Action: x.Action, Port: x.Port, Value: x.Value, Timezone: n.Timezone, Warning: warning, Enters: api.Active}
				if d.When, err = pass[api.When](x.When); err != nil {
					return err
				}
				if warning != nil {
					d.Enters = api.ToConfirm
				}
				detail[x.ID] = d
				h, there := active[x.ID]
				if !(there && h.Active && sameScheduled(h, n)) {
					keys = append(keys, scheduled.Scheduled{ID: "traida " + x.ID, ToConfirm: n.ToConfirm}) // cómo entra, también en la huella
				}
				switch {
				case !there:
					adds = append(adds, c)
				case h.Active && sameScheduled(h, n): // ya está aquí, igual y activa: no cambia ni pierde su permiso, aunque tenga aviso
					continue
				case h.ToConfirm != n.ToConfirm && sameScheduled(h, n):
					c.Fields = []string{"toConfirm"}
					changes = append(changes, c)
					if h.Active {
						im.leave = append(im.leave, h)
					}
				case !sameScheduled(h, n):
					c.Fields = []string{"action", "when", "port", "switch", "value"}
					c.Fields = slices.DeleteFunc(c.Fields, func(k string) bool {
						switch k {
						case "action":
							return h.Action == n.Action
						case "when":
							return h.When.Same(n.When)
						case "port":
							return h.Port == n.Port
						case "switch":
							return h.Switch == n.Switch
						}
						return textOf(h.Value) == textOf(n.Value)
					})
					changes = append(changes, c)
					if h.Active {
						im.leave = append(im.leave, h)
					}
				default:
					continue
				}
				if n.ToConfirm {
					im.toConfirm = append(im.toConfirm, n)
				} else {
					im.enter = append(im.enter, n)
				}
				im.nScheduled++
			}
			for id, h := range active {
				if !ya[id] {
					removes = append(removes, inventory.Change{Object: "scheduledChange", ID: id, Name: scheduledName(h)})
					if h.Active {
						im.leave = append(im.leave, h)
					}
					im.cancelProg = append(im.cancelProg, h)
					im.nScheduled++
				}
			}
		}
		for _, l := range [][]inventory.Change{adds, changes, removes, conflicts} {
			inventory.Sort(l)
		}
		slices.SortFunc(keys, func(x, y scheduled.Scheduled) int { return strings.Compare(x.ID, y.ID) })

		// la huella: el archivo, lo guardado y la bandera
		j, err := json.Marshal(struct {
			File any
			Here inventory.Data
			Sil  []audit.Silenced
			Prog []scheduled.Scheduled
			Con  bool
		}{File: a.Data, Here: f.Data(), Sil: sils, Prog: keys, Con: con})
		if err != nil {
			return err
		}
		h := sha256.Sum256(j)

		r := &im.r
		r.Fingerprint, r.Converted, r.WithScheduledChanges = hex.EncodeToString(h[:]), false, con
		r.Since.Format, r.Since.Version, r.Since.Contract, r.Since.Exported, r.Since.Who = a.Format, a.Tonatiuh.Version, a.Tonatiuh.Contract, a.Exported, a.Who
		r.Adds, r.Changes, r.Removes, r.Conflicts, r.Notices = []api.ImportedChange{}, []api.ImportedChange{}, []api.ImportedChange{}, []api.ImportedChange{}, []api.ImportWarning{}
		for _, x := range []struct {
			de  []inventory.Change
			a   *[]api.ImportedChange
			sum *int
		}{{de: adds, a: &r.Adds, sum: &im.changesTotal[0]}, {de: changes, a: &r.Changes, sum: &im.changesTotal[1]}, {de: removes, a: &r.Removes, sum: &im.changesTotal[2]}, {de: conflicts, a: &r.Conflicts, sum: new(int)}} {
			for _, c := range x.de {
				y := importedChange(c)
				if c.Object == "scheduledChange" && x.a != &r.Removes {
					y.ScheduledChange = detail[c.ID]
				}
				*x.a = append(*x.a, y)
			}
			*x.sum = len(x.de)
		}
		r.Notices = s.importNotices(data, plan, con, len(fetchedItems), len(im.toConfirm))

		if ap == nil {
			return nil
		}
		if r.Fingerprint != ap.fingerprint {
			return fault.Conflict("change", "Algo cambió desde el simulacro: vuelve a simularlo").T("error.import.change")
		}
		if n := len(conflicts); n > 0 {
			return fault.Conflict("conflict", "Hay %d conflictos: resuélvelos antes de importar", n).T("error.import.conflict", "n", n)
		}
		if ap.before, ap.large, err = s.saveBefore(ctx, f, sils, progs); err != nil {
			return err
		}
		for _, x := range im.setSil {
			if err := s.Silences.SetIn(ctx, tx, x); err != nil {
				return err
			}
		}
		for _, x := range im.removeSil {
			if err := s.Silences.RemoveIn(ctx, tx, x.Device, x.Finding); err != nil {
				return err
			}
		}
		now := s.c.Now().UTC()
		for _, x := range im.enter {
			x.Created, x.Seen = ap.dice[x.ID], ap.dice[x.ID]
			if err := s.Scheduler.SetIn(ctx, tx, x); err != nil {
				return err
			}
			im.setProg = append(im.setProg, x)
		}
		for _, x := range im.toConfirm {
			x.Created, x.Seen = now, now
			if err := s.Scheduler.SetIn(ctx, tx, x); err != nil {
				return err
			}
			im.setProg = append(im.setProg, x)
		}
		for _, x := range im.cancelProg {
			x.Active, x.ToConfirm, x.Cancelled = false, false, &scheduled.Cancelled{Who: p.ses.User, When: now}
			if err := s.Scheduler.SetIn(ctx, tx, x); err != nil {
				return err
			}
			im.setProg = append(im.setProg, x)
		}
		t := im.changesTotal
		return s.Book.Record(ctx, tx, auditlog.AuditEntry{Who: p.ses.User, Since: p.ip, What: "import", OK: true,
			Detail: fmt.Sprintf("%d agregados, %d cambiados, %d quitados (%d programadas) de un archivo de %s del %s; lo de antes en %s", t[0], t[1], t[2], im.nScheduled,
				a.Who, a.Exported.UTC().Format(time.RFC3339), ap.before)})
	})
	return im, err
}

// programable: una programada del archivo pasa lo mismo que al programarla aquí. Si no, qué campo y por qué.
// aviso: el que Programar pediría confirmar.
func (s *Server) schedulable(x scheduled.Scheduled) (field, message string, t *texts.Text, warning *string) {
	if !ids.Valid(x.ID) {
		return "id", "No es un archivo exportado de Tonatiuh, o está dañado", &texts.Text{Key: "error.import.format", Data: map[string]any{}}, nil
	}
	var sw *string
	if x.Switch != "" {
		sw = &x.Switch
	}
	keyName, err := s.writable(sw)
	if f := fault.From(err); f != nil && f.Text != nil {
		if f.Code == "not_found" {
			return "switch", "No hay switch «" + x.Switch + "» en esta instalación", &texts.Text{Key: "import.conflict.switch", Data: map[string]any{"key": x.Switch}}, nil
		}
		return "switch", f.Message, f.Text, nil
	}
	if !x.When.Valid() {
		return "when", "Falta la fecha o los días", &texts.Text{Key: "error.scheduledChange.when", Data: map[string]any{}}, nil
	}
	d, errD := s.Actions.AvailableOf(keyName)
	warning, no, tx := schedulable(d, errD, x.Action, x.Port)
	if no != nil {
		return "port", *no, tx, nil
	}
	return "", "", nil, warning
}

func (s *Server) importNotices(d inventory.Data, plan inventory.Plan, con bool, fetchedItems, toConfirm int) []api.ImportWarning {
	r := []api.ImportWarning{}
	warning := func(message string, t texts.Text) {
		r = append(r, api.ImportWarning{Message: message, Texts: inAPI(texts.Texts{"message": t})})
	}
	withAgent := map[string]bool{}
	for _, x := range s.Agents.Orders() {
		withAgent[x.Device] = true
	}
	f := s.Inventory.Snapshot()
	for _, id := range plan.Retired {
		if e := f.Device(id); e != nil && withAgent[id] {
			warning("«"+e.Name+"» se retira y tiene agente: se revoca su credencial", texts.T("import.warning.agent", "name", e.Name))
		}
	}
	for _, c := range plan.Adds {
		if i := slices.IndexFunc(d.Devices, func(e *inventory.Device) bool { return e.ID == c.ID }); c.Object == "device" && i >= 0 && len(d.Devices[i].Streams) > 0 {
			warning("«"+c.Name+"» es nuevo y tiene video: falta su contraseña", texts.T("import.warning.camera", "name", c.Name))
		}
	}
	if !con && fetchedItems > 0 {
		m := fmt.Sprintf("Trae %d programadas: escriben en la red cuando les toque. Ni ellas ni las de aquí se tocan si no las pides", fetchedItems)
		if fetchedItems == 1 {
			m = "Trae 1 programada: escribe en la red cuando le toque. Ni ella ni las de aquí se tocan si no la pides"
		}
		warning(m, texts.T("import.warning.scheduledChanges", "n", fetchedItems))
	}
	if toConfirm > 0 {
		m := fmt.Sprintf("%d programadas tienen aviso: entran desactivadas y se confirman con PIN en Programadas", toConfirm)
		if toConfirm == 1 {
			m = "1 programada tiene aviso: entra desactivada y se confirma con PIN en Programadas"
		}
		warning(m, texts.T("import.warning.to_confirm", "n", toConfirm))
	}
	return r
}

// guardarAntes exporta lo que había a datos/importaciones: importarlo lo deja como estaba.
// Si pasa del tope, se guarda igual (es lo único que hay de antes) y se dice.
func (s *Server) saveBefore(ctx context.Context, f *inventory.Snapshot, sils []audit.Silenced, progs []scheduled.Scheduled) (name string, large bool, err error) {
	x, err := s.export(ctx, f, sils, progs)
	if err != nil {
		return "", false, err
	}
	j, err := json.Marshal(x)
	if err != nil {
		return "", false, err
	}
	dir := filepath.Join(s.c.Data, "imports")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", false, err
	}
	name = "antes-" + s.c.Now().UTC().Format("2006-01-02T15-04-05.000Z") + ".json"
	t, err := os.CreateTemp(dir, ".before-")
	if err != nil {
		return "", false, err
	}
	_, err = t.Write(j)
	if err = errors.Join(err, t.Sync(), t.Close()); err == nil {
		err = os.Rename(t.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		os.Remove(t.Name())
		return "", false, err
	}
	return name, len(j) > fileLimit, nil
}

// podarAntes deja los más nuevos, y siempre el recién hecho: sin reloj propio, el servidor puede creer que los de antes son del futuro.
func (s *Server) pruneBefore(newer string) {
	l, _ := filepath.Glob(filepath.Join(s.c.Data, "imports", "antes-*.json"))
	l = slices.DeleteFunc(l, func(x string) bool { return filepath.Base(x) == newer })
	slices.Sort(l)
	for len(l) > saveBefore-1 {
		if err := os.Remove(l[0]); err != nil {
			s.log.Error("imports", "error", err)
		}
		l = l[1:]
	}
}

func (s *Server) SimulateImport(ctx context.Context, q api.SimulateImportRequestObject) (api.SimulateImportResponseObject, error) {
	a, err := s.readFile(de(ctx).body)
	if err != nil {
		return nil, err
	}
	im, err := s.imp(ctx, a, o(q.Params.ScheduledChanges, false), nil)
	return api.SimulateImport200JSONResponse(im.r), err
}

func (s *Server) Import(ctx context.Context, q api.ImportRequestObject) (api.ImportResponseObject, error) {
	var body struct{ File json.RawMessage }
	if err := json.Unmarshal(de(ctx).body, &body); err != nil {
		return nil, notIsExport()
	}
	a, err := s.readFile(body.File)
	if err != nil {
		return nil, err
	}
	con := o(q.Body.ScheduledChanges, false)
	before, err := s.imp(ctx, a, con, nil) // antes de pedirle nada al ejecutor
	if err != nil {
		return nil, err
	}
	if before.r.Fingerprint != q.Body.Fingerprint {
		return nil, fault.Conflict("change", "Algo cambió desde el simulacro: vuelve a simularlo").T("error.import.change")
	}
	if n := len(before.r.Conflicts); n > 0 {
		return nil, fault.Conflict("conflict", "Hay %d conflictos: resuélvelos antes de importar", n).T("error.import.conflict", "n", n)
	}
	ap := &application{fingerprint: q.Body.Fingerprint}
	var im imp
	do := func(dice map[string]time.Time) error {
		ap.dice = dice
		im, err = s.imp(ctx, a, con, ap)
		if err != nil && ap.before != "" {
			os.Remove(filepath.Join(s.c.Data, "imports", ap.before))
		}
		return err
	}
	if len(before.enter)+len(before.leave) > 0 {
		err = s.Scheduler.Import(ctx, before.enter, before.leave, q.Params.XPin, do)
	} else {
		err = do(nil)
	}
	if err != nil {
		return nil, err
	}
	s.pruneBefore(ap.before)
	for _, x := range im.setProg {
		s.Scheduler.Notify(x)
	}
	t := im.changesTotal
	r := api.Import200JSONResponse{Added: t[0], Changed: t[1], Removed: t[2], ScheduledChanges: im.nScheduled, Before: ap.before}
	if ap.large {
		mb := fileLimit >> 20
		r.Notices = &[]api.ImportWarning{{Message: fmt.Sprintf("Lo de antes pasa de %d MB: se guardó, pero no se podría volver a importar", mb),
			Texts: inAPI(texts.Texts{"message": texts.T("import.warning.previous_too_large", "mb", mb)})}}
	}
	return r, nil
}
