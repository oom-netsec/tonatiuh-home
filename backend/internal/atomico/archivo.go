// Package atomico writes a file all or nothing: a temporary file in the same folder, fsync, rename only if everything went well,
// and fsync of the folder so the rename survives a power cut.
package atomico

import (
	"errors"
	"os"
	"path/filepath"
)

var escribir = (*os.File).Write // tests make it fail

// Escribir d in ruta with that mode. On any error the old file stays as it was.
func Escribir(ruta string, d []byte, modo os.FileMode) error {
	carpeta := filepath.Dir(ruta)
	f, err := os.CreateTemp(carpeta, "."+filepath.Base(ruta)+".nuevo-")
	if err != nil {
		return err
	}
	_, err = escribir(f, d)
	if err = errors.Join(err, f.Chmod(modo), f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if err := os.Rename(f.Name(), ruta); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	c, err := os.Open(carpeta)
	if err != nil {
		return err
	}
	return errors.Join(c.Sync(), c.Close())
}
