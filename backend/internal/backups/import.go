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

const maxPrevious = 8 << 20 // los que se tomaban solos no tenían tope

var previousFile = regexp.MustCompile(`^(\d{8}-\d{6})\.(cfg|json|bin)$`)

// Importar trae los respaldos de la app anterior: <carpeta>/<equipo>/AAAAMMDD-HHMMSS.<cfg|json|bin>, con la hora local de esa Pi. Cada uno queda
// marcado en la misma transacción: se puede repetir sin duplicar ni revivir lo que aquí ya se borró. saltados dice cuáles no y por qué.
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
			skipped = append(skipped, e.ID+": no es una carpeta")
			continue
		}
		l, err := fs.ReadDir(root.FS(), e.ID)
		if err != nil {
			return n, skipped, err
		}
		slices.Reverse(l) // del más nuevo al más viejo: lo vencido solo entra si no hay nada mejor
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
	brand := "respaldo previo " + device + "/" + name
	var already bool
	if err := r.b.Reads().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM ajustes WHERE clave = ?)", brand).Scan(&already); err != nil || already {
		return false, "", err
	}
	t, err := time.ParseInLocation("20060102-150405", m[1], timezone)
	if err != nil || t.After(r.now()) {
		return false, "la fecha no vale", nil
	}
	typ, origin := typeOf[device], "semanal"
	if typ == "" {
		typ, origin = "binario", "subido"
	}
	if extension[typ] != path.Ext(name) {
		return false, "no es de los que guarda ese equipo", nil
	}
	if origin != "subido" && t.Before(r.now().AddDate(0, -Months, 0)) {
		l, err := readRows(ctx, r.b.Reads(), "WHERE equipo = ? AND origen <> 'subido' LIMIT 1", device)
		if err != nil || len(l) > 0 {
			return false, "tiene más de 6 meses", err
		}
	}
	f, i, err := legacy.File(root, device+"/"+name)
	if err != nil {
		return false, strings.TrimPrefix(err.Error(), device+"/"+name+": "), nil
	}
	defer f.Close()
	if i.Size() == 0 || i.Size() > maxPrevious {
		return false, fmt.Sprintf("está vacío o pasa de %d MB", maxPrevious>>20), nil
	}
	d, err := io.ReadAll(io.LimitReader(f, maxPrevious))
	if err != nil {
		return false, "", err
	}
	if typ != "binario" && !complete(device, d) {
		return false, "está incompleto", nil
	}
	a := r.auditEntry("importador", "127.0.0.1", "importar", device)
	a.Detail = name
	_, err = r.save(ctx, device, typ, origin, d, t, a, func(tx db.Querier) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO ajustes VALUES (?, 'importado')", brand)
		return err
	})
	return err == nil, "", err
}
