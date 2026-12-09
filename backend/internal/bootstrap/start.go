// Package arranque es lo común de los tres servicios: configuración en JSON, secretos en archivos 600, señales y salud.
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

// Version y Commit los pone el enlazador (-X).
var Version, Commit = "desarrollo", "desconocido"

// LeerConfig lee un JSON sin campos de más: un error de dedo no se ignora.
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

// Secretos lee un archivo CLAVE=valor que solo su dueño puede leer.
func Secrets(rpath string) (map[string]logging.Secret, error) {
	i, err := os.Stat(rpath)
	if err != nil {
		return nil, err
	}
	if i.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s: debe tener permisos 600", rpath)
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
			if n := len(v); n >= 2 && (v[0] == '"' || v[0] == '\'') && v[n-1] == v[0] { // solo un par que la envuelve: lo demás es de ella
				v = v[1 : n-1]
			}
			r[k] = logging.Secret(v)
		}
	}
	return r, nil
}

// Contexto que termina con SIGINT o SIGTERM.
func Context() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// Servir atiende hasta que termina ctx, y deja acabar lo que esté en curso.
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

// Cada llama f ahora y luego cada d, hasta que termina ctx. Un error se registra; un panic no tira el servicio.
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
			err = fmt.Errorf("pánico: %v", x)
		}
	}()
	return f(ctx)
}
