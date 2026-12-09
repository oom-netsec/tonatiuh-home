package syslogd

import (
	"cmp"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"
)

// Ordenar comprime los días cerrados, borra lo de más de 6 meses y, si todo pasa del tope, los días más viejos. Diario.
// Sin hora de fiar solo se respeta el tope de tamaño.
// tope en bytes; 0, el de siempre (2 GB).
func Sort(folder string, now time.Time, limit int64, goodHour bool) error {
	return sortItems(folder, now, cmp.Or(limit, bytesLimit), goodHour)
}

func sortItems(folder string, now time.Time, limit int64, goodHour bool) error {
	type day struct {
		rpath string
		bytes int64
	}
	today, cut := now.Format("2006-01-02"), now.AddDate(0, 0, -days).Format("2006-01-02")
	var saved []day
	var total int64
	err := filepath.WalkDir(folder, func(rpath string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		n := d.Name()
		if strings.HasPrefix(n, previousTemporary) { // de un importador que se cortó
			i, err := d.Info()
			if err != nil || now.Sub(i.ModTime()) <= idleForZ {
				return err
			}
			return os.Remove(rpath)
		}
		date := strings.TrimSuffix(strings.TrimSuffix(n, ".zst"), ".jsonl")
		if _, err := time.Parse("2006-01-02", date); err != nil || !strings.Contains(n, ".jsonl") {
			return nil // LEEME.md y lo ajeno no se toca
		}
		if goodHour && date < cut {
			return os.Remove(rpath)
		}
		i, err := d.Info()
		if err != nil {
			return err
		}
		if strings.HasSuffix(n, ".jsonl") && goodHour && date != today && now.Sub(i.ModTime()) > idleForZ {
			if rpath, err = compress(rpath); err != nil {
				return err
			}
			if i, err = os.Stat(rpath); err != nil {
				return err
			}
		}
		saved = append(saved, day{rpath, i.Size()})
		total += i.Size()
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	sort.Slice(saved, func(i, j int) bool { return filepath.Base(saved[i].rpath) < filepath.Base(saved[j].rpath) })
	for _, g := range saved {
		if total <= limit || strings.HasPrefix(filepath.Base(g.rpath), today) {
			break
		}
		if err := os.Remove(g.rpath); err != nil {
			return err
		}
		total -= g.bytes
	}
	return nil
}

// comprimir: lo de una corrida interrumpida quedó en .parcial y se rehace; el original se borra solo cuando el comprimido quedó entero.
func compress(rpath string) (string, error) {
	e, err := os.Open(rpath)
	if err != nil {
		return "", err
	}
	defer e.Close()
	destination, partial := rpath+".zst", rpath+".zst.parcial"
	s, err := os.OpenFile(partial, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return "", err
	}
	if before, err := os.Open(destination); err == nil { // el día ya tenía lo suyo comprimido (el servidor arrancó con el reloj atrasado): se conserva y se agrega
		_, err = before.WriteTo(s)
		if err = errors.Join(err, before.Close()); err != nil {
			return "", errors.Join(err, s.Close(), os.Remove(partial))
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", errors.Join(err, s.Close(), os.Remove(partial))
	}
	z, err := zstd.NewWriter(s, zstd.WithEncoderConcurrency(1), zstd.WithWindowSize(1<<20))
	if err != nil {
		return "", errors.Join(err, s.Close())
	}
	_, err = e.WriteTo(z)
	if err = errors.Join(err, z.Close(), s.Sync(), s.Close()); err != nil {
		return "", errors.Join(err, os.Remove(partial))
	}
	if err := os.Rename(partial, destination); err != nil {
		return "", err
	}
	return destination, os.Remove(rpath)
}
