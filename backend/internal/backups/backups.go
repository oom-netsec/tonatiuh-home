package backups

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/tasks"
	"tonatiuh/backend/internal/texts"
	"tonatiuh/backend/internal/timeline"
)

const (
	maximum   = 1 << 20
	Months    = 6                // how long a backup is kept
	readLimit = 90 * time.Second // the switch's copy takes at most 70
	everyWeek = 7 * 24 * time.Hour
	retry     = 24 * time.Hour  // the first one; each failure in a row waits twice as long, up to a week
	fresh     = 2 * time.Minute // «now» and «startup» are shared among whoever is looking: the device is not asked every moment
)

// Device that is backed up.
type Device struct{ ID, Name string }

// Devices: the two that are backed up automatically and the ones uploaded by hand.
var Devices = []Device{{"switch", "Switch"}, {"ewc", "EWC (Cisco Wi-Fi)"}, {"modem", "Provider modem"}, {"tplink", "TP-Link"}, {"dvr", "Camera DVR"}, {"other", "Other device"}}

var nameKey = map[string]string{"switch": "backup.device.switch", "ewc": "backup.device.ewc", "modem": "backup.device.modem", "tplink": "backup.device.tplink", "dvr": "backup.device.dvr", "other": "backup.device.other"}

var typeOf = map[string]string{"switch": "text", "ewc": "json"}

var extension = map[string]string{"text": ".cfg", "json": ".json", "binary": ".bin"}

// Source gives a device's configuration now.
type Source func(context.Context) ([]byte, error)

// Backup that is stored.
type Backup struct {
	Device, ID, Type, Origin string
	Bytes                    int
	Taken                    time.Time
	file, sum                string
}

// FromDevice groups one device's backups.
type FromDevice struct {
	Device
	Automatic, Start bool
	Live             *bool  // today what is running can be read; nil: unknown, or it is uploaded by hand
	LiveNot          string // and if not, why
	Texts            texts.Texts
	Backups          []Backup
}

type saved struct {
	d []byte
	t time.Time
}

// Backups on disk (folders 700, files 600) with their list in the database.
type Backups struct {
	folder  string
	b       *db.Base
	bit     *auditlog.AuditLog
	now     func() time.Time
	log     *slog.Logger
	sources map[string]Source                      // what is running
	start   map[string]Source                      // what is in the startup configuration
	Ready   map[string]func(context.Context) error // per device: whether its configuration can be requested today (optional)
	// The other switches with write access (optional): backed up like the main one, by their key.
	Others     func() []string
	FromOther  func(keyName, which string) Source // which: orders.Running or orders.Start
	OtherName  func(keyName string) string
	OtherReady func(ctx context.Context, keyName string) error
	Saved      func(device string)               // optional: there is a new one
	Busy       func(device string) (bool, int64) // optional: something is changing it, and how many times so far: what is read in between is half done
	Tasks      *tasks.Logging                    // optional: where it is shown while a device is being asked
	noTry      sync.Map                          // device → why it can't be read live; "" = it can; without an entry, unknown
	caps       capper
	mu         sync.Mutex // one at a time
	flightMu   sync.Mutex // guards what was read and the reads in progress; never held while asking
	flights    map[string]*flight
	readItems  map[string]saved
	forgotten  int                         // how many times what was read was forgotten
	split      map[string][]timeline.Block // what changed between two saved ones
	turn       chan struct{}               // one comparison at a time
}

// New opens the backups.
func New(folder string, b *db.Base, bit *auditlog.AuditLog, now func() time.Time, log *slog.Logger, sources, start map[string]Source) *Backups {
	return &Backups{folder: folder, b: b, bit: bit, now: now, log: log, sources: sources, start: start, caps: newCapper(), readItems: map[string]saved{}, flights: map[string]*flight{}, split: map[string][]timeline.Block{}, turn: make(chan struct{}, 1)}
}

func (r *Backups) known(device string) error {
	if !slices.ContainsFunc(r.devices(), func(e Device) bool { return e.ID == device }) {
		return fault.NotFound("That device isn't backed up").T("error.backup.device")
	}
	return nil
}

// isOther: it is another switch with write access.
func (r *Backups) isOther(device string) bool {
	return r.Others != nil && !slices.ContainsFunc(Devices, func(e Device) bool { return e.ID == device }) && slices.Contains(r.Others(), device)
}

