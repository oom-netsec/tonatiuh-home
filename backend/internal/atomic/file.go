// Package atomic writes a file all or nothing: a temporary file in the same folder, fsync, rename only if everything went well,
// and fsync of the folder so the rename survives a power cut.
package atomic

import (
	"errors"
	"os"
	"path/filepath"
)

var write = (*os.File).Write // tests make it fail

// Write writes d to rpath with that mode. On any error the old file stays as it was.
func Write(rpath string, d []byte, mode os.FileMode) error {
	folder := filepath.Dir(rpath)
	f, err := os.CreateTemp(folder, "."+filepath.Base(rpath)+".new-")
	if err != nil {
		return err
	}
	_, err = write(f, d)
	if err = errors.Join(err, f.Chmod(mode), f.Sync(), f.Close()); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	if err := os.Rename(f.Name(), rpath); err != nil {
		return errors.Join(err, os.Remove(f.Name()))
	}
	c, err := os.Open(folder)
	if err != nil {
		return err
	}
	return errors.Join(c.Sync(), c.Close())
}
