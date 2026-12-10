package importer

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os"
	"slices"

	"github.com/google/uuid"
	_ "modernc.org/sqlite" // pure-Go SQLite

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/compat"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/series"
)

// loggingType: the previous app's «tipo» (the keys stay as it wrote them) → the 0.4 inventory type.
var loggingType = map[string]string{"iphone": "phone", "ipad": "tablet", "laptop": "laptop", "tv": "tv", "cámara": "camera", "bocina": "speaker", "impresora": "printer", "iot": "iot"}

// importedKey marks in settings a copy that was imported whole. The key is stored (0.3 wrote it too): it stays as it is.
const importedKey = "imported "

// History brings in, ONCE, what is in the previous app's database: devices named from its page, actions, samples, events and metrics. Each
// step can be repeated without duplicating and the samples go last, all or nothing: if it is cut off, it is run again and finishes.
// The previous audit log doesn't go into the new chain: it stays in its file, and one entry records how many lines it had and the file's fingerprint.
func History(ctx context.Context, rpath string, op *db.Base, s *series.Series, inv *inventory.Inventory, bit *auditlog.AuditLog, log *slog.Logger) error {
	fingerprint, old, ya, err := openOld(ctx, rpath, op)
	if err != nil || ya {
		return err
	}
	defer old.Close()
	notices, err := registered(ctx, old, inv)
	if err != nil {
		return err
	}
	for _, a := range notices {
		log.Warn("device not imported", "reason", a)
	}
	acc, err := oldActions(ctx, old, op, fingerprint)
	if err != nil {
		return err
	}
	var changes int
	if err := old.QueryRowContext(ctx, "SELECT COUNT(*) FROM cambios").Scan(&changes); err != nil {
		return err
	}
	n, err := s.Import(ctx, old, fingerprint)
	if err != nil {
		return err
	}
	log.Info("history imported", "rows", n)
	return closeImport(ctx, op, bit, fingerprint, "previous history", fmt.Sprintf("sha256 %s; %d lines of the previous audit log stay in that file; %d actions brought over", fingerprint, changes, acc))
}

// HAHistory brings in, ONCE, the internet outages and speeds Home Assistant still keeps.
func HAHistory(ctx context.Context, rpath string, op *db.Base, s *series.Series, bit *auditlog.AuditLog, log *slog.Logger) error {
	fingerprint, old, ya, err := openOld(ctx, rpath, op)
	if err != nil || ya {
		return err
	}
	defer old.Close()
	n, err := s.ImportHA(ctx, old, fingerprint)
	if err != nil {
		return err
	}
	log.Info("HA history imported", "rows", n)
	return closeImport(ctx, op, bit, fingerprint, "home-assistant_v2.db", fmt.Sprintf("sha256 %s; %d outages and %d speeds", fingerprint, n["internet_outages"], n["metrics"]))
}

// openOld opens it read-only. ya = that same copy was already imported whole.
func openOld(ctx context.Context, rpath string, op *db.Base) (fingerprint string, old *sql.DB, ya bool, err error) {
	if fingerprint, err = fingerprintOf(rpath); err != nil {
		return
	}
	if err = op.Reads().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM settings WHERE key = ?)", importedKey+fingerprint).Scan(&ya); err != nil || ya {
		return
	}
	old, err = sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: url.PathEscape(rpath), RawQuery: "mode=ro&immutable=1"}).String())
	return
}

// closeImport leaves the mark and the audit-log entry together.
func closeImport(ctx context.Context, op *db.Base, bit *auditlog.AuditLog, fingerprint, what, detail string) error {
	return op.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES (?, ?)", importedKey+fingerprint, what); err != nil {
			return err
		}
		return bit.Record(ctx, tx, auditlog.AuditEntry{Who: "importer", Since: "127.0.0.1", What: "import history", Object: &what, OK: true, Detail: detail})
	})
}

