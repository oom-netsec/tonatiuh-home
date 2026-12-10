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

// Light of the 3D printer: the only thing written to it. No PIN (§7): admin only, and the core records it in the audit log. One at a time.
type Light struct {
	Account *bambu.Account // nil: not configured
	Log     *slog.Logger

	mu       sync.Mutex
	rejected bool
}

// Set the light.
func (l *Light) Set(ctx context.Context, on bool) error {
	if l.Account == nil {
		return fault.NotAvailable("bambu", "The 3D printer isn't configured in the executor").T("error.bambu.no_executor")
	}
	if !l.mu.TryLock() {
		return fault.Conflict("busy", "The light is already being changed").T("error.bambu.light_busy")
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
		l.rejected = true // not retried until a restart with another token
	case errors.Is(err, bambu.ErrDenied):
		return fault.Conflict("printer", "%v", err).T("error.bambu.light_denied")
	}
	if errors.Is(err, bambu.ErrRejected) {
		return fault.NotAvailable("bambu", "%v", err).T("error.bambu.rejected")
	}
	return fault.NotAvailable("bambu", "%v", err).T("error.bambu.other", "reason", err.Error())
}
