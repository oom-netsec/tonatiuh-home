package series

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/lectura"
)

// ErrNoVacio: el historial ya tiene datos; la importación es de una sola vez, antes de empezar a recibir.
var ErrNoVacio = errors.New("el historial no está vacío: la importación es de una sola vez")

// Importar el historial de la app anterior (catalyst.db, abierta de solo lectura). Todo o nada. Devuelve filas por tabla.
// Con la misma huella ya importada no hace nada: así se puede repetir tras un corte.
func (s *Series) Importar(ctx context.Context, viejo *sql.DB, huella string) (map[string]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := map[string]int{}
	err := s.b.Tx(ctx, func(tx base.Consultor) error {
		if ya, err := importada(ctx, tx, huella); ya || err != nil {
			return err
		}
		for _, t := range []string{"eventos", "metricas", "metricas_hora", "muestras", "puertos_muestras", "vistos"} {
			var hay bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM "+t+")").Scan(&hay); err != nil {
				return err
			}
			if hay {
				return ErrNoVacio
			}
		}
		i := importacion{ctx, tx, viejo, n}
		for _, f := range []func() error{i.sueltas, i.metricas, i.wifi, i.cable} {
			if err := f(); err != nil {
				return err
			}
		}
		return marcar(ctx, tx, huella, "catalyst", s.ahora().Unix())
	})
	if err != nil {
		return nil, fmt.Errorf("historial: %w", err)
	}
	otra, err := Abrir(ctx, s.b, s.ahora, s.log)
	if err != nil {
		return nil, err
	}
	s.presentes, s.puertos, s.vistos, s.macPuerto = otra.presentes, otra.puertos, otra.vistos, otra.macPuerto
	return n, nil
}

type importacion struct {
	ctx   context.Context
	tx    base.Consultor
	viejo *sql.DB
	n     map[string]int
}

func (i importacion) exec(tabla, q string, a ...any) error {
	i.n[tabla]++
	_, err := i.tx.ExecContext(i.ctx, q, a...)
	return err
}

func (i importacion) cada(q string, f func(*sql.Rows) error) error {
	filas, err := i.viejo.QueryContext(i.ctx, q)
	if err != nil {
		return err
	}
	defer filas.Close()
	for filas.Next() {
		if err := f(filas); err != nil {
			return err
		}
	}
	return filas.Err()
}

func (i importacion) sueltas() error {
	for _, x := range []struct {
		tabla, lee, pone string
		columnas         int
	}{
		{"eventos", `SELECT ts, tipo, mac, de_ap, a_ap FROM eventos WHERE ts IS NOT NULL AND tipo IS NOT NULL AND mac IS NOT NULL UNION ALL SELECT ts, tipo, objeto, de, a FROM eventos_switch WHERE ts IS NOT NULL AND tipo IS NOT NULL AND objeto IS NOT NULL ORDER BY 1`, "INSERT INTO eventos VALUES (?,?,?,?,?)", 5},
		{"vistos", "SELECT mac, COALESCE(primera, ultima), COALESCE(ultima, primera), COALESCE(ip, ''), 'AP ' || COALESCE(ap, '?') FROM vistos WHERE mac IS NOT NULL AND COALESCE(primera, ultima) IS NOT NULL", "INSERT INTO vistos VALUES (?,?,?,?,?)", 5},
		{"presentes", "SELECT mac, COALESCE(ap, '?') FROM presentes WHERE mac IS NOT NULL", "INSERT INTO presentes VALUES (?,?)", 2},
		{"mac_puerto", "SELECT mac, COALESCE(puerto, '?'), COALESCE(primera, ultima), COALESCE(ultima, primera) FROM mac_puerto WHERE mac IS NOT NULL AND COALESCE(primera, ultima) IS NOT NULL", "INSERT INTO mac_puerto VALUES (?,?,?,?)", 4},
		{"puertos_estado", "SELECT puerto, estado, COALESCE(mbps, 0), poe FROM puertos_estado WHERE puerto IS NOT NULL AND estado IS NOT NULL", "INSERT INTO puertos_estado VALUES (?,?,?,?)", 4},
		{"puertos_muestras", "SELECT puerto, ts, 60, in_bps, out_bps, COALESCE(errores, 0), COALESCE(descartes, 0) FROM puertos_muestras WHERE ts IS NOT NULL AND puerto IS NOT NULL AND in_bps IS NOT NULL AND out_bps IS NOT NULL",
			"INSERT OR IGNORE INTO puertos_muestras VALUES (?,?,?,?,?,?,?)", 7},
	} {
		if err := i.cada(x.lee, func(f *sql.Rows) error {
			v, p := make([]any, x.columnas), make([]any, x.columnas)
			for k := range v {
				p[k] = &v[k]
			}
			if err := f.Scan(p...); err != nil {
				return err
			}
			return i.exec(x.tabla, x.pone, v...)
		}); err != nil {
			return fmt.Errorf("%s: %w", x.tabla, err)
		}
	}
	return nil
}

