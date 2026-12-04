package red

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

	"tonatiuh/backend/internal/lectura"
)

const (
	conexiones  = 4
	porSentido  = 8 * time.Second
	bytesBajada = 50_000_000
	bytesSubida = 25_000_000
)

// Velocidad contra Cloudflare: 4 conexiones, 8 s por sentido. Solo cada 4 horas, para no saturar la casa.
type Velocidad struct {
	URL   string // https://speed.cloudflare.com
	H     *http.Client
	Marca string // archivo que recuerda la última buena: reiniciar no vuelve a cargar la línea
}

// Falta para la siguiente, si se mide cada tanto.
func (v Velocidad) Falta(cada time.Duration, ahora time.Time) time.Duration {
	i, err := os.Stat(v.Marca)
	if err != nil || i.ModTime().After(ahora) { // sin marca, o de una hora que no era
		return 0
	}
	return max(0, cada-ahora.Sub(i.ModTime()))
}

// Leer mide bajada y subida.
func (v Velocidad) Leer(ctx context.Context, _ lectura.Ordenes) (any, error) {
	b, err := v.medir(ctx, func(ctx context.Context, n *atomic.Int64) error {
		r, err := v.pedir(ctx, http.MethodGet, fmt.Sprintf("%s/__down?bytes=%d", v.URL, bytesBajada), nil)
		if err != nil {
			return err
		}
		defer r.Body.Close()
		_, err = io.Copy(contador{n}, r.Body)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("bajada: %w", err)
	}
	s, err := v.medir(ctx, func(ctx context.Context, n *atomic.Int64) error {
		r, err := v.pedir(ctx, http.MethodPost, v.URL+"/__up", io.TeeReader(io.LimitReader(ceros{}, bytesSubida), contador{n}))
		if err != nil {
			return err
		}
		return r.Body.Close()
	})
	if err != nil {
		return nil, fmt.Errorf("subida: %w", err)
	}
	if v.Marca != "" {
		if err := os.WriteFile(v.Marca, nil, 0o600); err != nil {
			return nil, err
		}
		if err := os.Chtimes(v.Marca, time.Time{}, time.Now()); err != nil {
			return nil, err
		}
	}
	return lectura.DatosVelocidad{BajadaMbps: b, SubidaMbps: s}, nil
}

func (v Velocidad) pedir(ctx context.Context, metodo, url string, cuerpo io.Reader) (*http.Response, error) {
	p, err := http.NewRequestWithContext(ctx, metodo, url, cuerpo)
	if err != nil {
		return nil, err
	}
	r, err := v.H.Do(p)
	if err != nil {
		return nil, err
	}
	if r.StatusCode != http.StatusOK {
		return nil, errors.Join(fmt.Errorf("respondió %d", r.StatusCode), r.Body.Close())
	}
	return r, nil
}

func (v Velocidad) medir(ctx context.Context, una func(context.Context, *atomic.Int64) error) (float64, error) {
	c, fin := context.WithTimeout(ctx, porSentido)
	defer fin()
	var n atomic.Int64
	t := time.Now()
	errs := make(chan error, conexiones)
	for range conexiones {
		go func() { errs <- una(c, &n) }()
	}
	var mal error
	for range conexiones {
		if err := <-errs; err != nil && !errors.Is(err, context.DeadlineExceeded) {
			mal = err
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s := time.Since(t).Seconds()
	if n.Load() == 0 || s <= 0 {
		if mal == nil {
			mal = errors.New("no pasó ningún dato")
		}
		return 0, mal
	}
	return math.Round(float64(n.Load())*8/s/1e5) / 10, nil
}

type contador struct{ n *atomic.Int64 }

func (c contador) Write(b []byte) (int, error) { c.n.Add(int64(len(b))); return len(b), nil }

type ceros struct{}

func (ceros) Read(b []byte) (int, error) { clear(b); return len(b), nil }
