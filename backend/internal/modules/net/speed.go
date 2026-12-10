package net

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	"tonatiuh/backend/internal/reading"
)

const (
	connections   = 4
	byDirection   = 8 * time.Second
	downloadBytes = 50_000_000
	uploadBytes   = 25_000_000
)

// Speed measures against Cloudflare: 4 connections, 8 s per direction. Only every 4 hours, so as not to saturate the home.
type Speed struct {
	URL   string // https://speed.cloudflare.com
	H     *http.Client
	Brand string // file that remembers the last good one: a restart doesn't load the line again
}

// Missing is the time until the next one, when measuring every so often.
func (v Speed) Missing(every time.Duration, now time.Time) time.Duration {
	i, err := os.Stat(v.Brand)
	if err != nil || i.ModTime().After(now) { // no mark, or one from a wrong clock
		return 0
	}
	return max(0, every-now.Sub(i.ModTime()))
}

// Read measures download and upload.
func (v Speed) Read(ctx context.Context, _ reading.Orders) (any, error) {
	b, err := v.measure(ctx, func(ctx context.Context, n *atomic.Int64) error {
		r, err := v.ask(ctx, http.MethodGet, fmt.Sprintf("%s/__down?bytes=%d", v.URL, downloadBytes), nil)
		if err != nil {
			return err
		}
		defer r.Body.Close()
		_, err = io.Copy(counter{n}, r.Body)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	s, err := v.measure(ctx, func(ctx context.Context, n *atomic.Int64) error {
		r, err := v.ask(ctx, http.MethodPost, v.URL+"/__up", io.TeeReader(io.LimitReader(zeros{}, uploadBytes), counter{n}))
		if err != nil {
			return err
		}
		return r.Body.Close()
	})
	if err != nil {
		return nil, fmt.Errorf("upload: %w", err)
	}
	if v.Brand != "" {
		if err := os.WriteFile(v.Brand, nil, 0o600); err != nil {
			return nil, err
		}
		if err := os.Chtimes(v.Brand, time.Time{}, time.Now()); err != nil {
			return nil, err
		}
	}
	return reading.SpeedData{DownloadMbps: b, UploadMbps: s}, nil
}

func (v Speed) ask(ctx context.Context, method, url string, body io.Reader) (*http.Response, error) {
	p, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	r, err := v.H.Do(p)
	if err != nil {
		return nil, err
	}
	if r.StatusCode != http.StatusOK {
		return nil, errors.Join(fmt.Errorf("replied %d", r.StatusCode), r.Body.Close())
	}
	return r, nil
}

func (v Speed) measure(ctx context.Context, one func(context.Context, *atomic.Int64) error) (float64, error) {
	c, end := context.WithTimeout(ctx, byDirection)
	defer end()
	var n atomic.Int64
	t := time.Now()
	errs := make(chan error, connections)
	for range connections {
		go func() { errs <- one(c, &n) }()
	}
	var bad error
	for range connections {
		if err := <-errs; err != nil && !errors.Is(err, context.DeadlineExceeded) {
			bad = err
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s := time.Since(t).Seconds()
	if n.Load() == 0 || s <= 0 {
		if bad == nil {
			bad = errors.New("no data went through")
		}
		return 0, bad
	}
	return math.Round(float64(n.Load())*8/s/1e5) / 10, nil
}

type counter struct{ n *atomic.Int64 }

func (c counter) Write(b []byte) (int, error) { c.n.Add(int64(len(b))); return len(b), nil }

type zeros struct{}

func (zeros) Read(b []byte) (int, error) { clear(b); return len(b), nil }
