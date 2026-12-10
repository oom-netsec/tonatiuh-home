package collector

import (
	"context"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/signing"
)

// PorSocket entrega lotes al núcleo.
func BySocket(c *signing.Client) func(context.Context, reading.Batch) (reading.Orders, error) {
	return func(ctx context.Context, l reading.Batch) (o reading.Orders, err error) {
		err = c.Request(ctx, "POST", "/batches", l, &o)
		return o, err
	}
}

// rechazado: el núcleo contestó que ese lote no sirve; reintentarlo no cambia nada.
func rejected(err error) bool {
	f := fault.From(err)
	return f != nil && f.HTTP == 400
}
