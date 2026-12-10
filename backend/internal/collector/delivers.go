package collector

import (
	"context"

	"tonatiuh/backend/internal/fault"
	"tonatiuh/backend/internal/reading"
	"tonatiuh/backend/internal/signing"
)

// BySocket delivers batches to the core.
func BySocket(c *signing.Client) func(context.Context, reading.Batch) (reading.Orders, error) {
	return func(ctx context.Context, l reading.Batch) (o reading.Orders, err error) {
		err = c.Request(ctx, "POST", "/batches", l, &o)
		return o, err
	}
}

// rejected: the core answered that the batch is no good; retrying it changes nothing.
func rejected(err error) bool {
	f := fault.From(err)
	return f != nil && f.HTTP == 400
}
