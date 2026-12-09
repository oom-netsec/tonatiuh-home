package bootstrap

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Candado sobre la carpeta de datos: el núcleo lo comparte mientras corre (dos a la vez pasa al desplegar); lo que pide que esté detenido lo toma solo.
// Se suelta al cerrarlo, o con el proceso.
func Lock(data string, only bool) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(data, "nucleo.candado"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	how := syscall.LOCK_SH
	if only {
		how = syscall.LOCK_EX
	}
	if err := syscall.Flock(int(f.Fd()), how|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}
