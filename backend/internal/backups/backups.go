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
	Months    = 6                // lo que se guarda un respaldo
	readLimit = 90 * time.Second // la copia del switch tarda a lo más 70
	everyWeek = 7 * 24 * time.Hour
	retry     = 24 * time.Hour  // el primero; cada falla seguida espera el doble, hasta una semana
	fresh     = 2 * time.Minute // «ahora» y «arranque» se comparten entre quienes miran: no se le pide al equipo a cada rato
)

// Equipo que se respalda.
type Device struct{ ID, Name string }

// Equipos: los dos que se respaldan solos y los que se suben a mano.
var Devices = []Device{{"switch", "Switch"}, {"ewc", "EWC (Wi-Fi Cisco)"}, {"modem", "Módem Proveedor"}, {"tplink", "TP-Link"}, {"dvr", "DVR de cámaras"}, {"otro", "Otro equipo"}}

var nameKey = map[string]string{"switch": "respaldo.equipo.switch", "ewc": "respaldo.equipo.ewc", "modem": "respaldo.equipo.modem", "tplink": "respaldo.equipo.tplink", "dvr": "respaldo.equipo.dvr", "otro": "respaldo.equipo.otro"}

var typeOf = map[string]string{"switch": "texto", "ewc": "json"}

var extension = map[string]string{"texto": ".cfg", "json": ".json", "binario": ".bin"}

// Fuente da la configuración de un equipo ahora.
type Source func(context.Context) ([]byte, error)

// Respaldo guardado.
type Backup struct {
	Device, ID, Type, Origin string
	Bytes                    int
	Taken                    time.Time
	file, sum                string
}

// DeEquipo agrupa los de uno.
type FromDevice struct {
	Device
	Automatic, Start bool
	Live             *bool  // hoy se puede leer lo que corre; nulo: no se sabe, o se sube a mano
	LiveNot          string // y si no, por qué
	Texts            texts.Texts
	Backups          []Backup
}

type saved struct {
	d []byte
	t time.Time
}

// Respaldos en disco (carpetas 700, archivos 600) con su lista en la base.
type Backups struct {
	folder  string
	b       *db.Base
	bit     *auditlog.AuditLog
	now     func() time.Time
	log     *slog.Logger
	sources map[string]Source                      // lo que corre
	start   map[string]Source                      // lo que hay en el arranque
	Ready   map[string]func(context.Context) error // por equipo: si hoy se le puede pedir la configuración (opcional)
	// Los demás switches con escritura (opcional): se respaldan como el principal, por su clave.
	Others     func() []string
	FromOther  func(keyName, which string) Source // cual: ordenes.Corriendo u ordenes.Arranque
	OtherName  func(keyName string) string
	OtherReady func(ctx context.Context, keyName string) error
	Saved      func(device string)               // opcional: hay uno nuevo
	Busy       func(device string) (bool, int64) // opcional: algo lo está cambiando, y cuántas veces van: lo leído entre medio es a medias
	Tasks      *tasks.Logging                    // opcional: donde se ve mientras se le pide a un equipo
	noTry      sync.Map                          // equipo → por qué no se puede leer en vivo; "" = sí se puede; sin él, no se sabe
	caps       capper
	mu         sync.Mutex // uno a la vez
	flightMu   sync.Mutex // protege lo leído y las lecturas en curso; nunca se tiene mientras se pide
	flights    map[string]*flight
	readItems  map[string]saved
	forgotten  int                         // cuántas veces se olvidó lo leído
	split      map[string][]timeline.Block // lo que cambió entre dos guardados
	turn       chan struct{}               // una comparación a la vez
}

// Nuevos respaldos.
func New(folder string, b *db.Base, bit *auditlog.AuditLog, now func() time.Time, log *slog.Logger, sources, start map[string]Source) *Backups {
	return &Backups{folder: folder, b: b, bit: bit, now: now, log: log, sources: sources, start: start, caps: newCapper(), readItems: map[string]saved{}, flights: map[string]*flight{}, split: map[string][]timeline.Block{}, turn: make(chan struct{}, 1)}
}

func (r *Backups) known(device string) error {
	if !slices.ContainsFunc(r.devices(), func(e Device) bool { return e.ID == device }) {
		return fault.NotFound("Ese equipo no se respalda").T("error.respaldo.equipo")
	}
	return nil
}

