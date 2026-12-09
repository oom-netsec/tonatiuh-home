// Package previo lee las carpetas de los servicios anteriores para importarlas una vez: solo lectura y sin seguir enlaces.
package legacy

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
func Open(folder string) (*os.Root, error) {
	folder = filepath.Clean(folder) // con diagonal al final, Lstat seguiría el enlace
	i, err := os.Lstat(folder)
	if err != nil {
		return nil, err
	}
	if !i.IsDir() {
		return nil, fmt.Errorf("%s: no es una carpeta", folder)
	}
	return os.OpenRoot(folder)
}

// Carpeta dice si ruta es una carpeta de verdad, sin enlaces en el camino.
func Folder(r *os.Root, rpath string) bool { return real(r, rpath, fs.ModeDir) == nil }

func real(r *os.Root, rpath string, typ fs.FileMode) error {
	p := strings.Split(path.Clean(rpath), "/")
	for k := range p {
		t := fs.ModeDir
		if k == len(p)-1 {
			t = typ
		}
		i, err := r.Lstat(path.Join(p[:k+1]...))
		if err != nil {
			return err
		}
		if i.Mode().Type() != t {
			return fmt.Errorf("%s: no se lee (enlace o tipo inesperado)", rpath)
		}
	}
	return nil
}

// Archivo normal, abierto para leer.
func File(r *os.Root, rpath string) (*os.File, fs.FileInfo, error) {
	if err := real(r, rpath, 0); err != nil {
		return nil, nil, err
	}
	before, err := r.Lstat(rpath)
	if err != nil {
		return nil, nil, err
	}
	f, err := r.OpenFile(rpath, os.O_RDONLY|syscall.O_NONBLOCK, 0) // que una tubería puesta en medio no cuelgue
	if err != nil {
		return nil, nil, err
	}
	i, err := f.Stat()
	if err != nil || !os.SameFile(before, i) {
		f.Close()
		return nil, nil, fmt.Errorf("%s: cambió mientras se abría", rpath)
	}
	return f, i, nil
}
