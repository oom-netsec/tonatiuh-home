package series

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"strconv"

	"tonatiuh/backend/internal/base"
)

// Entidades de Home Assistant que se traen (14 días de su recorder).
const (
	haCaido  = "binary_sensor.internet_caido"
	haBajada = "sensor.internet_bajada"
	haSubida = "sensor.internet_subida"
	cercaHA  = 600 // s: una velocidad que ya está (la app anterior la recibía de HA) no se repite
)

// ImportarHA trae caídas de internet y velocidades de home-assistant_v2.db. Todo o nada; con la misma huella no hace nada.
func (s *Series) ImportarHA(ctx context.Context, viejo *sql.DB, huella string) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := map[string]int{}
	err := s.b.Tx(ctx, func(tx base.Consultor) error {
		if ya, err := importada(ctx, tx, huella); ya || err != nil {
			return err
		}
		i := importacion{ctx, tx, viejo, n}
		if err := i.caidasHA(); err != nil {
			return err
		}
		for e, k := range map[string]string{haBajada: "net.bajada", haSubida: "net.subida"} {
			if err := i.velocidadHA(e, k); err != nil {
				return err
			}
		}
		return marcar(ctx, tx, huella, "home-assistant", s.ahora().Unix())
	})
	if err != nil {
		return nil, fmt.Errorf("historial de HA: %w", err)
	}
	return n, nil
}

func importada(ctx context.Context, tx base.Consultor, huella string) (ya bool, err error) {
	err = tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM importaciones WHERE huella = ?)", huella).Scan(&ya)
	return ya, err
}

func marcar(ctx context.Context, tx base.Consultor, huella, que string, ts int64) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO importaciones VALUES (?,?,?)", huella, que, ts)
	return err
}

type estadoHA struct {
	ts    int64
	valor string
}

func (i importacion) estadosHA(entidad string) (r []estadoHA, err error) {
	filas, err := i.viejo.QueryContext(i.ctx, `SELECT CAST(s.last_updated_ts AS INTEGER), COALESCE(s.state, '') FROM states s JOIN states_meta m ON m.metadata_id = s.metadata_id
		WHERE m.entity_id = ? AND s.last_updated_ts IS NOT NULL ORDER BY s.last_updated_ts`, entidad)
	if err != nil {
		return nil, err
	}
	defer filas.Close()
	for filas.Next() {
		var e estadoHA
		if err := filas.Scan(&e.ts, &e.valor); err != nil {
			return nil, err
		}
		r = append(r, e)
	}
	return r, filas.Err()
}

// caidasHA: de «on» a lo que siga. Si HA dejó de saber (reinicio), la caída acaba ahí. Una que sigue abierta al final no se inventa.
func (i importacion) caidasHA() error {
	l, err := i.estadosHA(haCaido)
	if err != nil {
		return err
	}
	var ini int64
	for _, e := range l {
		switch {
		case e.valor == "on" && ini == 0:
			ini = e.ts
		case e.valor != "on" && ini > 0:
			var choca bool
			if err := i.tx.QueryRowContext(i.ctx, "SELECT EXISTS (SELECT 1 FROM caidas_internet WHERE inicio <= ? AND fin >= ?)", e.ts, ini).Scan(&choca); err != nil {
				return err
			}
			if !choca {
				if err := i.exec("caidas_internet", "INSERT INTO caidas_internet VALUES (?,?)", ini, e.ts); err != nil {
					return err
				}
			}
			ini = 0
		}
	}
	return nil
}

func (i importacion) velocidadHA(entidad, clave string) error {
	l, err := i.estadosHA(entidad)
	if err != nil {
		return err
	}
	horas := map[int64][]float64{}
	for _, e := range l {
		v, err := strconv.ParseFloat(e.valor, 64)
		if err != nil || math.IsNaN(v) || v < 0 || v > 100_000 { // unknown, unavailable
			continue
		}
		var ya bool
		if err := i.tx.QueryRowContext(i.ctx, "SELECT EXISTS (SELECT 1 FROM metricas WHERE clave = ? AND desde BETWEEN ? AND ?)", clave, e.ts-cercaHA, e.ts+cercaHA).Scan(&ya); err != nil {
			return err
		}
		if ya {
			continue
		}
		if err := i.exec("metricas", "INSERT INTO metricas VALUES (?,?,?,?)", clave, e.ts, e.ts, v); err != nil {
			return err
		}
		horas[e.ts/3600*3600] = append(horas[e.ts/3600*3600], v)
	}
	for h, vs := range horas { // el resumen ya pasó por esas horas
		mn, mx, suma := math.Inf(1), math.Inf(-1), 0.0
		for _, v := range vs {
			mn, mx, suma = min(mn, v), max(mx, v), suma+v
		}
		if _, err := i.tx.ExecContext(i.ctx, "INSERT OR IGNORE INTO metricas_hora VALUES (?,?,?,?,?,?)", clave, h, mn, suma/float64(len(vs)), mx, 60*len(vs)); err != nil {
			return err
		}
	}
	return nil
}
