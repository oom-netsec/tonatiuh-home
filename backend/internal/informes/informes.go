// Package informes arma lo que se ve en Operación a partir del historial: salud, incidentes, presencia, estadísticas, Proveedor,
// energía, expediente y la máquina del tiempo. Solo lee.
package informes

import (
	"time"

	"tonatiuh/backend/internal/inventario"
	"tonatiuh/backend/internal/lectura"
	"tonatiuh/backend/internal/series"
)

// Base de todo informe: historial, inventario, zona horaria y la hora.
type Base struct {
	S    *series.Series
	Inv  *inventario.Foto
	Zona *time.Location
	Hoy  time.Time
	// PuertoTplink: el del switch donde cuelga el TP-Link del estudio, deducido (1.17); vacío: PuertoEstudio
	PuertoTplink string
}

func (b Base) ahora() int64 { return b.Hoy.Unix() }

func puertoDe(puertos []lectura.Puerto, nombre string) *lectura.Puerto {
	for i := range puertos {
		if puertos[i].Puerto == nombre {
			return &puertos[i]
		}
	}
	return nil
}

func idDe(e *inventario.Equipo) *string {
	if e == nil {
		return nil
	}
	return &e.ID
}

// medianoche local de una fecha y la siguiente (los días de cambio de hora no duran 24 h).
func (b Base) dia(t time.Time) (ini, fin int64) {
	a, m, d := t.In(b.Zona).Date()
	return time.Date(a, m, d, 0, 0, 0, 0, b.Zona).Unix(), time.Date(a, m, d+1, 0, 0, 0, 0, b.Zona).Unix()
}

func redondo(v float64, p float64) float64 {
	if v < 0 {
		return -redondo(-v, p)
	}
	return float64(int64(v*p+.5)) / p
}