func fingerprintOf(rpath string) (string, error) {
	f, err := os.Open(rpath)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

type logging struct {
	mac, name, typ, owner string
	presence              bool
	replaces              sql.NullString
}

// registered: the devices named, approved or replaced from the previous page, on top of the imported inventory.
func registered(ctx context.Context, old *sql.DB, inv *inventory.Inventory) (notices []string, err error) {
	f, err := old.QueryContext(ctx, "SELECT mac, COALESCE(nombre, ''), COALESCE(tipo, ''), COALESCE(dueno, ''), COALESCE(presencia, 0), reemplaza FROM equipos WHERE mac IS NOT NULL ORDER BY COALESCE(reemplazo_ts, 0), ts, mac")
	if err != nil {
		return nil, err
	}
	var l []logging
	for f.Next() {
		var r logging
		if err := f.Scan(&r.mac, &r.name, &r.typ, &r.owner, &r.presence, &r.replaces); err != nil {
			return nil, err
		}
		l = append(l, r)
	}
	if err := errors.Join(f.Err(), f.Close()); err != nil {
		return nil, err
	}
	a := inventory.Actor{Who: "importer", Since: "127.0.0.1"}
	seen := func(m string) (inventory.Seen, bool) { // the previous app saw it: the samples are not brought over yet
		var there bool
		e := old.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM vistos WHERE mac = ?1) OR EXISTS (SELECT 1 FROM mac_puerto WHERE mac = ?1)", m).Scan(&there)
		return inventory.Seen{MAC: m}, e == nil && there
	}
	for _, r := range l {
		if err := register(ctx, r, inv, a, seen); err != nil {
			if fault.From(err) == nil {
				return nil, err
			}
			notices = append(notices, r.mac+": "+err.Error()) // one that collides doesn't stop the others; it says which
		}
	}
	return notices, nil
}

func register(ctx context.Context, r logging, inv *inventory.Inventory, a inventory.Actor, seen func(string) (inventory.Seen, bool)) error {
	e := inv.Snapshot().FromMAC(r.mac)
	if r.replaces.Valid {
		if e != nil && e.ToReplaces != nil { // already brought over in an earlier run
			return nil
		}
		v := inv.Snapshot().FromMAC(r.replaces.String)
		if v == nil {
			return fault.NotFound("the device it replaced is no longer there")
		}
		_, err := inv.Replace(ctx, a, v.ID, r.mac, seen)
		return err
	}
	if r.name == "" {
		if e != nil {
			return nil
		}
		return inv.Approve(ctx, a, []string{r.mac}, seen)
	}
	n := inventory.New{Name: r.name, Type: loggingType[r.typ], Owner: &r.owner}
	if n.Type == "" {
		n.Type = "other"
	}
	if e != nil && e.Name == r.name && e.Owner == r.owner { // already brought over in an earlier run
		return nil
	}
	if e == nil {
		n.MACs = &[]string{r.mac}
		n.Monitoring = &inventory.Monitoring{Type: "none"}
		n.NetworkRole = &inventory.NetworkRole{Presence: r.presence}
		_, err := inv.Create(ctx, a, n)
		return err
	}
	if n.Type == "other" {
		n.Type = e.Type
	}
	if role := e.NetworkRole; r.presence && !role.Presence {
		role.Presence = true
		n.NetworkRole = &role
	}
	_, err := inv.Edit(ctx, a, e.ID, e.Revision, &n)
	return err
}

// oldActions: so that earlier incidents know whether a change was made from the app, and the «unsaved» warning stays the same.
func oldActions(ctx context.Context, old *sql.DB, op *db.Base, fingerprint string) (n int, err error) {
	f, err := old.QueryContext(ctx, "SELECT rowid, COALESCE(ts, 0), COALESCE(origen, ''), COALESCE(accion, ''), puerto, antes, despues, COALESCE(ok, 0), COALESCE(detalle, '') FROM cambios ORDER BY ts, rowid")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return n, op.Tx(ctx, func(tx db.Querier) error {
		for f.Next() {
			var row, ts int64
			var origin, action, detail string
			var port, before, after *string
			var ok bool
			if err := f.Scan(&row, &ts, &origin, &action, &port, &before, &after, &ok, &detail); err != nil {
				return err
			}
			if action == "cable" { // the previous app's «cable» is «probar_cable» in 0.3, «cable_test» in 0.4
				action = "probar_cable"
			}
			action = compat.Value(action)
			if !slices.Contains(orders.Actions, action) {
				continue
			}
			phase := orders.Failed
			if ok {
				phase = orders.Done
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO actions (id, action, port, phase, before, after, detail, start, end, who, since) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
				uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%s %d", fingerprint, row))).String(), action, port, phase, before, after, detail, ts, ts, "previous app", origin); err != nil {
				return err
			}
			n++
		}
		return f.Err()
	})
}
