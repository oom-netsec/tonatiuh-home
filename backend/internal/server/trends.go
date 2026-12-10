package server

import (
	"context"
	"strings"
	"time"

	"tonatiuh/backend/internal/api"
	"tonatiuh/backend/internal/reports"
	"tonatiuh/backend/internal/series"
)

func (s *Server) Trends(ctx context.Context, _ api.TrendsRequestObject) (api.TrendsResponseObject, error) {
	return remember(&s.memo, "trends", 10*time.Minute, func() (r api.Trends200JSONResponse, err error) {
		ctx := context.WithoutCancel(ctx)
		b, ports := s.statusReport(), s.LiveHub.Snapshot().Ports()
		as, err := s.Actions.Between(ctx, b.Today.AddDate(0, 0, -series.LengthDays), b.Today)
		if err != nil {
			return r, err
		}
		var tests []reports.Test
		var done []reports.DoneIn
		for _, a := range as {
			if a.Action == "cable_test" {
				if strings.HasPrefix(a.After, "pair ") || strings.HasPrefix(a.After, "par ") { // "par " is what 0.3 stored
					tests = append(tests, reports.Test{Port: a.Port, Text: a.After, When: a.End})
				}
			} else if a.Port != "" {
				done = append(done, reports.DoneIn{Port: a.Port, TS: a.End.Unix()})
			}
		}
		l, sin, err := b.Trends(ctx, ports, s.unique(ports), tests, done)
		if err != nil {
			return r, err
		}
		return pass[api.Trends200JSONResponse](map[string]any{"data": l, "noHistory": sin, "computed": b.Today.UTC()})
	})
}