// devices: the usual ones and the other switches with write access, by their key.
func (r *Backups) devices() []Device {
	l := slices.Clone(Devices)
	if r.Others != nil {
		for _, c := range r.Others() {
			if !slices.ContainsFunc(l, func(e Device) bool { return e.ID == c }) {
				n := c
				if r.OtherName != nil {
					n = r.OtherName(c)
				}
				l = append(l, Device{c, n})
			}
		}
	}
	return l
}

func (r *Backups) source(device string) Source {
	if f := r.sources[device]; f != nil || !r.isOther(device) || r.FromOther == nil {
		return f
	}
	return r.FromOther(device, orders.Running)
}

func (r *Backups) fromStart(device string) Source {
	if f := r.start[device]; f != nil || !r.isOther(device) || r.FromOther == nil {
		return f
	}
	return r.FromOther(device, orders.Start)
}

func (r *Backups) typ(device string) string {
	if r.isOther(device) {
		return "text"
	}
	return typeOf[device]
}

func (r *Backups) complete(device string, d []byte) bool {
	if r.isOther(device) {
		device = "switch"
	}
	return complete(device, d)
}

func (r *Backups) ready(device string) func(context.Context) error {
	if f := r.Ready[device]; f != nil || !r.isOther(device) || r.OtherReady == nil {
		return f
	}
	return func(ctx context.Context) error { return r.OtherReady(ctx, device) }
}

func (r *Backups) tName(device string) texts.Text {
	if k := nameKey[device]; k != "" {
		return texts.T(k)
	}
	n := device
	if r.OtherName != nil {
		n = r.OtherName(device)
	}
	return texts.T("backup.device.other_switch", "name", n)
}

func complete(device string, d []byte) bool {
	if device == "switch" { // IOS always ends with «end»
		return bytes.Contains(d, []byte("hostname ")) && bytes.HasSuffix(bytes.TrimSpace(bytes.ReplaceAll(d, []byte("\r"), nil)), []byte("\nend"))
	}
	var m map[string]map[string]any
	return json.Unmarshal(d, &m) == nil && len(m["Cisco-IOS-XE-native:native"]) > 0
}

const columns = "device, id, file, type, bytes, taken, origin, sum"

func readRows(ctx context.Context, c db.Querier, where string, a ...any) ([]Backup, error) {
	f, err := c.QueryContext(ctx, "SELECT "+columns+" FROM backups "+where, a...)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := []Backup{}
	for f.Next() {
		var x Backup
		var t int64
		if err := f.Scan(&x.Device, &x.ID, &x.file, &x.Type, &x.Bytes, &t, &x.Origin, &x.sum); err != nil {
			return nil, err
		}
		x.Taken = time.Unix(t, 0).UTC()
		r = append(r, x)
	}
	return r, f.Err()
}

