package collector

import (
	"context"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/signing"
)

// PorSocket entrega lotes al núcleo.
func BySocket(c *signing.Client) func(context.Context, reading.Batch) (reading.Orders, error) {
	return func(ctx context.Context, l reading.Batch) (or reading.Orders, err error) {
		err = c.Request(ctx, "POST", "/lotes", l, &or)
		return or, err
	}
}

// rechazado: el núcleo contestó que ese lote no sirve; reintentarlo no cambia nada.
func rejected(err error) bool {
	f := fault.De(err)
	return f != nil && f.HTTP == 400
}
