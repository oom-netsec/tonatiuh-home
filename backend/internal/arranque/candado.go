package arranque

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Candado sobre la carpeta de datos: el núcleo lo comparte mientras corre (dos a la vez pasa al desplegar); lo que pide que esté detenido lo toma solo.
// Se suelta al cerrarlo, o con el proceso.
func Candado(datos string, solo bool) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(datos, "nucleo.candado"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	como := syscall.LOCK_SH
	if solo {
		como = syscall.LOCK_EX
	}
	if err := syscall.Flock(int(f.Fd()), como|syscall.LOCK_NB); err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
}