// List lists all of them, by device, newest first.
func (r *Backups) List(ctx context.Context) ([]FromDevice, error) {
	all, err := readRows(ctx, r.b.Reads(), "ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	l := []FromDevice{}
	for _, e := range r.devices() {
		x := FromDevice{Device: e, Automatic: r.source(e.ID) != nil, Start: r.fromStart(e.ID) != nil, Backups: []Backup{}}
		x.Texts = texts.Texts{"name": r.tName(e.ID)}
		if x.Automatic {
			si := true
			if r.ready(e.ID) == nil {
				x.Live = &si
			} else if m, there := r.noTry.Load(e.ID); there {
				x.LiveNot = m.(string)
				if si = x.LiveNot == ""; !si {
					x.Texts = x.Texts.Con("liveUnavailable", texts.T("error.switch.no_tftp"))
				}
				x.Live = &si
			}
		}
		for _, y := range all {
			if y.Device == e.ID {
				x.Backups = append(x.Backups, y)
			}
		}
		l = append(l, x)
	}
	return l, nil
}

func (r *Backups) one(ctx context.Context, device, id string) (Backup, error) {
	if err := r.known(device); err != nil {
		return Backup{}, err
	}
	l, err := readRows(ctx, r.b.Reads(), "WHERE device = ? AND id = ?", device, id)
	if err != nil {
		return Backup{}, err
	}
	if len(l) == 0 {
		return Backup{}, fault.NotFound("That backup doesn't exist").T("error.backup.not_found")
	}
	return l[0], nil
}

func (r *Backups) read(x Backup) ([]byte, error) {
	d, err := os.ReadFile(filepath.Join(r.folder, x.Device, x.file))
	if err != nil {
		return nil, err
	}
	if s := sha256.Sum256(d); hex.EncodeToString(s[:]) != x.sum {
		return nil, fault.Conflict("damaged", "The backup file changed or is damaged").T("error.backup.damaged")
	}
	return d, nil
}

// save saves and notifies.
func (r *Backups) save(ctx context.Context, device, typ, origin string, d []byte, t time.Time, a auditlog.AuditEntry, together func(db.Querier) error) (Backup, error) {
	x, err := r.saveFile(ctx, device, typ, origin, d, t, a, together)
	if err == nil && r.Saved != nil {
		r.Saved(device)
	}
	return x, err
}

// saveFile (with whatever must go with it) writes the whole file and then its row: whatever appears in the list always exists.
func (r *Backups) saveFile(ctx context.Context, device, typ, origin string, d []byte, t time.Time, a auditlog.AuditEntry, together func(db.Querier) error) (Backup, error) {
	dir := filepath.Join(r.folder, device)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Backup{}, err
	}
	s := sha256.Sum256(d)
	x := Backup{Device: device, Type: typ, Origin: origin, Bytes: len(d), sum: hex.EncodeToString(s[:])}
	t = t.UTC().Truncate(time.Second)
	for {
		x.ID, x.Taken = t.Format("20060102-150405"), t
		x.file = x.ID + extension[typ]
		l, err := readRows(ctx, r.b.Reads(), "WHERE device = ? AND id = ?", device, x.ID)
		if err != nil {
			return Backup{}, err
		}
		if _, err := os.Lstat(filepath.Join(dir, x.file)); len(l) == 0 && errors.Is(err, os.ErrNotExist) {
			break // never on top of another one
		}
		t = t.Add(time.Second)
	}
	if err := write(filepath.Join(dir, x.file), d); err != nil {
		return Backup{}, err
	}
	err := r.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO backups ("+columns+") VALUES (?,?,?,?,?,?,?,?)", x.Device, x.ID, x.file, x.Type, x.Bytes, x.Taken.Unix(), x.Origin, x.sum); err != nil {
			return err
		}
		if together != nil {
			if err := together(tx); err != nil {
				return err
			}
		}
		a.After, a.OK = &x.ID, true
		return r.bit.Record(ctx, tx, a)
	})
	return x, err
}

func write(rpath string, d []byte) error {
	f, err := os.CreateTemp(filepath.Dir(rpath), ".partial-") // 600
	if err != nil {
		return err
	}
	_, err = f.Write(d)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	return os.Rename(f.Name(), rpath)
}

func (r *Backups) auditEntry(who, since, what, device string) auditlog.AuditEntry {
	return auditlog.AuditEntry{Who: who, Since: since, What: "backup: " + what, Object: auditlog.Text(device)}
}

func (r *Backups) fail(ctx context.Context, a auditlog.AuditEntry, err error) error {
	a.Detail = "failed"
	if f := fault.From(err); f != nil {
		a.Detail = f.Message
	} else {
		r.log.Error("backup", "what", a.What, "error", err)
	}
	return errors.Join(err, r.bit.Append(context.WithoutCancel(ctx), a))
}

// Take reads the device and saves if anything changed. origin: button | weekly. One that succeeds counts as the week's, whoever asked for it.
func (r *Backups) Take(ctx context.Context, device, origin, who, since string) (x Backup, newer bool, err error) {
	if err := r.known(device); err != nil {
		return x, false, err
	}
	f := r.source(device)
	if f == nil {
		return x, false, fault.Conflict("manual", "That device can't be backed up automatically: export its configuration from its own page and upload it").T("error.backup.manual")
	}
	if !r.mu.TryLock() {
		return x, false, fault.Conflict("busy", "Another backup is in progress").T("error.backup.busy")
	}
	defer r.mu.Unlock()
	defer func() {
		if err == nil {
			err = r.recordAttempt(context.WithoutCancel(ctx), device, 0)
		}
	}()
	a := r.auditEntry(who, since, "take", device)
	t := r.task(tasks.Backup, device, who)
	defer t.Safe()
	x, newer, err = r.take(ctx, device, origin, f, a, t)
	if newer {
		t.Finish(err, "saved "+x.ID, texts.T("task.backup.saved", "backup", x.ID))
	} else {
		t.Finish(err, "no changes since "+x.ID, texts.T("task.backup.no_changes", "backup", x.ID))
	}
	return x, newer, err
}