// esOtro: es otro switch con escritura.
func (r *Backups) isOther(device string) bool {
	return r.Others != nil && !slices.ContainsFunc(Devices, func(e Device) bool { return e.ID == device }) && slices.Contains(r.Others(), device)
}

// equipos: los de siempre y los demás switches con escritura, por su clave.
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
		return "texto"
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
	return texts.T("respaldo.equipo.otro_switch", "nombre", n)
}

func complete(device string, d []byte) bool {
	if device == "switch" { // IOS siempre cierra con «end»
		return bytes.Contains(d, []byte("hostname ")) && bytes.HasSuffix(bytes.TrimSpace(bytes.ReplaceAll(d, []byte("\r"), nil)), []byte("\nend"))
	}
	var m map[string]map[string]any
	return json.Unmarshal(d, &m) == nil && len(m["Cisco-IOS-XE-native:native"]) > 0
}

const columns = "equipo, id, archivo, tipo, bytes, tomado, origen, suma"

func readRows(ctx context.Context, c db.Querier, where string, a ...any) ([]Backup, error) {
	f, err := c.QueryContext(ctx, "SELECT "+columns+" FROM respaldos "+where, a...)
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

// Lista de todos, por equipo, del más nuevo al más viejo.
func (r *Backups) List(ctx context.Context) ([]FromDevice, error) {
	all, err := readRows(ctx, r.b.Reads(), "ORDER BY id DESC")
	if err != nil {
		return nil, err
	}
	l := []FromDevice{}
	for _, e := range r.devices() {
		x := FromDevice{Device: e, Automatic: r.source(e.ID) != nil, Start: r.fromStart(e.ID) != nil, Backups: []Backup{}}
		x.Texts = texts.Texts{"nombre": r.tName(e.ID)}
		if x.Automatic {
			yes := true
			if r.ready(e.ID) == nil {
				x.Live = &yes
			} else if m, there := r.noTry.Load(e.ID); there {
				x.LiveNot = m.(string)
				if yes = x.LiveNot == ""; !yes {
					x.Texts = x.Texts.With("enVivoNo", texts.T("error.switch.sin_tftp"))
				}
				x.Live = &yes
			}
		}
		for _, and := range all {
			if and.Device == e.ID {
				x.Backups = append(x.Backups, and)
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
	l, err := readRows(ctx, r.b.Reads(), "WHERE equipo = ? AND id = ?", device, id)
	if err != nil {
		return Backup{}, err
	}
	if len(l) == 0 {
		return Backup{}, fault.NotFound("Ese respaldo no existe").T("error.respaldo.no_existe")
	}
	return l[0], nil
}

func (r *Backups) read(x Backup) ([]byte, error) {
	d, err := os.ReadFile(filepath.Join(r.folder, x.Device, x.file))
	if err != nil {
		return nil, err
	}
	if s := sha256.Sum256(d); hex.EncodeToString(s[:]) != x.sum {
		return nil, fault.Conflict("danado", "El archivo del respaldo cambió o está dañado").T("error.respaldo.danado")
	}
	return d, nil
}

// guardar y avisar.
func (r *Backups) save(ctx context.Context, device, typ, origin string, d []byte, t time.Time, a auditlog.AuditEntry, together func(db.Querier) error) (Backup, error) {
	x, err := r.saveFile(ctx, device, typ, origin, d, t, a, together)
	if err == nil && r.Saved != nil {
		r.Saved(device)
	}
	return x, err
}

// guardarArchivo (con lo que deba quedar junto) el archivo entero y luego su renglón: lo que aparece en la lista siempre existe.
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
		l, err := readRows(ctx, r.b.Reads(), "WHERE equipo = ? AND id = ?", device, x.ID)
		if err != nil {
			return Backup{}, err
		}
		if _, err := os.Lstat(filepath.Join(dir, x.file)); len(l) == 0 && errors.Is(err, os.ErrNotExist) {
			break // nunca encima de otro
		}
		t = t.Add(time.Second)
	}
	if err := write(filepath.Join(dir, x.file), d); err != nil {
		return Backup{}, err
	}
	err := r.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO respaldos ("+columns+") VALUES (?,?,?,?,?,?,?,?)", x.Device, x.ID, x.file, x.Type, x.Bytes, x.Taken.Unix(), x.Origin, x.sum); err != nil {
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
	f, err := os.CreateTemp(filepath.Dir(rpath), ".parcial-") // 600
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
	return auditlog.AuditEntry{Who: who, Since: since, What: "respaldo: " + what, Object: auditlog.Text(device)}
}

func (r *Backups) fail(ctx context.Context, a auditlog.AuditEntry, err error) error {
	a.Detail = "no se pudo"
	if f := fault.De(err); f != nil {
		a.Detail = f.Message
	} else {
		r.log.Error("respaldo", "que", a.What, "error", err)
	}
	return errors.Join(err, r.bit.Append(context.WithoutCancel(ctx), a))
}

// Tomar lee el equipo y guarda si algo cambió. origen: boton | semanal. Uno que sale bien cuenta como el de la semana, lo pida quien lo pida.
func (r *Backups) Take(ctx context.Context, device, origin, who, since string) (x Backup, newer bool, err error) {
	if err := r.known(device); err != nil {
		return x, false, err
	}
	f := r.source(device)
	if f == nil {
		return x, false, fault.Conflict("a_mano", "Ese equipo no se deja respaldar solo: expórtalo de su página y súbelo").T("error.respaldo.a_mano")
	}
	if !r.mu.TryLock() {
		return x, false, fault.Conflict("ocupado", "Hay otro respaldo en curso").T("error.respaldo.ocupado")
	}
	defer r.mu.Unlock()
	defer func() {
		if err == nil {
			err = r.recordAttempt(context.WithoutCancel(ctx), device, 0)
		}
	}()
	a := r.auditEntry(who, since, "tomar", device)
	t := r.task(tasks.Backup, device, who)
	defer t.Safe()
	x, newer, err = r.take(ctx, device, origin, f, a, t)
	if newer {
		t.Finish(err, "guardado "+x.ID, texts.T("tarea.respaldo.guardado", "respaldo", x.ID))
	} else {
		t.Finish(err, "sin cambios desde "+x.ID, texts.T("tarea.respaldo.sin_cambios", "respaldo", x.ID))
	}
	return x, newer, err
}

func (r *Backups) take(ctx context.Context, device, origin string, f Source, a auditlog.AuditEntry, t *tasks.Live) (x Backup, newer bool, err error) {
	r.flightMu.Lock()
	time := r.forgotten
	r.flightMu.Unlock()
	d, err := r.ask(ctx, device, f)
	if err == nil && !r.complete(device, d) {
		err = fault.Device("La configuración llegó incompleta; no se guardó").T("error.respaldo.incompleta_sin_guardar")
	}
	if err != nil {
		return x, false, r.fail(ctx, a, err)
	}
	t.Step("guardando")
	r.flightMu.Lock()
	if time == r.forgotten {
		r.readItems[device+"/ahora"] = saved{d, r.now()}
	}
	r.flightMu.Unlock()
	l, err := readRows(ctx, r.b.Reads(), "WHERE equipo = ? AND tipo <> 'binario' ORDER BY id DESC LIMIT 1", device)
	if err != nil {
		return x, false, err
	}
	if len(l) > 0 {
		if before, e := r.read(l[0]); e == nil && bytes.Equal(noise.ReplaceAll(before, nil), noise.ReplaceAll(d, nil)) {
			a.OK, a.Detail = true, "sin cambios desde "+l[0].ID
			return l[0], false, r.bit.Append(ctx, a)
		}
	}
	x, err = r.save(ctx, device, r.typ(device), origin, d, r.now(), a, nil)
	return x, err == nil, err
}

// tarea a la vista de todos mientras se le pide a un equipo. Si ni se le va a pedir (sin TFTP propio), no hay tarea.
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
	t := r.Tasks.Start(tasks.Task{Class: class, Device: device, Name: name, Who: who, Texts: texts.Texts{"nombre": r.tName(device)}})
	t.Step("leyendo")
	return t
}

// Subir un archivo exportado a mano.
func (r *Backups) Upload(ctx context.Context, device string, d []byte, who, since string) (Backup, error) {
	if err := r.known(device); err != nil {
		return Backup{}, err
	}
	if r.source(device) != nil {
		return Backup{}, fault.Conflict("automatico", "Ese equipo se respalda con su botón").T("error.respaldo.automatico")
	}
	if len(d) == 0 || len(d) > maximum {
		return Backup{}, fault.Invalid("archivo", "El archivo está vacío o pasa de 1 MB").T("error.respaldo.tamano")
	}
	r.mu.Lock() // elegir nombre y guardar van juntos
	defer r.mu.Unlock()
	return r.save(ctx, device, "binario", "subido", d, r.now(), r.auditEntry(who, since, "subir", device), nil)
}

// Ver un respaldo con sus secretos tapados.
func (r *Backups) View(ctx context.Context, device, id string) (string, error) {
	x, err := r.one(ctx, device, id)
	if err != nil {
		return "", err
	}
	if x.Type == "binario" {
		return "", fault.Conflict("binario", "Es un archivo binario: solo se puede descargar").T("error.respaldo.binario")
	}
	d, err := r.read(x)
	if err != nil {
		return "", err
	}
	return r.caps.cap(d, x.Type)
}

// Descargar entero, con todo. El PIN se verifica antes de llamar.
func (r *Backups) Download(ctx context.Context, device, id, who, since string) ([]byte, string, error) {
	x, err := r.one(ctx, device, id)
	if err != nil {
		return nil, "", err
	}
	d, err := r.read(x)
	if err != nil {
		return nil, "", err
	}
	a := r.auditEntry(who, since, "descargar", device)
	a.OK, a.Detail = true, id
	return d, device + "-" + x.file, r.bit.Append(ctx, a) // sin rastro no se entrega
}

// Borrar uno. El PIN se verifica antes de llamar.
func (r *Backups) Delete(ctx context.Context, device, id, who, since string) error {
	x, err := r.one(ctx, device, id)
	if err != nil {
		return err
	}
	a := r.auditEntry(who, since, "borrar", device)
	a.OK, a.Before = true, &id
	return r.remove(ctx, x, a)
}

func (r *Backups) remove(ctx context.Context, x Backup, a auditlog.AuditEntry) error {
	if err := r.b.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "DELETE FROM respaldos WHERE equipo = ? AND id = ?", x.Device, x.ID); err != nil {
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

// Cruda es una configuración sin tapar: para leerla aquí, nunca para mandarla.
type Raw struct {
	Lines  []string
	Capped []string // los mismos, uno a uno: estos sí se enseñan
	ID     string   // del respaldo; vacío si es la de ahora
	Taken  time.Time
}

// Config de un equipo: el último respaldo, o la de «ahora» (se le pide).
func (r *Backups) Config(ctx context.Context, device string, now bool, who string) (c Raw, err error) {
	var d []byte
	if now {
		if r.source(device) == nil {
			return c, fault.NotFound("Ese equipo no se deja leer así").T("error.respaldo.no_se_lee")
		}
		d, err = r.live(ctx, device, "ahora", who, r.source(device))
		r.flightMu.Lock()
		c.Taken = r.readItems[device+"/ahora"].t.UTC() // pudo leerse hace un momento para otro
		r.flightMu.Unlock()
	} else {
		var l []Backup
		if l, err = readRows(ctx, r.b.Reads(), "WHERE equipo = ? AND tipo <> 'binario' ORDER BY id DESC LIMIT 1", device); err != nil || len(l) == 0 {
			return c, err
		}
		c.ID, c.Taken = l[0].ID, l[0].Taken
		d, err = r.read(l[0])
	}
	if err != nil {
		return c, err
	}
	c.Lines = lines(strings.ToValidUTF8(string(d), "�"))
	if r.typ(device) != "texto" {
		return c, nil
	}
	t, err := r.caps.cap(d, "texto")
	if c.Capped = lines(t); err == nil && len(c.Capped) != len(c.Lines) { // sin parejas no se sabría cuál enseñar
		err = errors.New("tapar cambió cuántos renglones hay")
	}
	return c, err
}

// Cambio entre un respaldo y el anterior del mismo equipo, ya partido. Antes vacío: es el primero.
type Change struct {
	Backup
	Before      string
	TakenBefore time.Time
	Blocks      []timeline.Block
}

const maxRemembered = 64

// Cambios de los respaldos tomados en ese lapso, del más viejo al más nuevo, y cuándo se tomó el primero de todos.
func (r *Backups) Changes(ctx context.Context, device string, since, until time.Time) (l []Change, first time.Time, err error) {
	all, err := readRows(ctx, r.b.Reads(), "WHERE equipo = ? AND tipo <> 'binario' ORDER BY id", device)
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

// bloques que cambian entre dos. Un respaldo guardado no cambia: se recuerda.
func (r *Backups) blocks(ctx context.Context, a, b Backup) ([]timeline.Block, error) {
	k := a.Device + " " + a.sum + " " + b.sum
	r.flightMu.Lock()
	l, there := r.split[k]
	r.flightMu.Unlock()
	if there {
		return l, nil
	}
	c, err := r.Compare(ctx, a.Device, a.ID, b.ID, "")
	if f := fault.De(err); f != nil && f.Code == "danado" || errors.Is(err, os.ErrNotExist) { // dañado o sin archivo no tira la línea: de ese lapso no se sabe qué cambió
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
	for i := range l { // son pedazos de las dos configuraciones enteras: se guarda solo lo que cambió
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

// Olvidar lo leído en vivo: quien sigue lo vuelve a pedir.
func (r *Backups) Forget(device string) {
	r.flightMu.Lock()
	defer r.flightMu.Unlock()
	r.forgotten++
	delete(r.readItems, device+"/ahora")
	delete(r.flights, device+"/ahora") // la que va en camino empezó antes
}

// TapadosDePuerto: los mismos renglones que DePuerto, uno a uno, tapados.
func (c Raw) PortCapped(port string) []string {
	r, _ := portLines(strings.Join(c.Capped, "\n"), port)
	return r
}

// DePuerto: sus renglones y los generales. Falso si no está.
func (c Raw) FromPort(port string) (blk, globals []string, there bool) {
	blk, there = portLines(strings.Join(c.Lines, "\n"), port)
	for _, l := range c.Lines {
		if !strings.HasPrefix(l, " ") {
			globals = append(globals, l)
		}
	}
	return blk, globals, there
}

// lado de una comparación: un respaldo, lo que corre «ahora» o lo que hay en el «arranque».
func (r *Backups) side(ctx context.Context, device, value, who string) (string, error) {
	var d []byte
	typ := r.typ(device)
	switch value {
	case "ahora", "arranque":
		f := r.source(device)
		if value == "arranque" {
			f = r.fromStart(device)
		}
		if f == nil {
			return "", fault.NotFound("Ese equipo no se deja leer así").T("error.respaldo.no_se_lee")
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
		if x.Type == "binario" {
			return "", fault.NotFound("Es un archivo binario: solo se puede descargar").T("error.respaldo.binario")
		}
		if d, err = r.read(x); err != nil {
			return "", err
		}
		typ = x.Type
	}
	if typ == "texto" {
		d = certificate.ReplaceAll(d, []byte("$1\n"))
	}
	return r.caps.cap(d, typ)
}

// vuelo es una lectura en vivo que otros pueden estar esperando también.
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
	yes, _ := r.Busy(device)
	return yes
}

// pedir la configuración, si nada la está cambiando; si empezó a cambiar mientras se leía, no vale.
func (r *Backups) ask(ctx context.Context, device string, f Source) ([]byte, error) {
	var yes bool
	var time int64
	if r.Busy != nil {
		yes, time = r.Busy(device)
	}
	var d []byte
	var err error
	if !yes {
		if d, err = f(ctx); err != nil || r.Busy == nil {
			return d, err
		}
		x, other := r.Busy(device)
		yes = x || other != time
	}
	if yes {
		return nil, fault.Conflict("ocupado", "Hay otra acción en curso: vuelve a intentarlo").T("error.accion.ocupado")
	}
	return d, nil
}

// enVivo da lo recién leído o lo lee. Los que esperan lo mismo comparten una sola lectura, salga como salga; una empezada termina aunque todos se vayan,
// y una que aún espera su turno no se hace si ya no la espera nadie.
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
		if x := recover(); x != nil { // fuera de la petición: un pánico aquí tiraría el núcleo
			r.log.Error("lectura en vivo", "equipo", device, "error", fmt.Sprint(x))
		}
		r.flightMu.Lock()
		if r.flights[k] == v { // si se olvidó mientras iba, lo suyo ya no vale para los demás
			if v.err == nil {
				r.readItems[k] = saved{v.d, r.now()}
			}
			delete(r.flights, k)
		}
		r.flightMu.Unlock()
		close(v.ready)
	}()
	r.mu.Lock() // uno a la vez
	defer r.mu.Unlock()
	r.flightMu.Lock()
	if v.expect == 0 { // se fueron todos antes de pedirla; quien llegue después empieza otra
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
		err = fault.Device("La configuración llegó incompleta").T("error.respaldo.incompleta")
	}
	if err != nil {
		r.log.Warn("lectura en vivo", "equipo", device, "error", err)
	}
	v.d, v.err = d, err
	t.Finish(err, "configuración leída", texts.T("tarea.leida"))
}

var errInterrupted = errors.New("la lectura se interrumpió")

// Comparar dos lados enteros.
func (r *Backups) Compare(ctx context.Context, device, a, b, who string) (Comparison, error) {
	if err := r.known(device); err != nil {
		return Comparison{}, err
	}
	x, err := r.side(ctx, device, a, who)
	if err != nil {
		return Comparison{}, err
	}
	and, err := r.side(ctx, device, b, who)
	if err != nil {
		return Comparison{}, err
	}
	return r.aComparison(ctx, lines(x), lines(and), a, b)
}

// unaComparacion a la vez: las demás esperan su turno mientras su petición siga viva.
func (r *Backups) aComparison(ctx context.Context, x, and []string, a, b string) (Comparison, error) {
	select {
	case r.turn <- struct{}{}:
	case <-ctx.Done():
		return Comparison{}, ctx.Err()
	}
	defer func() { <-r.turn }()
	return compare(ctx, x, and, a, b)
}

// CompararPuertos de un mismo respaldo del switch.
func (r *Backups) ComparePorts(ctx context.Context, device, backup, a, b, who string) (Comparison, error) {
	if device != "switch" && !r.isOther(device) {
		return Comparison{}, fault.NotFound("Solo el switch tiene puertos que comparar").T("error.respaldo.solo_switch")
	}
	t, err := r.side(ctx, device, backup, who)
	if err != nil {
		return Comparison{}, err
	}
	x, hasA := portLines(t, a)
	and, hasB := portLines(t, b)
	if !hasA || !hasB {
		return Comparison{}, fault.NotFound("Ese puerto no está en el respaldo").T("error.respaldo.puerto")
	}
	return r.aComparison(ctx, x, and, a, b)
}

// Automatico: uno por semana; si falla, espera cada vez más, y sin TFTP propio ni lo intenta. Un equipo que falla no detiene al otro. Y poda.
func (r *Backups) Automatic(ctx context.Context, goodHour bool) error {
	var bad error
	for _, e := range r.devices() {
		if r.source(e.ID) == nil {
			continue
		}
		if r.review(ctx, e.ID); r.unknownCan(e.ID) || r.busy(e.ID) { // se toma en la vuelta siguiente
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
		_, _, err = r.Take(ctx, e.ID, "semanal", "automático", "127.0.0.1")
		if f := fault.De(err); f != nil && f.Code == "ocupado" { // chocó con otro: en la vuelta siguiente, sin contarlo como falla
			continue
		}
		if err != nil {
			bad = errors.Join(bad, fmt.Errorf("%s: %w", e.ID, err))
			if err := r.recordAttempt(ctx, e.ID, failures+1); err != nil {
				return err
			}
		}
	}
	if !goodHour { // con la hora mal puesta no se borra nada
		return bad
	}
	return errors.Join(bad, r.prune(ctx))
}

// podar: seis meses. El más nuevo de cada equipo nunca se borra, ni lo que se subió a mano.
func (r *Backups) prune(ctx context.Context) error {
	cut := r.now().AddDate(0, -Months, 0).Unix()
	ids := []string{} // los configurados y los que solo quedan en la tabla: un switch quitado también se poda
	for _, e := range r.devices() {
		ids = append(ids, e.ID)
	}
	f, err := r.b.Reads().QueryContext(ctx, "SELECT DISTINCT equipo FROM respaldos")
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
		l, err := readRows(ctx, r.b.Reads(), "WHERE equipo = ? AND origen <> 'subido' ORDER BY id DESC", e)
		if err != nil {
			return err
		}
		for i, x := range l {
			if i > 0 && x.Taken.Unix() < cut {
				a := r.auditEntry("automático", "127.0.0.1", "podar", e)
				a.OK, a.Before, a.Detail = true, &x.ID, "más de 6 meses"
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

// huerfanos: archivos de la carpeta de un equipo sin fila (o un .parcial de una escritura cortada), de hace más de una hora.
func (r *Backups) orphan(ctx context.Context, device string) error {
	d := filepath.Join(r.folder, device)
	is, err := os.ReadDir(d)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	l, err := readRows(ctx, r.b.Reads(), "WHERE equipo = ?", device)
	if err != nil {
		return err
	}
	withRow := map[string]bool{}
	for _, x := range l {
		withRow[x.file] = true
	}
	for _, x := range is {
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

// esperaTras cuántas fallas seguidas.
func afterWait(failures int) time.Duration {
	return min(retry<<min(max(failures, 1)-1, 3), everyWeek)
}

// claveFallas en ajustes: sin columna nueva, volver a la versión anterior no exige reponer los datos.
func failuresKey(device string) string { return "respaldo_fallas " + device }

func (r *Backups) attempt(ctx context.Context, device string) (when time.Time, failures int, err error) {
	var t int64
	var ok bool
	err = r.b.Reads().QueryRowContext(ctx, "SELECT cuando, ok, COALESCE((SELECT CAST(valor AS INTEGER) FROM ajustes WHERE clave = ?), 1) FROM respaldo_intentos WHERE equipo = ?", failuresKey(device), device).Scan(&t, &ok, &failures)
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
		if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO respaldo_intentos VALUES (?,?,?)", device, r.now().Unix(), failures == 0); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO ajustes VALUES (?,?)", failuresKey(device), strconv.Itoa(failures))
		return err
	})
}

// sinTFTP es el detalle técnico, para Salud y el log; a quien lo pide se le dice en llano.
const noTFTP = "el puerto 69 del servidor no es de Tonatiuh (falta la capa tftp)"

// Revisar si a cada equipo se le puede leer ahora, sin pedirle nada: se sabe antes de intentarlo.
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
	switch f := fault.De(err); {
	case err == nil:
		r.noTry.Store(device, "")
	case f != nil && f.Code == "sin_tftp":
		if before, _ := r.noTry.Swap(device, f.Message); before != f.Message {
			r.log.Warn("no se le puede pedir la configuración", "equipo", device, "motivo", noTFTP)
		}
	default:
		r.noTry.Delete(device)
	}
}

func (r *Backups) unknownCan(device string) bool {
	m, there := r.noTry.Load(device)
	return there && m != ""
}

// Hallazgos para Salud: lo que no se está respaldando solo.
func (r *Backups) Findings(ctx context.Context) (l []reports.Finding) {
	for _, e := range r.devices() {
		if r.source(e.ID) == nil {
			continue
		}
		h := reports.Finding{Level: "revisar", Rule: "respaldo", Object: e.Name, Texts: texts.Texts{"objeto": r.tName(e.ID)}}
		if r.unknownCan(e.ID) {
			h.What = "No se respalda solo: " + noTFTP
			h.Texts = h.Texts.With("que", texts.T("hallazgo.respaldo.sin_tftp_que")).With("revisar", texts.T("hallazgo.respaldo.sin_tftp_revisar"))
			h.Review = "Cuando la app anterior ya no use el puerto 69, poner la capa tftp; el respaldo se toma solo en la hora siguiente"
			l = append(l, h)
			continue
		}
		_, n, err := r.attempt(ctx, e.ID)
		if err != nil {
			r.log.Error("respaldos: leer intentos", "error", err)
		}
		if n == 0 {
			continue
		}
		h.What = fmt.Sprintf("El respaldo automático falló %d veces seguidas", n)
		if n == 1 {
			h.What = "El último respaldo automático falló"
		}
		h.Review = fmt.Sprintf("El motivo está en la bitácora. Espera %d h entre intento e intento; «Tomar respaldo» lo intenta ya", int(afterWait(n).Hours()))
		h.Texts = h.Texts.With("que", texts.T("hallazgo.respaldo.fallo_que", "n", n)).With("revisar", texts.T("hallazgo.respaldo.fallo_revisar", "espera", int(afterWait(n).Seconds())))
		l = append(l, h)
	}
	return l
}
