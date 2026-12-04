package ejecutor

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"tonatiuh/backend/internal/bambu"
	"tonatiuh/backend/internal/fallo"
)

const topeLuz = 12 * time.Second

// Luz de la impresora 3D: lo único que se le escribe. Sin PIN (§7): solo admin, y el núcleo lo deja en la bitácora. Una a la vez.
type Luz struct {
	Cuenta *bambu.Cuenta // nula: sin configurar
	Log    *slog.Logger

	mu        sync.Mutex
	rechazada bool
}

// Poner la luz.
func (l *Luz) Poner(ctx context.Context, encendida bool) error {
	if l.Cuenta == nil {
		return fallo.NoDisponible("bambu", "La impresora 3D no está configurada en el ejecutor").T("error.bambu.sin_ejecutor")
	}
	if !l.mu.TryLock() {
		return fallo.Conflicto("ocupado", "Ya se está cambiando la luz").T("error.bambu.luz_ocupada")
	}
	defer l.mu.Unlock()
	if l.rechazada {
		return fallo.NoDisponible("bambu", "%v", bambu.ErrRechazada).T("error.bambu.rechazada")
	}
	ctx, fin := context.WithTimeout(context.WithoutCancel(ctx), topeLuz)
	defer fin()
	err := l.Cuenta.Luz(ctx, encendida)
	l.Log.Info("luz de la impresora 3D", "encendida", encendida, "ok", err == nil)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, bambu.ErrRechazada):
		l.rechazada = true // no se reintenta hasta reiniciar con otro token
	case errors.Is(err, bambu.ErrNegada):
		return fallo.Conflicto("impresora", "%v", err).T("error.bambu.luz_negada")
	}
	if errors.Is(err, bambu.ErrRechazada) {
		return fallo.NoDisponible("bambu", "%v", err).T("error.bambu.rechazada")
	}
	return fallo.NoDisponible("bambu", "%v", err).T("error.bambu.otro", "motivo", err.Error())
}