func (r *Backups) take(ctx context.Context, device, origin string, f Source, a auditlog.AuditEntry, t *tasks.Live) (x Backup, newer bool, err error) {
	r.flightMu.Lock()
	time := r.forgotten
	r.flightMu.Unlock()
	d, err := r.ask(ctx, device, f)
	if err == nil && !r.complete(device, d) {
		err = fault.Device("The configuration arrived incomplete and wasn't saved").T("error.backup.incomplete_unsaved")
	}
	if err != nil {
		return x, false, r.fail(ctx, a, err)
	}
	t.Step("saving")
	r.flightMu.Lock()
	if time == r.forgotten {
		r.readItems[device+"/running"] = saved{d, r.now()}
	}
	r.flightMu.Unlock()
	l, err := readRows(ctx, r.b.Reads(), "WHERE device = ? AND type <> 'binary' ORDER BY id DESC LIMIT 1", device)
	if err != nil {
		return x, false, err
	}
	if len(l) > 0 {
		if before, e := r.read(l[0]); e == nil && bytes.Equal(noise.ReplaceAll(before, nil), noise.ReplaceAll(d, nil)) {
			a.OK, a.Detail = true, "no changes since "+l[0].ID
			return l[0], false, r.bit.Append(ctx, a)
		}
	}
	x, err = r.save(ctx, device, r.typ(device), origin, d, r.now(), a, nil)
	return x, err == nil, err
}

// task in everyone's view while a device is being asked. If it won't even be asked (no TFTP of our own), there is no task.
func (r *Backups) task(class, device, who string) *tasks.Live {
	if r.unknownCan(device) {
		return nil
	}
	name := ""
	for _, e := range r.devices() {
		if e.ID == device {
			name = e.Name
		}
	}
	t := r.Tasks.Start(tasks.Task{Class: class, Device: device, Name: name, Who: who, Texts: texts.Texts{"name": r.tName(device)}})
	t.Step("reading")
	return t
}

// Upload uploads a file exported by hand.
func (r *Backups) Upload(ctx context.Context, device string, d []byte, who, since string) (Backup, error) {
	if err := r.known(device); err != nil {
		return Backup{}, err
	}
	if r.source(device) != nil {
		return Backup{}, fault.Conflict("automatic", "Use that device's own button to back it up").T("error.backup.automatic")
	}
	if len(d) == 0 || len(d) > maximum {
		return Backup{}, fault.Invalid("file", "The file is empty or larger than 1 MB").T("error.backup.size")
	}
	r.mu.Lock() // choosing the name and saving go together
	defer r.mu.Unlock()
	return r.save(ctx, device, "binary", "uploaded", d, r.now(), r.auditEntry(who, since, "upload", device), nil)
}

// View shows a backup with its secrets covered.
func (r *Backups) View(ctx context.Context, device, id string) (string, error) {
	x, err := r.one(ctx, device, id)
	if err != nil {
		return "", err
	}
	if x.Type == "binary" {
		return "", fault.Conflict("binary", "It's a binary file: it can only be downloaded").T("error.backup.binary")
	}
	d, err := r.read(x)
	if err != nil {
		return "", err
	}
	return r.caps.cap(d, x.Type)
}

// Download returns it whole, with everything. The PIN is checked before calling.
func (r *Backups) Download(ctx context.Context, device, id, who, since string) ([]byte, string, error) {
	x, err := r.one(ctx, device, id)
	if err != nil {
		return nil, "", err
	}
	d, err := r.read(x)
	if err != nil {
		return nil, "", err
	}
	a := r.auditEntry(who, since, "download", device)
	a.OK, a.Detail = true, id
	return d, device + "-" + x.file, r.bit.Append(ctx, a) // without a trace it is not handed over
}

// Delete deletes one. The PIN is checked before calling.
func (r *Backups) Delete(ctx context.Context, device, id, who, since string) error {
	x, err := r.one(ctx, device, id)
	if err != nil {
		return err
	}
	a := r.auditEntry(who, since, "delete", device)
	a.OK, a.Before = true, &id
	return r.remove(ctx, x, a)
}

func (r *Backups) remove(ctx context.Context, x Backup, a auditlog.AuditEntry) error {
	if err := r.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM backups WHERE device = ? AND id = ?", x.Device, x.ID); err != nil {
			return err
		}
		return r.bit.Record(ctx, tx, a)
	}); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(r.folder, x.Device, x.file)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Raw is a configuration without covering: to read it here, never to send it.
type Raw struct {
	Lines  []string
	Capped []string // the same ones, one by one: these can be shown
	ID     string   // of the backup; empty if it is the one from now
	Taken  time.Time
}

