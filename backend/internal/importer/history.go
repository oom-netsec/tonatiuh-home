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
	_ "modernc.org/sqlite" // SQLite en Go puro

	"tonatiuh/backend/internal/auditlog"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/orders"
	"tonatiuh/backend/internal/series"
)

var loggingType = map[string]string{"iphone": "telefono", "ipad": "tableta", "laptop": "laptop", "tv": "tv", "cámara": "camara", "bocina": "bocina", "impresora": "impresora", "iot": "iot"}

// Historial trae UNA vez lo de la base de la app anterior: equipos nombrados desde la página, acciones, muestras, eventos y métricas. Cada paso se puede
// repetir sin duplicar y las muestras van al final, todo o nada: si se corta, se vuelve a correr y termina.
// La bitácora anterior no se mete a la cadena nueva: queda en su archivo, y un renglón guarda cuántos traía y la huella del archivo.
func History(ctx context.Context, rpath string, op *db.Base, s *series.Series, inv *inventory.Inventory, bit *auditlog.AuditLog, log *slog.Logger) error {
	fingerprint, old, already, err := openOld(ctx, rpath, op)
	if err != nil || already {
		return err
	}
	defer old.Close()
	notices, err := registered(ctx, old, inv)
	if err != nil {
		return err
	}
	for _, a := range notices {
		log.Warn("equipo sin importar", "motivo", a)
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
	log.Info("historial importado", "filas", n)
	return closeImport(ctx, op, bit, fingerprint, "historial anterior", fmt.Sprintf("sha256 %s; %d renglones de la bitácora anterior quedan en ese archivo; %d acciones traídas", fingerprint, changes, acc))
}

// HistorialHA trae UNA vez las caídas de internet y las velocidades que aún conserve Home Assistant.
func HAHistory(ctx context.Context, rpath string, op *db.Base, s *series.Series, bit *auditlog.AuditLog, log *slog.Logger) error {
	fingerprint, old, already, err := openOld(ctx, rpath, op)
	if err != nil || already {
		return err
	}
	defer old.Close()
	n, err := s.ImportHA(ctx, old, fingerprint)
	if err != nil {
		return err
	}
	log.Info("historial de HA importado", "filas", n)
	return closeImport(ctx, op, bit, fingerprint, "home-assistant_v2.db", fmt.Sprintf("sha256 %s; %d caídas y %d velocidades", fingerprint, n["caidas_internet"], n["metricas"]))
}

// abrirViejo de solo lectura. ya = esa misma copia se importó entera antes.
func openOld(ctx context.Context, rpath string, op *db.Base) (fingerprint string, old *sql.DB, already bool, err error) {
	if fingerprint, err = fingerprintOf(rpath); err != nil {
		return
	}
	if err = op.Reads().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM ajustes WHERE clave = ?)", "importado "+fingerprint).Scan(&already); err != nil || already {
		return
	}
	old, err = sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: url.PathEscape(rpath), RawQuery: "mode=ro&immutable=1"}).String())
	return
}

// cerrarImportacion deja la marca y el renglón de la bitácora juntos.
func closeImport(ctx context.Context, op *db.Base, bit *auditlog.AuditLog, fingerprint, what, detail string) error {
	return op.Tx(ctx, func(tx db.Querier) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO ajustes VALUES (?, ?)", "importado "+fingerprint, what); err != nil {
			return err
		}
		return bit.Record(ctx, tx, auditlog.AuditEntry{Who: "importador", Since: "127.0.0.1", What: "importar historial", Object: &what, OK: true, Detail: detail})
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

// registrados: los equipos nombrados, aprobados o reemplazados desde la página anterior, encima del inventario importado.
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
	a := inventory.Actor{Who: "importador", Since: "127.0.0.1"}
	seen := func(m string) (inventory.Seen, bool) { // lo vio la app anterior: las muestras aún no se traen
		var there bool
		e := old.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM vistos WHERE mac = ?1) OR EXISTS (SELECT 1 FROM mac_puerto WHERE mac = ?1)", m).Scan(&there)
		return inventory.Seen{MAC: m}, e == nil && there
	}
	for _, r := range l {
		if err := register(ctx, r, inv, a, seen); err != nil {
			if fault.De(err) == nil {
				return nil, err
			}
			notices = append(notices, r.mac+": "+err.Error()) // uno que choca no detiene a los demás; se dice cuál
		}
	}
	return notices, nil
}

func register(ctx context.Context, r logging, inv *inventory.Inventory, a inventory.Actor, seen func(string) (inventory.Seen, bool)) error {
	e := inv.Snapshot().FromMAC(r.mac)
	if r.replaces.Valid {
		if e != nil && e.ToReplaces != nil { // ya se trajo en una corrida anterior
			return nil
		}
		v := inv.Snapshot().FromMAC(r.replaces.String)
		if v == nil {
			return fault.NotFound("el equipo que sustituyó ya no está")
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
		n.Type = "otro"
	}
	if e != nil && e.Name == r.name && e.Owner == r.owner { // ya se trajo en una corrida anterior
		return nil
	}
	if e == nil {
		n.MACs = &[]string{r.mac}
		n.Monitoring = &inventory.Monitoring{Type: "ninguna"}
		n.NetworkRole = &inventory.NetworkRole{Presence: r.presence}
		_, err := inv.Create(ctx, a, n)
		return err
	}
	if n.Type == "otro" {
		n.Type = e.Type
	}
	if role := e.NetworkRole; r.presence && !role.Presence {
		role.Presence = true
		n.NetworkRole = &role
	}
	_, err := inv.Edit(ctx, a, e.ID, e.Revision, &n)
	return err
}

// accionesViejas: para que los incidentes de antes sepan si fue un cambio hecho desde la app, y el aviso de «sin guardar» siga igual.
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
			if action == "cable" {
				action = "probar_cable"
			}
			if !slices.Contains(orders.Actions, action) {
				continue
			}
			phase := orders.Failed
			if ok {
				phase = orders.Done
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO acciones (id, accion, puerto, fase, antes, despues, detalle, inicio, fin, quien, desde) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
				uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%s %d", fingerprint, row))).String(), action, port, phase, before, after, detail, ts, ts, "app anterior", origin); err != nil {
				return err
			}
			n++
		}
		return f.Err()
	})
}