// metricas: las que aún tienen uso; las demás (p. ej. los picos de PoE viejos) se quedan en el archivo.
func (i importacion) metricas() error {
	var a *tramoMetrica
	cerrar := func() error {
		if a == nil {
			return nil
		}
		return i.exec("metricas", guardaMetrica, a.clave, a.desde, a.hasta, a.valor)
	}
	if err := i.cada("SELECT clave, ts, valor FROM metricas WHERE valor IS NOT NULL AND clave IS NOT NULL AND ts IS NOT NULL ORDER BY clave, ts", func(f *sql.Rows) error {
		var k string
		var ts int64
		var v float64
		if err := f.Scan(&k, &ts, &v); err != nil {
			return err
		}
		c, hay := claseDe(k)
		if !hay || a != nil && a.clave == k && ts <= a.hasta {
			return nil
		}
		if a != nil && a.clave == k && ts-a.hasta <= c.huecoS && c.igual(a.valor, v) {
			a.hasta = ts
			return nil
		}
		if err := cerrar(); err != nil {
			return err
		}
		a = &tramoMetrica{clave: k, desde: ts, hasta: ts, valor: v}
		return nil
	}); err != nil {
		return fmt.Errorf("metricas: %w", err)
	}
	if err := cerrar(); err != nil {
		return err
	}
	return i.cada("SELECT clave, ts, COALESCE(min, prom), prom, COALESCE(max, prom) FROM metricas_hora WHERE prom IS NOT NULL AND clave IS NOT NULL AND ts IS NOT NULL", func(f *sql.Rows) error {
		var k string
		var ts int64
		var mn, p, mx float64
		if err := f.Scan(&k, &ts, &mn, &p, &mx); err != nil {
			return err
		}
		if _, hay := claseDe(k); !hay {
			return nil
		}
		return i.exec("metricas_hora", "INSERT OR IGNORE INTO metricas_hora VALUES (?,?,?,?,?,3600)", k, ts, mn, p, mx)
	})
}

func (i importacion) wifi() error {
	var t *TramoWiFi
	cerrar := func() error {
		if t == nil {
			return nil
		}
		return i.exec("muestras", guardaWiFi, t.MAC, t.Desde, t.Hasta, t.AP, t.SSID, t.Banda, t.Canal, t.RSSI, t.SNR, t.Mbps, t.IP)
	}
	if err := i.cada(`SELECT mac, ts, COALESCE(ap, '?'), COALESCE(ssid, ''), COALESCE(banda, ''), COALESCE(canal, 0), COALESCE(rssi, -100), COALESCE(snr, 0), COALESCE(mbps, 0), COALESCE(ip, '')
		FROM muestras WHERE mac IS NOT NULL AND ts IS NOT NULL ORDER BY mac, ts`, func(f *sql.Rows) error {
		var c lectura.Cliente
		var ts int64
		if err := f.Scan(&c.MAC, &ts, &c.AP, &c.SSID, &c.Banda, &c.Canal, &c.RSSI, &c.SNR, &c.Mbps, &c.IP); err != nil {
			return err
		}
		if t != nil && t.MAC == c.MAC && ts <= t.Hasta {
			return nil
		}
		if t != nil && t.MAC == c.MAC && ts-t.Hasta <= huecoNormal && t.sigue(c) {
			t.Hasta = ts
			return nil
		}
		if err := cerrar(); err != nil {
			return err
		}
		t = &TramoWiFi{Desde: ts, Hasta: ts, Cliente: c}
		return nil
	}); err != nil {
		return fmt.Errorf("muestras: %w", err)
	}
	return cerrar()
}

func (i importacion) cable() error {
	var t *tramoCable
	cerrar := func() error {
		if t == nil {
			return nil
		}
		return i.exec("muestras_cable", guardaCable, t.mac, t.desde, t.hasta, t.puerto)
	}
	if err := i.cada("SELECT mac, ts, COALESCE(puerto, '') FROM muestras_cable WHERE mac IS NOT NULL AND ts IS NOT NULL ORDER BY mac, ts", func(f *sql.Rows) error {
		x := &tramoCable{}
		if err := f.Scan(&x.mac, &x.desde, &x.puerto); err != nil {
			return err
		}
		x.hasta = x.desde
		if t != nil && t.mac == x.mac && x.desde <= t.hasta {
			return nil
		}
		if t != nil && t.mac == x.mac && t.puerto == x.puerto && x.desde-t.hasta <= huecoNormal {
			t.hasta = x.desde
			return nil
		}
		if err := cerrar(); err != nil {
			return err
		}
		t = x
		return nil
	}); err != nil {
		return fmt.Errorf("muestras_cable: %w", err)
	}
	return cerrar()
}
