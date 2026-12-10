package executor

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/fault"
)

const lightLimit = 12 * time.Second

// Luz de la impresora 3D: lo único que se le escribe. Sin PIN (§7): solo admin, y el núcleo lo deja en la bitácora. Una a la vez.
type Light struct {
	Account *bambu.Account // nula: sin configurar
	Log     *slog.Logger

	mu       sync.Mutex
	rejected bool
}

// Poner la luz.
func (l *Light) Set(ctx context.Context, on bool) error {
	if l.Account == nil {
		return fault.NotAvailable("bambu", "La impresora 3D no está configurada en el ejecutor").T("error.bambu.no_executor")
	}
	if !l.mu.TryLock() {
		return fault.Conflict("busy", "Ya se está cambiando la luz").T("error.bambu.light_busy")
	}
	defer l.mu.Unlock()
	if l.rejected {
		return fault.NotAvailable("bambu", "%v", bambu.ErrRejected).T("error.bambu.rejected")
	}
	ctx, end := context.WithTimeout(context.WithoutCancel(ctx), lightLimit)
	defer end()
	err := l.Account.Light(ctx, on)
	l.Log.Info("3D printer light", "on", on, "ok", err == nil)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, bambu.ErrRejected):
		l.rejected = true // no se reintenta hasta reiniciar con otro token
	case errors.Is(err, bambu.ErrDenied):
		return fault.Conflict("printer", "%v", err).T("error.bambu.light_denied")
	}
	if errors.Is(err, bambu.ErrRejected) {
		return fault.NotAvailable("bambu", "%v", err).T("error.bambu.rejected")
	}
	return fault.NotAvailable("bambu", "%v", err).T("error.bambu.other", "reason", err.Error())
}