// Config of a device: the last backup, or the one from «now» (it is requested).
func (r *Backups) Config(ctx context.Context, device string, now bool, who string) (c Raw, err error) {
	var d []byte
	if now {
		if r.source(device) == nil {
			return c, fault.NotFound("That device can't be read that way").T("error.backup.unreadable")
		}
		d, err = r.live(ctx, device, "running", who, r.source(device))
		r.flightMu.Lock()
		c.Taken = r.readItems[device+"/running"].t.UTC() // it may have been read a moment ago for someone else
		r.flightMu.Unlock()
	} else {
		var l []Backup
		if l, err = readRows(ctx, r.b.Reads(), "WHERE device = ? AND type <> 'binary' ORDER BY id DESC LIMIT 1", device); err != nil || len(l) == 0 {
			return c, err
		}
		c.ID, c.Taken = l[0].ID, l[0].Taken
		d, err = r.read(l[0])
	}
	if err != nil {
		return c, err
	}
	c.Lines = lines(strings.ToValidUTF8(string(d), "�"))
	if r.typ(device) != "text" {
		return c, nil
	}
	t, err := r.caps.cap(d, "text")
	if c.Capped = lines(t); err == nil && len(c.Capped) != len(c.Lines) { // without pairs nobody would know which one to show
		err = errors.New("covering changed how many lines there are")
	}
	return c, err
}

// Change between a backup and the previous one of the same device, already split. Before empty: it is the first one.
type Change struct {
	Backup
	Before      string
	TakenBefore time.Time
	Blocks      []timeline.Block
}

const maxRemembered = 64

// Changes of the backups taken in that span, oldest first, and when the very first one was taken.
func (r *Backups) Changes(ctx context.Context, device string, since, until time.Time) (l []Change, first time.Time, err error) {
	all, err := readRows(ctx, r.b.Reads(), "WHERE device = ? AND type <> 'binary' ORDER BY id", device)
	if err != nil {
		return nil, first, err
	}
	for i, x := range all {
		if i == 0 {
			first = x.Taken
		}
		if x.Taken.Before(since) || x.Taken.After(until) {
			continue
		}
		c := Change{Backup: x}
		if i > 0 {
			c.Before, c.TakenBefore = all[i-1].ID, all[i-1].Taken
			if c.Blocks, err = r.blocks(ctx, all[i-1], x); err != nil {
				return nil, first, err
			}
		}
		l = append(l, c)
	}
	return l, first, nil
}

