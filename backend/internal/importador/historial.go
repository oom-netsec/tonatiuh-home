package importador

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

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/bitacora"
	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/ordenes"
	"tonatiuh/backend/internal/series"
)

var tipoDeRegistro = map[string]string{"iphone": "telefono", "ipad": "tableta", "laptop": "laptop", "tv": "tv", "cámara": "camara", "bocina": "bocina", "impresora": "impresora", "iot": "iot"}

// Historial trae UNA vez lo de la base de la app anterior: equipos nombrados desde la página, acciones, muestras, eventos y métricas. Cada paso se puede
// repetir sin duplicar y las muestras van al final, todo o nada: si se corta, se vuelve a correr y termina.
// La bitácora anterior no se mete a la cadena nueva: queda en su archivo, y un renglón guarda cuántos traía y la huella del archivo.
func Historial(ctx context.Context, ruta string, op *base.Base, s *series.Series, inv *inventario.Inventario, bit *bitacora.Bitacora, log *slog.Logger) error {
	huella, viejo, ya, err := abrirViejo(ctx, ruta, op)
	if err != nil || ya {
		return err
	}
	defer viejo.Close()
	avisos, err := registrados(ctx, viejo, inv)
	if err != nil {
		return err
	}
	for _, a := range avisos {
		log.Warn("equipo sin importar", "motivo", a)
	}
	acc, err := accionesViejas(ctx, viejo, op, huella)
	if err != nil {
		return err
	}
	var cambios int
	if err := viejo.QueryRowContext(ctx, "SELECT COUNT(*) FROM cambios").Scan(&cambios); err != nil {
		return err
	}
	n, err := s.Importar(ctx, viejo, huella)
	if err != nil {
		return err
	}
	log.Info("historial importado", "filas", n)
	return cerrarImportacion(ctx, op, bit, huella, "historial anterior", fmt.Sprintf("sha256 %s; %d renglones de la bitácora anterior quedan en ese archivo; %d acciones traídas", huella, cambios, acc))
}

// HistorialHA trae UNA vez las caídas de internet y las velocidades que aún conserve Home Assistant.
func HistorialHA(ctx context.Context, ruta string, op *base.Base, s *series.Series, bit *bitacora.Bitacora, log *slog.Logger) error {
	huella, viejo, ya, err := abrirViejo(ctx, ruta, op)
	if err != nil || ya {
		return err
	}
	defer viejo.Close()
	n, err := s.ImportarHA(ctx, viejo, huella)
	if err != nil {
		return err
	}
	log.Info("historial de HA importado", "filas", n)
	return cerrarImportacion(ctx, op, bit, huella, "home-assistant_v2.db", fmt.Sprintf("sha256 %s; %d caídas y %d velocidades", huella, n["caidas_internet"], n["metricas"]))
}

// abrirViejo de solo lectura. ya = esa misma copia se importó entera antes.
func abrirViejo(ctx context.Context, ruta string, op *base.Base) (huella string, viejo *sql.DB, ya bool, err error) {
	if huella, err = huellaDe(ruta); err != nil {
		return
	}
	if err = op.Lee().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM ajustes WHERE clave = ?)", "importado "+huella).Scan(&ya); err != nil || ya {
		return
	}
	viejo, err = sql.Open("sqlite", (&url.URL{Scheme: "file", Opaque: url.PathEscape(ruta), RawQuery: "mode=ro&immutable=1"}).String())
	return
}

// cerrarImportacion deja la marca y el renglón de la bitácora juntos.
func cerrarImportacion(ctx context.Context, op *base.Base, bit *bitacora.Bitacora, huella, que, detalle string) error {
	return op.Tx(ctx, func(tx base.Consultor) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO ajustes VALUES (?, ?)", "importado "+huella, que); err != nil {
			return err
		}
		return bit.Anotar(ctx, tx, bitacora.Asiento{Quien: "importador", Desde: "127.0.0.1", Que: "importar historial", Objeto: &que, OK: true, Detalle: detalle})
	})
}

func huellaDe(ruta string) (string, error) {
	f, err := os.Open(ruta)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	_, err = io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), err
}

type registro struct {
	mac, nombre, tipo, dueno string
	presencia                bool
	reemplaza                sql.NullString
}

