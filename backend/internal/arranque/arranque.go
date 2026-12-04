// Package arranque es lo común de los tres servicios: configuración en JSON, secretos en archivos 600, señales y salud.
package arranque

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

	"tonatiuh/backend/internal/registro"
)

// Version y Commit los pone el enlazador (-X).
var Version, Commit = "desarrollo", "desconocido"

// LeerConfig lee un JSON sin campos de más: un error de dedo no se ignora.
func LeerConfig(ruta string, destino any) error {
	d, err := os.ReadFile(ruta)
	if err != nil {
		return err
	}
	x := json.NewDecoder(bytes.NewReader(d))
	x.DisallowUnknownFields()
	if err := x.Decode(destino); err != nil {
		return fmt.Errorf("%s: %w", ruta, err)
	}
	return nil
}

// Secretos lee un archivo CLAVE=valor que solo su dueño puede leer.
func Secretos(ruta string) (map[string]registro.Secreto, error) {
	i, err := os.Stat(ruta)
	if err != nil {
		return nil, err
	}
	if i.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s: debe tener permisos 600", ruta)
	}
	d, err := os.ReadFile(ruta)
	if err != nil {
		return nil, err
	}
	r := map[string]registro.Secreto{}
	for l := range strings.Lines(string(d)) {
		k, v, hay := strings.Cut(strings.TrimRight(l, "\r\n"), "=")
		k = strings.TrimSpace(k)
		if hay && !strings.HasPrefix(k, "#") {
			if n := len(v); n >= 2 && (v[0] == '"' || v[0] == '\'') && v[n-1] == v[0] { // solo un par que la envuelve: lo demás es de ella
				v = v[1 : n-1]
			}
			r[k] = registro.Secreto(v)
		}
	}
	return r, nil
}

// Contexto que termina con SIGINT o SIGTERM.
func Contexto() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}

// Servir atiende hasta que termina ctx, y deja acabar lo que esté en curso.
func Servir(ctx context.Context, l net.Listener, h http.Handler, escritura time.Duration) error {
	s := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: escritura, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 16 << 10,
		ErrorLog: slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug)}
	fin := make(chan error, 1)
	go func() { fin <- s.Serve(l) }()
	select {
	case err := <-fin:
		return err
	case <-ctx.Done():
	}
	c, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancelar()
	err := s.Shutdown(c)
	if e := <-fin; !errors.Is(e, http.ErrServerClosed) {
		err = errors.Join(err, e)
	}
	return err
}

// Cada llama f ahora y luego cada d, hasta que termina ctx. Un error se registra; un panic no tira el servicio.
func Cada(ctx context.Context, log *slog.Logger, que string, d time.Duration, f func(context.Context) error) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		if err := protegida(ctx, f); err != nil && ctx.Err() == nil {
			log.Error(que, "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func protegida(ctx context.Context, f func(context.Context) error) (err error) {
	defer func() {
		if x := recover(); x != nil {
			err = fmt.Errorf("pánico: %v", x)
		}
	}()
	return f(ctx)
}
