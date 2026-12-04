// Package agenda dice a qué hora le toca a un cambio programado, en la zona de la casa y con sus cambios de horario.
package agenda

import (
	"regexp"
	"slices"
	"time"
)

// MaxDias de anticipación.
const MaxDias = 366

// Cuando le toca. Una: fecha y hora; semanal: días y hora.
type Cuando struct {
	Tipo  string   `json:"tipo"`
	Fecha string   `json:"fecha,omitempty"`
	Hora  string   `json:"hora"`
	Dias  []string `json:"dias,omitempty"`
}

// Dias de la semana, desde el domingo.
var Dias = []string{"domingo", "lunes", "martes", "miercoles", "jueves", "viernes", "sabado"}

var formaHora = regexp.MustCompile(`^([01][0-9]|2[0-3]):[0-5][0-9]$`)

// Valido: con lo de su tipo y nada más.
func (c Cuando) Valido() bool {
	if !formaHora.MatchString(c.Hora) {
		return false
	}
	switch c.Tipo {
	case "una":
		_, err := time.Parse("2006-01-02", c.Fecha)
		return err == nil && len(c.Dias) == 0
	case "semanal":
		for i, d := range c.Dias {
			if !slices.Contains(Dias, d) || slices.Contains(c.Dias[:i], d) {
				return false
			}
		}
		return len(c.Dias) > 0 && c.Fecha == ""
	}
	return false
}

// Igual, sin que importe el orden de los días.
func (c Cuando) Igual(o Cuando) bool {
	a, b := slices.Clone(c.Dias), slices.Clone(o.Dias)
	slices.Sort(a)
	slices.Sort(b)
	return c.Tipo == o.Tipo && c.Fecha == o.Fecha && c.Hora == o.Hora && slices.Equal(a, b)
}

// momento de esa hora ese día. Si no existe, el primero que sigue; si existe dos veces, la primera.
func momento(dia time.Time, hora string, z *time.Location) time.Time {
	h, _ := time.Parse("15:04", hora)
	quiero := dia.Format("2006-01-02") + " " + hora
	t := time.Date(dia.Year(), dia.Month(), dia.Day(), h.Hour(), h.Minute(), 0, 0, z).Add(-4 * time.Hour) // ningún cambio de horario pasa de 3 h
	for t.In(z).Format("2006-01-02 15:04") < quiero {
		t = t.Add(time.Minute)
	}
	return t.UTC()
}

// Siguiente vez después de un momento; falso si ya no hay.
func (c Cuando) Siguiente(desde time.Time, z *time.Location) (time.Time, bool) {
	if !c.Valido() {
		return time.Time{}, false
	}
	if c.Tipo == "una" {
		d, _ := time.Parse("2006-01-02", c.Fecha)
		t := momento(d, c.Hora, z)
		return t, t.After(desde)
	}
	hoy := desde.In(z)
	for i := -1; i <= 8; i++ {
		d := time.Date(hoy.Year(), hoy.Month(), hoy.Day()+i, 12, 0, 0, 0, time.UTC)
		if !slices.Contains(c.Dias, Dias[d.Weekday()]) {
			continue
		}
		if t := momento(d, c.Hora, z); t.After(desde) {
			return t, true
		}
	}
	return time.Time{}, false
}

// LeToca justo en ese momento.
func (c Cuando) LeToca(t time.Time, z *time.Location) bool {
	x, hay := c.Siguiente(t.Add(-time.Second), z)
	return hay && x.Equal(t)
}
