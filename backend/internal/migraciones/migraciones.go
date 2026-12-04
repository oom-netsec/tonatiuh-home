// Package migraciones trae las migraciones de las dos bases. Solo se agregan al final; las aplicadas no se editan.
package migraciones

import (
	"embed"
	"io/fs"
)

//go:embed operacion/*.sql series/*.sql
var todo embed.FS

// Operacion son las migraciones de operacion.db; Series, las de series.db.
var Operacion, Series = sub("operacion"), sub("series")

func sub(d string) fs.FS {
	f, err := fs.Sub(todo, d)
	if err != nil {
		panic(err)
	}
	return f
}
