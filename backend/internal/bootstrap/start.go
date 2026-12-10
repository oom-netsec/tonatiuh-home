// Package bootstrap is what the three services share: JSON configuration, secrets in 600 files, signals and health.
package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"tonatiuh/backend/internal/logging"
)

// Version and Commit are set by the linker (-X).
var Version, Commit = "development", "unknown"

// Repo is the public repository's address with a final «/», set by the linker (-X) at release: it is not written in the tree. Empty in a
// development build, and then the core gives no guide or report links.
var Repo string

// ReadConfig reads a JSON with no extra fields: a typo is not ignored.
func ReadConfig(rpath string, destination any) error {
	d, err := os.ReadFile(rpath)
	if err != nil {
		return err
	}
	x := json.NewDecoder(bytes.NewReader(d))
	x.DisallowUnknownFields()
	if err := x.Decode(destination); err != nil {
		return fmt.Errorf("%s: %w", rpath, err)
	}
	return nil
}

// Secrets reads a KEY=value file that only its owner can read.
func Secrets(rpath string) (map[string]logging.Secret, error) {
	i, err := os.Stat(rpath)
	if err != nil {
		return nil, err
	}
	if i.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s: must have mode 600", rpath)
	}
	d, err := os.ReadFile(rpath)
	if err != nil {
		return nil, err
	}
	r := map[string]logging.Secret{}
	for l := range strings.Lines(string(d)) {
		k, v, there := strings.Cut(strings.TrimRight(l, "\r\n"), "=")
		k = strings.TrimSpace(k)
		if there && !strings.HasPrefix(k, "#") {
			if n := len(v); n >= 2 && (v[0] == '"' || v[0] == '\'') && v[n-1] == v[0] { // only one pair wrapping it: anything else is part of it
				v = v[1 : n-1]
			}
			r[k] = logging.Secret(v)
		}
	}
	return r, nil
}

// Context returns a context that ends on SIGINT or SIGTERM.
func Context() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// Serve serves until ctx ends, and lets whatever is in progress finish.
func Serve(ctx context.Context, l net.Listener, h http.Handler, write time.Duration) error {
	s := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: write, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 16 << 10,
		ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug)}
	end := make(chan error, 1)
	go func() { end <- s.Serve(l) }()
	select {
	case err := <-end:
		return err
	case <-ctx.Done():
	}
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	err := s.Shutdown(c)
	if e := <-end; !errors.Is(e, http.ErrServerClosed) {
		err = errors.Join(err, e)
	}
	return err
}

// Every calls f now and then every d, until ctx ends. An error is logged; a panic does not bring the service down.
func Every(ctx context.Context, log *slog.Logger, what string, d time.Duration, f func(context.Context) error) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		if err := protected(ctx, f); err != nil && ctx.Err() == nil {
			log.Error(what, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func protected(ctx context.Context, f func(context.Context) error) (err error) {
	defer func() {
		if x := recover(); x != nil {
			err = fmt.Errorf("panic: %v", x)
		}
	}()
	return f(ctx)
}