// registrados: los equipos nombrados, aprobados o reemplazados desde la página anterior, encima del inventario importado.
func registrados(ctx context.Context, viejo *sql.DB, inv *inventario.Inventario) (avisos []string, err error) {
	f, err := viejo.QueryContext(ctx, "SELECT mac, COALESCE(nombre, ''), COALESCE(tipo, ''), COALESCE(dueno, ''), COALESCE(presencia, 0), reemplaza FROM equipos WHERE mac IS NOT NULL ORDER BY COALESCE(reemplazo_ts, 0), ts, mac")
	if err != nil {
		return nil, err
	}
	var l []registro
	for f.Next() {
		var r registro
		if err := f.Scan(&r.mac, &r.nombre, &r.tipo, &r.dueno, &r.presencia, &r.reemplaza); err != nil {
			return nil, err
		}
		l = append(l, r)
	}
	if err := errors.Join(f.Err(), f.Close()); err != nil {
		return nil, err
	}
	a := inventario.Actor{Quien: "importador", Desde: "127.0.0.1"}
	visto := func(m string) (inventario.Visto, bool) { // lo vio la app anterior: las muestras aún no se traen
		var hay bool
		e := viejo.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM vistos WHERE mac = ?1) OR EXISTS (SELECT 1 FROM mac_puerto WHERE mac = ?1)", m).Scan(&hay)
		return inventario.Visto{MAC: m}, e == nil && hay
	}
	for _, r := range l {
		if err := registrar(ctx, r, inv, a, visto); err != nil {
			if fallo.De(err) == nil {
				return nil, err
			}
			avisos = append(avisos, r.mac+": "+err.Error()) // uno que choca no detiene a los demás; se dice cuál
		}
	}
	return avisos, nil
}

func registrar(ctx context.Context, r registro, inv *inventario.Inventario, a inventario.Actor, visto func(string) (inventario.Visto, bool)) error {
	e := inv.Foto().DeMAC(r.mac)
	if r.reemplaza.Valid {
		if e != nil && e.ReemplazaA != nil { // ya se trajo en una corrida anterior
			return nil
		}
		v := inv.Foto().DeMAC(r.reemplaza.String)
		if v == nil {
			return fallo.NoExiste("el equipo que sustituyó ya no está")
		}
		_, err := inv.Reemplazar(ctx, a, v.ID, r.mac, visto)
		return err
	}
	if r.nombre == "" {
		if e != nil {
			return nil
		}
		return inv.Aprobar(ctx, a, []string{r.mac}, visto)
	}
	n := inventario.Nuevo{Nombre: r.nombre, Tipo: tipoDeRegistro[r.tipo], Dueno: &r.dueno}
	if n.Tipo == "" {
		n.Tipo = "otro"
	}
	if e != nil && e.Nombre == r.nombre && e.Dueno == r.dueno { // ya se trajo en una corrida anterior
		return nil
	}
	if e == nil {
		n.MACs = &[]string{r.mac}
		n.Vigilancia = &inventario.Vigilancia{Tipo: "ninguna"}
		n.RolRed = &inventario.RolRed{Presencia: r.presencia}
		_, err := inv.Crear(ctx, a, n)
		return err
	}
	if n.Tipo == "otro" {
		n.Tipo = e.Tipo
	}
	if rol := e.RolRed; r.presencia && !rol.Presencia {
		rol.Presencia = true
		n.RolRed = &rol
	}
	_, err := inv.Editar(ctx, a, e.ID, e.Revision, &n)
	return err
}

// accionesViejas: para que los incidentes de antes sepan si fue un cambio hecho desde la app, y el aviso de «sin guardar» siga igual.
func accionesViejas(ctx context.Context, viejo *sql.DB, op *base.Base, huella string) (n int, err error) {
	f, err := viejo.QueryContext(ctx, "SELECT rowid, COALESCE(ts, 0), COALESCE(origen, ''), COALESCE(accion, ''), puerto, antes, despues, COALESCE(ok, 0), COALESCE(detalle, '') FROM cambios ORDER BY ts, rowid")
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return n, op.Tx(ctx, func(tx base.Consultor) error {
		for f.Next() {
			var fila, ts int64
			var origen, accion, detalle string
			var puerto, antes, despues *string
			var ok bool
			if err := f.Scan(&fila, &ts, &origen, &accion, &puerto, &antes, &despues, &ok, &detalle); err != nil {
				return err
			}
			if accion == "cable" {
				accion = "probar_cable"
			}
			if !slices.Contains(ordenes.Acciones, accion) {
				continue
			}
			fase := ordenes.Fallo
			if ok {
				fase = ordenes.Hecha
			}
			if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO acciones (id, accion, puerto, fase, antes, despues, detalle, inicio, fin, quien, desde) VALUES (?,?,?,?,?,?,?,?,?,?,?)",
				uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("%s %d", huella, fila))).String(), accion, puerto, fase, antes, despues, detalle, ts, ts, "app anterior", origen); err != nil {
				return err
			}
			n++
		}
		return f.Err()
	})
}