// blocks that change between two. A saved backup doesn't change: it is remembered.
func (r *Backups) blocks(ctx context.Context, a, b Backup) ([]timeline.Block, error) {
	k := a.Device + " " + a.sum + " " + b.sum
	r.flightMu.Lock()
	l, there := r.split[k]
	r.flightMu.Unlock()
	if there {
		return l, nil
	}
	c, err := r.Compare(ctx, a.Device, a.ID, b.ID, "")
	if f := fault.From(err); f != nil && f.Code == "damaged" || errors.Is(err, os.ErrNotExist) { // damaged or missing doesn't break the timeline: for that span it is unknown what changed
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows := make([]timeline.Row, 0, len(c.Rows))
	for _, f := range c.Rows {
		rows = append(rows, timeline.Row(f))
	}
	l = timeline.Split(rows, b.Type == "json")
	for i := range l { // they are pieces of the two whole configurations: only what changed is kept
		l[i].Name = strings.Clone(l[i].Name)
		for j := range l[i].Rows {
			f := &l[i].Rows[j]
			f.A, f.B = copied(f.A), copied(f.B)
		}
	}
	r.flightMu.Lock()
	defer r.flightMu.Unlock()
	if len(r.split) >= maxRemembered {
		clear(r.split)
	}
	r.split[k] = l
	return l, nil
}

func copied(s *string) *string {
	if s == nil {
		return nil
	}
	c := strings.Clone(*s)
	return &c
}

// Forget forgets what was read live: whoever comes next asks again.
func (r *Backups) Forget(device string) {
	r.flightMu.Lock()
	defer r.flightMu.Unlock()
	r.forgotten++
	delete(r.readItems, device+"/running")
	delete(r.flights, device+"/running") // the one on its way started earlier
}

// PortCapped: the same lines as FromPort, one by one, covered.
func (c Raw) PortCapped(port string) []string {
	r, _ := portLines(strings.Join(c.Capped, "\n"), port)
	return r
}

// FromPort: its lines and the general ones. False if it isn't there.
func (c Raw) FromPort(port string) (blk, globals []string, there bool) {
	blk, there = portLines(strings.Join(c.Lines, "\n"), port)
	for _, l := range c.Lines {
		if !strings.HasPrefix(l, " ") {
			globals = append(globals, l)
		}
	}
	return blk, globals, there
}

// side of a comparison: a backup, what is running «now» or what is in the «start» (startup) configuration. now and start are the
// contract's names (0.3: ahora, arranque); running and startup are the switch's, never taken from the request.
func (r *Backups) side(ctx context.Context, device, value, who string) (string, error) {
	var d []byte
	typ := r.typ(device)
	switch value {
	case "now", "start", "running", "startup": // running and startup: the names a build of 0.4 before the audit took; still read
		value = map[string]string{"now": "running", "start": "startup", "running": "running", "startup": "startup"}[value]
		f := r.source(device)
		if value == "startup" {
			f = r.fromStart(device)
		}
		if f == nil {
			return "", fault.NotFound("That device can't be read that way").T("error.backup.unreadable")
		}
		var err error
		if d, err = r.live(ctx, device, value, who, f); err != nil {
			return "", err
		}
	default:
		x, err := r.one(ctx, device, value)
		if err != nil {
			return "", err
		}
		if x.Type == "binary" {
			return "", fault.NotFound("It's a binary file: it can only be downloaded").T("error.backup.binary")
		}
		if d, err = r.read(x); err != nil {
			return "", err
		}
		typ = x.Type
	}
	if typ == "text" {
		d = certificate.ReplaceAll(d, []byte("$1\n"))
	}
	return r.caps.cap(d, typ)
}

// flight is a live read that others may be waiting for too.
type flight struct {
	expect int
	ready  chan struct{}
	d      []byte
	err    error
}

func (r *Backups) busy(device string) bool {
	if r.Busy == nil {
		return false
	}
	si, _ := r.Busy(device)
	return si
}

// ask requests the configuration, if nothing is changing it; if it started changing while it was being read, it doesn't count.
func (r *Backups) ask(ctx context.Context, device string, f Source) ([]byte, error) {
	var si bool
	var time int64
	if r.Busy != nil {
		si, time = r.Busy(device)
	}
	var d []byte
	var err error
	if !si {
		if d, err = f(ctx); err != nil || r.Busy == nil {
			return d, err
		}
		x, other := r.Busy(device)
		si = x || other != time
	}
	if si {
		return nil, fault.Conflict("busy", "Another action is in progress: try again shortly").T("error.action.busy")
	}
	return d, nil
}

// live gives what was just read or reads it. Those waiting for the same thing share a single read, however it turns out; one that started finishes even if
// everyone leaves, and one still waiting for its turn is not done if nobody is waiting for it any more.
func (r *Backups) live(ctx context.Context, device, value, who string, f Source) ([]byte, error) {
	k := device + "/" + value
	r.flightMu.Lock()
	if g := r.readItems[k]; r.now().Sub(g.t) <= fresh {
		r.flightMu.Unlock()
		return g.d, nil
	}
	v := r.flights[k]
	if v == nil {
		v = &flight{ready: make(chan struct{})}
		r.flights[k] = v
		go r.fly(context.WithoutCancel(ctx), v, device, value, who, f)
	}
	v.expect++
	r.flightMu.Unlock()
	select {
	case <-v.ready:
		return v.d, v.err
	case <-ctx.Done():
		r.flightMu.Lock()
		v.expect--
		r.flightMu.Unlock()
		return nil, ctx.Err()
	}
}

func (r *Backups) fly(ctx context.Context, v *flight, device, value, who string, f Source) {
	k := device + "/" + value
	v.err = errInterrupted
	defer func() {
		if x := recover(); x != nil { // outside the request: a panic here would bring the core down
			r.log.Error("live read", "device", device, "error", fmt.Sprint(x))
		}
		r.flightMu.Lock()
		if r.flights[k] == v { // if it was forgotten on the way, its result no longer counts for the others
			if v.err == nil {
				r.readItems[k] = saved{v.d, r.now()}
			}
			delete(r.flights, k)
		}
		r.flightMu.Unlock()
		close(v.ready)
	}()
	r.mu.Lock() // one at a time
	defer r.mu.Unlock()
	r.flightMu.Lock()
	if v.expect == 0 { // everyone left before it was requested; whoever comes later starts another
		delete(r.flights, k)
		r.flightMu.Unlock()
		return
	}
	r.flightMu.Unlock()
	ctx, end := context.WithTimeout(ctx, readLimit)
	defer end()
	t := r.task(tasks.ReadConfig, device, who)
	defer t.Safe()
	d, err := r.ask(ctx, device, f)
	if err == nil && !r.complete(device, d) {
		err = fault.Device("The configuration arrived incomplete").T("error.backup.incomplete")
	}
	if err != nil {
		r.log.Warn("live read", "device", device, "error", err)
	}
	v.d, v.err = d, err
	t.Finish(err, "configuration read", texts.T("task.read"))
}

var errInterrupted = errors.New("the read was interrupted")

// Compare compares two whole sides.
func (r *Backups) Compare(ctx context.Context, device, a, b, who string) (Comparison, error) {
	if err := r.known(device); err != nil {
		return Comparison{}, err
	}
	x, err := r.side(ctx, device, a, who)
	if err != nil {
		return Comparison{}, err
	}
	y, err := r.side(ctx, device, b, who)
	if err != nil {
		return Comparison{}, err
	}
	return r.aComparison(ctx, lines(x), lines(y), a, b)
}

// aComparison runs one comparison at a time: the others wait for their turn while their request is still alive.
func (r *Backups) aComparison(ctx context.Context, x, y []string, a, b string) (Comparison, error) {
	select {
	case r.turn <- struct{}{}:
	case <-ctx.Done():
		return Comparison{}, ctx.Err()
	}
	defer func() { <-r.turn }()
	return compare(ctx, x, y, a, b)
}

// ComparePorts compares ports of the same switch backup.
func (r *Backups) ComparePorts(ctx context.Context, device, backup, a, b, who string) (Comparison, error) {
	if device != "switch" && !r.isOther(device) {
		return Comparison{}, fault.NotFound("Only the switch has ports to compare").T("error.backup.switch_only")
	}
	t, err := r.side(ctx, device, backup, who)
	if err != nil {
		return Comparison{}, err
	}
	x, hasA := portLines(t, a)
	y, hasB := portLines(t, b)
	if !hasA || !hasB {
		return Comparison{}, fault.NotFound("That port isn't in the backup").T("error.backup.port")
	}
	return r.aComparison(ctx, x, y, a, b)
}

// Automatic: one per week; if it fails, it waits longer each time, and without a TFTP of our own it doesn't even try. A device that fails doesn't stop the other. And it prunes.
func (r *Backups) Automatic(ctx context.Context, goodHour bool) error {
	var bad error
	for _, e := range r.devices() {
		if r.source(e.ID) == nil {
			continue
		}
		if r.review(ctx, e.ID); r.unknownCan(e.ID) || r.busy(e.ID) { // it is taken on the next round
			continue
		}
		when, failures, err := r.attempt(ctx, e.ID)
		if err != nil {
			return err
		}
		waitTime := everyWeek
		if failures > 0 {
			waitTime = afterWait(failures)
		}
		if r.now().Sub(when) < waitTime {
			continue
		}
		_, _, err = r.Take(ctx, e.ID, "weekly", "automatic", "127.0.0.1")
		if f := fault.From(err); f != nil && f.Code == "busy" { // it collided with another: on the next round, without counting it as a failure
			continue
		}
		if err != nil {
			bad = errors.Join(bad, fmt.Errorf("%s: %w", e.ID, err))
			if err := r.recordAttempt(ctx, e.ID, failures+1); err != nil {
				return err
			}
		}
	}
	if !goodHour { // with the clock set wrong nothing is deleted
		return bad
	}
	return errors.Join(bad, r.prune(ctx))
}

// prune: six months. The newest of each device is never deleted, nor what was uploaded by hand.
func (r *Backups) prune(ctx context.Context) error {
	cut := r.now().AddDate(0, -Months, 0).Unix()
	ids := []string{} // the configured ones and the ones only left in the table: a removed switch is pruned too
	for _, e := range r.devices() {
		ids = append(ids, e.ID)
	}
	f, err := r.b.Reads().QueryContext(ctx, "SELECT DISTINCT device FROM backups")
	if err != nil {
		return err
	}
	for f.Next() {
		var e string
		if err := f.Scan(&e); err != nil {
			f.Close()
			return err
		}
		if !slices.Contains(ids, e) {
			ids = append(ids, e)
		}
	}
	if err := errors.Join(f.Err(), f.Close()); err != nil {
		return err
	}
	for _, e := range ids {
		l, err := readRows(ctx, r.b.Reads(), "WHERE device = ? AND origin <> 'uploaded' ORDER BY id DESC", e)
		if err != nil {
			return err
		}
		for i, x := range l {
			if i > 0 && x.Taken.Unix() < cut {
				a := r.auditEntry("automatic", "127.0.0.1", "prune", e)
				a.OK, a.Before, a.Detail = true, &x.ID, "older than 6 months"
				if err := r.remove(ctx, x, a); err != nil {
					return err
				}
			}
		}
		if err := r.orphan(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

// orphan: files in a device's folder without a row (or a .partial from an interrupted write), older than an hour.
func (r *Backups) orphan(ctx context.Context, device string) error {
	d := filepath.Join(r.folder, device)
	es, err := os.ReadDir(d)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	l, err := readRows(ctx, r.b.Reads(), "WHERE device = ?", device)
	if err != nil {
		return err
	}
	withRow := map[string]bool{}
	for _, x := range l {
		withRow[x.file] = true
	}
	for _, x := range es {
		i, err := x.Info()
		if err != nil || x.IsDir() || withRow[x.Name()] || r.now().Sub(i.ModTime()) < time.Hour {
			continue
		}
		if err := os.Remove(filepath.Join(d, x.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

// afterWait: how long to wait after so many failures in a row.
func afterWait(failures int) time.Duration {
	return min(retry<<min(max(failures, 1)-1, 3), everyWeek)
}

// failuresKey in settings: no new column, so going back to the previous version needs no data restored. The key is stored: it stays as it is.
func failuresKey(device string) string { return "backup_failures " + device }

func (r *Backups) attempt(ctx context.Context, device string) (when time.Time, failures int, err error) {
	var t int64
	var ok bool
	err = r.b.Reads().QueryRowContext(ctx, "SELECT at, ok, COALESCE((SELECT CAST(value AS INTEGER) FROM settings WHERE key = ?), 1) FROM backup_attempts WHERE device = ?", failuresKey(device), device).Scan(&t, &ok, &failures)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, 0, nil
	}
	if failures = max(failures, 1); ok {
		failures = 0
	}
	return time.Unix(t, 0), failures, err
}

func (r *Backups) recordAttempt(ctx context.Context, device string, failures int) error {
	return r.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO backup_attempts VALUES (?,?,?)", device, r.now().Unix(), failures == 0); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO settings VALUES (?,?)", failuresKey(device), strconv.Itoa(failures))
		return err
	})
}

// noTFTP is the technical detail, for Health and the log; whoever asks is told in plain words.
const noTFTP = "port 69 on the server doesn't belong to Tonatiuh (the tftp layer is missing)"

// Review checks whether each device can be read now, without asking it anything: it is known before trying.
func (r *Backups) Review(ctx context.Context) {
	for _, e := range r.devices() {
		if r.source(e.ID) != nil {
			r.review(ctx, e.ID)
		}
	}
}

func (r *Backups) review(ctx context.Context, device string) {
	ready := r.ready(device)
	if ready == nil {
		return
	}
	err := ready(ctx)
	switch f := fault.From(err); {
	case err == nil:
		r.noTry.Store(device, "")
	case f != nil && f.Code == "no_tftp":
		if before, _ := r.noTry.Swap(device, f.Message); before != f.Message {
			r.log.Warn("the configuration can't be requested", "device", device, "reason", noTFTP)
		}
	default:
		r.noTry.Delete(device)
	}
}

func (r *Backups) unknownCan(device string) bool {
	m, there := r.noTry.Load(device)
	return there && m != ""
}

// Findings for Health: what is not being backed up automatically.
func (r *Backups) Findings(ctx context.Context) (l []reports.Finding) {
	for _, e := range r.devices() {
		if r.source(e.ID) == nil {
			continue
		}
		h := reports.Finding{Level: "review", Rule: "backup", Object: e.Name, Texts: texts.Texts{"object": r.tName(e.ID)}}
		if r.unknownCan(e.ID) {
			h.What = "Not being backed up automatically: " + noTFTP
			h.Texts = h.Texts.Con("what", texts.T("finding.backup.no_tftp_what")).Con("review", texts.T("finding.backup.no_tftp_review"))
			h.Review = "Once the previous app stops using port 69, add the tftp layer; the backup is taken within the next hour"
			l = append(l, h)
			continue
		}
		_, n, err := r.attempt(ctx, e.ID)
		if err != nil {
			r.log.Error("backups: reading attempts", "error", err)
		}
		if n == 0 {
			continue
		}
		h.What = fmt.Sprintf("The automatic backup failed %d times in a row", n)
		if n == 1 {
			h.What = "The last automatic backup failed"
		}
		h.Review = fmt.Sprintf("The reason is in the audit log. It waits %d h between attempts; “Take a backup” tries right away", int(afterWait(n).Hours()))
		h.Texts = h.Texts.Con("what", texts.T("finding.backup.failed_what", "n", n)).Con("review", texts.T("finding.backup.failed_review", "wait", int(afterWait(n).Seconds())))
		l = append(l, h)
	}
	return l
}
