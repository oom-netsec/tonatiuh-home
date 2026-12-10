// Package legacy reads the previous services' folders to import them once: read-only and without following links.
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

// Open opens the folder; a link doesn't count.
func Open(folder string) (*os.Root, error) {
	folder = filepath.Clean(folder) // with a trailing slash, Lstat would follow the link
	i, err := os.Lstat(folder)
	if err != nil {
		return nil, err
	}
	if !i.IsDir() {
		return nil, fmt.Errorf("%s: not a folder", folder)
	}
	return os.OpenRoot(folder)
}

// Folder says whether rpath is a real folder, without links along the way.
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
			return fmt.Errorf("%s: not read (a link or an unexpected type)", rpath)
		}
	}
	return nil
}

// File: a regular file, opened for reading.
func File(r *os.Root, rpath string) (*os.File, fs.FileInfo, error) {
	if err := real(r, rpath, 0); err != nil {
		return nil, nil, err
	}
	before, err := r.Lstat(rpath)
	if err != nil {
		return nil, nil, err
	}
	f, err := r.OpenFile(rpath, os.O_RDONLY|syscall.O_NONBLOCK, 0) // so that a pipe put in the way doesn't hang
	if err != nil {
		return nil, nil, err
	}
	i, err := f.Stat()
	if err != nil || !os.SameFile(before, i) {
		f.Close()
		return nil, nil, fmt.Errorf("%s: changed while it was being opened", rpath)
	}
	return f, i, nil
}
