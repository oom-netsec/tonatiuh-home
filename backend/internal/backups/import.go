package backups

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"

	"tonatiuh/backend/internal/db"
	"tonatiuh/backend/internal/legacy"
)

const maxPrevious = 8 << 20 // the ones taken automatically had no limit

var previousFile = regexp.MustCompile(`^(\d{8}-\d{6})\.(cfg|json|bin)$`)

// Import brings in the previous app's backups: <folder>/<device>/YYYYMMDD-HHMMSS.<cfg|json|bin>, in that Pi's local time. Each one is
// marked in the same transaction: it can be repeated without duplicating or reviving what was already deleted here. skipped says which ones didn't and why.
func (r *Backups) Import(ctx context.Context, folder string, timezone *time.Location) (n int, skipped []string, err error) {
	root, err := legacy.Open(folder)
	if err != nil {
		return 0, nil, err
	}
	defer root.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range Devices {
		if _, err := root.Lstat(e.ID); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if !legacy.Folder(root, e.ID) {
			skipped = append(skipped, e.ID+": not a folder")
			continue
		}
		l, err := fs.ReadDir(root.FS(), e.ID)
		if err != nil {
			return n, skipped, err
		}
		slices.Reverse(l) // newest first: an expired one only goes in if there is nothing better
		for _, f := range l {
			m := previousFile.FindStringSubmatch(f.Name())
			if m == nil {
				continue
			}
			entered, reason, err := r.importOne(ctx, root, e.ID, f.Name(), m, timezone)
			if err != nil {
				return n, skipped, err
			}
			if entered {
				n++
			} else if reason != "" {
				skipped = append(skipped, e.ID+"/"+f.Name()+": "+reason)
			}
		}
	}
	return n, skipped, nil
}

func (r *Backups) importOne(ctx context.Context, root *os.Root, device, name string, m []string, timezone *time.Location) (entered bool, reason string, err error) {
	brand := "backup previous " + device + "/" + name
	var ya bool
	if err := r.b.Reads().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM settings WHERE key = ?)", brand).Scan(&ya); err != nil || ya {
		return false, "", err
	}
	t, err := time.ParseInLocation("20060102-150405", m[1], timezone)
	if err != nil || t.After(r.now()) {
		return false, "the date isn't valid", nil
	}
	typ, origin := typeOf[device], "weekly"
	if typ == "" {
		typ, origin = "binary", "uploaded"
	}
	if extension[typ] != path.Ext(name) {
		return false, "not one of the kinds that device keeps", nil
	}
	if origin != "uploaded" && t.Before(r.now().AddDate(0, -Months, 0)) {
		l, err := readRows(ctx, r.b.Reads(), "WHERE device = ? AND origin <> 'uploaded' LIMIT 1", device)
		if err != nil || len(l) > 0 {
			return false, "older than 6 months", err
		}
	}
	f, i, err := legacy.File(root, device+"/"+name)
	if err != nil {
		return false, strings.TrimPrefix(err.Error(), device+"/"+name+": "), nil
	}
	defer f.Close()
	if i.Size() == 0 || i.Size() > maxPrevious {
		return false, fmt.Sprintf("empty or larger than %d MB", maxPrevious>>20), nil
	}
	d, err := io.ReadAll(io.LimitReader(f, maxPrevious))
	if err != nil {
		return false, "", err
	}
	if typ != "binary" && !complete(device, d) {
		return false, "incomplete", nil
	}
	a := r.auditEntry("importer", "127.0.0.1", "import", device)
	a.Detail = name
	_, err = r.save(ctx, device, typ, origin, d, t, a, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO settings VALUES (?, 'imported')", brand)
		return err
	})
	return err == nil, "", err
}
