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
	"tonatiuh/backend/internal/compat"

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

// Export and import what the owner wrote.

const (
	formatToday = 2  // the one Export writes; each new one brings its conversion from the one before (toFormatToday)
	saveBefore  = 10 // antes-*.json files that are kept
)

var fileLimit = 8 << 20 // what import accepts; export never gives more (a variable: tests lower it)

// ── export ──────────────────────────────────────────────────────────────────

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
	nodes := d.Diagram.Nodes // all of them: retired ones keep their place
	if nodes == nil {
		nodes = []inventory.Node{}
	}
	if x.Data.Diagram, err = pass[api.Diagram](map[string]any{"id": d.Diagram.ID, "title": d.Diagram.Title, "revision": d.Diagram.Revision, "nodes": nodes,
		"groups": orCmp(d.Diagram.Groups), "links": []string{}}); err != nil {
		return x, err
	}
	floors := slices.Clone(d.Floors)
	for i := range floors { // the background is a separate image and doesn't travel in the file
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
	if len(j) > fileLimit { // one that couldn't be imported back doesn't go out
		return nil, fault.Conflict("large", "The export is larger than %d MB and could not be imported back", fileLimit>>20).T("error.export.large", "mb", fileLimit>>20)
	}
	p := de(ctx)
	if err := s.Book.Append(ctx, auditlog.AuditEntry{Who: p.ses.User, Since: p.ip, What: "export", OK: true, Detail: fmt.Sprintf("%d devices", len(f.Devices))}); err != nil {
		return nil, err
	}
	return download{j, "tonatiuh-" + x.Exported.In(s.c.Timezone).Format("2006-01-02") + ".json"}, nil
}

// ── reading a file ──────────────────────────────────────────────────────────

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
	return fault.Invalid("format", "Not a Tonatiuh export, or it is damaged").T("error.import.format")
}

func largeFile() error {
	return fault.Invalid("large", "The file is larger than %d MB", fileLimit>>20).T("error.import.large", "mb", fileLimit>>20)
}

// toFormatToday converts an older export to today's format: format 1 (0.3, Spanish names) becomes format 2 through compat. Today's
// format, a newer one or something that is not an export pass untouched (readFile judges them).
func toFormatToday(raw []byte) ([]byte, error) {
	var f struct {
		Format int `json:"formato"`
	}
	if json.Unmarshal(raw, &f) != nil || f.Format != 1 {
		return raw, nil
	}
	s, err := compat.JSON(string(raw))
	if err != nil {
		return nil, err
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(s), &m); err != nil {
		return nil, err
	}
	m["format"] = formatToday
	return json.Marshal(m)
}

// readFile: a newer one is refused, saying which one it is; one of this format must have its whole shape.
func (s *Server) readFile(raw []byte) (a exported, err error) {
	if len(raw) > fileLimit {
		return a, largeFile()
	}
	if raw, err = toFormatToday(raw); err != nil {
		return a, notIsExport()
	}
	if json.Unmarshal(raw, &a) != nil && a.Format == 0 {
		return a, notIsExport()
	}
	if a.Format > formatToday {
		return a, fault.Conflict("newer", "It comes from Tonatiuh %s (format %d), newer than this one (%s): update this one before importing it", a.Tonatiuh.Version, a.Format, s.c.Version).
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

// ── dry run and apply ───────────────────────────────────────────────────────

type application struct {
	large       bool // what was there before could not be imported back
	fingerprint string
	dice        map[string]time.Time // permissions the executor gave
	before      string               // file with what was there
}

type imp struct {
	r            api.ImportDryRun
	enter, leave []scheduled.Scheduled // those that get and lose their permission
	toConfirm    []scheduled.Scheduled // with a warning: they come in without permission
	nScheduled   int                   // scheduled-change changes
	setSil       []audit.Silenced
	removeSil    []audit.Silenced
	setProg      []scheduled.Scheduled
	cancelProg   []scheduled.Scheduled
	changesTotal [3]int
	plan         inventory.Plan
}

// word: a device or finding id, with no spaces or anything odd.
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
		n += " on " + p.Switch
	}
	return n
}

// sameScheduled: what it does and when; the rest is its history.
func sameScheduled(a, b scheduled.Scheduled) bool {
	return a.Switch == b.Switch && a.Action == b.Action && a.Port == b.Port && textOf(a.Value) == textOf(b.Value) && a.When.Same(b.When)
}

func textOf(t *string) string {
	if t == nil {
		return "\x00"
	}
	return *t
}

