// Package informes arma lo que se ve en Operación a partir del historial: salud, incidentes, presencia, estadísticas, Proveedor,
// energía, expediente y la máquina del tiempo. Solo lee.
package reports

import (
	"time"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
)

// Base de todo informe: historial, inventario, zona horaria y la hora.
type Base struct {
	S        *series.Series
	Inv      *inventory.Snapshot
	Timezone *time.Location
	Today    time.Time
	// PuertoTplink: el del switch donde cuelga el TP-Link, deducido; vacío: no se sabe
	TplinkPort string
}

func (b Base) now() int64 { return b.Today.Unix() }

func portOf(ports []reading.Port, name string) *reading.Port {
	for i := range ports {
		if ports[i].Port == name {
			return &ports[i]
		}
	}
	return nil
}

func idOf(e *inventory.Device) *string {
	if e == nil {
		return nil
	}
	return &e.ID
}

// medianoche local de una fecha y la siguiente (los días de cambio de hora no duran 24 h).
func (b Base) day(t time.Time) (ini, end int64) {
	a, m, d := t.In(b.Timezone).Date()
	return time.Date(a, m, d, 0, 0, 0, 0, b.Timezone).Unix(), time.Date(a, m, d+1, 0, 0, 0, 0, b.Timezone).Unix()
}

func round(v float64, p float64) float64 {
	if v < 0 {
		return -round(-v, p)
	}
	return float64(int64(v*p+.5)) / p
}
