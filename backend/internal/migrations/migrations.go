// Package migrations holds the migrations of both databases. They are only appended; applied ones are never edited.
package migrations

import (
	"context"
	"embed"
	"io/fs"

	"tonatiuh/backend/internal/db"
)

//go:embed operations/*.sql series/*.sql
var all embed.FS

// Operations are the migrations of operations.db; Series, those of series.db. Each may carry Go steps (see english.go).
var (
	Operations fs.FS = withSteps{sub("operations"), map[int]func(context.Context, db.Querier) error{7: operationsEnglish}}
	Series     fs.FS = withSteps{sub("series"), map[int]func(context.Context, db.Querier) error{4: seriesEnglish}}
)

func sub(d string) fs.FS {
	f, err := fs.Sub(all, d)
	if err != nil {
		panic(err)
	}
	return f
}
