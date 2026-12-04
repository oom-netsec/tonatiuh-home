package respaldos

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

	"tonatiuh/backend/internal/base"
	"tonatiuh/backend/internal/previo"
)

const maxPrevio = 8 << 20 // los que se tomaban solos no tenían tope

var archivoPrevio = regexp.MustCompile(`^(\d{8}-\d{6})\.(cfg|json|bin)$`)

// Importar trae los respaldos de la app anterior: <carpeta>/<equipo>/AAAAMMDD-HHMMSS.<cfg|json|bin>, con la hora local de esa Pi. Cada uno queda
// marcado en la misma transacción: se puede repetir sin duplicar ni revivir lo que aquí ya se borró. saltados dice cuáles no y por qué.
func (r *Respaldos) Importar(ctx context.Context, carpeta string, zona *time.Location) (n int, saltados []string, err error) {
	raiz, err := previo.Abrir(carpeta)
	if err != nil {
		return 0, nil, err
	}
	defer raiz.Close()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range Equipos {
		if _, err := raiz.Lstat(e.ID); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if !previo.Carpeta(raiz, e.ID) {
			saltados = append(saltados, e.ID+": no es una carpeta")
			continue
		}
		l, err := fs.ReadDir(raiz.FS(), e.ID)
		if err != nil {
			return n, saltados, err
		}
		slices.Reverse(l) // del más nuevo al más viejo: lo vencido solo entra si no hay nada mejor
		for _, f := range l {
			m := archivoPrevio.FindStringSubmatch(f.Name())
			if m == nil {
				continue
			}
			entro, motivo, err := r.importarUno(ctx, raiz, e.ID, f.Name(), m, zona)
			if err != nil {
				return n, saltados, err
			}
			if entro {
				n++
			} else if motivo != "" {
				saltados = append(saltados, e.ID+"/"+f.Name()+": "+motivo)
			}
		}
	}
	return n, saltados, nil
}

func (r *Respaldos) importarUno(ctx context.Context, raiz *os.Root, equipo, nombre string, m []string, zona *time.Location) (entro bool, motivo string, err error) {
	marca := "respaldo previo " + equipo + "/" + nombre
	var ya bool
	if err := r.b.Lee().QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM ajustes WHERE clave = ?)", marca).Scan(&ya); err != nil || ya {
		return false, "", err
	}
	t, err := time.ParseInLocation("20060102-150405", m[1], zona)
	if err != nil || t.After(r.ahora()) {
		return false, "la fecha no vale", nil
	}
	tipo, origen := tipoDe[equipo], "semanal"
	if tipo == "" {
		tipo, origen = "binario", "subido"
	}
	if extension[tipo] != path.Ext(nombre) {
		return false, "no es de los que guarda ese equipo", nil
	}
	if origen != "subido" && t.Before(r.ahora().AddDate(0, -Meses, 0)) {
		l, err := leerFilas(ctx, r.b.Lee(), "WHERE equipo = ? AND origen <> 'subido' LIMIT 1", equipo)
		if err != nil || len(l) > 0 {
			return false, "tiene más de 6 meses", err
		}
	}
	f, i, err := previo.Archivo(raiz, equipo+"/"+nombre)
	if err != nil {
		return false, strings.TrimPrefix(err.Error(), equipo+"/"+nombre+": "), nil
	}
	defer f.Close()
	if i.Size() == 0 || i.Size() > maxPrevio {
		return false, fmt.Sprintf("está vacío o pasa de %d MB", maxPrevio>>20), nil
	}
	d, err := io.ReadAll(io.LimitReader(f, maxPrevio))
	if err != nil {
		return false, "", err
	}
	if tipo != "binario" && !completa(equipo, d) {
		return false, "está incompleto", nil
	}
	a := r.asiento("importador", "127.0.0.1", "importar", equipo)
	a.Detalle = nombre
	_, err = r.guardar(ctx, equipo, tipo, origen, d, t, a, func(tx base.Consultor) error {
		_, err := tx.ExecContext(ctx, "INSERT INTO ajustes VALUES (?, 'importado')", marca)
		return err
	})
	return err == nil, "", err
}
