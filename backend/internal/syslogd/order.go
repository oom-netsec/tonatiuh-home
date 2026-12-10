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

// Sort compresses closed days, removes what is older than 6 months and, if everything is over the limit, the oldest days. Daily.
// Without a trustworthy clock only the size limit is enforced.
// limit in bytes; 0 means the usual one (2 GB).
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
		if strings.HasPrefix(n, previousTemporary) { // from an importer that was cut off
			i, err := d.Info()
			if err != nil || now.Sub(i.ModTime()) <= idleForZ {
				return err
			}
			return os.Remove(rpath)
		}
		date := strings.TrimSuffix(strings.TrimSuffix(n, ".zst"), ".jsonl")
		if _, err := time.Parse("2006-01-02", date); err != nil || !strings.Contains(n, ".jsonl") {
			return nil // LEEME.md and anything foreign is left alone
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

// compress: an interrupted run left its output in .partial and it is redone; the original is removed only once the compressed file is complete.
func compress(rpath string) (string, error) {
	e, err := os.Open(rpath)
	if err != nil {
		return "", err
	}
	defer e.Close()
	destination, partial := rpath+".zst", rpath+".zst.partial"
	s, err := os.OpenFile(partial, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return "", err
	}
	if before, err := os.Open(destination); err == nil { // the day already had its compressed part (the server started with its clock behind): it is kept and appended to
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
