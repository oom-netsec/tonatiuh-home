package recolector

import (
	"context"

	"tonatiuh/backend/internal/fallo"
	"tonatiuh/backend/internal/firma"
	"tonatiuh/backend/internal/lectura"
)

// PorSocket entrega lotes al núcleo.
func PorSocket(c *firma.Cliente) func(context.Context, lectura.Lote) (lectura.Ordenes, error) {
	return func(ctx context.Context, l lectura.Lote) (o lectura.Ordenes, err error) {
		err = c.Pedir(ctx, "POST", "/lotes", l, &o)
		return o, err
	}
}

// rechazado: el núcleo contestó que ese lote no sirve; reintentarlo no cambia nada.
func rechazado(err error) bool {
	f := fallo.De(err)
	return f != nil && f.HTTP == 400
}