// imp compares the file with what is stored, in one transaction; with ap, it also applies it. Dry run and apply both go through here: same fingerprint.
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

		// silences: by device and finding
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
			// it comes in under the importer's name, as if they silenced it now
			n := audit.Silenced{Device: x.Device, Finding: x.Finding, Silence: audit.Silence{Reason: x.Reason, Who: p.ses.User, When: s.c.Now().UTC(), Fingerprint: o(x.Fingerprint, "")}}
			c := inventory.Change{Object: "silence", ID: k, Name: x.Finding + " · " + name(x.Device)}
			if x.Device != reading.Switch && !fetched[x.Device] {
				c.Fields, c.Message = []string{"device"}, "There is no device “"+x.Device+"” here"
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

		// scheduled changes: without the flag, neither the ones here nor the file's
		active := map[string]scheduled.Scheduled{} // and those to confirm: they are current too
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
		var keys []scheduled.Scheduled // what counts for the fingerprint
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
				if tx != nil { // the same as Schedule asks for
					c.Fields, c.Message, c.Text = []string{field}, m, tx
					conflicts = append(conflicts, c)
					continue
				}
				n.ToConfirm, n.Warning, n.Active = warning != nil, warning, warning == nil // what Schedule would ask to confirm, the owner confirms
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
					keys = append(keys, scheduled.Scheduled{ID: "traida " + x.ID, ToConfirm: n.ToConfirm}) // how it comes in, also in the fingerprint
				}
				switch {
				case !there:
					adds = append(adds, c)
				case h.Active && sameScheduled(h, n): // already here, the same and active: it doesn't change or lose its permission, even with a warning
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

		// the fingerprint: the file, what is stored and the flag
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
			return fault.Conflict("change", "Something changed since the dry run: run it again").T("error.import.change")
		}
		if n := len(conflicts); n > 0 {
			return fault.Conflict("conflict", "There are %d conflicts: resolve them before importing", n).T("error.import.conflict", "n", n)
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
			Detail: fmt.Sprintf("%d added, %d changed, %d removed (%d scheduled changes) from a file by %s of %s; the previous state is in %s", t[0], t[1], t[2], im.nScheduled,
				a.Who, a.Exported.UTC().Format(time.RFC3339), ap.before)})
	})
	return im, err
}

// schedulable: a scheduled change from the file passes the same checks as scheduling it here. If not, which field and why.
// warning: the one Schedule would ask to confirm.
func (s *Server) schedulable(x scheduled.Scheduled) (field, message string, t *texts.Text, warning *string) {
	if !ids.Valid(x.ID) {
		return "id", "Not a Tonatiuh export, or it is damaged", &texts.Text{Key: "error.import.format", Data: map[string]any{}}, nil
	}
	var sw *string
	if x.Switch != "" {
		sw = &x.Switch
	}
	keyName, err := s.writable(sw)
	if f := fault.From(err); f != nil && f.Text != nil {
		if f.Code == "not_found" {
			return "switch", "There is no switch “" + x.Switch + "” in this installation", &texts.Text{Key: "import.conflict.switch", Data: map[string]any{"key": x.Switch}}, nil
		}
		return "switch", f.Message, f.Text, nil
	}
	if !x.When.Valid() {
		return "when", "The date or the days are missing", &texts.Text{Key: "error.scheduled_change.when", Data: map[string]any{}}, nil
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
			warning("“"+e.Name+"” is being retired and has an agent: its credential is revoked", texts.T("import.warning.agent", "name", e.Name))
		}
	}
	for _, c := range plan.Adds {
		if i := slices.IndexFunc(d.Devices, func(e *inventory.Device) bool { return e.ID == c.ID }); c.Object == "device" && i >= 0 && len(d.Devices[i].Streams) > 0 {
			warning("“"+c.Name+"” is new and has video: its password is missing", texts.T("import.warning.camera", "name", c.Name))
		}
	}
	if !con && fetchedItems > 0 {
		m := fmt.Sprintf("It brings %d scheduled actions: they write to the network when due. Neither they nor the ones here are touched unless you ask for them", fetchedItems)
		if fetchedItems == 1 {
			m = "It brings 1 scheduled action: it writes to the network when due. Neither it nor the ones here are touched unless you ask for it"
		}
		warning(m, texts.T("import.warning.scheduled_changes", "n", fetchedItems))
	}
	if toConfirm > 0 {
		m := fmt.Sprintf("%d scheduled changes have a warning: they come in disabled and are confirmed with the PIN in Scheduled", toConfirm)
		if toConfirm == 1 {
			m = "1 scheduled change has a warning: it comes in disabled and is confirmed with the PIN in Scheduled"
		}
		warning(m, texts.T("import.warning.to_confirm", "n", toConfirm))
	}
	return r
}

// saveBefore exports what was there to data/imports: importing it puts things back as they were.
// If it is over the limit it is saved anyway (it is all there is of the previous state), and that is said.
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

// pruneBefore keeps the newest ones, and always the one just made: without its own clock, the server may think the earlier ones are from the future.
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
	before, err := s.imp(ctx, a, con, nil) // before asking the executor for anything
	if err != nil {
		return nil, err
	}
	if before.r.Fingerprint != q.Body.Fingerprint {
		return nil, fault.Conflict("change", "Something changed since the dry run: run it again").T("error.import.change")
	}
	if n := len(before.r.Conflicts); n > 0 {
		return nil, fault.Conflict("conflict", "There are %d conflicts: resolve them before importing", n).T("error.import.conflict", "n", n)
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
		r.Notices = &[]api.ImportWarning{{Message: fmt.Sprintf("What was there before is larger than %d MB: it was saved, but it could not be imported back", mb),
			Texts: inAPI(texts.Texts{"message": texts.T("import.warning.previous_too_large", "mb", mb)})}}
	}
	return r, nil
}
