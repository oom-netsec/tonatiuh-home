package bootstrap

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Lock takes the lock on the data folder: the core holds it shared while it runs (two at once happens during a deploy); whatever needs
// the core stopped takes it exclusively. It is released when closed, or with the process.
func Lock(data string, only bool) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(data, "core.lock"), os.O_CREATE|os.O_RDWR, 0o600)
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
