package reports

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/migrations"
	"tonatiuh/backend/internal/series"
)

var ctx = context.Background()

// An outage imported from HA, from when nothing was measured here, counts in Provider the same as in internet; and one both measured and saved does not count twice.
func TestProviderAccountSavedOutages(t *testing.T) {
	timezone, _ := time.LoadLocation("Asia/Kolkata")
	now := time.Date(2026, 6, 10, 12, 0, 0, 0, timezone)
	clock := func() time.Time { return now }
	b, err := db.Open(ctx, filepath.Join(t.TempDir(), "s.db"), migrations.Series, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	s, err := series.Open(ctx, b, clock, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	en := func(d, h, m int) int64 { return time.Date(2026, 6, d, h, m, 0, 0, timezone).Unix() }
	for ts := en(9, 0, 0); ts < en(10, 0, 0); ts += 60 { // yesterday: measured, with 10 min down that were also saved
		v := 1.0
		if ts >= en(9, 5, 0) && ts < en(9, 5, 10) {
			v = 0
		}
		if err := s.Metrics(ts, map[string]float64{"net.internet": v, "net.provider_outage": 1 - v}); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []series.Outage{{Start: en(9, 5, 0), End: en(9, 5, 10)}, {Start: en(9, 8, 0), End: en(9, 8, 5)}, {Start: en(4, 10, 0), End: en(4, 10, 24)}, {Start: en(2, 23, 50), End: en(3, 0, 20)}} {
		s.SetOutage(c)
	}
	if err := s.Empty(ctx, true); err != nil {
		t.Fatal(err)
	}
	if err := s.Keep(ctx, true); err != nil {
		t.Fatal(err)
	}
	days, months, err := Base{S: s, Timezone: timezone, Today: now}.Provider(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// yesterday: 10 measured (and saved) and 5 that HA saw and the measurement did not
	want := map[string][4]int{"2026-06-09": {1440, 15, 15, 0}, "2026-06-04": {1440, 24, 24, 0}, "2026-06-03": {1440, 20, 20, 0}, "2026-06-02": {1440, 10, 10, 0}}
	for _, p := range days {
		if w := want[p.Name]; w != [4]int{p.Minutes, p.NoInternet, p.ByProvider, p.InHome} {
			t.Errorf("%+v", p)
		}
		delete(want, p.Name)
	}
	if len(want) != 0 {
		t.Error("missing", want)
	}
	if len(months) != 1 || months[0].NoInternet != 69 || months[0].ByProvider != 69 || months[0].Minutes != 4*1440 || months[0].Availability < 98.7 || months[0].Availability > 98.9 {
		t.Errorf("%+v", months)
	}
}
