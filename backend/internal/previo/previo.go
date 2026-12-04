// Package previo lee las carpetas de los servicios anteriores para importarlas una vez: solo lectura y sin seguir enlaces.
package previo

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"syscall"
)

// Abrir la carpeta; un enlace no vale.
func Abrir(carpeta string) (*os.Root, error) {
	carpeta = filepath.Clean(carpeta) // con diagonal al final, Lstat seguiría el enlace
	i, err := os.Lstat(carpeta)
	if err != nil {
		return nil, err
	}
	if !i.IsDir() {
		return nil, fmt.Errorf("%s: no es una carpeta", carpeta)
	}
	return os.OpenRoot(carpeta)
}

// Carpeta dice si ruta es una carpeta de verdad, sin enlaces en el camino.
func Carpeta(r *os.Root, ruta string) bool { return real(r, ruta, fs.ModeDir) == nil }

func real(r *os.Root, ruta string, tipo fs.FileMode) error {
	p := strings.Split(path.Clean(ruta), "/")
	for k := range p {
		t := fs.ModeDir
		if k == len(p)-1 {
			t = tipo
		}
		i, err := r.Lstat(path.Join(p[:k+1]...))
		if err != nil {
			return err
		}
		if i.Mode().Type() != t {
			return fmt.Errorf("%s: no se lee (enlace o tipo inesperado)", ruta)
		}
	}
	return nil
}

// Archivo normal, abierto para leer.
func Archivo(r *os.Root, ruta string) (*os.File, fs.FileInfo, error) {
	if err := real(r, ruta, 0); err != nil {
		return nil, nil, err
	}
	antes, err := r.Lstat(ruta)
	if err != nil {
		return nil, nil, err
	}
	f, err := r.OpenFile(ruta, os.O_RDONLY|syscall.O_NONBLOCK, 0) // que una tubería puesta en medio no cuelgue
	if err != nil {
		return nil, nil, err
	}
	i, err := f.Stat()
	if err != nil || !os.SameFile(antes, i) {
		f.Close()
		return nil, nil, fmt.Errorf("%s: cambió mientras se abría", ruta)
	}
	return f, i, nil
}
