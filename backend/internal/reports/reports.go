// Package reports builds what Operations shows from the history: health, incidents, presence, statistics, Provider,
// power, the device record and the time machine. It only reads.
package reports

import (
	"time"

	"tonatiuh/backend/internal/inventory"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/series"
)

// Base is what every report starts from: history, inventory, time zone and the current time.
type Base struct {
	S        *series.Series
	Inv      *inventory.Snapshot
	Timezone *time.Location
	Today    time.Time
	// TplinkPort is the switch port the TP-Link hangs from, deduced; empty: unknown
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

// day returns the local midnight of a date and the next one (days with a clock change do not last 24 h).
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
